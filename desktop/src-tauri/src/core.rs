use serde::{Deserialize, Serialize};
use std::fs::{self, File, OpenOptions};
use std::io::Write;
use std::net::{TcpListener, TcpStream, ToSocketAddrs};
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;
use std::time::{Duration, Instant};
use tauri::{AppHandle, Manager, State};
use tauri_plugin_shell::process::{CommandChild, CommandEvent};
use tauri_plugin_shell::ShellExt;

const SIDECAR_NAME: &str = "mihomo";
const MAX_LOG_BYTES: u64 = 5 * 1024 * 1024;

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct CoreInfo {
    pub api_base: String,
    pub ws_base: String,
    pub secret: String,
    pub config_dir: String,
    pub log_dir: String,
    pub log_path: String,
    pub pid: Option<u32>,
    pub running: bool,
    pub error: Option<String>,
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct DesktopStatus {
    #[serde(flatten)]
    pub core: CoreInfo,
    pub platform: String,
    pub app_version: String,
}

pub struct CoreManager {
    inner: Mutex<CoreInner>,
    quitting: AtomicBool,
}

struct CoreInner {
    child: Option<CommandChild>,
    runtime: Option<CoreRuntime>,
    last_error: Option<String>,
    generation: u64,
}

struct CoreRuntime {
    api_base: String,
    ws_base: String,
    secret: String,
    config_dir: String,
    log_dir: String,
    log_path: String,
    probe_host: String,
    probe_port: u16,
    pid: Option<u32>,
    running: bool,
    generation: u64,
}

impl CoreRuntime {
    fn to_info(&self, error: &Option<String>) -> CoreInfo {
        CoreInfo {
            api_base: if self.running { self.api_base.clone() } else { String::new() },
            ws_base: if self.running { self.ws_base.clone() } else { String::new() },
            secret: self.secret.clone(),
            config_dir: self.config_dir.clone(),
            log_dir: self.log_dir.clone(),
            log_path: self.log_path.clone(),
            pid: self.pid,
            running: self.running,
            error: error.clone(),
        }
    }
}

struct PreparedCore {
    config_dir: PathBuf,
    log_dir: PathBuf,
    log_path: PathBuf,
    secret: String,
    api_base: String,
    ws_base: String,
    probe_host: String,
    probe_port: u16,
    args: Vec<String>,
}

#[derive(Deserialize, Default)]
struct ServiceFile {
    #[serde(rename = "external-controller", default)]
    external_controller: Option<String>,
    #[serde(default)]
    secret: Option<String>,
}

impl CoreManager {
    pub fn new() -> Self {
        Self {
            inner: Mutex::new(CoreInner {
                child: None,
                runtime: None,
                last_error: None,
                generation: 0,
            }),
            quitting: AtomicBool::new(false),
        }
    }

    pub fn is_quitting(&self) -> bool {
        self.quitting.load(Ordering::SeqCst)
    }

    pub fn mark_quitting(&self) {
        self.quitting.store(true, Ordering::SeqCst);
    }
}

fn core_paths(app: &AppHandle) -> Result<(PathBuf, PathBuf, PathBuf), String> {
    let data_dir = app
        .path()
        .app_data_dir()
        .map_err(|err| format!("resolve app data directory: {err}"))?;
    let config_dir = data_dir.join("mihomo_config");
    let log_dir = data_dir.join("logs");
    fs::create_dir_all(&config_dir)
        .map_err(|err| format!("create config directory {}: {err}", config_dir.display()))?;
    fs::create_dir_all(&log_dir)
        .map_err(|err| format!("create log directory {}: {err}", log_dir.display()))?;
    let log_path = log_dir.join("mihomo.log");
    Ok((config_dir, log_dir, log_path))
}

fn write_private_file(path: &Path, content: &[u8]) -> Result<(), String> {
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        let mut file = OpenOptions::new()
            .create(true)
            .truncate(true)
            .write(true)
            .mode(0o600)
            .open(path)
            .map_err(|err| format!("create {}: {err}", path.display()))?;
        file.write_all(content)
            .map_err(|err| format!("write {}: {err}", path.display()))?;
        Ok(())
    }
    #[cfg(not(unix))]
    {
        fs::write(path, content).map_err(|err| format!("write {}: {err}", path.display()))
    }
}

