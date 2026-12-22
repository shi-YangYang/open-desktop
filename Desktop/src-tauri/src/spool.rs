// Download into an unguessable, non-executable partial file. The receiver
// verifies SHA-256 before asking us to publish it in the same directory.
use std::{
    collections::HashMap,
    fs,
    io::{self, Write},
    path::Path,
    sync::{
        atomic::{AtomicU32, Ordering},
        Arc, Mutex,
    },
};
use tauri::{
    ipc::{InvokeBody, Request},
    AppHandle, Manager, State,
};
use tempfile::NamedTempFile;

type Slot = Arc<Mutex<NamedTempFile>>;

#[derive(Default)]
pub struct Spools {
    serial: AtomicU32,
    open: Mutex<HashMap<u32, Slot>>,
}

fn partial(downloads: &Path) -> io::Result<NamedTempFile> {
    let folder = downloads.join("Open Desktop");
    fs::create_dir_all(&folder)?;
    if !fs::symlink_metadata(&folder)?.is_dir() {
        return Err(io::Error::other("下载目录无效。"));
    }
    tempfile::Builder::new()
        .prefix(".incoming-")
        .suffix(".part")
        .tempfile_in(folder)
}

#[tauri::command]
pub fn spool_open(app: AppHandle, state: State<'_, Spools>) -> Result<u32, String> {
    let downloads = app.path().download_dir().map_err(|e| e.to_string())?;
    let file = partial(&downloads).map_err(|e| e.to_string())?;
    let mut open = state.open.lock().unwrap();
    if open.len() >= 32 {
        return Err("请先完成其他文件的传输。".into());
    }
    let id = state.serial.fetch_add(1, Ordering::Relaxed);
    open.insert(id, Arc::new(Mutex::new(file)));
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
    let slot = state
        .open
        .lock()
        .unwrap()
        .get(&id)
        .cloned()
        .ok_or("文件传输已结束。")?;
    let mut file = slot.lock().unwrap();
    file.write_all(&chunk[4..]).map_err(|e| e.to_string())
}

fn publish(mut file: NamedTempFile, name: &str, size: u64) -> io::Result<String> {
    if name.trim().is_empty() || name.contains(['/', '\\', ':', '\0']) || name.ends_with(['.', ' '])
    {
        return Err(io::Error::other("文件名无效。"));
    }
    if file.as_file().metadata()?.len() != size {
        return Err(io::Error::other("文件长度不匹配。"));
    }
    file.as_file().sync_all()?;
    let folder = file.path().parent().unwrap().to_owned();
    let (stem, suffix) = name.split_at(name.rfind('.').filter(|at| *at > 0).unwrap_or(name.len()));
    let mut candidate = name.to_owned();
    for i in 1.. {
        match file.persist_noclobber(folder.join(&candidate)) {
            Ok(_) => return Ok(candidate),
            Err(err) if err.error.kind() == io::ErrorKind::AlreadyExists => {
                file = err.file;
                candidate = format!("{stem} ({i}){suffix}");
            }
            Err(err) => return Err(err.error),
        }
    }
    unreachable!()
}

#[tauri::command]
pub async fn spool_finish(
    id: u32,
    name: String,
    size: u64,
    state: State<'_, Spools>,
) -> Result<String, String> {
    // JS serializes the writes and waits for the final ACK before finishing.
    let slot = state
        .open
        .lock()
        .unwrap()
        .remove(&id)
        .ok_or("文件传输已结束。")?;
    let file = Arc::try_unwrap(slot)
        .map_err(|_| "文件仍在写入。")?
        .into_inner()
        .unwrap();
    tauri::async_runtime::spawn_blocking(move || publish(file, &name, size))
        .await
        .map_err(|e| e.to_string())?
        .map_err(|e| e.to_string())
}

#[tauri::command]
pub fn spool_drop(id: u32, state: State<'_, Spools>) {
    state.open.lock().unwrap().remove(&id);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn inbox_never_overwrites_or_publishes_partial_data() {
        let dir = tempfile::tempdir().unwrap();
        let inbox = dir.path().join("Open Desktop");
        let new = || partial(dir.path()).unwrap();
        let mut first = new();
        first.write_all(b"hello").unwrap();
        assert_eq!(publish(first, "测试.xyz", 5).unwrap(), "测试.xyz");
        assert_eq!(publish(new(), "测试.xyz", 0).unwrap(), "测试 (1).xyz");
        assert!(publish(new(), "../escape", 0).is_err());
        assert!(publish(new(), "partial", 1).is_err());
        drop(new());
        assert_eq!(fs::read(inbox.join("测试.xyz")).unwrap(), b"hello");
        assert_eq!(fs::read_dir(inbox).unwrap().count(), 2);
    }
}
