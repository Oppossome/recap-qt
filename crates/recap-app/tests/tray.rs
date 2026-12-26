//! The tray icon end to end (architecture §08 › Tray): a real `recap daemon` on a private
//! D-Bus bus, with this test playing the panel's StatusNotifierWatcher.
//!
//! Isolation: the bus has no service directory (nothing gets activated), and the daemon
//! runs with a cleared environment, a scratch HOME and XDG dirs, offscreen Qt and the test
//! capture backend, so it cannot touch the real session or the user's files.

#![cfg(target_os = "linux")]

use std::collections::HashMap;
use std::io::{BufRead, BufReader};
use std::path::Path;
use std::process::{Child, Command, Stdio};
use std::time::{Duration, Instant};

use tokio::sync::mpsc;
use zbus::{OwnedObjectPath, OwnedVariant, Variant};

const WATCHER: &str = "org.kde.StatusNotifierWatcher";

/// dbusmenu's layout node, `(ia{sv}av)`.
type Layout = (i32, HashMap<String, OwnedVariant>, Vec<OwnedVariant>);

struct Watcher {
    registered: mpsc::UnboundedSender<String>,
    /// Answer registrations with an error (they are still reported).
    refuses: bool,
}

#[zbus::interface(name = "org.kde.StatusNotifierWatcher")]
impl Watcher {
    fn register_status_notifier_item(&self, service: String) -> zbus::fdo::Result<()> {
        let _ = self.registered.send(service);
        if self.refuses {
            return Err(zbus::fdo::Error::Failed("refused".into()));
        }
        Ok(())
    }

    #[zbus(property)]
    fn is_status_notifier_host_registered(&self) -> bool {
        true
    }
}

/// Kills the process when the test ends, passed or not.
struct Reap(Child);

impl Drop for Reap {
    fn drop(&mut self) {
        let _ = self.0.kill();
        let _ = self.0.wait();
    }
}

fn private_bus(dir: &Path) -> Option<(Reap, String)> {
    let config = dir.join("bus.conf");
    std::fs::write(
        &config,
        format!(
            r#"<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:dir={}</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>"#,
            dir.display()
        ),
    )
    .unwrap();
    let mut child = Command::new("dbus-daemon")
        .arg(format!("--config-file={}", config.display()))
        .args(["--nofork", "--print-address=1"])
        .stdout(Stdio::piped())
        .spawn()
        .ok()?;
    // On a thread: a bus that never prints its address must fail the test, not hang it.
    let stdout = child.stdout.take().unwrap();
    let (tx, rx) = std::sync::mpsc::channel();
    std::thread::spawn(move || {
        let mut address = String::new();
        let _ = BufReader::new(stdout).read_line(&mut address);
        let _ = tx.send(address);
    });
    let address = rx.recv_timeout(Duration::from_secs(10)).ok()?;
    Some((Reap(child), address.trim().to_owned()))
}

