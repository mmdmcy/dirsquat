//! Main egui application.

use std::collections::HashMap;
use std::path::PathBuf;
use std::time::{Duration, Instant};

use dirsquat_core::{
    format_bytes, format_duration, layout_treemap, start_scan, NodeId, ScanHandle, ScanOptions,
    ScanProgress, ScanStatus, ScanTree, TreemapRect,
};
use egui::{Align, Color32, FontId, Layout, Pos2, Rect, RichText, Sense, Stroke, Ui, Vec2};

use crate::colors::{color_for_extension, darken};
use crate::reveal::reveal_in_file_manager;

pub struct DirSquatApp {
    path_input: String,
    scan: Option<ScanHandle>,
    progress: ScanProgress,
    tree: Option<ScanTree>,
    zoom: NodeId,
    selected: Option<NodeId>,
    last_snapshot: Instant,
    status_message: String,
    free_space: Option<(u64, u64)>, // (available, total)
    legend: Vec<(String, Color32, u64)>,
    layout_cache: LayoutCache,
}

struct LayoutCache {
    zoom: NodeId,
    size: Vec2,
    tree_nodes: usize,
    rects: Vec<TreemapRect>,
}

impl Default for LayoutCache {
    fn default() -> Self {
        Self {
            zoom: 0,
            size: Vec2::ZERO,
            tree_nodes: 0,
            rects: Vec::new(),
        }
    }
}

impl DirSquatApp {
    pub fn new(cc: &eframe::CreationContext<'_>) -> Self {
        configure_style(&cc.egui_ctx);
        let start_path = default_start_path();
        Self {
            path_input: start_path,
            scan: None,
            progress: ScanProgress::default(),
            tree: None,
            zoom: 0,
            selected: None,
            last_snapshot: Instant::now() - Duration::from_secs(1),
            status_message: "Pick a folder and click Scan.".into(),
            free_space: None,
            legend: Vec::new(),
            layout_cache: LayoutCache::default(),
        }
    }

    fn start_scan(&mut self) {
        let path = PathBuf::from(self.path_input.trim());
        if path.as_os_str().is_empty() {
            self.status_message = "Enter a path to scan.".into();
            return;
        }
        if let Some(prev) = self.scan.take() {
            prev.cancel();
        }
        match start_scan(path.clone(), ScanOptions::default()) {
            Ok(handle) => {
                self.free_space = disk_space(&path);
                self.tree = None;
                self.zoom = 0;
                self.selected = None;
                self.legend.clear();
                self.layout_cache = LayoutCache::default();
                self.status_message = format!("Scanning {}…", path.display());
                self.scan = Some(handle);
                self.progress.status = ScanStatus::Running;
            }
            Err(e) => {
                self.status_message = format!("Failed to start scan: {e}");
            }
        }
    }

    fn cancel_scan(&mut self) {
        if let Some(s) = &self.scan {
            s.cancel();
            self.status_message = "Cancelling…".into();
        }
    }

    fn poll_scan(&mut self) {
        let Some(handle) = &self.scan else {
            return;
        };
        self.progress = handle.progress();

        let running = self.progress.status == ScanStatus::Running;
        let due = self.last_snapshot.elapsed() >= Duration::from_millis(100);
        let finished = handle.is_finished();

        if (running && due) || finished {
            let tree = handle.snapshot_tree();
            self.zoom = self.zoom.min(tree.root); // keep valid; root is always 0
            if self.zoom as usize >= tree.node_count() {
                self.zoom = tree.root;
            }
            // Validate zoom still exists / is under root
            if (self.zoom as usize) >= tree.nodes.len() {
                self.zoom = tree.root;
            }
            self.rebuild_legend(&tree);
            self.tree = Some(tree);
            self.layout_cache.tree_nodes = 0; // invalidate
            self.last_snapshot = Instant::now();
        }

        if finished {
            match self.progress.status {
                ScanStatus::Finished => {
                    self.status_message = format!(
                        "Done — {} files, {} in {}",
                        self.progress.files,
                        format_bytes(self.progress.bytes),
                        format_duration(self.progress.elapsed_ms)
                    );
                }
                ScanStatus::Cancelled => {
                    self.status_message = "Scan cancelled.".into();
                }
                ScanStatus::Failed => {
                    self.status_message = format!(
                        "Scan failed: {}",
                        self.progress
                            .error_message
                            .clone()
                            .unwrap_or_else(|| "unknown error".into())
                    );
                }
                ScanStatus::Running => {}
            }
        }
    }

