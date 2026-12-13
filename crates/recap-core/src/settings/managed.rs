//! Managed settings: values an administrator fixes in a system file (FEATURES › 07).

use super::*;

/// Settings fixed by the system configuration, e.g. a NixOS or Home Manager module
/// (architecture §04 › Settings store › Managed settings). Read from `recap/managed.toml` in
/// `$XDG_CONFIG_DIRS` and then `$XDG_CONFIG_HOME` ([`naming::managed_settings_files`]), later
/// files winning, and keyed like `settings.toml`. Its values beat the user's, the Settings
/// window cannot change them, and they are never written to `settings.toml`.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct Managed {
    /// Dotted path (`files.jpg_quality`) → value, as JSON like the Settings bridge uses.
    values: Vec<(String, serde_json::Value)>,
}

impl Managed {
    /// Parse and check managed TOML: every key must be a known setting, and the values must
    /// be valid on their own. Errors name the first problem.
    pub fn from_toml(text: &str) -> Result<Self, String> {
        let table: toml::Table = toml::from_str(text).map_err(|e| e.message().to_owned())?;
        Self::from_table(table)
    }

    fn from_table(table: toml::Table) -> Result<Self, String> {
        let known = serde_json::to_value(Settings::default()).map_err(|e| e.to_string())?;
        let mut values = Vec::new();
        collect_leaves(String::new(), toml::Value::Table(table), &mut values);
        values.retain(|(path, _)| path != "version");
        for (path, _) in &values {
            match known.pointer(&pointer(path)) {
                Some(v) if !v.is_object() => {}
                _ => return Err(format!("{path}: not a Recap setting")),
            }
        }
        values.sort_by(|a, b| a.0.cmp(&b.0));
        let managed = Self { values };
        let on_defaults = managed.put(&Settings::default())?;
        on_defaults.validate().map_err(|e| e.to_string())?;
        Ok(managed)
    }

    /// Read `files` in order (missing ones are skipped), later ones winning key by key.
    /// On a problem nothing is managed and the error names the file.
    pub fn load(files: &[PathBuf]) -> Result<Self, String> {
        let mut merged = toml::Table::new();
        for file in files {
            let text = match std::fs::read_to_string(file) {
                Ok(t) => t,
                Err(e) if e.kind() == std::io::ErrorKind::NotFound => continue,
                Err(e) => return Err(format!("{}: {e}", file.display())),
            };
            let table: toml::Table = toml::from_str(&text)
                .map_err(|e| format!("{}: {}", file.display(), e.message()))?;
            merge_tables(&mut merged, table);
            Self::from_table(merged.clone()).map_err(|e| format!("{}: {e}", file.display()))?;
        }
        Self::from_table(merged)
    }

    pub fn is_empty(&self) -> bool {
        self.values.is_empty()
    }

    /// Dotted paths of every managed setting, sorted.
    pub fn keys(&self) -> impl Iterator<Item = &str> {
        self.values.iter().map(|(p, _)| p.as_str())
    }

    /// Whether changing `path` (a setting, or a whole section) would touch a managed value.
    pub fn covers(&self, path: &str) -> bool {
        let path = path.trim_end_matches('.');
        self.keys().any(|k| {
            k == path
                || k.strip_prefix(path).is_some_and(|r| r.starts_with('.'))
                || path.strip_prefix(k).is_some_and(|r| r.starts_with('.'))
        })
    }

    /// `settings` with the managed values put in. A user shortcut on the same keys as a
    /// managed one is cleared: the managed one has them.
    ///
    /// Cannot fail: [`from_table`](Self::from_table) only accepts values that fit their
    /// setting, and every setting has the same type in any `Settings`.
    pub fn apply(&self, settings: &Settings) -> Settings {
        self.put(settings)
            .expect("managed values were checked on load")
    }

    fn put(&self, settings: &Settings) -> Result<Settings, String> {
        let mut out = self.with_values(settings, |path| self.value(path).cloned())?;
        drop_clashing_shortcuts(&mut out, |a| self.covers(&shortcut_path(a)));
        Ok(out)
    }

    /// What goes on disk: `effective` with every managed value replaced by the user's own
    /// (`user`), so `settings.toml` never holds managed values. A restored user shortcut on
    /// keys the user has since given to another action is cleared.
    pub(super) fn restore(&self, effective: &Settings, user: &Settings) -> Settings {
        let user = serde_json::to_value(user).expect("settings serialize");
        let mut out = self
            .with_values(effective, |path| user.pointer(&pointer(path)).cloned())
            .expect("values taken from a valid Settings fit it");
        drop_clashing_shortcuts(&mut out, |a| !self.covers(&shortcut_path(a)));
        out
    }

    fn value(&self, path: &str) -> Option<&serde_json::Value> {
        self.values.iter().find(|(p, _)| p == path).map(|(_, v)| v)
    }

    /// `settings` with each managed setting set to `value(path)` (left alone for `None`).
    fn with_values(
        &self,
        settings: &Settings,
        value: impl Fn(&str) -> Option<serde_json::Value>,
    ) -> Result<Settings, String> {
        if self.is_empty() {
            return Ok(settings.clone());
        }
        let mut tree = serde_json::to_value(settings).map_err(|e| e.to_string())?;
        for (path, _) in &self.values {
            if let (Some(slot), Some(v)) = (tree.pointer_mut(&pointer(path)), value(path)) {
                *slot = v;
            }
        }
        serde_json::from_value(tree).map_err(|e| format!("managed settings: {e}"))
    }
}

pub(super) fn pointer(path: &str) -> String {
    format!("/{}", path.replace('.', "/"))
}

/// `shortcuts.grab_text`: the field in [`Shortcuts`], as serde names it.
pub(super) fn shortcut_path(action: ShortcutAction) -> String {
    match serde_json::to_value(action) {
        Ok(serde_json::Value::String(key)) => format!("shortcuts.{key}"),
        _ => unreachable!("actions serialize as strings"),
    }
}

/// Flatten a TOML tree into dotted leaf paths. Arrays are values, not tables.
fn collect_leaves(prefix: String, value: toml::Value, out: &mut Vec<(String, serde_json::Value)>) {
    match value {
        toml::Value::Table(t) => {
            for (k, v) in t {
                let path = if prefix.is_empty() {
                    k
                } else {
                    format!("{prefix}.{k}")
                };
                collect_leaves(path, v, out);
            }
        }
        v => {
            let json = serde_json::to_value(&v).unwrap_or(serde_json::Value::Null);
            out.push((prefix, json));
        }
    }
}

/// `over` into `base`, key by key: tables merge, anything else is replaced.
pub(super) fn merge_tables(base: &mut toml::Table, over: toml::Table) {
    for (k, v) in over {
        match (base.get_mut(&k), v) {
            (Some(toml::Value::Table(b)), toml::Value::Table(o)) => merge_tables(b, o),
            (_, v) => {
                base.insert(k, v);
            }
        }
    }
}

/// Clear every shortcut not `kept` that uses the same keys as a `kept` one.
fn drop_clashing_shortcuts(s: &mut Settings, kept: impl Fn(ShortcutAction) -> bool) {
    let norm = |s: &Settings, a| s.shortcuts.get(a).and_then(|k| normalize_shortcut(k).ok());
    let taken: Vec<String> = ShortcutAction::ALL
        .into_iter()
        .filter(|a| kept(*a))
        .filter_map(|a| norm(s, a))
        .collect();
    for a in ShortcutAction::ALL {
        if !kept(a) && norm(s, a).is_some_and(|k| taken.contains(&k)) {
            s.shortcuts.set(a, None);
        }
    }
}
