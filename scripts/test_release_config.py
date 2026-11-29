"""Offline release/config tests using only synthetic credentials, never real secrets."""

import base64
import importlib.util
import json
import os
import shutil
import subprocess
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("validate_release", ROOT / "scripts/validate-release.py")
release = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(release)


def b64(data):
    return base64.b64encode(data).decode()


def synthetic_secrets():
    return {
        "APPLE_CERTIFICATE_P12_BASE64": b64(b"synthetic p12 format placeholder; not a certificate"),
        "APPLE_CERTIFICATE_PASSWORD": "synthetic password",
        "APPLE_TEAM_ID": "TESTTEAM01",
        "APPLE_API_KEY_ID": "TESTKEY001",
        "APPLE_API_ISSUER_ID": "12345678-1234-1234-1234-123456789abc",
        "APPLE_API_KEY_P8_BASE64": b64(b"-----BEGIN PRIVATE KEY-----\nsynthetic placeholder\n-----END PRIVATE KEY-----\n"),
    }


class ReleaseTests(unittest.TestCase):
    def test_numeric_stable_tags_only(self):
        for tag in ("v1.2.3", "v0.0.0", "v10.20.30"):
            self.assertEqual(release.validate(tag, synthetic_secrets()), tag[1:])
        for tag in ("1.2.3", "v01.2.3", "v1.2", "v1.2.3-beta.1", "v1.2.3+build", "v1.2.3\n", "vbad"):
            with self.subTest(tag=tag), self.assertRaises(ValueError):
                release.validate(tag, synthetic_secrets())

    def test_each_apple_secret_is_required(self):
        for name in release.APPLE_SECRETS:
            env = synthetic_secrets()
            del env[name]
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, name):
                release.validate("v1.2.3", env)

    def test_invalid_base64_fails_without_leaking_value(self):
        env = synthetic_secrets()
        env["APPLE_CERTIFICATE_P12_BASE64"] = "synthetic sensitive invalid!"
        with self.assertRaisesRegex(ValueError, "valid base64") as raised:
            release.validate("v1.2.3", env)
        self.assertNotIn(env["APPLE_CERTIFICATE_P12_BASE64"], str(raised.exception))

    def test_updater_keys_must_be_paired_and_match(self):
        env = synthetic_secrets()
        env["MYGO_UPDATER_PUBLIC_KEY"] = b64(bytes(range(32)))
        with self.assertRaisesRegex(ValueError, "both"):
            release.validate("v1.2.3", env)
        env["MYGO_UPDATER_PRIVATE_KEY"] = b64(bytes(64))
        with self.assertRaisesRegex(ValueError, "matching"):
            release.validate("v1.2.3", env)
        env["MYGO_UPDATER_PRIVATE_KEY"] = b64(bytes(32) + bytes(range(32)))
        self.assertEqual(release.validate("v1.2.3", env), "1.2.3")


@unittest.skipUnless(shutil.which("node"), "Node is required only to test MyGo TypeScript config evaluation")
class MyGoConfigTests(unittest.TestCase):
    def evaluate(self, extra=None):
        # Do not inherit any real signing secrets from the local shell.
        env = {"PATH": os.environ.get("PATH", ""), **(extra or {})}
        loader = 'import config from "./mygo.config.ts"; console.log(JSON.stringify(config));'
        return subprocess.run([shutil.which("node"), "--no-warnings", "--experimental-strip-types",
                               "--input-type=module", "-e", loader], cwd=ROOT, env=env,
                              capture_output=True, text=True)

    def test_native_default_object_and_actual_field_names(self):
        result = self.evaluate()
        self.assertEqual(result.returncode, 0, result.stderr)
        config = json.loads(result.stdout)
        self.assertEqual(config["out"], ".work/native")
        self.assertEqual(config["main"], "./cmd/agentlens")
        self.assertEqual(config["macos"]["signingIdentity"], "-")
        self.assertNotIn("updates", config)
        self.assertNotIn("frontendDist", config)
        self.assertNotIn("buildCommand", config)

    def test_real_notary_config_and_numeric_version(self):
        result = self.evaluate({"AGENTLENS_VERSION": "1.2.3", "AGENTLENS_NOTARY_PROFILE": "test-notary",
                                "AGENTLENS_NOTARY_KEYCHAIN": "/tmp/synthetic-test.keychain-db",
                                "AGENTLENS_SIGNING_IDENTITY": "Developer ID Application: Synthetic (TESTTEAM01)"})
        self.assertEqual(result.returncode, 0, result.stderr)
        config = json.loads(result.stdout)
        self.assertEqual(config["version"], "1.2.3")
        self.assertEqual(config["macos"]["notarize"], {"keychainProfile": "test-notary", "keychain": "/tmp/synthetic-test.keychain-db"})

    def test_notary_without_developer_id_fails(self):
        self.assertNotEqual(self.evaluate({"AGENTLENS_NOTARY_PROFILE": "test-notary"}).returncode, 0)

    def test_half_configured_update_fails(self):
        self.assertNotEqual(self.evaluate({"MYGO_UPDATER_PUBLIC_KEY": "synthetic"}).returncode, 0)

    def test_update_config_never_exports_private_key(self):
        result = self.evaluate({"MYGO_UPDATER_PUBLIC_KEY": "synthetic-public", "MYGO_UPDATER_PRIVATE_KEY": "synthetic-private"})
        self.assertEqual(result.returncode, 0, result.stderr)
        config = json.loads(result.stdout)
        self.assertEqual(config["updates"]["deltas"], 0)
        self.assertEqual(config["updates"]["tagPrefix"], "v")
        self.assertNotIn("synthetic-private", result.stdout)


if __name__ == "__main__":
    unittest.main()
