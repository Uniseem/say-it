"""Install the pinned Codex executable and notices without npm or a user login."""
from pathlib import Path
import base64
import hashlib
import os
import platform
import shutil
import subprocess
import sys
import tarfile

VERSION = "0.180.0"
PACKAGES = {
    ("Darwin", "arm64"): ("darwin-arm64", "aarch64-apple-darwin", "19IG8fNGmwNPqdkP9EusfDJKCP1iexr+WqpgUMSBD5fSstK25p4G+g4w43G1Mlu286PI+nFEDWyA1bjVSTxAJA=="),
    ("Darwin", "x86_64"): ("darwin-x64", "x86_64-apple-darwin", "ActayWiZ1sOVQCZkZEMFzRB5eEYi8Baiesav+QLZSkwjH8ZTPMRVVM/9mRkHRXv0LYdsjYrEr8okKSPNiqmHCA=="),
    ("Windows", "amd64"): ("win32-x64", "x86_64-pc-windows-msvc", "d2lvL89PG2IqUOoF66EeGOUP9swhXcXDrjcEUqf0oEwa6jUWbGGpi6pnZWugr4UsqsHNcPgMlA5JnHINRH6g0Q=="),
    ("Linux", "x86_64"): ("linux-x64", "x86_64-unknown-linux-musl", "J4NDVus5omTCK+onN+a8KFUcXmP2ddc3FB/FPikrGQfIU5eJyMZ/5gu5bvp49+9pbbvx2YwO6VDMqmT+arcyQg=="),
}
system = platform.system()
target, triple, integrity = PACKAGES[system, platform.machine().lower()]
directory = Path(sys.argv[1])
notices = Path(sys.argv[2]) if len(sys.argv) > 2 else directory
directory.mkdir(parents=True, exist_ok=True)
notices.mkdir(parents=True, exist_ok=True)
archive = Path(".runtime/codex") / f"codex-{VERSION}-{target}.tgz"
archive.parent.mkdir(parents=True, exist_ok=True)
if not archive.exists():
    url = f"https://registry.npmjs.org/@openai/codex/-/{archive.name}"
    tmp = archive.with_suffix(".part")
    subprocess.run(["curl", "--retry", "3", "-fsSL", url, "-o", str(tmp)], check=True)
    os.replace(tmp, archive)
digest = hashlib.sha512()
with archive.open("rb") as f:
    for block in iter(lambda: f.read(1024 * 1024), b""):
        digest.update(block)
if digest.digest() != base64.b64decode(integrity):
    raise SystemExit("Unexpected Codex archive digest")
name = "codex.exe" if system == "Windows" else "codex"
binary = directory / name
with tarfile.open(archive) as tar:
    with tar.extractfile(f"package/vendor/{triple}/bin/{name}") as src, binary.open("wb") as dst:
        shutil.copyfileobj(src, dst)
binary.chmod(0o755)
for doc in ["LICENSE", "NOTICE"]:
    shutil.copyfile(Path(__file__).with_name(doc), notices / f"Codex-{doc}.txt")
version = subprocess.check_output([str(binary.resolve()), "--version"], text=True).strip()
if version != f"codex-cli {VERSION}":
    raise SystemExit("Unexpected Codex version")
print(version)