fn free_loopback_port() -> Result<u16, String> {
    let listener = TcpListener::bind(("127.0.0.1", 0))
        .map_err(|err| format!("allocate local control port: {err}"))?;
    let port = listener
        .local_addr()
        .map_err(|err| format!("read local control port: {err}"))?
        .port();
    Ok(port)
}

fn default_service_yaml(port: u16, secret: &str) -> String {
    format!(
        r#"external-controller: 127.0.0.1:{port}
external-controller-cors:
  allow-origins:
    - "*"
  allow-private-network: true
secret: {secret}
proxy-enabled: false
config-sources:
  - name: local
    type: local
    path: clash-config.yaml
active-config-source: local
"#
    )
}

fn parse_controller(raw: &str) -> Option<(String, u16, String)> {
    let mut value = raw.trim();
    if value.is_empty() {
        return None;
    }
    if let Some(rest) = value.strip_prefix("http://").or_else(|| value.strip_prefix("https://")) {
        value = rest;
    }
    let value = value.split('/').next().unwrap_or(value);
    let (host, port_text) = if let Some(rest) = value.strip_prefix('[') {
        let (host, port) = rest.split_once("]:")?;
        (host, port)
    } else {
        let (host, port) = value.rsplit_once(':')?;
        (host, port)
    };
    let port: u16 = port_text.trim().parse().ok()?;
    if port == 0 {
        return None;
    }
    let host = host.trim();
    let probe_host = match host {
        "" | "*" | "0.0.0.0" | "::" => "127.0.0.1".to_string(),
        "localhost" => "127.0.0.1".to_string(),
        other => other.to_string(),
    };
    let display_host = if probe_host.contains(':') && !probe_host.starts_with('[') {
        format!("[{probe_host}]")
    } else {
        probe_host.clone()
    };
    Some((display_host, port, probe_host))
}

fn prepare_core(app: &AppHandle) -> Result<PreparedCore, String> {
    let (config_dir, log_dir, log_path) = core_paths(app)?;
    let service_path = config_dir.join("service.yaml");
    let (controller, secret) = if !service_path.exists() {
        let port = free_loopback_port()?;
        let secret = uuid::Uuid::new_v4().simple().to_string();
        write_private_file(
            &service_path,
            default_service_yaml(port, &secret).as_bytes(),
        )?;
        (format!("127.0.0.1:{port}"), secret)
    } else {
        let text = fs::read_to_string(&service_path)
            .map_err(|err| format!("read {}: {err}", service_path.display()))?;
        let parsed: ServiceFile = serde_yaml::from_str(&text)
            .map_err(|err| format!("parse {}: {err}", service_path.display()))?;
        let controller = parsed.external_controller.unwrap_or_default();
        let secret = parsed.secret.unwrap_or_default();
        (controller, secret)
    };

    let mut args = vec![
        "-d".to_string(),
        config_dir.to_string_lossy().to_string(),
    ];
    let (display_host, port, probe_host) = match parse_controller(&controller) {
        Some(parts) => parts,
        None => {
            let port = free_loopback_port()?;
            let addr = format!("127.0.0.1:{port}");
            args.push("-ext-ctl".to_string());
            args.push(addr);
            ("127.0.0.1".to_string(), port, "127.0.0.1".to_string())
        }
    };
    let api_base = format!("http://{display_host}:{port}");
    let ws_base = format!("ws://{display_host}:{port}");
    Ok(PreparedCore {
        config_dir,
        log_dir,
        log_path,
        secret,
        api_base,
        ws_base,
        probe_host,
        probe_port: port,
        args,
    })
}

fn open_log_file(path: &Path) -> Option<File> {
    if let Ok(meta) = fs::metadata(path) {
        if meta.len() > MAX_LOG_BYTES {
            let rotated = path.with_extension("log.1");
            let _ = fs::remove_file(&rotated);
            let _ = fs::rename(path, rotated);
        }
    }
    OpenOptions::new().create(true).append(true).open(path).ok()
}

