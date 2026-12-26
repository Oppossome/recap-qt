use super::*;

#[test]
fn values_by_path() {
    use serde_json::json;
    let s = Settings::default();
    let s = s.with_value("files.jpg_quality", json!(80)).unwrap();
    assert_eq!(s.files.jpg_quality, 80);
    let s = s
        .with_value("quick_access.auto_dismiss", json!("never"))
        .unwrap();
    assert_eq!(s.quick_access.auto_dismiss, AutoDismiss::Never);
    let s = s.with_value("annotation.tool", json!("pen")).unwrap();
    assert_eq!(s.annotation.tool, ToolKind::Pen);
    let s = s.with_value("shortcuts.record", json!("")).unwrap();
    assert_eq!(s.shortcuts.record, None, "an empty shortcut is unset");
    assert!(s.with_value("files.nope", json!(1)).is_err());
    assert!(s.with_value("files.jpg_quality", json!("high")).is_err());
}

#[test]
fn clashes_name_the_other_action() {
    use serde_json::json;
    let store = SettingsStore::in_memory();
    // Record takes History's keys: the store flags History (it comes later).
    let e = store
        .set("shortcuts.record", json!("Super+Shift+H"))
        .unwrap_err();
    assert_eq!(
        (e.field.as_str(), e.message.as_str()),
        ("shortcuts.record", "Used by Open history")
    );
    // History takes Record's: flagged on History itself.
    let e = store
        .set("shortcuts.history", json!("Super+Shift+R"))
        .unwrap_err();
    assert_eq!(e.message, "Used by Record");
    assert_eq!(*store.get(), Settings::default(), "nothing changed");
}

#[test]
fn json_round_trip_keeps_everything() {
    let s = Settings::default();
    let back: Settings = serde_json::from_str(&serde_json::to_string(&s).unwrap()).unwrap();
    assert_eq!(back, s);
}

/// Everything the UI offers is a value the store accepts.
#[test]
fn every_offered_choice_validates() {
    let all = choices();
    let defaults = serde_json::to_value(Settings::default()).unwrap();
    for (path, options) in all.as_object().unwrap() {
        let Some(list) = options.as_array() else {
            continue;
        };
        if defaults
            .pointer(&pointer(path))
            .is_none_or(|v| v.is_object())
        {
            continue; // palette, stroke_widths, shortcuts: lists, not one setting's values
        }
        for option in list {
            let mut tree = defaults.clone();
            *tree.pointer_mut(&pointer(path)).unwrap() = option["v"].clone();
            let s: Settings = serde_json::from_value(tree)
                .unwrap_or_else(|e| panic!("{path} = {}: {e}", option["v"]));
            assert!(
                s.validate().is_ok(),
                "{path} = {} is offered but rejected",
                option["v"]
            );
        }
    }
    let jpg = &all["files.jpg_quality"];
    assert_eq!(jpg["from"], *JPG_QUALITY.start());
    assert_eq!(jpg["to"], *JPG_QUALITY.end());
}

#[test]
fn values_outside_the_choices_are_rejected() {
    let mut s = Settings::default();
    s.quick_access.gif.fps = 30;
    assert_eq!(
        s.validate().unwrap_err().message,
        "GIF frame rate must be 10, 15 or 24"
    );
    let mut s = Settings::default();
    s.history.limit = 20;
    assert_eq!(
        s.validate().unwrap_err().message,
        "History limit must be 10, 25, 50, 100 or 250"
    );
}

#[test]
fn defaults_match_features() {
    let s = Settings::default();
    assert!(s.validate().is_ok());
    assert_eq!(s.shortcuts.capture_menu.as_deref(), Some("Print"));
    assert_eq!(s.annotation.colour, "#ff4d5e");
    assert_eq!(s.annotation.stroke.width(), 4);
    assert!(s.recording.system_audio && !s.recording.microphone);
    assert_eq!(
        s.quick_access.auto_dismiss.duration(),
        Some(Duration::from_secs(10))
    );
    assert_eq!(s.quick_access.gif.fps, 15);
    assert_eq!(s.files.jpg_quality, 92);
    assert_eq!(s.history.limit, 50);
}

