use rfd::{MessageButtons, MessageDialog, MessageDialogResult, MessageLevel};

pub fn error(message: &str) {
    MessageDialog::new()
        .set_title("Open Desktop")
        .set_level(MessageLevel::Error)
        .set_description(message)
        .show();
}

#[cfg(target_os = "windows")]
fn guide() -> bool {
    use std::ptr::null;
    #[link(name = "shell32")]
    extern "system" {
        fn ShellExecuteW(
            window: isize,
            operation: *const u16,
            file: *const u16,
            args: *const u16,
            dir: *const u16,
            show: i32,
        ) -> isize;
    }
    // Microsoft Evergreen Bootstrapper. Only open the download after consent.
    let url: Vec<u16> = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
        .encode_utf16()
        .chain(Some(0))
        .collect();
    unsafe { ShellExecuteW(0, null(), url.as_ptr(), null(), null(), 1) > 32 }
}

#[cfg(target_os = "macos")]
fn guide() -> bool {
    std::process::Command::new("/usr/bin/open")
        .arg("x-apple.systempreferences:com.apple.Software-Update-Settings.extension")
        .status()
        .is_ok_and(|s| s.success())
}

#[cfg(target_os = "linux")]
fn guide() -> bool {
    std::process::Command::new("xdg-open")
        .arg("apt:libwebkit2gtk-4.1-0")
        .spawn()
        .is_ok()
}

pub fn ready() -> bool {
    if tauri::webview_version().is_ok_and(|v| !v.trim().is_empty() && v != "0.0.0.0") {
        return true;
    }
    #[cfg(target_os = "windows")]
    let (message, action) = (
        "运行此应用需要 Microsoft Edge WebView2。请从微软下载安装，完成后重新打开应用。",
        "下载 WebView2",
    );
    #[cfg(target_os = "macos")]
    let (message, action) = (
        "系统 WebKit 不可用。请更新 macOS 后重新打开应用。",
        "打开软件更新",
    );
    #[cfg(target_os = "linux")]
    let (message, action) = (
        "运行此应用需要 WebKitGTK 4.1。请安装 libwebkit2gtk-4.1-0 后重新打开应用。",
        "打开软件安装器",
    );
    let reply = MessageDialog::new()
        .set_title("Open Desktop")
        .set_description(message)
        .set_level(MessageLevel::Warning)
        .set_buttons(MessageButtons::OkCancelCustom(action.into(), "退出".into()))
        .show();
    if (reply == MessageDialogResult::Custom(action.into()) || reply == MessageDialogResult::Ok)
        && !guide()
    {
        error("无法打开系统安装入口，请安装所需的运行组件后重试。");
    }
    false
}