    fn rebuild_legend(&mut self, tree: &ScanTree) {
        let mut map: HashMap<String, u64> = HashMap::new();
        for node in &tree.nodes {
            if node.is_dir || node.size == 0 {
                continue;
            }
            let key = if node.extension.is_empty() {
                "(no ext)".to_string()
            } else {
                format!(".{}", node.extension)
            };
            *map.entry(key).or_default() += node.size;
        }
        let mut items: Vec<_> = map.into_iter().collect();
        items.sort_by(|a, b| b.1.cmp(&a.1));
        items.truncate(12);
        self.legend = items
            .into_iter()
            .map(|(name, size)| {
                let ext = name.trim_start_matches('.').to_string();
                let color = if name == "(no ext)" {
                    color_for_extension("")
                } else {
                    color_for_extension(&ext)
                };
                (name, color, size)
            })
            .collect();
    }

    fn zoom_to(&mut self, id: NodeId) {
        if let Some(tree) = &self.tree {
            if tree.get(id).is_dir && !tree.get(id).children.is_empty() {
                self.zoom = id;
                self.selected = Some(id);
                self.layout_cache.tree_nodes = 0;
            } else {
                self.selected = Some(id);
            }
        }
    }

    fn reveal_selected(&mut self) {
        let Some(tree) = &self.tree else {
            self.status_message = "Nothing to reveal — scan first.".into();
            return;
        };
        let id = self.selected.unwrap_or(self.zoom);
        let path = tree.path_of(id);
        match reveal_in_file_manager(&path) {
            Ok(()) => self.status_message = format!("Opened {}", path.display()),
            Err(e) => self.status_message = format!("Reveal failed: {e}"),
        }
    }
}

impl eframe::App for DirSquatApp {
    fn update(&mut self, ctx: &egui::Context, _frame: &mut eframe::Frame) {
        self.poll_scan();
        if self.progress.status == ScanStatus::Running {
            ctx.request_repaint_after(Duration::from_millis(50));
        }

        egui::TopBottomPanel::top("toolbar").show(ctx, |ui| {
            ui.add_space(4.0);
            ui.horizontal(|ui| {
                ui.label(RichText::new("dirsquat").strong().size(18.0));
                ui.separator();
                ui.label("Path:");
                let edit = ui.add(
                    egui::TextEdit::singleline(&mut self.path_input)
                        .desired_width(360.0)
                        .hint_text("/path/to/scan"),
                );
                if edit.lost_focus() && ui.input(|i| i.key_pressed(egui::Key::Enter)) {
                    self.start_scan();
                }
                if ui.button("Browse…").clicked() {
                    if let Some(path) = rfd::FileDialog::new().pick_folder() {
                        self.path_input = path.display().to_string();
                    }
                }
                let scanning = self.progress.status == ScanStatus::Running;
                if ui
                    .add_enabled(!scanning, egui::Button::new("Scan"))
                    .clicked()
                {
                    self.start_scan();
                }
                if ui
                    .add_enabled(scanning, egui::Button::new("Cancel"))
                    .clicked()
                {
                    self.cancel_scan();
                }
                if ui
                    .add_enabled(self.tree.is_some(), egui::Button::new("Reveal in Files"))
                    .clicked()
                {
                    self.reveal_selected();
                }
            });

            ui.horizontal(|ui| {
                if self.progress.status == ScanStatus::Running {
                    ui.spinner();
                }
                ui.label(&self.status_message);
                ui.with_layout(Layout::right_to_left(Align::Center), |ui| {
                    if let Some((avail, total)) = self.free_space {
                        ui.label(format!(
                            "Disk free {} / {}",
                            format_bytes(avail),
                            format_bytes(total)
                        ));
                    }
                    if self.progress.status == ScanStatus::Running
                        || self.progress.files > 0
                    {
                        ui.label(format!(
                            "{} files · {} dirs · {} · {}",
                            self.progress.files,
                            self.progress.dirs,
                            format_bytes(self.progress.bytes),
                            format_duration(self.progress.elapsed_ms)
                        ));
                    }
                });
            });
            ui.add_space(2.0);
        });

        egui::TopBottomPanel::bottom("legend")
            .resizable(false)
            .show(ctx, |ui| {
                ui.horizontal_wrapped(|ui| {
                    ui.label(RichText::new("Extensions:").weak());
                    for (name, color, size) in &self.legend {
                        let (rect, _resp) =
                            ui.allocate_exact_size(Vec2::new(12.0, 12.0), Sense::hover());
                        ui.painter().rect_filled(rect, 2.0, *color);
                        ui.label(format!("{name} ({})", format_bytes(*size)));
                        ui.add_space(6.0);
                    }
                });
            });

        egui::SidePanel::left("list")
            .default_width(280.0)
            .width_range(180.0..=480.0)
            .show(ctx, |ui| {
                self.ui_side_list(ui);
            });

        egui::CentralPanel::default().show(ctx, |ui| {
            self.ui_breadcrumbs(ui);
            ui.add_space(4.0);
            self.ui_treemap(ui);
        });
    }
}

