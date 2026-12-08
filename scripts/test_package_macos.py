"""Offline command-plan tests with fake bundles; not evidence of Apple notarization."""

import hashlib
import importlib.util
import plistlib
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
from zipfile import ZipFile

SPEC = importlib.util.spec_from_file_location("package_macos", Path(__file__).with_name("package-macos.py"))
macos = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(macos)
TEAM = "TESTTEAM01"


def bundle(directory, arch="arm64"):
    app = directory / "AgentLens.app"
    (app / "Contents/MacOS").mkdir(parents=True)
    info = {"CFBundleIdentifier": "io.github.amlun.agentlens", "CFBundleName": "AgentLens",
            "CFBundlePackageType": "APPL", "CFBundleShortVersionString": "1.2.3", "CFBundleVersion": "1.2.3",
            "LSMinimumSystemVersion": "13.0", "CFBundleExecutable": "AgentLens"}
    (app / "Contents/Info.plist").write_bytes(plistlib.dumps(info))
    binary = app / "Contents/MacOS/AgentLens"
    binary.write_text("synthetic executable " + arch)
    binary.chmod(0o755)
    return app


class MacOSTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.input = self.root / "native"
        self.output = self.root / "assets"
        self.app = bundle(self.input / "darwin-arm64")
        self.mode = "adhoc"
        self.calls = []

    def fake_run(self, *args):
        args = [str(arg) for arg in args]
        self.calls.append(args)
        if args[0] == "lipo":
            return b"x86_64" if Path(args[-1]).read_text().endswith("amd64") else b"arm64"
        if args[:2] == ["codesign", "--display"]:
            if self.mode == "adhoc":
                return b"Signature=adhoc\nTeamIdentifier=not set\n"
            return ("Authority=Developer ID Application: Synthetic (" + TEAM + ")\nTeamIdentifier=" + TEAM +
                    "\nCodeDirectory v=20500 flags=0x10000(runtime)\nTimestamp=Nov 28, 2026\n").encode()
        if args[:3] == ["ditto", "-c", "-k"]:
            app, output = Path(args[-2]), Path(args[-1])
            with ZipFile(output, "w") as archive:
                for path in app.rglob("*"):
                    if path.is_file():
                        archive.write(path, path.relative_to(app.parent).as_posix())
        elif args[:3] == ["ditto", "-x", "-k"]:
            output, temporary = Path(args[-2]), Path(args[-1])
            with ZipFile(output) as archive:
                archive.extractall(temporary)
            (temporary / "AgentLens.app/Contents/MacOS/AgentLens").chmod(0o755)
        elif args[:2] == ["hdiutil", "attach"]:
            mount = Path(args[args.index("-mountpoint") + 1])
            dmg = Path(args[-1])
            shutil.copytree(dmg.parent / "AgentLens.app", mount / "AgentLens.app")
            (mount / "Applications").symlink_to("/Applications")
        return b""

    def stage(self, arches=None, mode=None, team_id=""):
        with patch.object(macos, "run", side_effect=self.fake_run):
            macos.stage(self.input, self.output, arches or ["arm64"], "1.2.3", mode or self.mode, team_id)

    def test_adhoc_asset_name_and_relative_checksum(self):
        self.stage()
        self.assertEqual({p.name for p in self.output.iterdir()}, {"AgentLens-darwin-arm64-unsigned-v1.2.3.zip", "SHA256SUMS"})
        asset = self.output / "AgentLens-darwin-arm64-unsigned-v1.2.3.zip"
        self.assertEqual((self.output / "SHA256SUMS").read_text(), hashlib.sha256(asset.read_bytes()).hexdigest() + "  " + asset.name + "\n")
        self.assertTrue(any(call[:4] == ["codesign", "--verify", "--deep", "--strict"] for call in self.calls))
        self.assertFalse(any(call[0] in {"spctl", "xcrun"} for call in self.calls))
        self.assertEqual(sum(call[:2] == ["codesign", "--display"] for call in self.calls), 2)

    def test_notarized_both_architectures_stable_and_versioned_aliases(self):
        self.mode = "notarized"
        bundle(self.input / "darwin-amd64", "amd64")
        for arch in ("arm64", "amd64"):
            directory = self.input / f"darwin-{arch}"
            (directory / f"agentlens-1.2.3-{arch}.dmg").write_bytes(b"synthetic dmg " + arch.encode())
            (directory / f"agentlens-1.2.3-darwin-{arch}.tar.gz").write_bytes(b"signed archive " + arch.encode())
            (directory / f"update-darwin-{arch}.json").write_text('{"arch":"%s"}' % arch)
            (directory / f"AgentLens-darwin-{arch}.zip").write_bytes(b"not a release asset")
        with patch.object(macos, "run", side_effect=self.fake_run):
            macos.stage(self.input, self.output, ["arm64", "amd64"], "1.2.3", "notarized", TEAM, "synthetic-public-key")
        expected = {
            "AgentLens-darwin-arm64.dmg", "AgentLens-darwin-arm64-v1.2.3.dmg",
            "AgentLens-darwin-amd64.dmg", "AgentLens-darwin-amd64-v1.2.3.dmg",
            "agentlens-1.2.3-darwin-arm64.tar.gz", "agentlens-1.2.3-darwin-amd64.tar.gz",
            "update-darwin-arm64.json", "update-darwin-amd64.json", "SHA256SUMS",
        }
        self.assertEqual({p.name for p in self.output.iterdir()}, expected)
        for arch in ("arm64", "amd64"):
            stable = self.output / f"AgentLens-darwin-{arch}.dmg"
            versioned = self.output / f"AgentLens-darwin-{arch}-v1.2.3.dmg"
            self.assertEqual(stable.read_bytes(), versioned.read_bytes())
            self.assertEqual((self.output / f"agentlens-1.2.3-darwin-{arch}.tar.gz").read_bytes(), b"signed archive " + arch.encode())
            self.assertEqual((self.output / f"update-darwin-{arch}.json").read_text(), '{"arch":"%s"}' % arch)
        listed = [line.split("  ", 1)[1] for line in (self.output / "SHA256SUMS").read_text().splitlines()]
        self.assertEqual(listed, [
            "AgentLens-darwin-amd64-v1.2.3.dmg", "AgentLens-darwin-amd64.dmg",
            "AgentLens-darwin-arm64-v1.2.3.dmg", "AgentLens-darwin-arm64.dmg",
            "agentlens-1.2.3-darwin-amd64.tar.gz", "agentlens-1.2.3-darwin-arm64.tar.gz",
            "update-darwin-amd64.json", "update-darwin-arm64.json",
        ])
        self.assertEqual(sum(call[:3] == ["xcrun", "stapler", "validate"] for call in self.calls), 6)
        self.assertEqual(sum(call[:2] == ["hdiutil", "detach"] for call in self.calls), 2)
        self.assertEqual(sum(call[:2] == ["go", "run"] and call[2].endswith("verify-updates.go") for call in self.calls), 2)

    def test_notarized_release_requires_update_feed(self):
        self.mode = "notarized"
        (self.input / "darwin-arm64/agentlens-1.2.3-arm64.dmg").write_bytes(b"synthetic dmg")
        with patch.object(macos, "run", side_effect=self.fake_run), self.assertRaisesRegex(ValueError, "update feed"):
            macos.stage(self.input, self.output, ["arm64"], "1.2.3", "notarized", TEAM, "")
        self.assertFalse(self.output.exists())

    def test_failed_codesign_cannot_stage(self):
        def failed(*args):
            if args[0] == "codesign":
                raise subprocess.CalledProcessError(1, args, stderr=b"synthetic invalid signature")
            return self.fake_run(*args)
        with patch.object(macos, "run", side_effect=failed), self.assertRaises(subprocess.CalledProcessError):
            macos.stage(self.input, self.output, ["arm64"], "1.2.3", "adhoc")
        self.assertFalse(self.output.exists())

    def test_adhoc_never_passes_developer_id_verification(self):
        with self.assertRaisesRegex(ValueError, "Developer ID"):
            self.stage(mode="notarized", team_id=TEAM)
        self.assertFalse(self.output.exists())

    def test_wrong_team_and_missing_hardened_runtime_rejected(self):
        signed = b"Authority=Developer ID Application: Synthetic\nTeamIdentifier=WRONGTEAM1\n"
        with self.assertRaisesRegex(ValueError, "TeamIdentifier"):
            macos.verify_identity(signed, "notarized", TEAM)
        self.mode = "notarized"
        def missing_runtime(*args):
            data = self.fake_run(*args)
            return data.replace(b"flags=0x10000(runtime)", b"flags=0x0(none)")
        with patch.object(macos, "run", side_effect=missing_runtime), self.assertRaisesRegex(ValueError, "hardened runtime"):
            macos.verify_app(self.app, "arm64", "1.2.3", "notarized", TEAM)

    def test_architecture_and_version_mismatch_rejected(self):
        with patch.object(macos, "run", side_effect=self.fake_run):
            with self.assertRaisesRegex(ValueError, "architectures"):
                macos.verify_app(self.app, "amd64", "1.2.3", "adhoc")
            with self.assertRaisesRegex(ValueError, "CFBundleShortVersionString"):
                macos.verify_app(self.app, "arm64", "9.9.9", "adhoc")

    def test_missing_dmg_cannot_publish_notarized_assets(self):
        self.mode = "notarized"
        with self.assertRaisesRegex(ValueError, "missing disk image"):
            self.stage(team_id=TEAM)
        self.assertFalse(self.output.exists())

    def test_stapler_failure_is_not_ignored(self):
        self.mode = "notarized"
        def fail_stapler(*args):
            if list(args[:3]) == ["xcrun", "stapler", "validate"]:
                raise subprocess.CalledProcessError(1, args, stderr=b"synthetic missing ticket")
            return self.fake_run(*args)
        with patch.object(macos, "run", side_effect=fail_stapler), self.assertRaises(subprocess.CalledProcessError):
            macos.stage(self.input, self.output, ["arm64"], "1.2.3", "notarized", TEAM)
        self.assertFalse(self.output.exists())

    def test_stale_assets_and_invalid_versions_rejected(self):
        self.output.mkdir()
        (self.output / "stale.zip").write_text("synthetic old asset")
        with self.assertRaisesRegex(ValueError, "stale"):
            self.stage()
        for version in ("v1.2.3", "01.2.3", "1.2.3\n"):
            with self.subTest(version=version), self.assertRaisesRegex(ValueError, "numeric"):
                macos.stage(self.input, self.output, ["arm64"], version, "adhoc")


if __name__ == "__main__":
    unittest.main()
