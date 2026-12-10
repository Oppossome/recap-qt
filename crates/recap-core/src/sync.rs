//! Lock helpers.

use std::sync::{Mutex, MutexGuard};

/// Locks that carry on after a panic elsewhere: the guarded data is plain state, never
/// left half-written in a way that matters more than stopping the app.
pub trait MutexExt<T> {
    /// Lock, taking the data even if another thread panicked while holding it.
    fn locked(&self) -> MutexGuard<'_, T>;
}

impl<T> MutexExt<T> for Mutex<T> {
    fn locked(&self) -> MutexGuard<'_, T> {
        self.lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
    }
}
