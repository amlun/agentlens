#!/usr/bin/env python3
"""Verify actual MyGo macOS output and stage assets; never sign, publish or upload."""

import argparse
import hashlib
import os
import plistlib
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path, PurePosixPath
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]
ARCHES = {"arm64": {"arm64"}, "amd64": {"x86_64"}, "universal": {"arm64", "x86_64"}}
VERSION = re.compile(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\Z")


def run(*args):
    command = [str(arg) for arg in args]
    result = subprocess.run(command, check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    return result.stdout + result.stderr


def verify_identity(details, mode, team_id):
    text = details.decode("utf-8", errors="replace")
    if mode == "adhoc":
        if "Signature=adhoc" not in text:
            raise ValueError("expected an explicitly ad-hoc signed app")
        return
    if "Authority=Developer ID Application:" not in text or "Signature=adhoc" in text:
        raise ValueError("expected a Developer ID Application signature")
    if f"TeamIdentifier={team_id}" not in text.splitlines():
        raise ValueError("signing TeamIdentifier does not match APPLE_TEAM_ID")


def verify_app(app, arch, version, mode, team_id=""):
    if not app.is_dir() or app.is_symlink():
        raise ValueError(f"missing regular app bundle: {app}")
    with (app / "Contents/Info.plist").open("rb") as handle:
        info = plistlib.load(handle)
    expected = {"CFBundleIdentifier": "io.github.amlun.agentlens", "CFBundleName": "AgentLens",
                "CFBundlePackageType": "APPL", "CFBundleShortVersionString": version,
                "CFBundleVersion": version, "LSMinimumSystemVersion": "13.0"}
    for key, value in expected.items():
        if info.get(key) != value:
            raise ValueError(f"{app}: {key} is {info.get(key)!r}, expected {value!r}")
    executable = info.get("CFBundleExecutable", "")
    if not executable or Path(executable).name != executable or executable in {".", ".."}:
        raise ValueError("invalid CFBundleExecutable")
    binary = app / "Contents/MacOS" / executable
    if not binary.is_file() or binary.is_symlink() or not os.access(binary, os.X_OK):
        raise ValueError(f"missing executable binary: {binary}")
    actual = set(run("lipo", "-archs", binary).decode().split())
    if actual != ARCHES[arch]:
        raise ValueError(f"{binary}: architectures {actual}, expected {ARCHES[arch]}")
    run("codesign", "--verify", "--deep", "--strict", "--verbose=2", app)
    details = run("codesign", "--display", "--verbose=4", app)
    verify_identity(details, mode, team_id)
    if mode == "notarized":
        if not re.search(rb"flags=.*\bruntime\b", details):
            raise ValueError("Developer ID app is missing hardened runtime")
        if not re.search(rb"^Timestamp=.+", details, re.M):
            raise ValueError("Developer ID app is missing a secure timestamp")
        run("xcrun", "stapler", "validate", app)
        run("spctl", "--assess", "--type", "execute", "--verbose=2", app)


def verify_dmg(dmg, arch, version, team_id):
    if not dmg.is_file() or dmg.is_symlink() or dmg.stat().st_size == 0:
        raise ValueError(f"missing disk image: {dmg}")
    run("hdiutil", "verify", dmg)
    run("codesign", "--verify", "--strict", "--verbose=2", dmg)
    verify_identity(run("codesign", "--display", "--verbose=4", dmg), "notarized", team_id)
    run("xcrun", "stapler", "validate", dmg)
    run("spctl", "--assess", "--type", "open", "--context", "context:primary-signature", "--verbose=2", dmg)
    with tempfile.TemporaryDirectory(prefix="agentlens-dmg-verify-") as temporary:
        mount = Path(temporary) / "mount"
        mount.mkdir()
        attached = False
        try:
            run("hdiutil", "attach", "-readonly", "-nobrowse", "-noautoopen", "-mountpoint", mount, dmg)
            attached = True
            verify_app(mount / "AgentLens.app", arch, version, "notarized", team_id)
            applications = mount / "Applications"
            if not applications.is_symlink() or os.readlink(applications) != "/Applications":
                raise ValueError("DMG is missing the /Applications installation link")
        finally:
            if attached:
                run("hdiutil", "detach", mount)


def archive_app(app, output, arch, version, mode, team_id):
    run("ditto", "-c", "-k", "--sequesterRsrc", "--keepParent", app, output)
    with ZipFile(output) as archive:
        names = archive.namelist()
        if len(names) != len(set(names)) or archive.testzip():
            raise ValueError(f"corrupt or duplicate ZIP entries: {output}")
        if "AgentLens.app/Contents/Info.plist" not in names:
            raise ValueError("ZIP is missing its app bundle")
        for name in names:
            path = PurePosixPath(name)
            if path.is_absolute() or ".." in path.parts or "\\" in name:
                raise ValueError("unsafe ZIP member: " + name)
            if not path.parts or path.parts[0] not in {"AgentLens.app", "__MACOSX"}:
                raise ValueError("unexpected ZIP member: " + name)
    with tempfile.TemporaryDirectory(prefix="agentlens-zip-verify-") as temporary:
        run("ditto", "-x", "-k", output, temporary)
        verify_app(Path(temporary) / "AgentLens.app", arch, version, mode, team_id)


def checksums(directory):
    files = sorted(path for path in directory.iterdir() if path.name != "SHA256SUMS")
    if not files:
        raise ValueError("no release assets to checksum")
    lines = []
    for path in files:
        if not path.is_file() or path.is_symlink() or path.stat().st_size == 0:
            raise ValueError(f"invalid release asset: {path}")
        if not re.fullmatch(r"[A-Za-z0-9_.-]+", path.name):
            raise ValueError(f"unsafe asset name: {path.name}")
        digest = hashlib.sha256()
        with path.open("rb") as handle:
            for chunk in iter(lambda: handle.read(1024 * 1024), b""):
                digest.update(chunk)
        lines.append(f"{digest.hexdigest()}  {path.name}\n")
    (directory / "SHA256SUMS").write_text("".join(lines), encoding="utf-8")


def stage(input_dir, output, arches, version, mode, team_id="", public_key=""):
    if not VERSION.fullmatch(version):
        raise ValueError("version must be numeric X.Y.Z (without v)")
    if mode == "notarized" and not re.fullmatch(r"[A-Z0-9]{10}", team_id):
        raise ValueError("notarized verification requires the 10-character Apple Team ID")
    if mode == "adhoc" and public_key:
        raise ValueError("unsigned CI artifacts must not advertise a signed update feed")
    if any(arch not in ARCHES for arch in arches) or len(set(arches)) != len(arches):
        raise ValueError("architectures must be unique arm64, amd64 or universal")
    if output.exists() and any(output.iterdir()):
        raise ValueError("asset output must be empty; refusing stale release assets")
    for arch in arches:
        directory = input_dir / f"darwin-{arch}"
        verify_app(directory / "AgentLens.app", arch, version, mode, team_id)
        if mode == "notarized":
            suffix = "" if arch == "universal" else f"-{arch}"
            verify_dmg(directory / f"agentlens-{version}{suffix}.dmg", arch, version, team_id)
    if mode == "notarized" and not public_key:
        raise ValueError("notarized release requires MYGO_UPDATER_PUBLIC_KEY so the signed update feed is published")
    output.mkdir(parents=True, exist_ok=True)
    for arch in arches:
        directory = input_dir / f"darwin-{arch}"
        basename = f"AgentLens-darwin-{arch}"
        if mode == "adhoc":
            archive_app(directory / "AgentLens.app", output / f"{basename}-unsigned-v{version}.zip",
                        arch, version, mode, team_id)
        else:
            suffix = "" if arch == "universal" else f"-{arch}"
            dmg = directory / f"agentlens-{version}{suffix}.dmg"
            shutil.copy2(dmg, output / f"{basename}-v{version}.dmg")
            shutil.copy2(dmg, output / f"{basename}.dmg")
            # In-app updates read update-darwin-<arch>.json from the GitHub
            # Release and download the tar.gz named in that manifest.
            run("go", "run", ROOT / "scripts/verify-updates.go", "-directory", directory,
                "-version", version, "-arch", arch, "-public-key", public_key)
            for name in (f"agentlens-{version}-darwin-{arch}.tar.gz", f"update-darwin-{arch}.json"):
                shutil.copy2(directory / name, output / name)
    checksums(output)
    if mode == "notarized":
        expected = {"SHA256SUMS"}
        for arch in arches:
            base = f"AgentLens-darwin-{arch}"
            expected.update({
                f"{base}.dmg", f"{base}-v{version}.dmg",
                f"update-darwin-{arch}.json", f"agentlens-{version}-darwin-{arch}.tar.gz",
            })
        actual = {path.name for path in output.iterdir()}
        if actual != expected:
            raise ValueError("notarized release assets must be DMGs plus the signed update feed and SHA256SUMS")
    print(f"Verified and staged {mode} assets in {output}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", type=Path, default=ROOT / "build/native")
    parser.add_argument("--output", type=Path, default=ROOT / "build/release-assets")
    parser.add_argument("--architectures", nargs="+", choices=ARCHES, default=["arm64"])
    parser.add_argument("--version", required=True)
    parser.add_argument("--mode", choices=("adhoc", "notarized"), required=True)
    parser.add_argument("--team-id", default=os.environ.get("APPLE_TEAM_ID", ""))
    parser.add_argument("--updates-public-key", default=os.environ.get("MYGO_UPDATER_PUBLIC_KEY", ""))
    args = parser.parse_args()
    try:
        if sys.platform != "darwin":
            raise ValueError("real macOS verification requires macOS with Xcode command-line tools")
        stage(args.input.resolve(), args.output.resolve(), args.architectures, args.version,
              args.mode, args.team_id, args.updates_public_key)
    except (ValueError, OSError, subprocess.CalledProcessError, plistlib.InvalidFileException) as exc:
        detail = exc.stderr.decode(errors="replace") if isinstance(exc, subprocess.CalledProcessError) else str(exc)
        parser.exit(1, f"macOS package verification failed: {detail}\n")


if __name__ == "__main__":
    main()
