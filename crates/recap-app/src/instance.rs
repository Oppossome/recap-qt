//! One resident process (docs/03-windows §03). Not there yet: the named mutex and events
//! come with milestone 3. Windows has no CLI, so there are no commands to send either.

use crate::command::Command;

pub fn serve(_runtime: &tokio::runtime::Runtime) -> Result<(), String> {
    Ok(())
}

pub fn send(_cmd: &Command) -> Result<(), String> {
    Err("not on Windows yet; run `recap daemon`".into())
}
