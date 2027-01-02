"""Prepare the pinned TinyASR library and language packs for a native build."""
import concurrent.futures
import gzip
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time
import urllib.request

ROOT = Path(__file__).resolve().parents[2]
SRC = ROOT / ".runtime/tinyasr"
OUT = ROOT / ".runtime/models"
COMMIT = "82df8aaa266baacd80f54f80459028dd24e55b31"


def matches(data, expected):
    return hashlib.sha1(b"blob %d\0" % len(data) + data).hexdigest() == expected


def fetch(entry):
    name, expected = entry
    target = SRC / name
    if not target.exists() or not matches(target.read_bytes(), expected):
        url = "https://raw.githubusercontent.com/dkaraush/tinyasr/" + COMMIT + "/" + name
        for attempt in range(3):
            try:
                with urllib.request.urlopen(url, timeout=120) as response:
                    data = response.read()
                if not matches(data, expected):
                    raise ValueError("Unexpected Git object for " + name)
                break
            except OSError:
                if attempt == 2:
                    raise
                time.sleep(2 ** attempt)
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(data)
    if target.suffix == ".gz":
        with gzip.open(target, "rb") as inp, (OUT / target.stem).open("wb") as out:
            shutil.copyfileobj(inp, out)


def build():
    OUT.mkdir(parents=True, exist_ok=True)
    objects = json.loads(Path(__file__).with_name("objects.json").read_text())
    with concurrent.futures.ThreadPoolExecutor(5) as pool:
        list(pool.map(fetch, objects.items()))
    manifest = SRC / "Cargo.toml"
    original = manifest.read_bytes()
    try:
        manifest.write_bytes(original.replace(b'["rlib", "staticlib"]', b'["cdylib"]', 1))
        subprocess.run(["cargo", "build", "--release", "--features", "c-api"],
                       cwd=SRC, check=True, env={**os.environ, "CARGO_TARGET_DIR": str(SRC / "target")})
    finally:
        manifest.write_bytes(original)
    library = {"darwin": "libtinyasr.dylib", "win32": "tinyasr.dll"}[sys.platform]
    shutil.copyfile(SRC / "target/release" / library, OUT / library)
    shutil.copyfile(SRC / "LICENSE", OUT / "TinyASR-LICENSE.txt")


if __name__ == "__main__":
    build()
