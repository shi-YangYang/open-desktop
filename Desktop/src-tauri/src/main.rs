#![cfg_attr(target_os = "windows", windows_subsystem = "windows")]
#[cfg(target_os = "linux")]
mod clipboard;
mod core;
mod runtime;
mod spool;

use std::sync::atomic::{AtomicU8, Ordering};
use tauri::{Manager, RunEvent, WebviewUrl, WebviewWindowBuilder, WindowEvent};

fn local(url: &tauri::Url) -> bool {
    let origin = (url.scheme(), url.host_str());
    let expected = if cfg!(target_os = "windows") {
        ("http", Some("tauri.localhost"))
    } else {
        ("tauri", Some("localhost"))
    };
    origin == expected && url.port().is_none() && matches!(url.path(), "" | "/" | "/index.html")
}

fn setup(app: &mut tauri::App) -> Result<(), Box<dyn std::error::Error>> {
    let dir = app
        .path()
        .download_dir()
        .ok()
        .and_then(|p| p.into_os_string().into_string().ok())
        .unwrap_or_default();
    #[cfg(target_os = "linux")]
    clipboard::attach();
    let boot = core::start(dir)?;
    app.manage(boot);
    let builder = WebviewWindowBuilder::new(app, "main", WebviewUrl::App("index.html".into()))
        .title("Open Desktop")
        .inner_size(1040., 720.)
        .min_inner_size(800., 540.)
        .center()
        .decorations(true)
        .visible(false)
        .disable_drag_drop_handler()
        .on_navigation(local)
        .on_new_window(|_, _| tauri::webview::NewWindowResponse::Deny);
    #[cfg(target_os = "macos")]
    let builder = builder
        .title_bar_style(tauri::TitleBarStyle::Overlay)
        .hidden_title(true);

    let window = builder.build()?;
    #[cfg(target_os = "linux")]
    {
        use gtk::prelude::*;
        // Install the native client-side header before mapping the window.
        // The desktop chooses button layout, icon theme and window actions.
        let header = gtk::HeaderBar::new();
        header.set_title(Some("Open Desktop"));
        header.set_show_close_button(true);
        header.set_has_subtitle(false);
        header.set_custom_title(Some(&gtk::Box::new(gtk::Orientation::Horizontal, 0)));
        let style = gtk::CssProvider::new();
        style.load_from_data(
            b"headerbar { background: #fff; box-shadow: none; border-bottom: 0; min-height: 34px; }",
        )?;
        header
            .style_context()
            .add_provider(&style, gtk::STYLE_PROVIDER_PRIORITY_APPLICATION);
        window.gtk_window()?.set_titlebar(Some(&header));
        header.show_all();
    }
    #[cfg(target_os = "windows")]
    {
        use windows::Win32::Graphics::Dwm::{DwmSetWindowAttribute, DWMWA_CAPTION_COLOR};
        // Match the web surface on Windows 11. Older DWM keeps the system
        // colour; Windows always owns the frame, hit testing and Snap Layouts.
        let surface = 0x00ff_ffff_u32;
        // SAFETY: the HWND is live and DWM copies the COLORREF during this call.
        let _ = unsafe {
            DwmSetWindowAttribute(
                window.hwnd()?,
                DWMWA_CAPTION_COLOR,
                std::ptr::from_ref(&surface).cast(),
                std::mem::size_of_val(&surface) as u32,
            )
        };
    }
    window.show()?;
    Ok(())
}

// Keep the event loop alive for native capture cleanup (AppKit callbacks
// return on the main thread). Repeated close requests must not race shutdown.
static EXIT: AtomicU8 = AtomicU8::new(0);
fn shutdown(app: &tauri::AppHandle, code: i32) {
    if EXIT
        .compare_exchange(0, 1, Ordering::AcqRel, Ordering::Acquire)
        .is_err()
    {
        return;
    }
    let app = app.clone();
    tauri::async_runtime::spawn_blocking(move || {
        core::shutdown();
        EXIT.store(2, Ordering::Release);
        if code == tauri::RESTART_EXIT_CODE {
            app.request_restart();
        } else {
            app.exit(code);
        }
    });
}

fn main() {
    if !runtime::ready() {
        std::process::exit(1);
    }
    let app = tauri::Builder::default()
        .manage(spool::Spools::default())
        .invoke_handler(tauri::generate_handler![
            core::launch,
            core::request,
            spool::spool_open,
            spool::spool_write,
            spool::spool_finish,
            spool::spool_drop
        ])
        .setup(|app| {
            if let Err(problem) = setup(app) {
                runtime::error(&problem.to_string());
                shutdown(app.handle(), 1);
            }
            Ok(())
        })
        .build(tauri::generate_context!());
    let app = match app {
        Ok(app) => app,
        Err(e) => {
            runtime::error(&e.to_string());
            std::process::exit(1)
        }
    };
    app.run(|app, event| match event {
        RunEvent::WindowEvent {
            event: WindowEvent::CloseRequested { api, .. },
            ..
        } => {
            api.prevent_close();
            shutdown(app, 0);
        }
        RunEvent::ExitRequested { api, code, .. } if EXIT.load(Ordering::Acquire) != 2 => {
            api.prevent_exit();
            shutdown(app, code.unwrap_or(0));
        }
        _ => {}
    });
}