fn write_log_line(file: &mut Option<File>, log_path: &Path, written: &mut u64, line: &[u8]) {
    let line_len = line.len() as u64 + u64::from(!line.ends_with(b"\n"));
    if *written + line_len > MAX_LOG_BYTES {
        *file = None;
        let rotated = log_path.with_extension("log.1");
        let _ = fs::remove_file(&rotated);
        let _ = fs::rename(log_path, rotated);
        *file = open_log_file(log_path);
        *written = 0;
    }
    if let Some(file) = file.as_mut() {
        let _ = file.write_all(line);
        if !line.ends_with(b"\n") {
            let _ = file.write_all(b"\n");
        }
        let _ = file.flush();
        *written += line_len;
    }
}

fn spawn_log_task(
    app: AppHandle,
    mut rx: tauri::async_runtime::Receiver<CommandEvent>,
    log_path: PathBuf,
    generation: u64,
) {
    tauri::async_runtime::spawn(async move {
        let mut file = open_log_file(&log_path);
        let mut written = fs::metadata(&log_path).map(|meta| meta.len()).unwrap_or(0);
        while let Some(event) = rx.recv().await {
            match event {
                CommandEvent::Stdout(line) | CommandEvent::Stderr(line) => {
                    write_log_line(&mut file, &log_path, &mut written, &line);
                }
                CommandEvent::Error(err) => {
                    write_log_line(
                        &mut file,
                        &log_path,
                        &mut written,
                        format!("[desktop] shell error: {err}").as_bytes(),
                    );
                }
                CommandEvent::Terminated(payload) => {
                    write_log_line(
                        &mut file,
                        &log_path,
                        &mut written,
                        format!(
                            "[desktop] mihomo sidecar exited (code={:?}, signal={:?})",
                            payload.code, payload.signal
                        )
                        .as_bytes(),
                    );
                    let state = app.try_state::<CoreManager>();
                    if let Some(state) = state {
                        if let Ok(mut inner) = state.inner.lock() {
                            let mut matched = false;
                            let mut was_running = false;
                            if let Some(runtime) = inner.runtime.as_ref() {
                                if runtime.generation == generation {
                                    matched = true;
                                    was_running = runtime.running;
                                }
                            }
                            if matched {
                                inner.child = None;
                                if let Some(runtime) = inner.runtime.as_mut() {
                                    runtime.running = false;
                                    runtime.pid = None;
                                }
                                if was_running && !state.is_quitting() {
                                    inner.last_error = Some(format!(
                                        "mihomo kernel exited (code={:?}, signal={:?})",
                                        payload.code, payload.signal
                                    ));
                                }
                            }
                        }
                    }
                    break;
                }
                _ => {}
            }
        }
    });
}

fn socket_target(host: &str, port: u16) -> String {
    if host.contains(':') && !host.starts_with('[') {
        format!("[{host}]:{port}")
    } else {
        format!("{host}:{port}")
    }
}

fn port_open(host: &str, port: u16) -> bool {
    let target = socket_target(host, port);
    let Ok(addrs) = target.to_socket_addrs() else {
        return false;
    };
    for addr in addrs {
        if TcpStream::connect_timeout(&addr, Duration::from_millis(250)).is_ok() {
            return true;
        }
    }
    false
}

fn wait_for_port(host: &str, port: u16, timeout: Duration) -> Result<(), String> {
    let deadline = Instant::now() + timeout;
    loop {
        if port_open(host, port) {
            return Ok(());
        }
        if Instant::now() >= deadline {
            return Err(format!(
                "mihomo kernel did not start listening on {}",
                socket_target(host, port)
            ));
        }
        std::thread::sleep(Duration::from_millis(100));
    }
}

fn wait_for_port_closed(host: &str, port: u16, timeout: Duration) {
    let deadline = Instant::now() + timeout;
    while port_open(host, port) && Instant::now() < deadline {
        std::thread::sleep(Duration::from_millis(100));
    }
}