#[test]
fn shortcut_rules() {
    assert_eq!(
        normalize_shortcut("Shift+Super+R").unwrap(),
        "Shift+Super+R"
    );
    assert_eq!(
        normalize_shortcut("Super+Shift+R").unwrap(),
        "Shift+Super+R"
    );
    assert_eq!(normalize_shortcut("Print").unwrap(), "Print");
    assert_eq!(normalize_shortcut("F11").unwrap(), "F11");
    // Windows keeps F12 alone for debuggers.
    assert_eq!(normalize_shortcut("F12").is_ok(), !cfg!(windows));
    assert_eq!(normalize_shortcut("Ctrl+F12").unwrap(), "Ctrl+F12");
    assert!(normalize_shortcut("F13").is_err());
    assert!(normalize_shortcut("R").is_err());
    assert!(normalize_shortcut("Ctrl+Shift").is_err());
    assert!(normalize_shortcut("Hyper+R").is_err());
}

#[test]
fn duplicate_shortcut_rejected() {
    let store = SettingsStore::in_memory();
    let err = store
        .update(|s| s.shortcuts.record = Some("Shift+Super+T".into()))
        .unwrap_err();
    assert_eq!(err.field, "shortcuts.grab_text");
    assert_eq!(err.message, "Used by Record");
    // Nothing changed.
    assert_eq!(
        store.get().shortcuts.record.as_deref(),
        Some("Super+Shift+R")
    );
}

#[test]
fn validation_rules() {
    let store = SettingsStore::in_memory();
    assert!(store.update(|s| s.files.jpg_quality = 49).is_err());
    assert!(
        store
            .update(|s| s.files.screenshot_pattern = "a/b".into())
            .is_err()
    );
    assert!(
        store
            .update(|s| s.files.recording_pattern = "".into())
            .is_err()
    );
    assert!(
        store
            .update(|s| s.text_colour.ocr_languages.clear())
            .is_err()
    );
    assert!(store.update(|s| s.history.limit = 7).is_err());
    assert!(
        store
            .update(|s| s.annotation.colour = "red".into())
            .is_err()
    );
    assert_eq!(store.update(|s| s.files.jpg_quality = 80), Ok(true));
    assert_eq!(store.update(|s| s.files.jpg_quality = 80), Ok(false));
}

#[test]
fn subscribers_see_changes() {
    let store = SettingsStore::in_memory();
    let mut rx = store.subscribe();
    store.update(|s| s.recording.microphone = true).unwrap();
    assert!(rx.has_changed().unwrap());
    assert!(rx.borrow_and_update().recording.microphone);
}

#[test]
fn reset_section_only() {
    let store = SettingsStore::in_memory();
    store
        .update(|s| {
            s.recording.microphone = true;
            s.general.toasts = false;
        })
        .unwrap();
    store.reset(Some(SettingsSection::Recording));
    assert!(!store.get().recording.microphone);
    assert!(!store.get().general.toasts);
    store.reset(None);
    assert_eq!(*store.get(), Settings::default());
}

#[test]
fn toml_round_trip() {
    let mut s = Settings::default();
    s.quick_access.auto_dismiss = AutoDismiss::Never;
    s.quick_access.gif.width = GifWidth::Full;
    s.shortcuts.history = None;
    let text = toml::to_string_pretty(&s).unwrap();
    assert!(text.contains("auto_dismiss = \"never\""));
    assert_eq!(toml::from_str::<Settings>(&text).unwrap(), s);
}

#[test]
fn partial_file_fills_defaults() {
    let s: Settings = toml::from_str("[general]\ntoasts = false\n").unwrap();
    assert!(!s.general.toasts);
    assert!(s.general.launch_at_login);
    assert!(s.general.tray_icon);
    assert_eq!(s.history.limit, 50);
}

#[test]
fn desktop_defaults_fill_missing_fields_and_reset() {
    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join("settings.toml");
    let no_quick_access = DesktopDefaults {
        quick_access: false,
        ..DesktopDefaults::default()
    };
    let open = || {
        SettingsStore::open_managed(
            &path,
            Managed::default(),
            no_quick_access,
            Duration::from_millis(20),
        )
        .0
    };

    // No file: the desktop's defaults.
    let store = open();
    assert!(!store.get().quick_access.show_after_capture);
    drop(store);

    // A file without the field takes the desktop's default; one with it keeps its own.
    std::fs::write(&path, "[quick_access]\ncorner = \"bottom_right\"\n").unwrap();
    let store = open();
    assert!(!store.get().quick_access.show_after_capture);
    assert_eq!(store.get().quick_access.corner, Corner::BottomRight);
    drop(store);
    std::fs::write(&path, "[quick_access]\nshow_after_capture = true\n").unwrap();
    let store = open();
    assert!(store.get().quick_access.show_after_capture);

    // Reset goes back to the desktop's default, not the generic one.
    store.reset(Some(SettingsSection::QuickAccess));
    assert!(!store.get().quick_access.show_after_capture);
    assert!(Settings::default().quick_access.show_after_capture);
}

