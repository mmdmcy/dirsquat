//! dirsquat — fast lightweight disk space treemap visualizer.

mod app;
mod colors;
mod reveal;

use app::DirSquatApp;

fn main() -> eframe::Result<()> {
    let options = eframe::NativeOptions {
        viewport: egui::ViewportBuilder::default()
            .with_inner_size([1100.0, 720.0])
            .with_min_inner_size([640.0, 400.0])
            .with_title("dirsquat"),
        ..Default::default()
    };
    eframe::run_native(
        "dirsquat",
        options,
        Box::new(|cc| Ok(Box::new(DirSquatApp::new(cc)))),
    )
}
