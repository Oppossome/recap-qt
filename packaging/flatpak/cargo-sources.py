#!/usr/bin/env python3
"""Write cargo-sources.json for the Flatpak build from Cargo.lock.

Flatpak builds have no network, so every crate is a flatpak-builder source: the .crate
archive from crates.io (pinned by the checksum in Cargo.lock), unpacked into cargo/vendor,
plus the .cargo-checksum.json cargo wants next to a vendored crate. A cargo config then
points crates.io at that directory.

    python3 packaging/flatpak/cargo-sources.py            # rewrite the file
    python3 packaging/flatpak/cargo-sources.py --check    # CI: fail if it is out of date

Only crates.io packages are supported: Recap has no git dependencies.
"""

import json
import sys
import tomllib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
LOCK = ROOT / "Cargo.lock"
OUT = Path(__file__).resolve().parent / "cargo-sources.json"
CRATES_IO = "registry+https://github.com/rust-lang/crates.io-index"

CARGO_CONFIG = """[source.vendored-sources]
directory = "cargo/vendor"

[source.crates-io]
replace-with = "vendored-sources"
"""


def sources(lock: dict) -> list[dict]:
    out = []
    for pkg in sorted(lock["package"], key=lambda p: (p["name"], p["version"])):
        source = pkg.get("source")
        if source is None:
            continue  # a workspace member
        if source != CRATES_IO:
            sys.exit(f"cargo-sources.py: {pkg['name']} comes from {source}; only crates.io is supported")
        name, version, checksum = pkg["name"], pkg["version"], pkg["checksum"]
        dest = f"cargo/vendor/{name}-{version}"
        out.append(
            {
                "type": "archive",
                "archive-type": "tar-gzip",
                "url": f"https://static.crates.io/crates/{name}/{name}-{version}.crate",
                "sha256": checksum,
                "dest": dest,
            }
        )
        out.append(
            {
                "type": "inline",
                "contents": json.dumps({"package": checksum, "files": {}}),
                "dest": dest,
                "dest-filename": ".cargo-checksum.json",
            }
        )
    out.append(
        {
            "type": "inline",
            "contents": CARGO_CONFIG,
            "dest": "cargo",
            "dest-filename": "config.toml",
        }
    )
    return out


def main() -> None:
    with LOCK.open("rb") as f:
        text = json.dumps(sources(tomllib.load(f)), indent=2) + "\n"
    if "--check" in sys.argv[1:]:
        if not OUT.exists() or OUT.read_text() != text:
            sys.exit(
                "cargo-sources.json is out of date with Cargo.lock: "
                "run python3 packaging/flatpak/cargo-sources.py"
            )
        return
    OUT.write_text(text)


if __name__ == "__main__":
    main()