fn start_daemon(home: &Path, bus: &str) -> Reap {
    let runtime = home.join("runtime");
    std::fs::create_dir_all(&runtime).unwrap();
    std::fs::set_permissions(
        &runtime,
        std::os::unix::fs::PermissionsExt::from_mode(0o700),
    )
    .unwrap();
    let mut cmd = Command::new(env!("CARGO_BIN_EXE_recap"));
    cmd.arg("daemon").env_clear();
    // What Qt, its plugins and QML modules need to start (nix-shell spreads these over
    // several variables); nothing that names a session, display or compositor.
    const KEEP: [&str; 6] = [
        "PATH",
        "LANG",
        "LD_LIBRARY_PATH",
        "TESSDATA_PREFIX",
        "FONTCONFIG_FILE",
        "LOCALE_ARCHIVE",
    ];
    const QT_PREFIXES: [&str; 3] = ["QT_PLUGIN_PATH", "QML", "NIXPKGS_QT"];
    for (var, value) in std::env::vars_os() {
        let name = var.to_string_lossy();
        if KEEP.contains(&name.as_ref())
            || QT_PREFIXES.iter().any(|p| name.starts_with(p))
            || name == "QT_ADDITIONAL_PACKAGES_PREFIX_PATH"
        {
            cmd.env(&var, value);
        }
    }
    // Keep the desktop's own Qt plugins out: built against another Qt, the host's HEIF image
    // plugin crashed the daemon at quit now and then. The dev shell names Recap's own paths
    // apart (shell.nix), as the package's wrapper sets them; and nixpkgs' Qt also loads
    // plugins from `../lib/qt-6/plugins` beside every PATH entry, so on NixOS PATH keeps only
    // store paths (not /run/current-system/sw/bin or the profiles).
    if std::env::var_os("RECAP_OWN_QT_PLUGIN_PATH").is_some() {
        for var in ["QT_PLUGIN_PATH", "QML2_IMPORT_PATH"] {
            if let Some(own) = std::env::var_os(format!("RECAP_OWN_{var}")) {
                cmd.env(var, own);
            }
        }
        if let Some(path) = std::env::var_os("PATH") {
            let store = std::env::split_paths(&path).filter(|p| p.starts_with("/nix/store"));
            cmd.env("PATH", std::env::join_paths(store).unwrap());
        }
    }
    cmd.env("HOME", home)
        .env("XDG_CONFIG_HOME", home.join("config"))
        .env("XDG_DATA_HOME", home.join("data"))
        .env("XDG_CACHE_HOME", home.join("cache"))
        .env("XDG_STATE_HOME", home.join("state"))
        .env("XDG_RUNTIME_DIR", &runtime)
        .env("DBUS_SESSION_BUS_ADDRESS", bus)
        .env("QT_QPA_PLATFORM", "offscreen")
        .env("QT_QUICK_BACKEND", "software")
        .env("RECAP_BACKEND", "test")
        .env("RECAP_AUDIO", "silent")
        .env("RECAP_DEBUG", "1")
        .env("QT_FORCE_STDERR_LOGGING", "1")
        .stdin(Stdio::null());
    Reap(cmd.spawn().expect("start recap daemon"))
}

async fn next_registration(rx: &mut mpsc::UnboundedReceiver<String>) -> String {
    tokio::time::timeout(Duration::from_secs(30), rx.recv())
        .await
        .expect("the daemon registered its tray icon in time")
        .unwrap()
}

