#!/usr/bin/env python3
"""Validate a stable release tag and signing secrets without printing secrets."""

import argparse
import base64
import binascii
import os
import re

APPLE_SECRETS = (
    "APPLE_CERTIFICATE_P12_BASE64", "APPLE_CERTIFICATE_PASSWORD", "APPLE_TEAM_ID",
    "APPLE_API_KEY_ID", "APPLE_API_ISSUER_ID", "APPLE_API_KEY_P8_BASE64",
)
TAG = re.compile(r"v((?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*))\Z")


def decode_secret(env, name):
    try:
        data = base64.b64decode("".join(env[name].split()), validate=True)
    except (ValueError, binascii.Error):
        raise ValueError(f"{name} must be valid base64") from None
    if not data:
        raise ValueError(f"{name} decodes to an empty file")
    return data


def validate(tag, env, require_apple=True):
    match = TAG.fullmatch(tag)
    if not match:
        raise ValueError("release tag must be numeric vX.Y.Z, without leading zeroes or prerelease suffixes")
    if require_apple:
        missing = [name for name in APPLE_SECRETS if not env.get(name, "").strip()]
        if missing:
            raise ValueError("missing signing secrets: " + ", ".join(missing))
        if not re.fullmatch(r"[A-Z0-9]{10}", env["APPLE_TEAM_ID"]):
            raise ValueError("APPLE_TEAM_ID must have 10 uppercase letters/digits")
        if not re.fullmatch(r"[A-Z0-9]{10}", env["APPLE_API_KEY_ID"]):
            raise ValueError("APPLE_API_KEY_ID must have 10 uppercase letters/digits")
        if not re.fullmatch(r"[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}", env["APPLE_API_ISSUER_ID"]):
            raise ValueError("APPLE_API_ISSUER_ID must be a UUID")
        decode_secret(env, "APPLE_CERTIFICATE_P12_BASE64")
        p8 = decode_secret(env, "APPLE_API_KEY_P8_BASE64")
        if not p8.startswith(b"-----BEGIN PRIVATE KEY-----"):
            raise ValueError("APPLE_API_KEY_P8_BASE64 must encode an App Store Connect .p8 private key")
    public = env.get("MYGO_UPDATER_PUBLIC_KEY", "").strip()
    private = env.get("MYGO_UPDATER_PRIVATE_KEY", "").strip()
    if bool(public) != bool(private):
        raise ValueError("configure both MYGO_UPDATER_PUBLIC_KEY and MYGO_UPDATER_PRIVATE_KEY, or neither")
    if public:
        pub = decode_secret(env, "MYGO_UPDATER_PUBLIC_KEY")
        key = decode_secret(env, "MYGO_UPDATER_PRIVATE_KEY")
        if len(pub) != 32 or len(key) != 64 or key[32:] != pub:
            raise ValueError("updater secrets must be a matching MyGo Ed25519 key pair (32/64 bytes)")
    return match.group(1)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tag", default=os.environ.get("GITHUB_REF_NAME", ""))
    parser.add_argument("--require-apple", action="store_true")
    args = parser.parse_args()
    try:
        print(validate(args.tag, os.environ, require_apple=args.require_apple))
    except ValueError as exc:
        parser.exit(1, f"Release validation failed: {exc}\n")


if __name__ == "__main__":
    main()
