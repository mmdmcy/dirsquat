//! Core types and engines for dirsquat: arena tree, parallel scanner, treemap layout.

mod format;
mod scan;
mod treemap;
mod tree;

pub use format::{format_bytes, format_duration};
pub use scan::{ScanHandle, ScanOptions, ScanProgress, ScanStatus, start_scan};
pub use treemap::{TreemapRect, layout_treemap};
pub use tree::{Node, NodeId, ScanTree};
