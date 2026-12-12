//! Live frames with Desktop Duplication (docs/03-windows §04): one session per monitor, on
//! the GPU that drives it.
//!
//! Windows hands out a new desktop image only when something changed, so the newest one is
//! kept as a texture of our own: a still screen, or a region chosen after the last change,
//! can always be read. Each read copies just the region to a small staging texture and from
//! there to the caller's buffer.

use std::time::{Duration, Instant};

use recap_core::PxRect;
use windows::Win32::Foundation::HMODULE;
use windows::Win32::Graphics::Direct3D::D3D_DRIVER_TYPE_UNKNOWN;
use windows::Win32::Graphics::Direct3D11::{
    D3D11_BOX, D3D11_CPU_ACCESS_READ, D3D11_CREATE_DEVICE_BGRA_SUPPORT, D3D11_MAP_READ,
    D3D11_MAPPED_SUBRESOURCE, D3D11_SDK_VERSION, D3D11_TEXTURE2D_DESC, D3D11_USAGE_DEFAULT,
    D3D11_USAGE_STAGING, D3D11CreateDevice, ID3D11Device, ID3D11DeviceContext, ID3D11Texture2D,
};
use windows::Win32::Graphics::Dxgi::Common::{
    DXGI_MODE_ROTATION_IDENTITY, DXGI_MODE_ROTATION_UNSPECIFIED,
};
use windows::Win32::Graphics::Dxgi::{
    CreateDXGIFactory1, DXGI_ERROR_WAIT_TIMEOUT, DXGI_OUTDUPL_FRAME_INFO, IDXGIFactory1,
    IDXGIOutput1, IDXGIOutputDuplication, IDXGIResource,
};
use windows::core::Interface;

/// Why a session could not be opened or read.
pub type Error = windows::core::Error;

/// Duplicating one monitor.
/// How long one read waits for the first desktop image.
const FIRST_IMAGE: Duration = Duration::from_millis(500);

pub struct Duplication {
    context: ID3D11DeviceContext,
    device: ID3D11Device,
    session: IDXGIOutputDuplication,
    /// The monitor, in device pixels of the desktop.
    pub monitor: PxRect,
    /// The newest desktop image, once one has come.
    last: Option<ID3D11Texture2D>,
    /// The region's size, read back by the CPU.
    staging: Option<(ID3D11Texture2D, u32, u32)>,
}

// SAFETY: D3D11 devices are free-threaded, and the immediate context and the duplication
// are only used by whoever holds the `Duplication` (`&mut self`, behind a mutex).
unsafe impl Send for Duplication {}

impl Duplication {
    /// Start duplicating the monitor at `monitor` (device pixels). Fails where Windows
    /// refuses it (no display driver support, a secure desktop shown) or the monitor is
    /// rotated, whose images would need turning first.
    pub fn open(monitor: PxRect) -> Result<Self, Error> {
        // SAFETY: COM calls on interfaces the `windows` crate owns and releases.
        unsafe {
            let factory: IDXGIFactory1 = CreateDXGIFactory1()?;
            let mut a = 0;
            while let Ok(adapter) = factory.EnumAdapters1(a) {
                a += 1;
                let mut o = 0;
                while let Ok(output) = adapter.EnumOutputs(o) {
                    o += 1;
                    let desc = output.GetDesc()?;
                    let r = desc.DesktopCoordinates;
                    let rect = PxRect::new(
                        r.left,
                        r.top,
                        (r.right - r.left).max(0) as u32,
                        (r.bottom - r.top).max(0) as u32,
                    );
                    if rect != monitor {
                        continue;
                    }
                    if desc.Rotation != DXGI_MODE_ROTATION_IDENTITY
                        && desc.Rotation != DXGI_MODE_ROTATION_UNSPECIFIED
                    {
                        return Err(Error::new(
                            windows::Win32::Graphics::Dxgi::DXGI_ERROR_UNSUPPORTED,
                            "the monitor is rotated",
                        ));
                    }
                    let mut device = None;
                    let mut context = None;
                    D3D11CreateDevice(
                        &adapter,
                        D3D_DRIVER_TYPE_UNKNOWN,
                        HMODULE::default(),
                        D3D11_CREATE_DEVICE_BGRA_SUPPORT,
                        None,
                        D3D11_SDK_VERSION,
                        Some(&mut device),
                        None,
                        Some(&mut context),
                    )?;
                    let (Some(device), Some(context)) = (device, context) else {
                        return Err(Error::empty());
                    };
                    let session = output.cast::<IDXGIOutput1>()?.DuplicateOutput(&device)?;
                    return Ok(Self {
                        context,
                        device,
                        session,
                        monitor,
                        last: None,
                        staging: None,
                    });
                }
            }
            Err(Error::new(
                windows::Win32::Graphics::Dxgi::DXGI_ERROR_NOT_FOUND,
                "no output shows that monitor",
            ))
        }
    }

