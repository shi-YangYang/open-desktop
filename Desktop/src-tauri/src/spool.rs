// Temporary storage belongs to this process, never to a path from a peer.
// A verified transfer is copied only to a destination the user picked.
use std::{
    collections::HashMap,
    fs::File,
    io::{self, Seek, Write},
    sync::{
        atomic::{AtomicU32, Ordering},
        Arc, Mutex,
    },
};
use tauri::{
    ipc::{InvokeBody, Request},
    State,
};

struct Entry {
    file: File,
    finished: bool,
}
type Slot = Arc<Mutex<Entry>>;
#[derive(Default)]
pub struct Spools {
    serial: AtomicU32,
    open: Mutex<HashMap<u32, Slot>>,
}

impl Spools {
    fn get(&self, id: u32) -> Result<Slot, String> {
        self.open
            .lock()
            .unwrap()
            .get(&id)
            .cloned()
            .ok_or_else(|| "文件传输已结束。".into())
    }
}

#[tauri::command]
pub fn spool_open(state: State<'_, Spools>) -> Result<u32, String> {
    let mut open = state.open.lock().unwrap();
    if open.len() >= 32 {
        return Err("请先完成其他文件的传输。".into());
    }
    let file = tempfile::tempfile().map_err(|e| e.to_string())?;
    let id = state.serial.fetch_add(1, Ordering::Relaxed);
    open.insert(
        id,
        Arc::new(Mutex::new(Entry {
            file,
            finished: false,
        })),
    );
    Ok(id)
}

#[tauri::command]
pub async fn spool_write(request: Request<'_>, state: State<'_, Spools>) -> Result<(), String> {
    let InvokeBody::Raw(chunk) = request.body() else {
        return Err("需要二进制文件块。".into());
    };
    if !(5..=24 * 1024 + 4).contains(&chunk.len()) {
        return Err("文件块大小无效。".into());
    }
    let id = u32::from_le_bytes(chunk[..4].try_into().unwrap());
    let slot = state.get(id)?;
    let mut entry = slot.lock().unwrap();
    if entry.finished {
        return Err("文件已接收。".into());
    }
    entry.file.write_all(&chunk[4..]).map_err(|e| e.to_string())
}

#[tauri::command]
pub async fn spool_finish(id: u32, size: u64, state: State<'_, Spools>) -> Result<(), String> {
    let slot = state.get(id)?;
    let mut data = slot.lock().unwrap();
    if data.file.stream_position().map_err(|e| e.to_string())? != size {
        return Err("文件长度不匹配。".into());
    }
    data.finished = true;
    Ok(())
}

#[tauri::command]
pub fn spool_drop(id: u32, state: State<'_, Spools>) {
    state.open.lock().unwrap().remove(&id);
}

#[tauri::command]
pub async fn spool_save(id: u32, name: String, state: State<'_, Spools>) -> Result<bool, String> {
    if name.trim().is_empty()
        || name.contains(['/', '\\', ':', '\0'])
        || matches!(name.as_str(), "." | "..")
    {
        return Err("文件名无效。".into());
    }
    let slot = state.get(id)?;
    if !slot.lock().unwrap().finished {
        return Err("文件尚未校验。".into());
    }
    let Some(choice) = rfd::AsyncFileDialog::new()
        .set_file_name(&name)
        .save_file()
        .await
    else {
        return Ok(false);
    };
    let dest = choice.path().to_path_buf();
    let parent = dest.parent().ok_or("请选择保存位置。")?.to_path_buf();
    state.get(id)?;
    let staged =
        tauri::async_runtime::spawn_blocking(move || -> io::Result<tempfile::NamedTempFile> {
            let mut result = tempfile::NamedTempFile::new_in(parent)?;
            let mut data = slot.lock().unwrap();
            data.file.rewind()?;
            io::copy(&mut data.file, result.as_file_mut())?;
            result.as_file_mut().sync_all()?;
            Ok(result)
        })
        .await
        .map_err(|e| e.to_string())?
        .map_err(|e| e.to_string())?;
    state.get(id)?;
    staged.persist(dest).map_err(|e| e.error.to_string())?;
    spool_drop(id, state);
    Ok(true)
}
