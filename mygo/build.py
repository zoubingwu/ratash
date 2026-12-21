"""Build the independent MyGo desktop into target/mygo without installing it."""
import argparse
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
VERSION = json.loads((ROOT / "gui/nsh.json").read_text())["version"]
TARGETS = ("darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64")


def mac_bundle(app, work):
    contents = app / "Contents"
    resources = contents / "Resources"
    resources.mkdir(parents=True, exist_ok=True)
    major, minor, patch = map(int, VERSION.split("."))
    info = dict(
        CFBundleIdentifier="io.ratash.desktop.mygo", CFBundleName="Ratash",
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
    app = OUT / "Ratash.app"
    if system == "darwin":
        dest = app / "Contents/MacOS/Ratash"
    dest.parent.mkdir(exist_ok=True, parents=True)
    # Stage a small module so go:embed can use the original artwork and update
    # helper without writing generated sources or assets into either client.
    for src in [HERE / "go.mod", HERE / "go.sum", *HERE.glob("*.go")]:
        if not src.name.endswith("_test.go"):
            shutil.copyfile(src, work / src.name)
    if system == "darwin":
        for src in HERE.glob("*_darwin.[hm]"):
            shutil.copyfile(src, work / src.name)
    shutil.copytree(ROOT / "gui/assets", work / "assets")
    helper = "ext/ratash-native/src/update." + ("ps1" if system == "windows" else "sh")
    (work / helper).parent.mkdir(parents=True)
    shutil.copyfile(ROOT / "gui" / helper, work / helper)
    (work / "resources.go").write_text(
        'package main\nimport "embed"\n//go:embed assets ' + helper + '\nvar resources embed.FS\n'
    )
    flags = f"-s -w -buildid= -X main.version={VERSION}"
    flags += " -X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageIdentifier=io.ratash.desktop.mygo"
    if system == "windows":
        flags += " -H=windowsgui"
    env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0", GOWORK="off")
    if system == "darwin":
        env.update(CGO_ENABLED="1", MACOSX_DEPLOYMENT_TARGET="14.0")
        for option in ("CGO_CFLAGS", "CGO_LDFLAGS"):
            env[option] = env.get(option, "-O2 -g") + " -mmacosx-version-min=14.0"
    # Keep the UI renderer, system libraries and codecs fully optimized.
    # The macOS shell and its MyGo API wrappers are smaller out of line.
    shell_flags = ["-gcflags=-l", "-gcflags=github.com/egoist/mygo=-l"] if system == "darwin" else []
    subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false", *shell_flags,
                    "-tags=mygo_nowebview,mygo_noinspector,mygo_nodownload,netgo", "-ldflags", flags, "-o", dest, "."],
                   cwd=work, check=True, env=env)
    if system == "darwin":
        mac_bundle(app, work)
    print(dest, dest.stat().st_size, "bytes", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", nargs="*", help=", ".join(TARGETS))
    OUT.mkdir(exist_ok=True, parents=True)
    for target in parser.parse_args().target or [subprocess.check_output(
            ["go", "env", "GOOS", "GOARCH"], text=True).strip().replace("\n", "/")]:
        if target not in TARGETS:
            parser.error(f"Unsupported desktop target {target}")
        with tempfile.TemporaryDirectory(dir=OUT) as staging:
            build(target, Path(staging))
