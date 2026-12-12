//! Reading registry values (Windows): Launch at login and the Print key setting.

use std::io;
use std::ptr::null_mut;

use recap_core::wide;
use windows_sys::Win32::Foundation::{ERROR_FILE_NOT_FOUND, ERROR_SUCCESS, ERROR_UNSUPPORTED_TYPE};
use windows_sys::Win32::System::Registry::{HKEY, RRF_RT_REG_DWORD, RRF_RT_REG_SZ, RegGetValueW};

/// A registry status as a result.
pub fn check(status: u32) -> io::Result<()> {
    if status == ERROR_SUCCESS {
        Ok(())
    } else {
        Err(io::Error::from_raw_os_error(status as i32))
    }
}

/// A `REG_SZ` value; `None` if the key or the value is not there. A value of another type
/// reads as empty.
pub fn string(root: HKEY, key: &str, value: &str) -> io::Result<Option<String>> {
    let (key, value) = (wide(key), wide(value));
    let query = |data: *mut u16, size: &mut u32| {
        // SAFETY: NUL-terminated names; `data` is null or holds `size` bytes.
        unsafe {
            RegGetValueW(
                root,
                key.as_ptr(),
                value.as_ptr(),
                RRF_RT_REG_SZ,
                null_mut(),
                data.cast(),
                size,
            )
        }
    };
    // First the size, then the text.
    let mut size = 0u32;
    match query(null_mut(), &mut size) {
        ERROR_FILE_NOT_FOUND => return Ok(None),
        ERROR_UNSUPPORTED_TYPE => return Ok(Some(String::new())),
        status => check(status)?,
    }
    let mut buf = vec![0u16; (size as usize).div_ceil(2)];
    check(query(buf.as_mut_ptr(), &mut size))?;
    let len = buf.iter().position(|c| *c == 0).unwrap_or(buf.len());
    Ok(Some(String::from_utf16_lossy(&buf[..len])))
}

/// A `REG_DWORD` value, if it is there.
pub fn dword(root: HKEY, key: &str, value: &str) -> Option<u32> {
    let mut data = 0u32;
    let mut size = 4u32;
    // SAFETY: NUL-terminated names; `data` holds `size` bytes.
    let status = unsafe {
        RegGetValueW(
            root,
            wide(key).as_ptr(),
            wide(value).as_ptr(),
            RRF_RT_REG_DWORD,
            null_mut(),
            (&raw mut data).cast(),
            &mut size,
        )
    };
    (status == ERROR_SUCCESS).then_some(data)
}
