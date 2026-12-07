use serde::Deserialize;
use std::collections::HashSet;
use std::env;
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::{Duration, Instant};

use tauri::{
    menu::{Menu, MenuItem},
    tray::TrayIconBuilder,
    AppHandle, Manager,
};
use tauri_plugin_global_shortcut::{GlobalShortcutExt, ShortcutState};
use tauri_plugin_notification::NotificationExt;

const KERNEL_URL: &str = "http://127.0.0.1:18800";
const DESKTOP_AUTH_HEADER: &str = "X-Compa-Desktop-Auth";

#[derive(Clone)]
pub struct DesktopAuth {
    token: String,
}

impl DesktopAuth {
    pub fn generate() -> Option<Self> {
        let mut bytes = [0u8; 32];
        getrandom::fill(&mut bytes).ok()?;
        let token = bytes.iter().map(|byte| format!("{byte:02x}")).collect();
        Some(Self { token })
    }
}

#[derive(Default)]
pub struct DesktopSupervisor {
    child: Arc<Mutex<Option<Child>>>,
    stopping: Arc<AtomicBool>,
}

impl DesktopSupervisor {
    pub fn start(&self, auth: DesktopAuth, app_handle: AppHandle) {
        self.stopping.store(false, Ordering::SeqCst);
        let child_slot = Arc::clone(&self.child);
        let stopping = Arc::clone(&self.stopping);
        thread::spawn(move || {
            let mut restart_count = 0;
            let mut restart_window = Instant::now();
            loop {
                if stopping.load(Ordering::SeqCst) {
                    return;
                }
                let needs_spawn = child_slot.lock().map(|slot| slot.is_none()).unwrap_or(true);
                if needs_spawn {
                    if restart_count == 0 {
                        restart_window = Instant::now();
                    }
                    if restart_window.elapsed() > Duration::from_secs(30) {
                        restart_count = 0;
                        restart_window = Instant::now();
                    }
                    if restart_count >= 5 {
                        thread::sleep(Duration::from_secs(5));
                        continue;
                    }
                    if let Some(mut child) = spawn_launcher(&auth, &app_handle) {
                        if let Ok(mut slot) = child_slot.lock() {
                            if stopping.load(Ordering::SeqCst) {
                                let _ = child.kill();
                                let _ = child.wait();
                                return;
                            }
                            *slot = Some(child);
                        }
                        restart_count += 1;
                    } else {
                        thread::sleep(Duration::from_secs(2));
                    }
                }

                if let Ok(mut slot) = child_slot.lock() {
                    if let Some(child) = slot.as_mut() {
                        match child.try_wait() {
                            Ok(Some(_)) => *slot = None,
                            Ok(None) => {}
                            Err(_) => *slot = None,
                        }
                    }
                }
                thread::sleep(Duration::from_millis(500));
            }
        });
    }

    pub fn stop(&self) {
        self.stopping.store(true, Ordering::SeqCst);
        if let Ok(mut slot) = self.child.lock() {
            if let Some(mut child) = slot.take() {
                let _ = child.kill();
                let _ = child.wait();
            }
        }
    }
}

impl Drop for DesktopSupervisor {
    fn drop(&mut self) {
        self.stop();
    }
}

fn spawn_launcher(auth: &DesktopAuth, app_handle: &AppHandle) -> Option<Child> {
    let executable = launcher_executable(app_handle)?;
    let mut command = Command::new(executable);
    command
        .arg("-console")
        .arg("-no-browser")
        .arg("--host")
        .arg("127.0.0.1")
        .arg("--port")
        .arg("18800")
        .env("COMPA_GATEWAY_HOST", "127.0.0.1")
        .env("COMPA_DESKTOP_AUTH", &auth.token)
        .env("COMPA_BINARY", kernel_executable(app_handle).unwrap_or_default())
        .stdout(Stdio::inherit())
        .stderr(Stdio::inherit());
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x08000000;
        command.creation_flags(CREATE_NO_WINDOW);
    }
    match command.spawn() {
        Ok(child) => Some(child),
        Err(_) => None,
    }
}

fn find_packaged_binary(app_handle: &AppHandle, prefix: &str) -> Option<PathBuf> {
    let resource_dir = app_handle.path().resource_dir().ok()?;
    find_binary_in_tree(&resource_dir, prefix)
}

