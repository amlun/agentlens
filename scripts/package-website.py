#!/usr/bin/env python3
"""Validate and reproducibly package the existing static website (no Node build)."""

import argparse
import hashlib
import json
import re
from html.parser import HTMLParser
from pathlib import Path, PurePosixPath
from urllib.parse import unquote, urlsplit
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

ROOT = Path(__file__).resolve().parents[1]
EXTENSIONS = {".html", ".css", ".js", ".json", ".svg", ".png", ".jpg", ".jpeg",
              ".webp", ".avif", ".gif", ".ico", ".woff", ".woff2", ".ttf",
              ".txt", ".xml", ".webmanifest", ".pdf"}
BUILD_FILES = {"package.json", "package-lock.json", "yarn.lock", "bun.lock", "bun.lockb"}
CSS_URL = re.compile(r"url\(\s*['\"]?([^)'\"\s]+)['\"]?\s*\)", re.I)
CSS_IMPORT = re.compile(r"@import\s+['\"]([^'\"]+)['\"]", re.I)


class Page(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.ids = set()
        self.links = []
        self.has_html = False
        self.has_title = False

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        self.has_html |= tag == "html"
        self.has_title |= tag == "title"
        if attrs.get("id"):
            if attrs["id"] in self.ids:
                raise ValueError("duplicate HTML id: " + attrs["id"])
            self.ids.add(attrs["id"])
        for key in ("href", "src", "poster"):
            if attrs.get(key):
                self.links.append(attrs[key])
        if attrs.get("srcset"):
            for item in attrs["srcset"].split(","):
                parts = item.strip().split()
                if parts:
                    self.links.append(parts[0])
        if attrs.get("style"):
            self.links.extend(CSS_URL.findall(attrs["style"]))

    handle_startendtag = handle_starttag


def collect_files(website):
    website = website.resolve()
    if not website.is_dir():
        raise ValueError(f"missing website directory: {website}")
    files = {}
    for path in sorted(website.rglob("*")):
        rel = path.relative_to(website).as_posix()
        if path.is_symlink():
            raise ValueError(f"website symlinks are not deployable: {rel}")
        if path.is_dir():
            if path.name == "node_modules":
                raise ValueError("website must be static; found node_modules")
            continue
        if path.name == "README.md" or path.name == ".DS_Store":
            continue
        if any(part.startswith(".") for part in path.relative_to(website).parts):
            raise ValueError(f"unexpected hidden website file: {rel}")
        if path.name in BUILD_FILES or path.suffix.lower() not in EXTENSIONS:
            raise ValueError(f"unexpected static website file: {rel}")
        if not path.is_file() or path.stat().st_size == 0:
            raise ValueError(f"empty or non-regular website file: {rel}")
        files[rel] = path.read_bytes()
    if "index.html" not in files:
        raise ValueError("website must contain index.html")
    return files


def validate_files(files):
    pages = {}
    references = []
    for name, data in files.items():
        if name.endswith(".html"):
            page = Page()
            page.feed(data.decode("utf-8"))
            page.close()
            if not page.has_html or not page.has_title:
                raise ValueError(f"{name} must have html and title elements")
            pages[name] = page
            references.extend((name, link) for link in page.links)
            references.extend((name, link) for link in CSS_URL.findall(data.decode("utf-8")))
        elif name.endswith(".css"):
            css = data.decode("utf-8")
            references.extend((name, link) for link in CSS_URL.findall(css) + CSS_IMPORT.findall(css))
        elif name.endswith((".json", ".webmanifest")):
            json.loads(data)
    for source, link in references:
        url = urlsplit(link)
        if url.scheme:
            if url.scheme.lower() not in {"https", "http", "mailto", "tel", "data"}:
                raise ValueError(f"unsupported URL in {source}: {link}")
            continue
        if url.netloc:
            continue
        raw = unquote(url.path)
        if "\\" in raw or "\x00" in raw:
            raise ValueError(f"unsafe local URL in {source}: {link}")
        if raw.startswith("/"):
            path = PurePosixPath(raw.lstrip("/"))
        elif raw:
            path = PurePosixPath(source).parent / raw
        else:
            path = PurePosixPath(source)
        parts = []
        for part in path.parts:
            if part == "..":
                if not parts:
                    raise ValueError(f"local URL escapes website in {source}: {link}")
                parts.pop()
            elif part != ".":
                parts.append(part)
        target = "/".join(parts)
        if raw.endswith("/") or not target:
            target = (target + "/" if target else "") + "index.html"
        if target not in files:
            raise ValueError(f"broken local reference in {source}: {link}")
        if url.fragment and target in pages and unquote(url.fragment) not in pages[target].ids:
            raise ValueError(f"broken HTML fragment in {source}: {link}")


def verify_archive(output, files):
    with ZipFile(output) as archive:
        names = archive.namelist()
        if len(names) != len(set(names)) or set(names) != set(files):
            raise ValueError("ZIP contents do not exactly match the static website")
        bad = archive.testzip()
        if bad:
            raise ValueError(f"corrupt ZIP member: {bad}")
        for name, expected in files.items():
            if archive.read(name) != expected:
                raise ValueError(f"ZIP content mismatch: {name}")


def package(website, output):
    website, output = website.resolve(), output.resolve()
    if output == website or website in output.parents:
        raise ValueError("output must be outside the website source directory")
    files = collect_files(website)
    validate_files(files)
    output.parent.mkdir(parents=True, exist_ok=True)
    with ZipFile(output, "w", ZIP_DEFLATED, compresslevel=9) as archive:
        for name, data in sorted(files.items()):
            member = ZipInfo(name, date_time=(2026, 1, 1, 0, 0, 0))
            member.create_system = 3
            member.external_attr = 0o100644 << 16
            member.compress_type = ZIP_DEFLATED
            archive.writestr(member, data)
    verify_archive(output, files)
    print(f"Verified {len(files)} static files: {output}")
    print(f"SHA256 {hashlib.sha256(output.read_bytes()).hexdigest()}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--website", type=Path, default=ROOT / "website")
    parser.add_argument("--output", type=Path, default=ROOT / "build/release-artifacts/AgentLens-website.zip")
    parser.add_argument("--check", action="store_true", help="validate source only; do not write an archive")
    parser.add_argument("--verify-archive", type=Path, help="validate an existing ZIP against the source")
    args = parser.parse_args()
    try:
        if args.check or args.verify_archive:
            files = collect_files(args.website)
            validate_files(files)
            if args.verify_archive:
                verify_archive(args.verify_archive, files)
            print(f"Validated {len(files)} static website files")
        else:
            package(args.website, args.output)
    except (ValueError, OSError) as exc:
        parser.exit(1, f"Website validation failed: {exc}\n")


if __name__ == "__main__":
    main()
