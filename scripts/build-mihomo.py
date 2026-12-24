"""Build the pinned Core or export its corresponding source, including dependency updates."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
CONTRACT = json.loads((ROOT / "packaging/macos/package-contract-v1.json").read_bytes())
VERSION = CONTRACT["mihomo_version"]
SOURCE = "https://codeload.github.com/MetaCubeX/mihomo/tar.gz/refs/tags/" + VERSION
DIGESTS = {
    "darwin/arm64": CONTRACT["targets"]["aarch64-apple-darwin"]["sha256"],
    "linux/amd64": "3cc2fb01dc4602ccf47411de2b2de4698bf342fad635c78d6c780081f1a1994e",
    "linux/arm64": "7c798ae8ba87d2e96e3189a96ad13514535c05f1b00f6eaa3bc093da5401392f",
    "windows/amd64": "231b9d6260baea5b08fbd9342a15fca1b5626dac6377552b5ef9fbff5988e598",
}


def verify(path, expected):
    if hashlib.sha256(path.read_bytes()).hexdigest() != expected:
        raise SystemExit(f"Unexpected SHA-256 for {path.name}")


def build(work, target, output):
    archive = work / "source.tar.gz"
    subprocess.run(["curl", "-q", "-fsSL", "--retry", "3", "--proto", "=https",
                    SOURCE, "-o", archive], check=True)
    verify(archive, "e12ba99db5c0d551c32d1701e86e06827942c2e87e675570cdcffacc08fa5647")
    with tarfile.open(archive) as tar:
        tar.extractall(work, filter="data")
    src = work / ("mihomo-" + VERSION[1:])
    env = dict(os.environ, GOWORK="off", GOTOOLCHAIN="go1.27.5", GOFLAGS="", CGO_ENABLED="0")
    sums = (ROOT / "fixtures/mihomo" / VERSION / "security.sum").read_text().splitlines()
    requirements = []
    for line in sums:
        module, version, _ = line.split()
        if not version.endswith("/go.mod"):
            requirements.append(f"-require={module}@{version}")
    subprocess.run(["go", "mod", "edit", "-go=1.26.0", *requirements], cwd=src, env=env, check=True)
    with (src / "go.sum").open("a", encoding="utf-8", newline="\n") as f:
        f.write("\n".join(sums) + "\n")
    if target == "source":
        with tarfile.open(output, "w:gz") as tar:
            tar.add(src, arcname=src.name)
        return

    env["GOOS"], env["GOARCH"] = target.split("/")
    flags = f"-s -w -buildid= -X github.com/metacubex/mihomo/constant.Version={VERSION}"
    subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
                    "-tags", "with_gvisor", "-ldflags", flags, "-o", output, "."],
                   cwd=src, env=env, check=True)
    verify(output, DIGESTS[target])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", choices=[*DIGESTS, "source"])
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as temp:
        build(Path(temp), args.target, args.output.resolve())