fn find_binary_in_tree(root: &std::path::Path, prefix: &str) -> Option<PathBuf> {
    fn visit(directory: &std::path::Path, prefix: &str, depth: usize) -> Option<PathBuf> {
        if depth > 3 {
            return None;
        }
        let entries = std::fs::read_dir(directory).ok()?;
        for entry in entries.flatten() {
            let path = entry.path();
            if path.is_file() {
                let name = path.file_name()?.to_string_lossy();
                if name == prefix
                    || name == format!("{prefix}.exe")
                    || name.starts_with(&format!("{prefix}-"))
                {
                    if prefix == "compa"
                        && (name.starts_with("compa-kernel")
                            || name.starts_with("compa-desktop"))
                    {
                        continue;
                    }
                    return Some(path);
                }
            } else if path.is_dir() {
                if let Some(found) = visit(&path, prefix, depth + 1) {
                    return Some(found);
                }
            }
        }
        None
    }
    visit(root, prefix, 0)
}

fn launcher_executable(app_handle: &AppHandle) -> Option<PathBuf> {
    if let Some(configured) = env::var_os("COMPA_LAUNCHER") {
        let configured = PathBuf::from(configured);
        if configured.is_file() {
            return Some(configured);
        }
    }
    if let Some(packaged) = find_packaged_binary(app_handle, "compa") {
        if !packaged.file_name().unwrap_or_default().to_string_lossy().starts_with("compa-desktop") {
            return Some(packaged);
        }
    }

    if let Ok(executable) = env::current_exe() {
        if let Some(directory) = executable.parent() {
            for name in ["compa.exe", "compa"] {
                let candidate = directory.join(name);
                if candidate.is_file() {
                    return Some(candidate);
                }
            }
        }
    }

    let executable_name = if cfg!(windows) { "compa.exe" } else { "compa" };
    let path = env::var_os("PATH")?;
    for directory in env::split_paths(&path) {
        let candidate = directory.join(executable_name);
        if candidate.is_file() {
            return Some(candidate);
        }
    }
    None
}

fn kernel_executable(app_handle: &AppHandle) -> Option<PathBuf> {
    if let Some(configured) = env::var_os("COMPA_BINARY") {
        let configured = PathBuf::from(configured);
        if configured.is_file() {
            return Some(configured);
        }
    }
    if let Some(packaged) = find_packaged_binary(app_handle, "compa-kernel") {
        return Some(packaged);
    }
    if let Ok(executable) = env::current_exe() {
        if let Some(directory) = executable.parent() {
            for name in ["compa-kernel.exe", "compa-kernel"] {
                let candidate = directory.join(name);
                if candidate.is_file() {
                    return Some(candidate);
                }
            }
        }
    }
    None
}

fn show_main(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.unminimize();
        let _ = window.show();
        let _ = window.set_focus();
    }
}

fn show_quick_capture(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.unminimize();
        let _ = window.show();
        let _ = window.set_focus();
        let _ = window.eval(&format!(
            "if(window.location.pathname!=='/'){{window.location.assign('/?quick_capture=1');}}else{{const u=new URL(window.location.href);u.searchParams.set('quick_capture','1');window.history.replaceState(null,'',u.pathname+u.search+u.hash);window.dispatchEvent(new CustomEvent('compa:quick-capture'));}}"
        ));
    }
}

#[derive(Deserialize)]
struct PendingApprovals {
    approvals: Vec<PendingApproval>,
}

#[derive(Deserialize)]
struct PendingApproval {
    id: String,
    #[serde(default)]
    summary: String,
}

#[derive(Deserialize)]
struct ApprovalReceiptList {
    receipts: Vec<ApprovalReceipt>,
}

#[derive(Deserialize)]
struct ApprovalReceipt {
    #[serde(default)]
    receipt_id: String,
    #[serde(default)]
    decision: String,
    #[serde(default)]
    execution: String,
    #[serde(default)]
    tool: String,
}