impl DirSquatApp {
    fn ui_breadcrumbs(&mut self, ui: &mut Ui) {
        let crumbs: Vec<(NodeId, String)> = {
            let Some(tree) = &self.tree else {
                ui.label(RichText::new("No scan yet.").weak());
                return;
            };
            tree.breadcrumbs(self.zoom)
                .into_iter()
                .map(|id| {
                    let name = if id == tree.root {
                        tree.root_path.display().to_string()
                    } else {
                        tree.get(id).name.to_string()
                    };
                    (id, name)
                })
                .collect()
        };
        let mut clicked: Option<NodeId> = None;
        ui.horizontal_wrapped(|ui| {
            for (i, (id, name)) in crumbs.iter().enumerate() {
                if i > 0 {
                    ui.label("›");
                }
                let selected = *id == self.zoom;
                if ui
                    .selectable_label(selected, RichText::new(name).strong())
                    .clicked()
                {
                    clicked = Some(*id);
                }
            }
        });
        if let Some(id) = clicked {
            self.zoom = id;
            self.selected = Some(id);
            self.layout_cache.tree_nodes = 0;
        }
    }

    fn ui_side_list(&mut self, ui: &mut Ui) {
        ui.heading("Contents");
        let rows: Vec<(NodeId, String, bool)> = {
            let Some(tree) = &self.tree else {
                ui.label("Scan a folder to see contents.");
                return;
            };
            let children = tree.children_by_size(self.zoom);
            let total = tree.get(self.zoom).size.max(1);
            children
                .into_iter()
                .map(|id| {
                    let node = tree.get(id);
                    let pct = (node.size as f64 / total as f64) * 100.0;
                    let kind = if node.is_dir { "dir" } else { "file" };
                    let label = format!(
                        "[{kind}] {}  —  {} ({pct:.1}%)",
                        node.name,
                        format_bytes(node.size)
                    );
                    (id, label, node.is_dir)
                })
                .collect()
        };

        let mut click: Option<NodeId> = None;
        let mut dbl: Option<NodeId> = None;
        let mut reveal: Option<NodeId> = None;
        let mut zoom: Option<NodeId> = None;

        egui::ScrollArea::vertical().show(ui, |ui| {
            for (id, label, is_dir) in &rows {
                let selected = self.selected == Some(*id);
                let resp = ui.selectable_label(selected, label);
                if resp.clicked() {
                    click = Some(*id);
                }
                if resp.double_clicked() {
                    dbl = Some(*id);
                }
                resp.context_menu(|ui| {
                    if ui.button("Reveal in Files").clicked() {
                        reveal = Some(*id);
                        ui.close_menu();
                    }
                    if *is_dir && ui.button("Zoom in").clicked() {
                        zoom = Some(*id);
                        ui.close_menu();
                    }
                });
            }
        });

        if let Some(id) = click {
            self.selected = Some(id);
        }
        if let Some(id) = dbl {
            self.zoom_to(id);
        }
        if let Some(id) = reveal {
            self.selected = Some(id);
            self.reveal_selected();
        }
        if let Some(id) = zoom {
            self.zoom_to(id);
        }
    }