/// Login before the panel: the daemon is up first, and the icon appears by itself.
#[test]
fn tray_icon_appears_when_a_host_starts_later() {
    let dir = tempfile::tempdir().unwrap();
    let (_bus, address) = private_bus(dir.path()).expect("a private dbus-daemon started");
    let rt = tokio::runtime::Builder::new_multi_thread()
        .worker_threads(2)
        .enable_all()
        .build()
        .unwrap();
    rt.block_on(async {
        let conn = zbus::connection::Builder::address(address.as_str())
            .build()
            .await
            .unwrap();
        let mut daemon = start_daemon(&dir.path().join("home"), &address);
        let name = format!("org.kde.StatusNotifierItem-{}-1", daemon.0.id());
        let bus = zbus::fdo::DBusProxy::new(&conn).await.unwrap();
        let started = Instant::now();
        while !bus
            .name_has_owner(name.as_str().try_into().unwrap())
            .await
            .unwrap()
        {
            assert!(started.elapsed() < Duration::from_secs(30), "no item");
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
        // Let it find that there is no watcher.
        tokio::time::sleep(Duration::from_millis(500)).await;

        let (tx, mut rx) = mpsc::unbounded_channel();
        conn.object_server()
            .at(
                "/StatusNotifierWatcher",
                Watcher {
                    registered: tx,
                    refuses: false,
                },
            )
            .await
            .unwrap();
        conn.request_name(WATCHER).await.unwrap();
        assert_eq!(next_registration(&mut rx).await, name);
        assert!(daemon.0.try_wait().unwrap().is_none());
    });
}

/// A watcher that rejects the item does not end it: the next watcher gets it.
#[test]
fn tray_icon_appears_after_a_watcher_that_refused_it() {
    let dir = tempfile::tempdir().unwrap();
    let (_bus, address) = private_bus(dir.path()).expect("a private dbus-daemon started");
    let rt = tokio::runtime::Builder::new_multi_thread()
        .worker_threads(2)
        .enable_all()
        .build()
        .unwrap();
    rt.block_on(async {
        let (tx, mut rx) = mpsc::unbounded_channel();
        let watcher = Watcher {
            registered: tx,
            refuses: true,
        };
        let conn = zbus::connection::Builder::address(address.as_str())
            .name(WATCHER)
            .serve_at("/StatusNotifierWatcher", watcher)
            .build()
            .await
            .unwrap();
        let mut daemon = start_daemon(&dir.path().join("home"), &address);
        next_registration(&mut rx).await;

        conn.release_name(WATCHER).await.unwrap();
        conn.object_server()
            .interface::<_, Watcher>("/StatusNotifierWatcher")
            .await
            .unwrap()
            .get_mut()
            .await
            .refuses = false;
        conn.request_name(WATCHER).await.unwrap();
        let service = next_registration(&mut rx).await;
        assert!(
            service.starts_with("org.kde.StatusNotifierItem-"),
            "{service}"
        );
        assert!(daemon.0.try_wait().unwrap().is_none());
    });
}

#[test]
fn tray_icon_registers_serves_its_menu_and_quits() {
    let dir = tempfile::tempdir().unwrap();
    // The dev shell and the package's check phase both provide dbus-daemon.
    let (_bus, address) = private_bus(dir.path()).expect("a private dbus-daemon started");
    let rt = tokio::runtime::Builder::new_multi_thread()
        .worker_threads(2)
        .enable_all()
        .build()
        .unwrap();
    rt.block_on(async {
        let (tx, mut rx) = mpsc::unbounded_channel();
        let conn = zbus::connection::Builder::address(address.as_str())
            .name(WATCHER)
            .serve_at(
                "/StatusNotifierWatcher",
                Watcher {
                    registered: tx,
                    refuses: false,
                },
            )
            .build()
            .await
            .unwrap();

        let mut daemon = start_daemon(&dir.path().join("home"), &address);
        let service = next_registration(&mut rx).await;
        assert!(
            service.starts_with("org.kde.StatusNotifierItem-"),
            "{service}"
        );

        // The item.
        let item = zbus::Proxy::new(
            &conn,
            service.clone(),
            "/StatusNotifierItem",
            "org.kde.StatusNotifierItem",
        )
        .await
        .unwrap();
        assert_eq!(
            item.get_property::<String>("Status").await.unwrap(),
            "Active"
        );
        assert!(item.get_property::<bool>("ItemIsMenu").await.unwrap());
        assert_eq!(
            item.get_property::<OwnedObjectPath>("Menu")
                .await
                .unwrap()
                .as_str(),
            "/MenuBar"
        );
        let icons: Vec<(i32, i32, Vec<u8>)> = item.get_property("IconPixmap").await.unwrap();
        assert!(!icons.is_empty());
        assert!(
            icons
                .iter()
                .all(|(w, h, px)| px.len() == (w * h * 4) as usize)
        );
        // Left click belongs to the menu.
        assert!(item.call_method("Activate", &(0i32, 0i32)).await.is_err());

        // The menu.
        let menu = zbus::Proxy::new(&conn, service.clone(), "/MenuBar", "com.canonical.dbusmenu")
            .await
            .unwrap();
        let (_revision, (root, _props, children)): (u32, Layout) = menu
            .call("GetLayout", &(0i32, -1i32, Vec::<String>::new()))
            .await
            .unwrap();
        assert_eq!(root, 0);
        assert!(!children.is_empty());
        // The menu's contents are tested in tray/menu.rs; here, that it is served.
        let props: Vec<(i32, HashMap<String, OwnedVariant>)> = menu
            .call("GetGroupProperties", &(Vec::<i32>::new(), vec!["label"]))
            .await
            .unwrap();
        let quit = props
            .into_iter()
            .find_map(|(id, mut p)| {
                let label = String::try_from(p.remove("label")?).ok()?;
                (label == "Quit Recap").then_some(id)
            })
            .expect("a Quit Recap item");

        // A panel restart: the watcher goes away and comes back; the item registers again.
        while rx.try_recv().is_ok() {}
        conn.release_name(WATCHER).await.unwrap();
        conn.request_name(WATCHER).await.unwrap();
        assert_eq!(next_registration(&mut rx).await, service);

        // Quit Recap from the menu.
        menu.call_method("Event", &(quit, "clicked", Variant::from(0i32), 0u32))
            .await
            .unwrap();
        let started = Instant::now();
        loop {
            if let Some(status) = daemon.0.try_wait().unwrap() {
                assert!(status.success(), "daemon exited with {status}");
                break;
            }
            assert!(
                started.elapsed() < Duration::from_secs(15),
                "Quit Recap did not stop the daemon"
            );
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
    });

    // A dev build writes no autostart entry (the setting is on by default) or launcher.
    let home = dir.path().join("home");
    for written in ["config/autostart", "data/applications"] {
        assert!(!home.join(written).exists(), "{written} was written");
    }
}
