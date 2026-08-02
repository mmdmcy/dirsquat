//! Open a file or folder in the OS file manager.

use std::path::Path;
use std::process::Command;

/// Reveal `path` in the platform file manager (select file when possible).
pub fn reveal_in_file_manager(path: &Path) -> Result<(), String> {
    if !path.exists() {
        return Err(format!("path does not exist: {}", path.display()));
    }

    #[cfg(target_os = "windows")]
    {
        // explorer /select,"C:\path\to\file"
        let full = path
            .canonicalize()
            .unwrap_or_else(|_| path.to_path_buf());
        let arg = format!("/select,{}", full.display());
        Command::new("explorer")
            .arg(arg)
            .spawn()
            .map_err(|e| e.to_string())?;
        return Ok(());
    }

    #[cfg(target_os = "macos")]
    {
        Command::new("open")
            .args(["-R", &path.to_string_lossy()])
            .spawn()
            .map_err(|e| e.to_string())?;
        return Ok(());
    }

    #[cfg(all(unix, not(target_os = "macos")))]
    {
        // Prefer selecting the item when a known file manager is available.
        let path_str = path.to_string_lossy().to_string();
        let parent = path
            .parent()
            .filter(|p| !p.as_os_str().is_empty())
            .unwrap_or(path);

        // Try dbus FileManager1 (Nautilus, Dolphin, Nemo, …)
        let uri = path_to_file_uri(path);
        if Command::new("dbus-send")
            .args([
                "--session",
                "--dest=org.freedesktop.FileManager1",
                "--type=method_call",
                "/org/freedesktop/FileManager1",
                "org.freedesktop.FileManager1.ShowItems",
                &format!("array:string:{uri}"),
                "string:",
            ])
            .spawn()
            .is_ok()
        {
            return Ok(());
        }

        // Fallback: open containing folder
        let folder = if path.is_dir() {
            path
        } else {
            parent
        };
        open::that(folder).map_err(|e| e.to_string())?;
        let _ = path_str;
        return Ok(());
    }

    #[cfg(not(any(target_os = "windows", target_os = "macos", unix)))]
    {
        open::that(path).map_err(|e| e.to_string())
    }
}

#[cfg(all(unix, not(target_os = "macos")))]
fn path_to_file_uri(path: &Path) -> String {
    let abs = path.canonicalize().unwrap_or_else(|_| path.to_path_buf());
    let s = abs.to_string_lossy();
    // Minimal percent-encoding for spaces
    let encoded = s.replace(' ', "%20");
    format!("file://{encoded}")
}
