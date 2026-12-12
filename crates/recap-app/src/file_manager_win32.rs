//! "Show in folder" with Explorer (docs/03-windows §07 › Small ones).

use std::path::Path;

use windows_sys::Win32::System::Com::{
    COINIT_APARTMENTTHREADED, COINIT_DISABLE_OLE1DDE, CoInitializeEx, CoUninitialize,
};
use windows_sys::Win32::UI::Shell::{ILCreateFromPathW, ILFree, SHOpenFolderAndSelectItems};

/// Open an Explorer window on `path`'s folder with `path` selected.
pub fn show_in_folder(path: &Path) {
    let wide = recap_core::wide(path);
    // Its own thread: the shell wants COM, and may take a moment to open the window.
    std::thread::spawn(move || {
        // SAFETY: COM is set up and torn down on this thread; the item list comes from a
        // NUL-terminated path and is freed once Explorer has been asked.
        unsafe {
            let com = CoInitializeEx(
                std::ptr::null(),
                (COINIT_APARTMENTTHREADED | COINIT_DISABLE_OLE1DDE) as u32,
            );
            let item = ILCreateFromPathW(wide.as_ptr());
            if item.is_null() {
                eprintln!(
                    "recap: cannot show {} in its folder",
                    String::from_utf16_lossy(&wide)
                );
            } else {
                let result = SHOpenFolderAndSelectItems(item, 0, std::ptr::null(), 0);
                if result < 0 {
                    eprintln!("recap: Explorer did not open (error {result:#x})");
                }
                ILFree(item);
            }
            if com >= 0 {
                CoUninitialize();
            }
        }
    });
}
