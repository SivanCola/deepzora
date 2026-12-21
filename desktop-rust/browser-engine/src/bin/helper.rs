//! CEF helper process executable for macOS Helper/GPU/Renderer/Plugin/Alerts apps.
use cef::rc::Rc as _;
use cef::{App, ImplApp, WrapApp, api_hash, args::Args, execute_process, sys, wrap_app};

#[cfg(target_os = "macos")]
use cef::library_loader::LibraryLoader;

wrap_app! {
    struct HelperApp;
    impl App {}
}

fn main() {
    let args = Args::new();
    #[cfg(target_os = "macos")]
    let _loader = {
        let exe = std::env::current_exe().expect("helper current_exe");
        let loader = LibraryLoader::new(&exe, true);
        assert!(loader.load(), "load Chromium Embedded Framework in helper");
        loader
    };
    let _ = api_hash(sys::CEF_API_VERSION_LAST, 0);
    let mut app = HelperApp::new();
    let code = execute_process(Some(args.as_main_args()), Some(&mut app), std::ptr::null_mut());
    #[cfg(target_os = "macos")]
    drop(_loader);
    std::process::exit(code);
}