#[test]
fn windows_shortcuts_are_valid_and_fill_missing_ones() {
    let windows = DesktopDefaults {
        windows_shortcuts: true,
        ..DesktopDefaults::default()
    };
    let s = windows.settings();
    assert_eq!(s.validate(), Ok(()));
    for a in ShortcutAction::ALL {
        if let Some(k) = s.shortcuts.get(a) {
            assert_eq!(
                normalize_shortcut(k).as_deref(),
                Ok(k),
                "{a:?} is canonical"
            );
            assert!(!k.contains("Super"), "{a:?}: Windows keeps Win keys");
        }
    }

    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join("settings.toml");
    std::fs::write(&path, "[shortcuts]\nhistory = \"Ctrl+Alt+H\"\n").unwrap();
    let (store, _) =
        SettingsStore::open_managed(&path, Managed::default(), windows, Duration::ZERO);
    let got = &store.get().shortcuts;
    assert_eq!(got.record.as_deref(), Some("Ctrl+Print"));
    assert_eq!(got.history.as_deref(), Some("Ctrl+Alt+H"));
    assert_eq!(got.pick_colour, None);
}

#[test]
fn open_missing_broken_and_persist() {
    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join("recap/settings.toml");

    let (store, outcome) = SettingsStore::open(&path, Duration::from_millis(20));
    assert_eq!(outcome, LoadOutcome::Missing);
    store.update(|s| s.files.jpg_quality = 77).unwrap();
    drop(store); // flushes
    let (store, outcome) = SettingsStore::open(&path, Duration::from_millis(20));
    assert_eq!(outcome, LoadOutcome::Loaded);
    assert_eq!(store.get().files.jpg_quality, 77);
    drop(store);

    std::fs::write(&path, "this is = = not toml").unwrap();
    let (store, outcome) = SettingsStore::open(&path, Duration::from_millis(20));
    assert!(matches!(outcome, LoadOutcome::Broken { .. }));
    assert_eq!(*store.get(), Settings::default());
    assert!(path.with_extension("toml.bak").exists());

    std::fs::write(&path, "[files]\njpg_quality = 3\n").unwrap();
    let (_, outcome) = SettingsStore::open(&path, Duration::from_millis(20));
    assert!(matches!(outcome, LoadOutcome::Broken { reason, .. } if reason.contains("JPG")));
}

#[test]
fn broken_file_that_cannot_be_copied_is_left_alone() {
    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join("settings.toml");
    std::fs::write(&path, "this is = = not toml").unwrap();
    // A folder where the backup goes: the copy fails.
    std::fs::create_dir(path.with_extension("toml.bak")).unwrap();
    let (store, outcome) = SettingsStore::open(&path, Duration::ZERO);
    assert!(matches!(outcome, LoadOutcome::Broken { backup: None, .. }));
    assert!(store.update(|s| s.files.jpg_quality = 77).unwrap());
    assert_eq!(store.get().files.jpg_quality, 77, "works in memory");
    store.flush().unwrap();
    drop(store);
    assert_eq!(
        std::fs::read_to_string(&path).unwrap(),
        "this is = = not toml",
        "not overwritten"
    );
}

#[test]
fn writes_once_changes_settle() {
    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join("settings.toml");
    let (store, _) = SettingsStore::open(&path, Duration::from_secs(1));
    // A burst of changes inside the debounce is written once, with the last value.
    for q in 70..75 {
        store.update(|s| s.files.jpg_quality = q).unwrap();
        std::thread::sleep(Duration::from_millis(10));
    }
    assert!(!path.exists(), "still inside the debounce");
    let deadline = std::time::Instant::now() + Duration::from_secs(3);
    while !path.exists() && std::time::Instant::now() < deadline {
        std::thread::sleep(Duration::from_millis(10));
    }
    let text = std::fs::read_to_string(&path).unwrap();
    assert!(text.contains("jpg_quality = 74"), "{text}");
}

