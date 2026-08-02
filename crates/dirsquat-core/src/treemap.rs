//! Squarified treemap layout (Bruls, Huizing, van Wijk).

use crate::tree::{NodeId, ScanTree};

/// A laid-out rectangle for one child of the zoom root.
#[derive(Debug, Clone, Copy)]
pub struct TreemapRect {
    pub node: NodeId,
    pub x: f32,
    pub y: f32,
    pub w: f32,
    pub h: f32,
}

/// Layout direct children of `root` into `bounds` (x, y, w, h).
///
/// Only non-zero-size children are included. Area is proportional to size.
pub fn layout_treemap(
    tree: &ScanTree,
    root: NodeId,
    bounds: (f32, f32, f32, f32),
) -> Vec<TreemapRect> {
    let (x, y, w, h) = bounds;
    if w <= 0.0 || h <= 0.0 {
        return Vec::new();
    }

    let mut children: Vec<(NodeId, u64)> = tree
        .get(root)
        .children
        .iter()
        .copied()
        .map(|id| (id, tree.get(id).size))
        .filter(|(_, size)| *size > 0)
        .collect();

    if children.is_empty() {
        return Vec::new();
    }

    children.sort_by(|a, b| b.1.cmp(&a.1));

    let total: u64 = children.iter().map(|(_, s)| *s).sum();
    if total == 0 {
        return Vec::new();
    }

    let sizes: Vec<f64> = children
        .iter()
        .map(|(_, s)| *s as f64 / total as f64 * (w as f64 * h as f64))
        .collect();

    let mut rects = Vec::with_capacity(children.len());
    squarify(
        &children,
        &sizes,
        0,
        children.len(),
        x as f64,
        y as f64,
        w as f64,
        h as f64,
        &mut rects,
    );
    rects
}

fn squarify(
    children: &[(NodeId, u64)],
    areas: &[f64],
    start: usize,
    end: usize,
    mut x: f64,
    mut y: f64,
    mut w: f64,
    mut h: f64,
    out: &mut Vec<TreemapRect>,
) {
    if start >= end || w <= 0.0 || h <= 0.0 {
        return;
    }
    if end - start == 1 {
        out.push(TreemapRect {
            node: children[start].0,
            x: x as f32,
            y: y as f32,
            w: w as f32,
            h: h as f32,
        });
        return;
    }

    let total: f64 = areas[start..end].iter().sum();
    if total <= 0.0 {
        return;
    }

    let horizontal = w >= h;
    let side = if horizontal { h } else { w };

    let mut row_end = start + 1;
    let mut row_area = areas[start];
    let mut best_worst = worst(row_area, 1, side);

    while row_end < end {
        let candidate_area = row_area + areas[row_end];
        let candidate_worst = worst(candidate_area, row_end - start + 1, side);
        if candidate_worst <= best_worst {
            row_area = candidate_area;
            best_worst = candidate_worst;
            row_end += 1;
        } else {
            break;
        }
    }

    // Layout the row
    let row_fraction = row_area / total;
    if horizontal {
        let row_w = w * row_fraction;
        layout_row(
            children,
            areas,
            start,
            row_end,
            row_area,
            x,
            y,
            row_w,
            h,
            true,
            out,
        );
        x += row_w;
        w -= row_w;
    } else {
        let row_h = h * row_fraction;
        layout_row(
            children,
            areas,
            start,
            row_end,
            row_area,
            x,
            y,
            w,
            row_h,
            false,
            out,
        );
        y += row_h;
        h -= row_h;
    }

    squarify(children, areas, row_end, end, x, y, w, h, out);
}

fn layout_row(
    children: &[(NodeId, u64)],
    areas: &[f64],
    start: usize,
    end: usize,
    row_area: f64,
    x: f64,
    y: f64,
    w: f64,
    h: f64,
    horizontal: bool,
    out: &mut Vec<TreemapRect>,
) {
    let mut offset = 0.0;
    for i in start..end {
        let frac = if row_area > 0.0 {
            areas[i] / row_area
        } else {
            0.0
        };
        if horizontal {
            let rh = h * frac;
            out.push(TreemapRect {
                node: children[i].0,
                x: x as f32,
                y: (y + offset) as f32,
                w: w as f32,
                h: rh as f32,
            });
            offset += rh;
        } else {
            let rw = w * frac;
            out.push(TreemapRect {
                node: children[i].0,
                x: (x + offset) as f32,
                y: y as f32,
                w: rw as f32,
                h: h as f32,
            });
            offset += rw;
        }
    }
}

/// Worst aspect ratio in a row with `n` items totaling `row_area` along `side`.
fn worst(row_area: f64, n: usize, side: f64) -> f64 {
    if n == 0 || side <= 0.0 || row_area <= 0.0 {
        return f64::INFINITY;
    }
    let avg = row_area / n as f64;
    let s = side;
    let row_len = row_area / s;
    if row_len <= 0.0 {
        return f64::INFINITY;
    }
    let a = (s * s * avg) / (row_area * row_area);
    let b = row_area * row_area / (s * s * avg);
    a.max(b)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::tree::ScanTree;
    use std::path::PathBuf;

    fn sample_tree() -> ScanTree {
        let mut tree = ScanTree::new(PathBuf::from("/tmp"));
        tree.add_child(0, "big", 600, false, "bin");
        tree.add_child(0, "med", 300, false, "txt");
        tree.add_child(0, "small", 100, false, "log");
        tree.recompute_sizes();
        tree
    }

    #[test]
    fn covers_full_area() {
        let tree = sample_tree();
        let rects = layout_treemap(&tree, 0, (0.0, 0.0, 100.0, 50.0));
        assert_eq!(rects.len(), 3);
        let area: f32 = rects.iter().map(|r| r.w * r.h).sum();
        assert!((area - 5000.0).abs() < 1.0, "area={area}");
        for r in &rects {
            assert!(r.w > 0.0 && r.h > 0.0);
        }
    }

    #[test]
    fn empty_children() {
        let tree = ScanTree::new(PathBuf::from("/tmp"));
        let rects = layout_treemap(&tree, 0, (0.0, 0.0, 100.0, 100.0));
        assert!(rects.is_empty());
    }

    #[test]
    fn nested_dir() {
        let mut tree = ScanTree::new(PathBuf::from("/tmp"));
        let d = tree.add_child(0, "dir", 0, true, "");
        tree.add_child(d, "a", 40, false, "a");
        tree.add_child(d, "b", 60, false, "b");
        tree.recompute_sizes();
        let rects = layout_treemap(&tree, d, (0.0, 0.0, 200.0, 100.0));
        assert_eq!(rects.len(), 2);
        let area: f32 = rects.iter().map(|r| r.w * r.h).sum();
        assert!((area - 20_000.0).abs() < 1.0);
    }
}
