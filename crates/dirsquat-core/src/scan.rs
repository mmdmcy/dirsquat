//! Parallel cancellable filesystem scanner.

use std::collections::HashSet;
use std::fs;
use std::io;
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::Arc;
use std::thread;
use std::time::{Duration, Instant};

use crossbeam_channel::{unbounded, Receiver, Sender};
use parking_lot::Mutex;

use crate::tree::{extension_of, NodeId, ScanTree};

/// How the scan is progressing.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ScanStatus {
    Running,
    Finished,
    Cancelled,
    Failed,
}

#[derive(Debug, Clone)]
pub struct ScanProgress {
    pub status: ScanStatus,
    pub files: u64,
    pub dirs: u64,
    pub bytes: u64,
    pub errors: u64,
    pub elapsed_ms: u64,
    pub error_message: Option<String>,
}

impl Default for ScanProgress {
    fn default() -> Self {
        Self {
            status: ScanStatus::Finished,
            files: 0,
            dirs: 0,
            bytes: 0,
            errors: 0,
            elapsed_ms: 0,
            error_message: None,
        }
    }
}

#[derive(Debug, Clone)]
pub struct ScanOptions {
    /// Cross filesystem / mount boundaries.
    pub cross_devices: bool,
    /// Number of worker threads (0 = number of CPUs).
    pub threads: usize,
}

impl Default for ScanOptions {
    fn default() -> Self {
        Self {
            cross_devices: false,
            threads: 0,
        }
    }
}

struct WorkItem {
    path: PathBuf,
    parent: NodeId,
}

struct SharedState {
    tree: Mutex<ScanTree>,
    /// Seen (dev, ino) for hard-link dedup of file sizes.
    seen_inodes: Mutex<HashSet<(u64, u64)>>,
    files: AtomicU64,
    dirs: AtomicU64,
    bytes: AtomicU64,
    errors: AtomicU64,
    /// Directories queued or currently being processed.
    outstanding: AtomicU64,
    cancel: AtomicBool,
    root_device: Option<u64>,
    cross_devices: bool,
}

/// Handle returned to the UI for polling / cancellation.
pub struct ScanHandle {
    shared: Arc<SharedState>,
    started: Instant,
    join: Option<thread::JoinHandle<Result<(), String>>>,
    finished: Arc<AtomicBool>,
    failed_msg: Arc<Mutex<Option<String>>>,
    cancelled_flag: Arc<AtomicBool>,
}

impl ScanHandle {
    pub fn cancel(&self) {
        self.shared.cancel.store(true, Ordering::Relaxed);
        self.cancelled_flag.store(true, Ordering::Relaxed);
    }

    pub fn progress(&self) -> ScanProgress {
        let elapsed_ms = self.started.elapsed().as_millis() as u64;
        let finished = self.finished.load(Ordering::Relaxed);
        let cancelled = self.cancelled_flag.load(Ordering::Relaxed)
            || self.shared.cancel.load(Ordering::Relaxed);
        let err = self.failed_msg.lock().clone();

        let status = if err.is_some() {
            ScanStatus::Failed
        } else if finished && cancelled {
            ScanStatus::Cancelled
        } else if finished {
            ScanStatus::Finished
        } else {
            ScanStatus::Running
        };

        ScanProgress {
            status,
            files: self.shared.files.load(Ordering::Relaxed),
            dirs: self.shared.dirs.load(Ordering::Relaxed),
            bytes: self.shared.bytes.load(Ordering::Relaxed),
            errors: self.shared.errors.load(Ordering::Relaxed),
            elapsed_ms,
            error_message: err,
        }
    }

    /// Clone the current tree with recomputed directory sizes.
    pub fn snapshot_tree(&self) -> ScanTree {
        let mut tree = self.shared.tree.lock().clone();
        tree.recompute_sizes();
        tree
    }

    pub fn is_finished(&self) -> bool {
        self.finished.load(Ordering::Relaxed)
    }

    /// Block until the background scanner exits (used in tests).
    pub fn join(mut self) -> Result<(), String> {
        if let Some(h) = self.join.take() {
            match h.join() {
                Ok(r) => r,
                Err(_) => Err("scanner thread panicked".into()),
            }
        } else {
            Ok(())
        }
    }
}