fn log_tail(path: &Path, lines: usize) -> String {
    let Ok(text) = fs::read_to_string(path) else {
        return String::new();
    };
    let mut tail: Vec<&str> = text.lines().rev().take(lines).collect();
    tail.reverse();
    tail.join("\n")
}

fn stop_locked(inner: &mut CoreInner) {
    if let Some(child) = inner.child.take() {
        let _ = child.kill();
    }
    if let Some(runtime) = inner.runtime.as_mut() {
        runtime.running = false;
        runtime.pid = None;
    }
}

fn spawn_locked(app: &AppHandle, inner: &mut CoreInner) -> Result<CoreInfo, String> {
    let prepared = match prepare_core(app) {
        Ok(prepared) => prepared,
        Err(err) => {
            inner.runtime = None;
            inner.last_error = Some(err.clone());
            return Err(err);
        }
    };

    inner.generation = inner.generation.wrapping_add(1);
    let generation = inner.generation;
    let make_runtime = |running: bool, pid: Option<u32>| CoreRuntime {
        api_base: prepared.api_base.clone(),
        ws_base: prepared.ws_base.clone(),
        secret: prepared.secret.clone(),
        config_dir: prepared.config_dir.to_string_lossy().to_string(),
        log_dir: prepared.log_dir.to_string_lossy().to_string(),
        log_path: prepared.log_path.to_string_lossy().to_string(),
        probe_host: prepared.probe_host.clone(),
        probe_port: prepared.probe_port,
        pid,
        running,
        generation,
    };

    let shell = app.shell();
    let sidecar = match shell.sidecar(SIDECAR_NAME) {
        Ok(cmd) => cmd
            .args(&prepared.args)
            .env("MIHOMO_DESKTOP_PARENT_PID", std::process::id().to_string()),
        Err(err) => {
            let message = format!("resolve mihomo sidecar: {err}");
            inner.runtime = Some(make_runtime(false, None));
            inner.last_error = Some(message.clone());
            return Err(message);
        }
    };
    let (rx, child) = match sidecar.spawn() {
        Ok(pair) => pair,
        Err(err) => {
            let message = format!("spawn mihomo sidecar: {err}");
            inner.runtime = Some(make_runtime(false, None));
            inner.last_error = Some(message.clone());
            return Err(message);
        }
    };
    let pid = child.pid();
    spawn_log_task(app.clone(), rx, prepared.log_path.clone(), generation);

    if let Err(err) = wait_for_port(&prepared.probe_host, prepared.probe_port, Duration::from_secs(10))
    {
        let _ = child.kill();
        let tail = log_tail(&prepared.log_path, 20);
        let base = format!(
            "{err}\nconfig directory: {}\nlog file: {}",
            prepared.config_dir.display(),
            prepared.log_path.display()
        );
        let message = if tail.is_empty() {
            base
        } else {
            format!("{base}\n{tail}")
        };
        inner.runtime = Some(make_runtime(false, None));
        inner.last_error = Some(message.clone());
        return Err(message);
    }

    inner.child = Some(child);
    inner.last_error = None;
    let runtime = make_runtime(true, Some(pid));
    let info = runtime.to_info(&None);
    inner.runtime = Some(runtime);
    Ok(info)
}

pub fn start_sidecar(app: &AppHandle, state: &CoreManager) -> Result<CoreInfo, String> {
    let mut inner = state
        .inner
        .lock()
        .map_err(|_| "core manager lock poisoned".to_string())?;
    spawn_locked(app, &mut inner)
}

pub fn restart_sidecar(app: &AppHandle, state: &CoreManager) -> Result<CoreInfo, String> {
    let mut inner = state
        .inner
        .lock()
        .map_err(|_| "core manager lock poisoned".to_string())?;
    let old_endpoint = inner.runtime.as_ref().and_then(|runtime| {
        if runtime.running {
            Some((runtime.probe_host.clone(), runtime.probe_port))
        } else {
            None
        }
    });
    stop_locked(&mut inner);
    if let Some((host, port)) = old_endpoint {
        wait_for_port_closed(&host, port, Duration::from_secs(2));
    }
    spawn_locked(app, &mut inner)
}

