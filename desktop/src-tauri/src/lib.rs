mod core;

use core::{CoreInfo, CoreManager, DesktopStatus};
use tauri::menu::{Menu, MenuItem, PredefinedMenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::{AppHandle, Manager, RunEvent, WindowEvent};

fn show_main_window(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.show();
        let _ = window.unminimize();
        let _ = window.set_focus();
    }
}

fn request_quit(app: &AppHandle) {
    if let Some(state) = app.try_state::<CoreManager>() {
        state.mark_quitting();
    }
    core::shutdown(app);
    app.exit(0);
}

fn setup_tray(app: &tauri::App) -> tauri::Result<()> {
    let show = MenuItem::with_id(app, "show", "显示主窗口", true, None::<&str>)?;
    let restart = MenuItem::with_id(app, "restart_core", "重启内核", true, None::<&str>)?;
    let open_config = MenuItem::with_id(app, "open_config", "打开配置目录", true, None::<&str>)?;
    let separator = PredefinedMenuItem::separator(app)?;
    let quit = MenuItem::with_id(app, "quit", "退出", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&show, &restart, &open_config, &separator, &quit])?;

    let mut builder = TrayIconBuilder::with_id("mihomo-tray")
        .menu(&menu)
        .show_menu_on_left_click(false)
        .on_menu_event(|app, event| match event.id.as_ref() {
            "show" => show_main_window(app),
            "restart_core" => {
                let app_handle = app.clone();
                tauri::async_runtime::spawn(async move {
                    let state = app_handle.state::<CoreManager>();
                    if let Err(err) = core::restart_sidecar(&app_handle, &state) {
                        eprintln!("[desktop] restart mihomo kernel failed: {err}");
                    }
                });
            }
            "open_config" => {
                if let Err(err) = core::open_config_dir(app.clone()) {
                    eprintln!("[desktop] open config directory failed: {err}");
                }
            }
            "quit" => request_quit(app),
            _ => {}
        })
        .on_tray_icon_event(|tray, event| {
            if let TrayIconEvent::Click {
                button: MouseButton::Left,
                button_state: MouseButtonState::Up,
                ..
            } = event
            {
                show_main_window(tray.app_handle());
            }
        });
    if let Some(icon) = app.default_window_icon() {
        builder = builder.icon(icon.clone());
    }
    builder.build(app)?;
    Ok(())
}

#[tauri::command]
fn get_core_info(app: AppHandle, state: tauri::State<'_, CoreManager>) -> Result<CoreInfo, String> {
    core::get_core_info(app, state)
}

#[tauri::command]
fn restart_core(app: AppHandle, state: tauri::State<'_, CoreManager>) -> Result<CoreInfo, String> {
    core::restart_core(app, state)
}

#[tauri::command]
fn desktop_status(
    app: AppHandle,
    state: tauri::State<'_, CoreManager>,
) -> Result<DesktopStatus, String> {
    core::desktop_status(app, state)
}

#[tauri::command]
fn open_config_dir(app: AppHandle) -> Result<(), String> {
    core::open_config_dir(app)
}

#[tauri::command]
fn open_log_dir(app: AppHandle) -> Result<(), String> {
    core::open_log_dir(app)
}

pub fn run() {
    let app = tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .plugin(tauri_plugin_single_instance::init(|app, _args, _cwd| {
            show_main_window(app);
        }))
        .invoke_handler(tauri::generate_handler![
            get_core_info,
            restart_core,
            desktop_status,
            open_config_dir,
            open_log_dir
        ])
        .setup(|app| {
            app.manage(CoreManager::new());
            if let Err(err) = setup_tray(app) {
                eprintln!("[desktop] setup system tray failed: {err}");
            }
            let handle = app.handle().clone();
            let state = app.state::<CoreManager>();
            if let Err(err) = core::start_sidecar(&handle, &state) {
                eprintln!("[desktop] start mihomo kernel failed: {err}");
            }
            Ok(())
        })
        .on_window_event(|window, event| {
            if window.label() != "main" {
                return;
            }
            if let WindowEvent::CloseRequested { api, .. } = event {
                if let Some(state) = window.app_handle().try_state::<CoreManager>() {
                    if !state.is_quitting() {
                        api.prevent_close();
                        let _ = window.hide();
                    }
                }
            }
        })
        .build(tauri::generate_context!())
        .expect("error while building mihomo desktop");

    app.run(|app_handle, event| match event {
        RunEvent::Exit => core::shutdown(app_handle),
        RunEvent::Reopen {
            has_visible_windows,
            ..
        } => {
            if !has_visible_windows {
                show_main_window(app_handle);
            }
        }
        _ => {}
    });
}