/// Start a background parallel scan of `root`.
pub fn start_scan(root: PathBuf, options: ScanOptions) -> io::Result<ScanHandle> {
    let root = root.canonicalize().unwrap_or(root);
    if !root.exists() {
        return Err(io::Error::new(
            io::ErrorKind::NotFound,
            format!("path not found: {}", root.display()),
        ));
    }

    let root_meta = fs::symlink_metadata(&root)?;
    let root_device = device_id(&root_meta);

    let tree = ScanTree::new(root.clone());
    let shared = Arc::new(SharedState {
        tree: Mutex::new(tree),
        seen_inodes: Mutex::new(HashSet::new()),
        files: AtomicU64::new(0),
        dirs: AtomicU64::new(1), // root
        bytes: AtomicU64::new(0),
        errors: AtomicU64::new(0),
        outstanding: AtomicU64::new(1),
        cancel: AtomicBool::new(false),
        root_device,
        cross_devices: options.cross_devices,
    });

    let threads = if options.threads == 0 {
        std::thread::available_parallelism()
            .map(|n| n.get())
            .unwrap_or(4)
            .clamp(2, 32)
    } else {
        options.threads.max(1)
    };

    let finished = Arc::new(AtomicBool::new(false));
    let failed_msg = Arc::new(Mutex::new(None));
    let cancelled_flag = Arc::new(AtomicBool::new(false));

    let shared_bg = Arc::clone(&shared);
    let finished_bg = Arc::clone(&finished);
    let failed_bg = Arc::clone(&failed_msg);
    let cancelled_bg = Arc::clone(&cancelled_flag);

    let join = thread::Builder::new()
        .name("dirsquat-scan".into())
        .spawn(move || {
            let result = run_workers(shared_bg.clone(), root, threads);
            if let Err(ref e) = result {
                *failed_bg.lock() = Some(e.clone());
            }
            if shared_bg.cancel.load(Ordering::Relaxed) {
                cancelled_bg.store(true, Ordering::Relaxed);
            }
            shared_bg.tree.lock().recompute_sizes();
            let total = shared_bg.tree.lock().get(0).size;
            shared_bg.bytes.store(total, Ordering::Relaxed);
            finished_bg.store(true, Ordering::Relaxed);
            result
        })?;

    Ok(ScanHandle {
        shared,
        started: Instant::now(),
        join: Some(join),
        finished,
        failed_msg,
        cancelled_flag,
    })
}

fn run_workers(shared: Arc<SharedState>, root: PathBuf, threads: usize) -> Result<(), String> {
    let (tx, rx): (Sender<WorkItem>, Receiver<WorkItem>) = unbounded();

    tx.send(WorkItem {
        path: root,
        parent: 0,
    })
    .map_err(|e| e.to_string())?;

    let mut handles = Vec::with_capacity(threads);
    for i in 0..threads {
        let rx = rx.clone();
        let tx = tx.clone();
        let shared = Arc::clone(&shared);
        let h = thread::Builder::new()
            .name(format!("dirsquat-worker-{i}"))
            .spawn(move || worker_loop(rx, tx, shared))
            .map_err(|e| e.to_string())?;
        handles.push(h);
    }
    drop(tx);
    drop(rx);

    for h in handles {
        h.join().map_err(|_| "worker panicked".to_string())??;
    }
    Ok(())
}

fn worker_loop(
    rx: Receiver<WorkItem>,
    tx: Sender<WorkItem>,
    shared: Arc<SharedState>,
) -> Result<(), String> {
    loop {
        if shared.cancel.load(Ordering::Relaxed) {
            // Drop remaining queued work and account for it.
            while rx.try_recv().is_ok() {
                shared.outstanding.fetch_sub(1, Ordering::Relaxed);
            }
            return Ok(());
        }

        match rx.try_recv() {
            Ok(item) => {
                process_dir(&item, &tx, &shared);
                shared.outstanding.fetch_sub(1, Ordering::Relaxed);
            }
            Err(crossbeam_channel::TryRecvError::Empty) => {
                if shared.outstanding.load(Ordering::Relaxed) == 0
                    || shared.cancel.load(Ordering::Relaxed)
                {
                    return Ok(());
                }
                thread::sleep(Duration::from_micros(100));
            }
            Err(crossbeam_channel::TryRecvError::Disconnected) => {
                return Ok(());
            }
        }
    }
}

