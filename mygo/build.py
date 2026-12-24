"""Build the Ratash desktop into target/mygo without installing it."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import plistlib
import shutil
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
OUT = ROOT / "target/mygo"
VERSION = (ROOT / "VERSION").read_text().strip()
TARGETS = ("darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64")


def runtime_id(mac=False):
    """Identify the system installation independently of the foreground version."""
    inputs = ["go.mod", "go.sum", "version.go", "install.sh", "internal", "cmd",
              "fixtures", "packaging", "skills/ratash", "scripts/package-desktop.sh",
              "scripts/build-mihomo.py", "scripts/package-windows.ps1", "scripts/package-macos.sh", "scripts/prepare-macos-assets.sh"]
    digest = hashlib.sha256(b"ratash runtime v1\0")
    if mac:
        # Only changes to the installed trust boundary require a new package.
        core = json.loads((ROOT / "packaging/macos/package-contract-v1.json").read_bytes())["mihomo_version"]
        fixtures = f"fixtures/mihomo/{core}"
        inputs = ["go.mod", "go.sum", "internal/service", "internal/config", "internal/state",
                  f"{fixtures}/assets.go", f"{fixtures}/config-policy.yaml", f"{fixtures}/geodata-manifest.json",
                  "packaging/macos/scripts", "packaging/macos/io.ratash.core-runtime.plist",
                  "scripts/package-macos.sh"]
        digest = hashlib.sha256(b"ratash macOS service v1\0")
    for name in inputs:
        root = ROOT / name
        paths = sorted(root.rglob("*"), key=lambda p: p.as_posix()) if root.is_dir() else [root]
        for path in paths:
            relative = path.relative_to(ROOT)
            if not path.is_file() or path.name.endswith("_test.go") or "testdata" in relative.parts:
                continue
            rel = relative.as_posix()
            # Manuals are generated from internal/cli and include the release version.
            if rel.startswith(("packaging/generated/man/", "packaging/release/")):
                continue
            data = path.read_bytes()
            if b"\0" not in data:
                data = data.replace(b"\r\n", b"\n")
            if mac:
                # A Core bump alone changes the fixture directory and version labels.
                # Keep the actual policy, Geo digests and installer logic in the hash.
                rel = rel.replace(fixtures, "fixtures/mihomo")
                data = data.replace(fixtures.encode(), b"fixtures/mihomo")
                if path.name in ("config-policy.yaml", "geodata-manifest.json", "package-macos.sh"):
                    data = data.replace(core.encode(), b"CORE_VERSION")
            digest.update(rel.encode() + b"\0" + hashlib.sha256(data).digest())
    return digest.hexdigest()


def mac_bundle(app, work):
    contents = app / "Contents"
    resources = contents / "Resources"
    resources.mkdir(parents=True, exist_ok=True)
    major, minor, patch = map(int, VERSION.split("."))
    info = dict(
        CFBundleIdentifier="io.ratash.desktop", CFBundleName="Ratash",
        CFBundleDisplayName="Ratash", CFBundleExecutable="Ratash",
        CFBundlePackageType="APPL", CFBundleShortVersionString=VERSION,
        CFBundleVersion=str(major * 1000000 + minor * 1000 + patch),
        CFBundleIconFile="AppIcon", LSMinimumSystemVersion="14.0",
        NSHighResolutionCapable=True, NSPrincipalClass="NSApplication",
        CFBundleDevelopmentRegion="en",
    )
    (contents / "Info.plist").write_bytes(plistlib.dumps(info))
    svg = work / "AppIcon.svg"
    svg.write_bytes(subprocess.check_output([sys.executable, "scripts/desktop-macos-icon.py"], cwd=ROOT))
    iconset = work / "AppIcon.iconset"
    iconset.mkdir()
    for n in (16, 32, 128, 256, 512):
        for scale in (1, 2):
            icon = iconset / f"icon_{n}x{n}{'@2x' if scale == 2 else ''}.png"
            subprocess.run(["sips", "-s", "format", "png", "-Z", str(n * scale),
                            svg, "--out", icon], check=True, stdout=subprocess.DEVNULL)
    subprocess.run(["iconutil", "-c", "icns", iconset, "-o", resources / "AppIcon.icns"], check=True)
    subprocess.run(["codesign", "--force", "--options", "runtime", "--sign", "-", app], check=True)
    subprocess.run(["codesign", "--verify", "--strict", "--deep", app], check=True)


def build(target, work):
    system, arch = target.split("/")
    name = "Ratash.exe" if system == "windows" else "Ratash"
    dest = OUT / target.replace("/", "-") / name
    app = work / "Ratash.app"
    if system == "darwin":
        dest = app / "Contents/MacOS/Ratash"
    dest.parent.mkdir(exist_ok=True, parents=True)
    key = (HERE / "internal/manifest/public.key").read_text().strip()
    feed = "https://github.com/zoubingwu/ratash/releases/latest/download/update-" + target.replace("/", "-") + ".json"
    flags = (f"-buildid= -X main.version={VERSION} -X main.runtimeID={runtime_id(system == 'darwin')} "
             f"-X github.com/egoist/mygo.packageUpdateKey={key} "
             f"-X github.com/egoist/mygo.packageUpdateFeed={feed}")
    if system == "windows":
        # MyGo adds the application icon, version and per-monitor DPI manifest.
        module = subprocess.check_output(
            ["go", "list", "-mod=readonly", "-m", "-f", "{{.Path}}/cmd/mygo@{{.Version}}",
             "github.com/egoist/mygo"], cwd=HERE, text=True).strip()
        env = dict(os.environ, GOWORK="off", CGO_ENABLED="0",
                   GOFLAGS="-buildvcs=false -tags=mygo_nowebview,netgo",
                   MYGO_LDFLAGS=flags)
        subprocess.run(["go", "run", module, "build", "-platform", target, "-version", VERSION,
                        "-skip-installer", "-o", work], cwd=HERE, env=env, check=True)
        (work / "windows-amd64" / name).replace(dest)
        print(dest, dest.stat().st_size, "bytes", flush=True)
        return
    flags = "-s -w " + flags
    flags += " -X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageIdentifier=io.ratash.desktop"
    env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0", GOWORK="off")
    if system == "darwin":
        env.update(CGO_ENABLED="1", MACOSX_DEPLOYMENT_TARGET="14.0")
        for option in ("CGO_CFLAGS", "CGO_LDFLAGS"):
            flags_for_mac = env.get(option, "-O2 -g")
            if "-mmacosx-version-min=14.0" not in flags_for_mac.split():
                env[option] = flags_for_mac + " -mmacosx-version-min=14.0"
    # Keep the UI renderer, system libraries and codecs fully optimized.
    # The macOS shell and its MyGo API wrappers are smaller out of line.
    shell_flags = ["-gcflags=-l", "-gcflags=github.com/egoist/mygo=-l"] if system == "darwin" else []
    subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false", *shell_flags,
                    "-tags=mygo_nowebview,mygo_noinspector,mygo_nodownload,netgo", "-ldflags", flags, "-o", dest, "."],
                   cwd=HERE, check=True, env=env)
    if system == "darwin":
        mac_bundle(app, work)
        target_app = OUT / app.name
        if target_app.exists():
            shutil.rmtree(target_app)
        app.replace(target_app)
        dest = target_app / dest.relative_to(app)
    print(dest, dest.stat().st_size, "bytes", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--runtime-id", action="store_true")
    parser.add_argument("target", nargs="*", help=", ".join(TARGETS))
    args = parser.parse_args()
    if args.runtime_id:
        print(runtime_id(args.target == ["darwin/arm64"]))
        sys.exit()
    OUT.mkdir(exist_ok=True, parents=True)
    for target in args.target or [subprocess.check_output(
            ["go", "env", "GOOS", "GOARCH"], text=True).strip().replace("\n", "/")]:
        if target not in TARGETS:
            parser.error(f"Unsupported desktop target {target}")
        with tempfile.TemporaryDirectory(dir=OUT) as staging:
            build(target, Path(staging))