#[test]
fn flush_writes_only_changes() {
    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join("settings.toml");
    // Long debounce: only `flush` can write.
    let (store, _) = SettingsStore::open(&path, Duration::from_secs(60));
    store.flush().unwrap();
    assert!(!path.exists(), "nothing changed, nothing written");
    store.update(|s| s.general.toasts = false).unwrap();
    store.flush().unwrap();
    assert!(
        std::fs::read_to_string(&path)
            .unwrap()
            .contains("toasts = false")
    );
    std::fs::write(&path, "version = 1\n").unwrap();
    store.flush().unwrap();
    assert_eq!(
        std::fs::read_to_string(&path).unwrap(),
        "version = 1\n",
        "already saved"
    );
}

#[test]
fn debounced_write_happens() {
    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join("settings.toml");
    let (store, _) = SettingsStore::open(&path, Duration::from_millis(30));
    store.update(|s| s.general.toasts = false).unwrap();
    let deadline = std::time::Instant::now() + Duration::from_secs(3);
    while !path.exists() && std::time::Instant::now() < deadline {
        std::thread::sleep(Duration::from_millis(10));
    }
    let text = std::fs::read_to_string(&path).unwrap();
    assert!(text.contains("toasts = false"));
}

#[test]
fn managed_parses_and_checks() {
    let m = Managed::from_toml(
        "version = 1\n[files]\njpg_quality = 80\n[quick_access.gif]\nfps = 10\n\
         [text_colour]\nocr_languages = [\"eng\", \"deu\"]\n",
    )
    .unwrap();
    assert_eq!(
        m.keys().collect::<Vec<_>>(),
        [
            "files.jpg_quality",
            "quick_access.gif.fps",
            "text_colour.ocr_languages"
        ],
        "leaves only, arrays are values, version is not managed"
    );
    let s = m.apply(&Settings::default());
    assert_eq!(s.files.jpg_quality, 80);
    assert_eq!(s.quick_access.gif.fps, 10);
    assert_eq!(s.text_colour.ocr_languages, ["eng", "deu"]);

    let err = |t: &str| Managed::from_toml(t).unwrap_err();
    assert!(err("[files]\njpg_qualty = 80\n").contains("files.jpg_qualty: not a Recap setting"));
    assert!(err("files = 3\n").contains("files: not a Recap setting"));
    assert!(err("[files]\njpg_quality = \"high\"\n").contains("managed settings"));
    assert!(err("[files]\njpg_quality = 3\n").contains("JPG quality"));
    assert!(!err("[files\n").is_empty());
}

#[test]
fn readme_nix_example_is_valid() {
    // README › Installing › Settings from Nix. Not in the package's build sandbox,
    // which leaves docs out; CI's test job runs this on the full checkout.
    let path = concat!(env!("CARGO_MANIFEST_DIR"), "/../../README.md");
    let Ok(readme) = std::fs::read_to_string(path) else {
        eprintln!("skipped: no README.md next to the crates");
        return;
    };
    // The `settings = { … };` block: `a.b = v;` lines are TOML dotted keys once the
    // `;` goes and Nix lists get commas.
    let block = readme
        .split("  settings = {\n")
        .nth(1)
        .and_then(|rest| rest.split("  };").next())
        .expect("README has a programs.recap.settings example");
    let toml: String = block
        .lines()
        .map(|l| l.trim().trim_end_matches(';').replace("\" \"", "\", \"") + "\n")
        .collect();
    let m = Managed::from_toml(&toml).unwrap_or_else(|e| panic!("{e}\n{toml}"));
    assert_eq!(
        m.keys().count(),
        block.lines().filter(|l| l.contains('=')).count()
    );
    assert!(Managed::from_toml("[recording]\nfps = 45\n").is_err());
}

#[test]
fn managed_covers_settings_and_sections() {
    let m = Managed::from_toml("[quick_access.gif]\nfps = 10\n").unwrap();
    assert!(m.covers("quick_access.gif.fps"));
    assert!(m.covers("quick_access.gif"));
    assert!(m.covers("quick_access"));
    assert!(!m.covers("quick_access.gif.width"));
    assert!(!m.covers("quick_access.g"), "whole path segments only");
    assert!(!Managed::default().covers("files"));
}