pub fn shutdown(app: &AppHandle) {
    if let Some(state) = app.try_state::<CoreManager>() {
        state.mark_quitting();
        if let Ok(mut inner) = state.inner.lock() {
            stop_locked(&mut inner);
        }
    }
}

fn open_folder(path: &Path) -> Result<(), String> {
    fs::create_dir_all(path).map_err(|err| format!("create {}: {err}", path.display()))?;
    let status = {
        #[cfg(target_os = "macos")]
        {
            Command::new("open").arg(path).status()
        }
        #[cfg(target_os = "windows")]
        {
            Command::new("explorer").arg(path).status()
        }
        #[cfg(all(unix, not(target_os = "macos")))]
        {
            Command::new("xdg-open").arg(path).status()
        }
    };
    match status {
        Ok(status) if status.success() => Ok(()),
        Ok(status) => Err(format!("open {} failed with status {status}", path.display())),
        Err(err) => Err(format!("open {}: {err}", path.display())),
    }
}

pub fn get_core_info(app: AppHandle, state: State<'_, CoreManager>) -> Result<CoreInfo, String> {
    let inner = state
        .inner
        .lock()
        .map_err(|_| "core manager lock poisoned".to_string())?;
    if let Some(runtime) = inner.runtime.as_ref() {
        return Ok(runtime.to_info(&inner.last_error));
    }
    let (config_dir, log_dir, log_path) = core_paths(&app)?;
    Ok(CoreInfo {
        api_base: String::new(),
        ws_base: String::new(),
        secret: String::new(),
        config_dir: config_dir.to_string_lossy().to_string(),
        log_dir: log_dir.to_string_lossy().to_string(),
        log_path: log_path.to_string_lossy().to_string(),
        pid: None,
        running: false,
        error: inner.last_error.clone(),
    })
}

pub fn restart_core(app: AppHandle, state: State<'_, CoreManager>) -> Result<CoreInfo, String> {
    restart_sidecar(&app, &state)
}

pub fn desktop_status(app: AppHandle, state: State<'_, CoreManager>) -> Result<DesktopStatus, String> {
    let core = get_core_info(app.clone(), state)?;
    Ok(DesktopStatus {
        core,
        platform: format!("{} {}", std::env::consts::OS, std::env::consts::ARCH),
        app_version: app.package_info().version.to_string(),
    })
}

pub fn open_config_dir(app: AppHandle) -> Result<(), String> {
    let (config_dir, _, _) = core_paths(&app)?;
    open_folder(&config_dir)
}

pub fn open_log_dir(app: AppHandle) -> Result<(), String> {
    let (_, log_dir, _) = core_paths(&app)?;
    open_folder(&log_dir)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn controller_parser_normalizes_wildcard_hosts() {
        assert_eq!(parse_controller("0.0.0.0:9090").unwrap().2, "127.0.0.1");
        assert_eq!(parse_controller("127.0.0.1:9090").unwrap().1, 9090);
        assert_eq!(parse_controller("[::1]:9090").unwrap().0, "[::1]");
        assert!(parse_controller("").is_none());
        assert!(parse_controller("not-a-listener").is_none());
    }

    #[test]
    fn default_service_yaml_round_trips_and_preserves_source_indent() {
        let dump = default_service_yaml(19090, "secret123");
        let parsed: ServiceFile = serde_yaml::from_str(&dump).expect("parse generated service yaml");
        assert_eq!(parsed.external_controller.as_deref(), Some("127.0.0.1:19090"));
        assert_eq!(parsed.secret.as_deref(), Some("secret123"));
        let doc: serde_yaml::Value = serde_yaml::from_str(&dump).unwrap();
        let sources = doc.get("config-sources").and_then(|v| v.as_sequence()).unwrap();
        let source = sources[0].as_mapping().unwrap();
        assert_eq!(source.get("type").and_then(|v| v.as_str()), Some("local"));
        assert_eq!(source.get("path").and_then(|v| v.as_str()), Some("clash-config.yaml"));
    }
}
