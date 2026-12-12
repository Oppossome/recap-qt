//! The `recap` binary: everything lives in the library (`lib.rs`).

// A release build on Windows is a GUI program: started from the Start menu or at login it
// opens no console window. Its messages go nowhere, so dev builds keep the console.
#![cfg_attr(all(windows, not(debug_assertions)), windows_subsystem = "windows")]

fn main() {
    recap::run();
}