#[test]
fn managed_shortcut_takes_its_keys() {
    // capture_menu is Print by default; a managed Screenshot on Print takes it.
    let m = Managed::from_toml("[shortcuts]\nscreenshot = \"Print\"\n").unwrap();
    let s = m.apply(&Settings::default());
    assert_eq!(s.shortcuts.screenshot.as_deref(), Some("Print"));
    assert_eq!(s.shortcuts.capture_menu, None);
    assert!(s.validate().is_ok());
}

#[test]
fn later_managed_files_win() {
    let dir = tempfile::tempdir().unwrap();
    let system = dir.path().join("system.toml");
    let user = dir.path().join("user.toml");
    std::fs::write(
        &system,
        "[files]\njpg_quality = 60\neditor_format = \"jpg\"\n",
    )
    .unwrap();
    std::fs::write(&user, "[files]\njpg_quality = 90\n").unwrap();
    let missing = dir.path().join("missing.toml");
    let m = Managed::load(&[system.clone(), missing, user]).unwrap();
    let s = m.apply(&Settings::default());
    assert_eq!(s.files.jpg_quality, 90);
    assert_eq!(s.files.editor_format, ImageFormat::Jpg);

    std::fs::write(&system, "[files]\nnope = 1\n").unwrap();
    let e = Managed::load(&[system]).unwrap_err();
    assert!(e.contains("system.toml") && e.contains("files.nope"), "{e}");
}

#[test]
fn managed_values_win_but_are_not_saved() {
    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join("settings.toml");
    std::fs::write(&path, "[files]\njpg_quality = 77\n").unwrap();
    let m = Managed::from_toml("[files]\njpg_quality = 60\n[shortcuts]\nscreenshot = \"Print\"\n")
        .unwrap();
    let (store, outcome) = SettingsStore::open_managed(
        &path,
        m.clone(),
        DesktopDefaults::default(),
        Duration::from_secs(60),
    );
    assert_eq!(outcome, LoadOutcome::Loaded);
    assert_eq!(store.get().files.jpg_quality, 60);
    assert!(store.managed().covers("files.jpg_quality"));
    let e = store
        .set("files.jpg_quality", serde_json::json!(99))
        .unwrap_err();
    assert_eq!(e.message, MANAGED_MESSAGE);

    // The user cannot change a managed value; other changes go through.
    store
        .update(|s| {
            s.files.jpg_quality = 99;
            s.general.toasts = false;
            // Free in effect (Screenshot is on Print), but the user's own Screenshot
            // keys on disk: that one is cleared when written.
            s.shortcuts.capture_menu = Some("Shift+Print".into());
        })
        .unwrap();
    assert_eq!(store.get().files.jpg_quality, 60);
    assert!(!store.get().general.toasts);
    store.flush().unwrap();

    let on_disk: Settings = toml::from_str(&std::fs::read_to_string(&path).unwrap()).unwrap();
    assert_eq!(
        on_disk.files.jpg_quality, 77,
        "the user's own value stays on disk"
    );
    assert!(!on_disk.general.toasts);
    assert_eq!(
        on_disk.shortcuts.capture_menu.as_deref(),
        Some("Shift+Print")
    );
    assert_eq!(
        on_disk.shortcuts.screenshot, None,
        "the clashing user shortcut is cleared"
    );
    assert!(on_disk.validate().is_ok());

    // Reset keeps managed values in effect and resets the user's own.
    store.reset(Some(SettingsSection::Files));
    assert_eq!(store.get().files.jpg_quality, 60);
    store.update(|s| s.general.toasts = true).unwrap();
    store.flush().unwrap();
    let on_disk: Settings = toml::from_str(&std::fs::read_to_string(&path).unwrap()).unwrap();
    assert_eq!(on_disk.files.jpg_quality, Files::default().jpg_quality);
    drop(store);

    // Without the managed layer the user's settings come back.
    let (store, _) = SettingsStore::open(&path, Duration::from_secs(60));
    assert_eq!(store.get().files.jpg_quality, Files::default().jpg_quality);
    assert!(!store.managed().covers("files"));
}