fn decide_next(approved: bool, auth: &DesktopAuth) -> Result<String, String> {
    let agent = ureq::AgentBuilder::new()
        .timeout(Duration::from_secs(3))
        .build();
    let pending: PendingApprovals = agent
        .get(&format!("{}/api/compute/approvals", KERNEL_URL))
        .set(DESKTOP_AUTH_HEADER, &auth.token)
        .call()
        .map_err(|error| error.to_string())?
        .into_json()
        .map_err(|error| error.to_string())?;
    let approval = pending.approvals.first().ok_or_else(|| "no pending approval".to_string())?;
    agent
        .post(&format!("{}/api/compute/approvals/{}", KERNEL_URL, approval.id))
        .set(DESKTOP_AUTH_HEADER, &auth.token)
        .send_json(serde_json::json!({"approved": approved}))
        .map_err(|error| error.to_string())?;
    Ok(if approved { "approved" } else { "denied" }.to_string())
}

fn native_notify(app: &AppHandle, title: &str, body: &str) {
    let _ = app
        .notification()
        .builder()
        .title(title)
        .body(body)
        .show();
}

fn spawn_presence_poller(app: AppHandle, auth: DesktopAuth) {
    thread::spawn(move || {
        let agent = ureq::AgentBuilder::new()
            .timeout(Duration::from_secs(3))
            .build();
        let mut initial_pending = true;
        let mut known_pending = HashSet::<String>::new();
        let mut initial_receipts = true;
        let mut known_receipts = HashSet::<String>::new();
        loop {
            if let Ok(response) = agent
                .get(&format!("{}/api/compute/approvals", KERNEL_URL))
                .set(DESKTOP_AUTH_HEADER, &auth.token)
                .call()
            {
                if response.status() == 401 {
                    establish_desktop_session(&app, &auth);
                }
                if let Ok(pending) = response.into_json::<PendingApprovals>() {
                    let current: HashSet<String> =
                        pending.approvals.iter().map(|approval| approval.id.clone()).collect();
                    if !initial_pending {
                        for approval in pending.approvals {
                            if !known_pending.contains(&approval.id) {
                                let body = if approval.summary.is_empty() {
                                    "Compa is waiting for your approval.".to_string()
                                } else {
                                    approval.summary
                                };
                                native_notify(&app, "Compa approval needed", &body);
                            }
                        }
                    }
                    known_pending = current;
                    initial_pending = false;
                }
            }

            if let Ok(response) =
                agent
                    .get(&format!("{}/api/approvals/receipts", KERNEL_URL))
                    .set(DESKTOP_AUTH_HEADER, &auth.token)
                    .call()
            {
                if let Ok(receipts) = response.into_json::<ApprovalReceiptList>() {
                    let current: HashSet<String> = receipts
                        .receipts
                        .iter()
                        .map(|receipt| {
                            if receipt.receipt_id.is_empty() {
                                format!("{}:{}:{}", receipt.decision, receipt.execution, receipt.tool)
                            } else {
                                receipt.receipt_id.clone()
                            }
                        })
                        .collect();
                    if !initial_receipts {
                        for receipt in receipts.receipts {
                            let identity = if receipt.receipt_id.is_empty() {
                                format!("{}:{}:{}", receipt.decision, receipt.execution, receipt.tool)
                            } else {
                                receipt.receipt_id
                            };
                            if !known_receipts.contains(&identity) {
                                let title = if receipt.execution == "approved" {
                                    "Compa approved"
                                } else {
                                    "Compa denied"
                                };
                                native_notify(&app, title, &receipt.tool);
                            }
                        }
                    }
                    known_receipts = current;
                    initial_receipts = false;
                }
            }
            thread::sleep(Duration::from_secs(3));
        }
    });
}

fn establish_desktop_session(app: &AppHandle, auth: &DesktopAuth) {
    let token_json =
        serde_json::to_string(&auth.token).unwrap_or_else(|_| "\"\"".to_string());
    let script = format!(
        "const establish=()=>{{if(window.location.origin!=='http://127.0.0.1:18800'){{setTimeout(establish,500);return;}}fetch('/api/auth/desktop-session',{{method:'POST',headers:{{'Content-Type':'application/json','X-Compa-Desktop-Auth':{}}},credentials:'include',body:'{{}}'}}).then(r=>r.ok?r.json():Promise.reject()).then(data=>{{if(data.setup_required&&data.setup_token)window.location.replace('/launcher-setup?token='+encodeURIComponent(data.setup_token));else window.location.replace('/');}}).catch(()=>setTimeout(establish,500));}};establish();",
        token_json
    );
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.eval(&script);
    }
}

#[tauri::command]
fn quick_capture(app: AppHandle) {
    show_quick_capture(&app);
}