fn process_dir(item: &WorkItem, tx: &Sender<WorkItem>, shared: &SharedState) {
    let entries = match fs::read_dir(&item.path) {
        Ok(e) => e,
        Err(_) => {
            shared.errors.fetch_add(1, Ordering::Relaxed);
            return;
        }
    };

    let mut dirs_to_queue: Vec<(PathBuf, NodeId)> = Vec::new();

    {
        let mut tree = shared.tree.lock();
        for entry in entries.flatten() {
            if shared.cancel.load(Ordering::Relaxed) {
                return;
            }

            let file_name = match entry.file_name().into_string() {
                Ok(s) => s,
                Err(_) => {
                    shared.errors.fetch_add(1, Ordering::Relaxed);
                    continue;
                }
            };

            if file_name == "." || file_name == ".." {
                continue;
            }

            let file_type = match entry.file_type() {
                Ok(ft) => ft,
                Err(_) => {
                    shared.errors.fetch_add(1, Ordering::Relaxed);
                    continue;
                }
            };
            // Do not follow symlinks
            if file_type.is_symlink() {
                continue;
            }

            let meta = match fs::symlink_metadata(entry.path()) {
                Ok(m) => m,
                Err(_) => {
                    shared.errors.fetch_add(1, Ordering::Relaxed);
                    continue;
                }
            };

            if meta.is_dir() {
                if !shared.cross_devices {
                    if let (Some(root_dev), Some(dev)) = (shared.root_device, device_id(&meta)) {
                        if root_dev != dev {
                            continue;
                        }
                    }
                }
                let id = tree.add_child(item.parent, Arc::from(file_name.as_str()), 0, true, "");
                shared.dirs.fetch_add(1, Ordering::Relaxed);
                dirs_to_queue.push((entry.path(), id));
            } else if meta.is_file() {
                let mut size = meta.len();
                if let Some(key) = inode_key(&meta) {
                    let mut seen = shared.seen_inodes.lock();
                    if !seen.insert(key) {
                        size = 0;
                    }
                }
                let ext = extension_of(&file_name);
                tree.add_child(
                    item.parent,
                    Arc::from(file_name.as_str()),
                    size,
                    false,
                    ext,
                );
                shared.files.fetch_add(1, Ordering::Relaxed);
                shared.bytes.fetch_add(size, Ordering::Relaxed);
            }
        }
    }

    if !dirs_to_queue.is_empty() {
        if shared.cancel.load(Ordering::Relaxed) {
            return;
        }
        shared
            .outstanding
            .fetch_add(dirs_to_queue.len() as u64, Ordering::Relaxed);
        for (path, parent) in dirs_to_queue {
            if shared.cancel.load(Ordering::Relaxed) {
                // Approximate: leave outstanding high; cancel path drains queue.
                break;
            }
            if tx.send(WorkItem { path, parent }).is_err() {
                break;
            }
        }
    }
}

#[cfg(unix)]
fn device_id(meta: &fs::Metadata) -> Option<u64> {
    use std::os::unix::fs::MetadataExt;
    Some(meta.dev())
}

#[cfg(windows)]
fn device_id(_meta: &fs::Metadata) -> Option<u64> {
    // `MetadataExt::volume_serial_number` needs unstable `windows_by_handle` on
    // stable Rust. Skip mount-boundary detection until a Win32 GetFileInformation
    // path is wired up.
    None
}

#[cfg(not(any(unix, windows)))]
fn device_id(_meta: &fs::Metadata) -> Option<u64> {
    None
}

#[cfg(unix)]
fn inode_key(meta: &fs::Metadata) -> Option<(u64, u64)> {
    use std::os::unix::fs::MetadataExt;
    if meta.nlink() > 1 {
        Some((meta.dev(), meta.ino()))
    } else {
        None
    }
}

#[cfg(windows)]
fn inode_key(_meta: &fs::Metadata) -> Option<(u64, u64)> {
    // Same as device_id: file_index / number_of_links are unstable on stable.
    // Hard-link sizes may be double-counted until a Win32 fast path exists.
    None
}

#[cfg(not(any(unix, windows)))]
fn inode_key(_meta: &fs::Metadata) -> Option<(u64, u64)> {
    None
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::fs::File;
    use std::io::Write;

    #[test]
    fn scans_and_snapshots() {
        let dir = tempfile::tempdir().unwrap();
        let root = dir.path();
        fs::create_dir(root.join("sub")).unwrap();
        File::create(root.join("a.txt"))
            .unwrap()
            .write_all(b"hello")
            .unwrap();
        File::create(root.join("sub/b.bin"))
            .unwrap()
            .write_all(&[0u8; 100])
            .unwrap();

        let handle = start_scan(
            root.to_path_buf(),
            ScanOptions {
                threads: 2,
                ..Default::default()
            },
        )
        .unwrap();
        while !handle.is_finished() {
            thread::sleep(Duration::from_millis(5));
        }
        let prog = handle.progress();
        assert_eq!(prog.status, ScanStatus::Finished);
        assert!(prog.files >= 2);
        let tree = handle.snapshot_tree();
        assert!(tree.get(tree.root).size >= 105);
        handle.join().unwrap();
    }

    #[test]
    fn cancel_stops_scan() {
        let dir = tempfile::tempdir().unwrap();
        let root = dir.path();
        for i in 0..50 {
            let sub = root.join(format!("d{i}"));
            fs::create_dir(&sub).unwrap();
            File::create(sub.join("f.txt"))
                .unwrap()
                .write_all(b"x")
                .unwrap();
        }
        let handle = start_scan(root.to_path_buf(), ScanOptions::default()).unwrap();
        handle.cancel();
        while !handle.is_finished() {
            thread::sleep(Duration::from_millis(5));
        }
        let prog = handle.progress();
        assert!(matches!(
            prog.status,
            ScanStatus::Cancelled | ScanStatus::Finished
        ));
        handle.join().unwrap();
    }
}
