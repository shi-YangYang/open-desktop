// On Wayland only the focused client has a valid seat serial. The portal
// process owns no window; the main Tauri GTK client must own the clipboard.
use gtk::{gdk, glib, prelude::*, Clipboard};
use std::{
    ffi::c_void,
    sync::{
        atomic::{AtomicU32, Ordering},
        mpsc,
    },
    time::Duration,
};

extern "C" {
    fn SparkDesktopAttachClipboard(callback: unsafe extern "C" fn(i32, *mut c_void, i32) -> u32);
}

static SEQUENCE: AtomicU32 = AtomicU32::new(1);

pub fn attach() {
    let board = Clipboard::get(&gdk::SELECTION_CLIPBOARD);
    board.connect_local("owner-change", false, |_| {
        SEQUENCE.fetch_add(1, Ordering::Release);
        None
    });
    unsafe { SparkDesktopAttachClipboard(operate) }
}

// Only the Go clipboard goroutines wait. Do not keep borrowed Go pointers
// in GTK callbacks; delayed reads after disconnect must not touch the caller.
unsafe extern "C" fn operate(action: i32, bytes: *mut c_void, length: i32) -> u32 {
    if action == 0 {
        return SEQUENCE.load(Ordering::Acquire);
    }
    if bytes.is_null() || !(1..=16384).contains(&length) {
        return 0;
    }
    let size = length as usize;
    let (tx, rx) = mpsc::channel();
    if action == 2 {
        let Ok(text) = std::str::from_utf8(std::slice::from_raw_parts(bytes.cast(), size)) else {
            return 0;
        };
        if text.contains('\0') {
            return 0;
        }
        let owned = text.to_owned();
        glib::idle_add_once(move || {
            let board = Clipboard::get(&gdk::SELECTION_CLIPBOARD);
            board.set_text(&owned);
            let _ = tx.send(Vec::new());
        });
    } else if action == 1 {
        glib::idle_add_once(move || {
            Clipboard::get(&gdk::SELECTION_CLIPBOARD).request_text(move |_, text| {
                let value = text
                    .filter(|s| s.len() <= size)
                    .unwrap_or_default()
                    .as_bytes()
                    .to_owned();
                let _ = tx.send(value);
            });
        });
    } else {
        return 0;
    }
    let Ok(data) = rx.recv_timeout(Duration::from_secs(1)) else {
        return 0;
    };
    if action == 2 {
        return 1;
    }
    std::ptr::copy_nonoverlapping(data.as_ptr(), bytes.cast(), data.len());
    data.len() as u32
}