#[tauri::command]
fn open_console(app: AppHandle) {
    show_main(&app);
}

#[tauri::command]
fn approve_next(auth: tauri::State<'_, DesktopAuth>) -> Result<String, String> {
    decide_next(true, auth.inner())
}

#[tauri::command]
fn deny_next(auth: tauri::State<'_, DesktopAuth>) -> Result<String, String> {
    decide_next(false, auth.inner())
}

pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, _args, _cwd| {
            show_main(app);
        }))
        .plugin(tauri_plugin_notification::init())
        .plugin(
            tauri_plugin_global_shortcut::Builder::new()
                .with_handler(|app, _shortcut, event| {
                    if event.state == ShortcutState::Pressed {
                        show_quick_capture(app);
                    }
                })
                .build(),
        )
        .invoke_handler(tauri::generate_handler![quick_capture, open_console, approve_next, deny_next])
        .setup(|app| {
            let auth = DesktopAuth::generate().ok_or_else(|| {
                std::io::Error::other("could not generate native desktop auth")
            })?;
            let supervisor = DesktopSupervisor::default();
            supervisor.start(auth.clone(), app.handle().clone());
            app.manage(supervisor);
            app.manage(auth.clone());

            let open = MenuItem::with_id(app, "open", "Open Compa", true, None::<&str>)?;
            let capture = MenuItem::with_id(app, "capture", "Quick Capture", true, None::<&str>)?;
            let approve = MenuItem::with_id(app, "approve", "Approve Next", true, None::<&str>)?;
            let deny = MenuItem::with_id(app, "deny", "Deny Next", true, None::<&str>)?;
            let quit = MenuItem::with_id(app, "quit", "Quit", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&open, &capture, &approve, &deny, &quit])?;

            let mut tray_builder = TrayIconBuilder::new()
                .menu(&menu)
                .on_menu_event(|app, event| match event.id.as_ref() {
                    "open" => show_main(app),
                    "capture" => show_quick_capture(app),
                    "approve" => {
                        let auth = app.state::<DesktopAuth>();
                        let _ = decide_next(true, auth.inner());
                    }
                    "deny" => {
                        let auth = app.state::<DesktopAuth>();
                        let _ = decide_next(false, auth.inner());
                    }
                    "quit" => app.exit(0),
                    _ => {}
                })
                .tooltip("Compa");
            if let Some(icon) = app.default_window_icon() {
                tray_builder = tray_builder.icon(icon.clone());
            }
            tray_builder.build(app)?;

            let handle = app.handle().clone();
            spawn_presence_poller(handle.clone(), auth.clone());
            thread::spawn(move || {
                for _ in 0..60 {
                    if let Ok(stream) = std::net::TcpStream::connect_timeout(
                        &"127.0.0.1:18800".parse().unwrap(),
                        Duration::from_millis(250),
                    ) {
                        drop(stream);
                        if let Some(window) = handle.get_webview_window("main") {
                            if let Ok(url) = tauri::Url::parse(KERNEL_URL) {
                                let _ = window.navigate(url);
                                let _ = window.show();
                                let _ = window.set_focus();
                            }
                            thread::sleep(Duration::from_millis(750));
                        }
                        establish_desktop_session(&handle, &auth);
                        break;
                    }
                    thread::sleep(Duration::from_millis(500));
                }
            });

            let handle = app.handle().clone();
            if let Err(error) = handle
                .global_shortcut()
                .register("CommandOrControl+Shift+Space")
            {
                let _ = error;
            }

            Ok(())
        })
        .on_window_event(|window, event| {
            if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.hide();
            }
        })
        .build(tauri::generate_context!())
        .expect("error while building Compa desktop")
        .run(|app_handle, event| {
            if let tauri::RunEvent::Exit = event {
                if let Some(auth) = app_handle.try_state::<DesktopAuth>() {
                    let _ = ureq::AgentBuilder::new()
                        .timeout(Duration::from_secs(3))
                        .build()
                        .post(&format!("{}/api/gateway/stop", KERNEL_URL))
                        .set(DESKTOP_AUTH_HEADER, &auth.token)
                        .send_json(serde_json::json!({}));
                }
                if let Some(supervisor) = app_handle.try_state::<DesktopSupervisor>() {
                    supervisor.stop();
                }
            }
        });
}
