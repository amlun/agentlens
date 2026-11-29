#!/usr/bin/env python3
"""Build verified local macOS ZIPs; keep only final packages in the output."""

import argparse
import hashlib
import importlib.util
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("package_macos", ROOT / "scripts/package-macos.py")
macos = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(macos)
PACKAGE_NAMES = {f"AgentLens-darwin-{arch}.zip" for arch in macos.ARCHES}


def architectures(platform):
    values = platform.split(",")
    if not values or len(values) != len(set(values)):
        raise ValueError("platforms must be unique darwin/arm64, darwin/amd64 or darwin/universal")
    arches = []
    for value in values:
        if not value.startswith("darwin/") or value[7:] not in macos.ARCHES:
            raise ValueError("local ZIP packaging only supports macOS architectures")
        arches.append(value[7:])
    return arches


def validate_output(output):
    if output.is_symlink() or (output.exists() and not output.is_dir()):
        raise ValueError("package output must be a regular directory")
    if output.exists():
        for path in output.iterdir():
            if path.name not in PACKAGE_NAMES | {".DS_Store"} or not path.is_file() or path.is_symlink():
                raise ValueError(f"refusing to overwrite unrelated output: {path.name}")


def build_packages(output, platform, version, go="go", work_dir=None):
    arches = architectures(platform)
    if not macos.VERSION.fullmatch(version):
        raise ValueError("version must be numeric X.Y.Z (without v)")
    output = Path(output).absolute()
    validate_output(output)
    work_dir = Path(work_dir or ROOT / ".work")
    work_dir.mkdir(parents=True, exist_ok=True)
    # Everything except final ZIPs is scoped to this invocation and removed on
    # success or failure. Failed builds do not replace a previously good package.
    with tempfile.TemporaryDirectory(prefix="local-release-", dir=work_dir) as temporary:
        temporary = Path(temporary)
        native, archives = temporary / "native", temporary / "packages"
        archives.mkdir()
        env = dict(os.environ)
        env.update({"CGO_ENABLED": "0", "AGENTLENS_VERSION": version,
                    "AGENTLENS_SIGNING_IDENTITY": "-", "AGENTLENS_NOTARY_PROFILE": "",
                    "AGENTLENS_NOTARY_KEYCHAIN": "", "MYGO_UPDATER_PUBLIC_KEY": "",
                    "MYGO_UPDATER_PRIVATE_KEY": ""})
        subprocess.run([go, "tool", "mygo", "build", "-platform", platform, "-o", str(native),
                        "-sign", "-", "-skip-dmg", "-skip-notarize"], cwd=ROOT, env=env, check=True)
        for arch in arches:
            app = native / f"darwin-{arch}" / "AgentLens.app"
            macos.verify_app(app, arch, version, "adhoc")
            macos.archive_app(app, archives / f"AgentLens-darwin-{arch}.zip", arch, version, "adhoc", "")
        # Recheck before replacing outputs; do not consume files added by a user
        # while the compiler was running. No versioned copies or backups remain.
        validate_output(output)
        output.mkdir(parents=True, exist_ok=True)
        backup = temporary / "previous"
        backup.mkdir()
        previous = {path.name for path in output.iterdir() if path.name in PACKAGE_NAMES}
        for name in previous:
            shutil.copy2(output / name, backup / name)
        try:
            for path in archives.iterdir():
                os.replace(path, output / path.name)
            for name in previous - {f"AgentLens-darwin-{arch}.zip" for arch in arches}:
                (output / name).unlink()
        except OSError:
            for name in PACKAGE_NAMES:
                old = backup / name
                if old.exists():
                    os.replace(old, output / name)
                elif (output / name).exists():
                    (output / name).unlink()
            raise
    for arch in arches:
        path = output / f"AgentLens-darwin-{arch}.zip"
        digest = hashlib.sha256()
        with path.open("rb") as handle:
            for chunk in iter(lambda: handle.read(1024 * 1024), b""):
                digest.update(chunk)
        print(f"{path}\n  SHA256 {digest.hexdigest()}")
    return [output / f"AgentLens-darwin-{arch}.zip" for arch in arches]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=ROOT / "build")
    parser.add_argument("--platform", default="darwin/arm64,darwin/amd64")
    parser.add_argument("--version", default="0.1.0")
    parser.add_argument("--go", default="go")
    args = parser.parse_args()
    try:
        if sys.platform != "darwin":
            raise ValueError("local packaging requires macOS with Xcode command-line tools")
        build_packages(args.output, args.platform, args.version, args.go)
    except (ValueError, OSError, subprocess.CalledProcessError) as exc:
        parser.exit(1, f"local package build failed: {exc}\n")


if __name__ == "__main__":
    main()
