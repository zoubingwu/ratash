"""Print the NSH build number and the compatibility ID shared by all desktop targets."""
import hashlib
import json
from pathlib import Path
import re
import subprocess


def metadata():
    version = re.search(r'^version = "([^"]+)"', Path("Cargo.toml").read_text(), re.M)[1]
    major, minor, patch = map(int, version.split("."))
    if not (0 <= major < 4000 and 0 <= minor < 1000 and 0 <= patch < 1000):
        raise ValueError("Version is outside the desktop build number range")
    build = major * 1_000_000 + minor * 1000 + patch
    # Ignore only Ratash's release number and OTA-deliverable UI files.
    paths = subprocess.check_output([
        "git", "ls-files", "-z", "--", "Cargo.toml", "Cargo.lock", "build.rs", ".cargo",
        "src", "platform", "fixtures/mihomo", "gui/ext", "gui/nsh.json", "gui/nsh.lock",
        "gui/assets/ratash.svg", "packaging/linux", "packaging/windows", "packaging/macos",
        "scripts/desktop-*", "scripts/package-*", "scripts/prepare-macos-assets.sh",
        "scripts/sign-release-macos.sh",
    ]).decode().split("\0")
    digest = hashlib.sha256()
    for name in filter(None, paths):
        data = Path(name).read_bytes().replace(b"\r\n", b"\n")
        if name in ("Cargo.toml", "Cargo.lock", "gui/ext/ratash-native/Cargo.lock"):
            data = data.replace(f'name = "ratash"\nversion = "{version}"'.encode(), b'name = "ratash"', 1)
        if name == "gui/nsh.json":
            config = json.loads(data)
            config.pop("version")
            data = json.dumps(config, sort_keys=True).encode()
        digest.update(name.encode() + b"\0" + hashlib.sha256(data).digest())
    return build, digest.hexdigest()


if __name__ == "__main__":
    print(*metadata())