    /// Copy `region` (device pixels of the monitor, inside it) into `out`: rows of
    /// `region.width × 4` bytes, BGRx. `Ok(false)` while no image has come yet. An error
    /// means the session is lost (mode change, lock screen) and must be opened again.
    pub fn read(&mut self, region: PxRect, out: &mut [u8]) -> Result<bool, Error> {
        self.update()?;
        let Some(last) = &self.last else {
            return Ok(false);
        };
        let (w, h) = (region.width, region.height);
        if w == 0 || h == 0 || out.len() < w as usize * h as usize * 4 {
            return Ok(false);
        }
        // SAFETY: COM calls on our own device; the mapped memory is read within the rows and
        // pitch D3D reports, before Unmap.
        unsafe {
            let staging = match &self.staging {
                Some((t, sw, sh)) if (*sw, *sh) == (w, h) => t.clone(),
                _ => {
                    let mut desc = D3D11_TEXTURE2D_DESC::default();
                    last.GetDesc(&mut desc);
                    desc.Width = w;
                    desc.Height = h;
                    desc.Usage = D3D11_USAGE_STAGING;
                    desc.BindFlags = 0;
                    desc.CPUAccessFlags = D3D11_CPU_ACCESS_READ.0 as u32;
                    desc.MiscFlags = 0;
                    let mut t = None;
                    self.device.CreateTexture2D(&desc, None, Some(&mut t))?;
                    let t = t.ok_or_else(Error::empty)?;
                    self.staging = Some((t.clone(), w, h));
                    t
                }
            };
            let from = D3D11_BOX {
                left: region.x as u32,
                top: region.y as u32,
                front: 0,
                right: region.x as u32 + w,
                bottom: region.y as u32 + h,
                back: 1,
            };
            self.context
                .CopySubresourceRegion(&staging, 0, 0, 0, 0, last, 0, Some(&from));
            let mut mapped = D3D11_MAPPED_SUBRESOURCE::default();
            self.context
                .Map(&staging, 0, D3D11_MAP_READ, 0, Some(&mut mapped))?;
            let row = w as usize * 4;
            for y in 0..h as usize {
                let src = (mapped.pData as *const u8).add(y * mapped.RowPitch as usize);
                std::ptr::copy_nonoverlapping(src, out[y * row..].as_mut_ptr(), row);
            }
            self.context.Unmap(&staging, 0);
        }
        Ok(true)
    }

    /// Take the newest desktop image, if a new one came, into `last`.
    fn update(&mut self) -> Result<(), Error> {
        // Later images come only after a change, so do not wait for one. The first can take
        // a moment: until it comes, frames with no image (LastPresentTime 0: only the pointer
        // moved, or the session has nothing yet, which reads black) are skipped.
        let deadline = Instant::now() + FIRST_IMAGE;
        loop {
            let timeout = match self.last {
                Some(_) => 0,
                None => deadline
                    .saturating_duration_since(Instant::now())
                    .as_millis() as u32,
            };
            let mut info = DXGI_OUTDUPL_FRAME_INFO::default();
            let mut resource: Option<IDXGIResource> = None;
            // SAFETY: COM calls on our own session and device; the frame is released before
            // the next one is asked for.
            unsafe {
                match self
                    .session
                    .AcquireNextFrame(timeout, &mut info, &mut resource)
                {
                    Ok(()) => {}
                    Err(e) if e.code() == DXGI_ERROR_WAIT_TIMEOUT => return Ok(()),
                    Err(e) => return Err(e),
                }
                let copied = match resource {
                    Some(r) if info.LastPresentTime != 0 => {
                        self.keep(&r.cast::<ID3D11Texture2D>()?)
                    }
                    _ => Ok(()),
                };
                self.session.ReleaseFrame()?;
                copied?;
            }
            if self.last.is_some() || timeout == 0 {
                return Ok(());
            }
        }
    }

    /// Copy `frame` into `last`, made to match it on first use.
    unsafe fn keep(&mut self, frame: &ID3D11Texture2D) -> Result<(), Error> {
        // SAFETY: COM calls on our own device and textures.
        unsafe {
            if self.last.is_none() {
                let mut desc = D3D11_TEXTURE2D_DESC::default();
                frame.GetDesc(&mut desc);
                desc.Usage = D3D11_USAGE_DEFAULT;
                desc.BindFlags = 0;
                desc.CPUAccessFlags = 0;
                desc.MiscFlags = 0;
                let mut t = None;
                self.device.CreateTexture2D(&desc, None, Some(&mut t))?;
                self.last = t;
            }
            if let Some(last) = &self.last {
                self.context.CopyResource(last, frame);
            }
        }
        Ok(())
    }
}
