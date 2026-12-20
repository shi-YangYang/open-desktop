// Every returned pointer has exactly one owner. No borrowed Go memory crosses
// the ABI. Media buffers use their own bounded channels, not invoke JSON.
use serde_json::Value;
use std::ffi::{c_char, CStr, CString};
#[cfg(target_os = "macos")]
type Dispatch = unsafe extern "C" fn(usize, *const c_char, *const c_char);

extern "C" {
    fn SparkDesktopStart(downloads: *const c_char) -> *mut c_char;
    fn SparkDesktopInvoke(
        method: *const c_char,
        path: *const c_char,
        body: *const c_char,
    ) -> *mut c_char;
    fn SparkDesktopFree(ptr: *mut c_char);
    fn SparkDesktopStop();
    #[cfg(target_os = "macos")]
    fn SparkDesktopAttachMac(callback: Dispatch);
    #[cfg(target_os = "macos")]
    fn SparkMacDispatch(token: usize, command: *const c_char, value: *const c_char);
}

fn string(input: String) -> Result<CString, String> {
    CString::new(input).map_err(|_| "请求包含无效字符。".into())
}

unsafe fn take(ptr: *mut c_char) -> Result<Value, String> {
    if ptr.is_null() {
        return Err("桌面服务未响应。".into());
    }
    let result = serde_json::from_slice(CStr::from_ptr(ptr).to_bytes());
    SparkDesktopFree(ptr);
    result.map_err(|_| "无法读取桌面服务响应。".into())
}

pub struct Startup(Value);

pub fn start(downloads: String) -> Result<Startup, String> {
    let dir = string(downloads)?;
    let value = unsafe {
        #[cfg(target_os = "macos")]
        SparkDesktopAttachMac(SparkMacDispatch);
        take(SparkDesktopStart(dir.as_ptr()))?
    };
    if let Some(error) = value["error"].as_str() {
        return Err(error.into());
    }
    Ok(Startup(value))
}

pub fn shutdown() {
    unsafe { SparkDesktopStop() }
}

#[tauri::command]
pub fn launch(state: tauri::State<'_, Startup>) -> Value {
    state.0.clone()
}

#[tauri::command]
pub async fn request(method: String, path: String, body: String) -> Result<Value, String> {
    let (method, path, body) = (string(method)?, string(path)?, string(body)?);
    tauri::async_runtime::spawn_blocking(move || unsafe {
        take(SparkDesktopInvoke(
            method.as_ptr(),
            path.as_ptr(),
            body.as_ptr(),
        ))
    })
    .await
    .map_err(|_| "无法执行桌面请求。".to_string())?
}