    fn ui_treemap(&mut self, ui: &mut Ui) {
        let available = ui.available_size();
        let (response, painter) = ui.allocate_painter(available, Sense::click_and_drag());
        let rect = response.rect;

        painter.rect_filled(rect, 0.0, Color32::from_rgb(28, 30, 34));

        if self.tree.is_none() {
            painter.text(
                rect.center(),
                egui::Align2::CENTER_CENTER,
                "Scan a folder to visualize disk usage",
                FontId::proportional(16.0),
                Color32::from_rgb(160, 160, 160),
            );
            return;
        }

        let tree = self.tree.as_ref().unwrap();

        let need_layout = self.layout_cache.zoom != self.zoom
            || self.layout_cache.tree_nodes != tree.node_count()
            || (self.layout_cache.size - available).length_sq() > 1.0;

        if need_layout {
            let pad = 2.0;
            let bounds = (
                rect.min.x + pad,
                rect.min.y + pad,
                rect.width() - pad * 2.0,
                rect.height() - pad * 2.0,
            );
            self.layout_cache.rects = layout_treemap(tree, self.zoom, bounds);
            self.layout_cache.zoom = self.zoom;
            self.layout_cache.size = available;
            self.layout_cache.tree_nodes = tree.node_count();
        }

        let mut hovered: Option<NodeId> = None;
        let pointer = response.hover_pos();

        for tr in &self.layout_cache.rects {
            let node = tree.get(tr.node);
            let color = if node.is_dir {
                Color32::from_rgb(70, 90, 120)
            } else {
                color_for_extension(&node.extension)
            };
            let r = Rect::from_min_size(Pos2::new(tr.x, tr.y), Vec2::new(tr.w, tr.h));
            let is_sel = self.selected == Some(tr.node);
            let is_hov = pointer.map(|p| r.contains(p)).unwrap_or(false);
            if is_hov {
                hovered = Some(tr.node);
            }
            let fill = if is_sel {
                Color32::from_rgb(
                    color.r().saturating_add(40),
                    color.g().saturating_add(40),
                    color.b().saturating_add(40),
                )
            } else if is_hov {
                Color32::from_rgb(
                    color.r().saturating_add(25),
                    color.g().saturating_add(25),
                    color.b().saturating_add(25),
                )
            } else {
                color
            };
            painter.rect_filled(r.shrink(0.5), 1.0, fill);
            painter.rect_stroke(
                r.shrink(0.5),
                1.0,
                Stroke::new(1.0_f32, darken(fill, 0.55)),
                egui::StrokeKind::Inside,
            );

            if tr.w > 48.0 && tr.h > 18.0 {
                let label = format!("{}\n{}", node.name, format_bytes(node.size));
                painter.text(
                    Pos2::new(tr.x + 4.0, tr.y + 2.0),
                    egui::Align2::LEFT_TOP,
                    label,
                    FontId::proportional(11.0),
                    Color32::WHITE,
                );
            }
        }

        if let Some(id) = hovered {
            let node = tree.get(id);
            let path = tree.path_of(id);
            response.clone().on_hover_text(format!(
                "{}\n{}\n{}",
                path.display(),
                format_bytes(node.size),
                if node.is_dir { "folder" } else { "file" }
            ));
        }

        let mut select: Option<NodeId> = None;
        let mut zoom: Option<NodeId> = None;
        let mut zoom_out = false;

        if response.clicked() {
            if let Some(pos) = response.interact_pointer_pos() {
                if let Some(tr) = self.layout_cache.rects.iter().find(|t| {
                    Rect::from_min_size(Pos2::new(t.x, t.y), Vec2::new(t.w, t.h)).contains(pos)
                }) {
                    select = Some(tr.node);
                }
            }
        }

        if response.double_clicked() {
            if let Some(pos) = response.interact_pointer_pos() {
                if let Some(tr) = self.layout_cache.rects.iter().find(|t| {
                    Rect::from_min_size(Pos2::new(t.x, t.y), Vec2::new(t.w, t.h)).contains(pos)
                }) {
                    zoom = Some(tr.node);
                }
            }
        }

        if response.secondary_clicked() {
            zoom_out = true;
        }

        if let Some(id) = select {
            self.selected = Some(id);
        }
        if let Some(id) = zoom {
            self.zoom_to(id);
        }
        if zoom_out {
            if let Some(tree) = &self.tree {
                if let Some(parent) = tree.get(self.zoom).parent {
                    self.zoom = parent;
                    self.layout_cache.tree_nodes = 0;
                }
            }
        }
    }
}

fn configure_style(ctx: &egui::Context) {
    let mut style = (*ctx.style()).clone();
    style.spacing.item_spacing = Vec2::new(8.0, 6.0);
    ctx.set_style(style);
    let mut visuals = egui::Visuals::dark();
    visuals.window_fill = Color32::from_rgb(22, 24, 28);
    visuals.panel_fill = Color32::from_rgb(22, 24, 28);
    ctx.set_visuals(visuals);
}

fn default_start_path() -> String {
    dirs_next_home().unwrap_or_else(|| ".".into())
}

fn dirs_next_home() -> Option<String> {
    std::env::var_os("HOME")
        .or_else(|| std::env::var_os("USERPROFILE"))
        .map(|p| PathBuf::from(p).display().to_string())
}

fn disk_space(path: &std::path::Path) -> Option<(u64, u64)> {
    let avail = fs2::available_space(path).ok()?;
    let total = fs2::total_space(path).ok()?;
    Some((avail, total))
}
