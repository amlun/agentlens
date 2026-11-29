"""Offline local packaging tests; fake app bundles, no real signing credentials."""

import importlib.util
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(filename))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


local = load("package_local", "package-local.py")
fixtures = load("macos_fixtures", "test_package_macos.py")


class LocalPackageTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.output, self.work = self.root / "build", self.root / "work"
        self.calls, self.mode, self.environments = [], "adhoc", []

    def fake_build(self, command, **kwargs):
        self.environments.append(kwargs["env"])
        self.assertEqual(command[:4], ["go", "tool", "mygo", "build"])
        self.assertTrue(kwargs["check"])
        self.assertIn("-skip-dmg", command)
        self.assertIn("-skip-notarize", command)
        native = Path(command[command.index("-o") + 1])
        for platform in command[command.index("-platform") + 1].split(","):
            arch = platform.split("/")[1]
            fixtures.bundle(native / f"darwin-{arch}", arch)

    def build(self, platform="darwin/arm64,darwin/amd64", builder=None, runner=None):
        with patch.object(local.subprocess, "run", side_effect=builder or self.fake_build), \
                patch.object(local.macos, "run", side_effect=runner or (lambda *args: fixtures.MacOSTests.fake_run(self, *args))):
            return local.build_packages(self.output, platform, "1.2.3", work_dir=self.work)

    def old_packages(self):
        self.output.mkdir()
        for arch in ("arm64", "amd64"):
            (self.output / f"AgentLens-darwin-{arch}.zip").write_bytes(b"previous " + arch.encode())
        return {p.name: p.read_bytes() for p in self.output.iterdir()}

    def test_two_final_zips_and_no_retained_intermediates(self):
        paths = self.build()
        self.assertEqual({p.name for p in paths}, {"AgentLens-darwin-arm64.zip", "AgentLens-darwin-amd64.zip"})
        self.assertEqual(set(self.output.iterdir()), set(paths))
        self.assertEqual(list(self.work.iterdir()), [])
        self.assertTrue(any(call[:4] == ["codesign", "--verify", "--deep", "--strict"] for call in self.calls))

    def test_repeat_replaces_owned_packages_without_version_copies(self):
        self.old_packages()
        self.build()
        self.build()
        self.assertEqual(len(list(self.output.iterdir())), 2)
        self.assertTrue(all(p.read_bytes().startswith(b"PK") for p in self.output.iterdir()))
        self.assertEqual(list(self.work.iterdir()), [])

    def test_single_arch_override_removes_stale_other_arch(self):
        self.old_packages()
        self.build("darwin/arm64")
        self.assertEqual({p.name for p in self.output.iterdir()}, {"AgentLens-darwin-arm64.zip"})

    def test_finder_metadata_is_preserved_when_replacing_packages(self):
        self.old_packages()
        metadata = self.output / ".DS_Store"
        metadata.write_bytes(b"synthetic Finder metadata")
        self.build()
        self.build("darwin/arm64")
        self.assertEqual(metadata.read_bytes(), b"synthetic Finder metadata")
        self.assertEqual({p.name for p in self.output.iterdir()}, {"AgentLens-darwin-arm64.zip", ".DS_Store"})

    def test_finder_metadata_created_during_build_is_preserved(self):
        def builder(command, **kwargs):
            self.output.mkdir()
            (self.output / ".DS_Store").write_bytes(b"synthetic Finder metadata")
            self.fake_build(command, **kwargs)
        self.build(builder=builder)
        self.assertEqual((self.output / ".DS_Store").read_bytes(), b"synthetic Finder metadata")

    def test_finder_metadata_directory_or_symlink_is_rejected(self):
        self.output.mkdir()
        metadata = self.output / ".DS_Store"
        metadata.mkdir()
        with self.assertRaisesRegex(ValueError, "unrelated"):
            self.build()
        self.assertTrue(metadata.is_dir())
        metadata.rmdir()
        metadata.symlink_to(self.root / "outside")
        with self.assertRaisesRegex(ValueError, "unrelated"):
            self.build()
        self.assertTrue(metadata.is_symlink())

    def test_build_or_verification_failure_keeps_previous_packages(self):
        previous = self.old_packages()
        def failed_build(*args, **kwargs):
            raise subprocess.CalledProcessError(1, args[0])
        with self.assertRaises(subprocess.CalledProcessError):
            self.build(builder=failed_build)
        def failed_verify(*args):
            raise subprocess.CalledProcessError(1, args, stderr=b"synthetic invalid signature")
        with self.assertRaises(subprocess.CalledProcessError):
            self.build(runner=failed_verify)
        self.assertEqual({p.name: p.read_bytes() for p in self.output.iterdir()}, previous)
        self.assertEqual(list(self.work.iterdir()), [])

    def test_failed_second_replacement_rolls_back_both_archives(self):
        previous = self.old_packages()
        replace = os.replace
        def fail_second(source, target):
            if Path(source).parent.name == "packages" and "amd64" in Path(source).name:
                raise OSError("synthetic replacement failure")
            return replace(source, target)
        with patch.object(local.os, "replace", side_effect=fail_second), self.assertRaises(OSError):
            self.build()
        self.assertEqual({p.name: p.read_bytes() for p in self.output.iterdir()}, previous)
        self.assertEqual(list(self.work.iterdir()), [])

    def test_unrelated_or_symlink_output_is_never_deleted(self):
        self.output.mkdir()
        note = self.output / "user-note.txt"
        note.write_text("do not delete")
        with self.assertRaisesRegex(ValueError, "unrelated"):
            self.build()
        self.assertEqual(note.read_text(), "do not delete")
        note.unlink()
        (self.output / "AgentLens-darwin-arm64.zip").symlink_to(self.root / "outside")
        with self.assertRaisesRegex(ValueError, "unrelated"):
            self.build()

    def test_signing_and_updater_env_are_explicitly_cleared(self):
        keys = ["AGENTLENS_NOTARY_PROFILE", "AGENTLENS_NOTARY_KEYCHAIN", "MYGO_UPDATER_PUBLIC_KEY", "MYGO_UPDATER_PRIVATE_KEY"]
        with patch.dict(os.environ, {key: "synthetic" for key in keys}):
            self.build()
        env = self.environments[0]
        self.assertEqual(env["AGENTLENS_SIGNING_IDENTITY"], "-")
        self.assertEqual(env["CGO_ENABLED"], "0")
        self.assertTrue(all(env[key] == "" for key in keys))

    def test_platform_and_version_validation_happen_before_build(self):
        for platform in ("linux/amd64", "darwin/arm64,darwin/arm64", "", "darwin/unknown"):
            with self.subTest(platform=platform), self.assertRaises(ValueError):
                self.build(platform)
        with self.assertRaisesRegex(ValueError, "numeric"):
            local.build_packages(self.output, "darwin/arm64", "v1.2.3", work_dir=self.work)
        self.assertEqual(self.environments, [])


if __name__ == "__main__":
    unittest.main()
