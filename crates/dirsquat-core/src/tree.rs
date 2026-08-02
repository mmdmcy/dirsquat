//! Arena-backed filesystem tree.

use std::path::{Path, PathBuf};
use std::sync::Arc;

/// Index into [`ScanTree::nodes`].
pub type NodeId = u32;

#[derive(Debug, Clone)]
pub struct Node {
    pub name: Arc<str>,
    pub parent: Option<NodeId>,
    pub children: Vec<NodeId>,
    /// Logical size in bytes. For directories this is the sum of children.
    pub size: u64,
    pub is_dir: bool,
    /// Lowercased extension without the leading dot (empty for dirs / no ext).
    pub extension: Arc<str>,
}

#[derive(Debug, Clone)]
pub struct ScanTree {
    pub root_path: PathBuf,
    pub nodes: Vec<Node>,
    pub root: NodeId,
}

impl ScanTree {
    pub fn new(root_path: PathBuf) -> Self {
        let name = root_path
            .file_name()
            .and_then(|s| s.to_str())
            .unwrap_or_else(|| root_path.to_str().unwrap_or("/"))
            .to_string();
        let root = Node {
            name: Arc::from(name),
            parent: None,
            children: Vec::new(),
            size: 0,
            is_dir: true,
            extension: Arc::from(""),
        };
        Self {
            root_path,
            nodes: vec![root],
            root: 0,
        }
    }

    pub fn get(&self, id: NodeId) -> &Node {
        &self.nodes[id as usize]
    }

    pub fn get_mut(&mut self, id: NodeId) -> &mut Node {
        &mut self.nodes[id as usize]
    }

    pub fn add_child(
        &mut self,
        parent: NodeId,
        name: impl Into<Arc<str>>,
        size: u64,
        is_dir: bool,
        extension: impl Into<Arc<str>>,
    ) -> NodeId {
        let id = self.nodes.len() as NodeId;
        self.nodes.push(Node {
            name: name.into(),
            parent: Some(parent),
            children: Vec::new(),
            size,
            is_dir,
            extension: extension.into(),
        });
        self.nodes[parent as usize].children.push(id);
        id
    }

    /// Full filesystem path for a node.
    pub fn path_of(&self, id: NodeId) -> PathBuf {
        let mut parts = Vec::new();
        let mut cur = Some(id);
        while let Some(cid) = cur {
            let node = self.get(cid);
            if cid == self.root {
                break;
            }
            parts.push(node.name.clone());
            cur = node.parent;
        }
        parts.reverse();
        let mut path = self.root_path.clone();
        for p in parts {
            path.push(p.as_ref());
        }
        path
    }

    /// Recompute directory sizes bottom-up from files (and incomplete dirs).
    pub fn recompute_sizes(&mut self) {
        // Post-order: process children before parents via reverse DFS stack.
        let mut order = Vec::with_capacity(self.nodes.len());
        let mut stack = vec![self.root];
        while let Some(id) = stack.pop() {
            order.push(id);
            for &child in &self.nodes[id as usize].children {
                stack.push(child);
            }
        }
        for &id in order.iter().rev() {
            let is_dir = self.nodes[id as usize].is_dir;
            if !is_dir {
                continue;
            }
            let sum: u64 = self.nodes[id as usize]
                .children
                .iter()
                .map(|&c| self.nodes[c as usize].size)
                .sum();
            self.nodes[id as usize].size = sum;
        }
    }

    /// Children of `id` sorted by size descending.
    pub fn children_by_size(&self, id: NodeId) -> Vec<NodeId> {
        let mut kids = self.get(id).children.clone();
        kids.sort_by(|a, b| {
            self.get(*b)
                .size
                .cmp(&self.get(*a).size)
                .then_with(|| self.get(*a).name.cmp(&self.get(*b).name))
        });
        kids
    }

    /// Ancestor chain from root to `id` (inclusive).
    pub fn breadcrumbs(&self, id: NodeId) -> Vec<NodeId> {
        let mut chain = Vec::new();
        let mut cur = Some(id);
        while let Some(cid) = cur {
            chain.push(cid);
            cur = self.get(cid).parent;
        }
        chain.reverse();
        chain
    }

    pub fn node_count(&self) -> usize {
        self.nodes.len()
    }
}

/// Extract a lowercase extension key from a file name.
pub fn extension_of(name: &str) -> Arc<str> {
    Path::new(name)
        .extension()
        .and_then(|e| e.to_str())
        .map(|e| Arc::from(e.to_ascii_lowercase()))
        .unwrap_or_else(|| Arc::from(""))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn path_and_sizes() {
        let mut tree = ScanTree::new(PathBuf::from("/tmp/root"));
        let a = tree.add_child(tree.root, "a", 0, true, "");
        let _f1 = tree.add_child(a, "one.txt", 100, false, "txt");
        let _f2 = tree.add_child(a, "two.bin", 50, false, "bin");
        tree.recompute_sizes();
        assert_eq!(tree.get(a).size, 150);
        assert_eq!(tree.get(tree.root).size, 150);
        assert_eq!(tree.path_of(a), PathBuf::from("/tmp/root/a"));
    }
}
