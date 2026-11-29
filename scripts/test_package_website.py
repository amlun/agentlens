"""Offline tests; all website fixtures are synthetic and contain no user data."""

import importlib.util
import json
import tempfile
import unittest
from pathlib import Path
from zipfile import ZipFile

SPEC = importlib.util.spec_from_file_location("package_website", Path(__file__).with_name("package-website.py"))
website_module = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(website_module)


class WebsiteTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.website = self.root / "website"
        self.website.mkdir()
        (self.website / "index.html").write_text(
            '<html><head><title>Sanitized demo</title><link href="styles.css"></head>'
            '<body id="demo"><a href="#demo">Demo</a><img src="assets/icon.svg"></body></html>',
            encoding="utf-8")
        (self.website / "styles.css").write_text('body { background: url("assets/icon.svg") }', encoding="utf-8")
        (self.website / "assets").mkdir()
        (self.website / "assets/icon.svg").write_text('<svg xmlns="http://www.w3.org/2000/svg"/>', encoding="utf-8")
        (self.website / "README.md").write_text("Deployment notes only", encoding="utf-8")
        (self.website / "vercel.json").write_text(json.dumps({"cleanUrls": True}), encoding="utf-8")

    def validate(self):
        files = website_module.collect_files(self.website)
        website_module.validate_files(files)
        return files

    def test_reproducible_exact_deployable_archive(self):
        first, second = self.root / "first.zip", self.root / "second.zip"
        website_module.package(self.website, first)
        website_module.package(self.website, second)
        self.assertEqual(first.read_bytes(), second.read_bytes())
        with ZipFile(first) as archive:
            self.assertEqual(set(archive.namelist()), {"index.html", "styles.css", "assets/icon.svg", "vercel.json"})
        website_module.verify_archive(first, self.validate())

    def test_missing_entrypoint(self):
        (self.website / "index.html").unlink()
        with self.assertRaisesRegex(ValueError, "index.html"):
            self.validate()

    def test_missing_local_image(self):
        (self.website / "assets/icon.svg").unlink()
        with self.assertRaisesRegex(ValueError, "broken local reference"):
            self.validate()

    def test_broken_fragment(self):
        entry = self.website / "index.html"
        entry.write_text(entry.read_text().replace('href="#demo"', 'href="#missing"'))
        with self.assertRaisesRegex(ValueError, "broken HTML fragment"):
            self.validate()

    def test_css_import_is_validated(self):
        (self.website / "styles.css").write_text('@import "missing.css";')
        with self.assertRaisesRegex(ValueError, "broken local reference"):
            self.validate()

    def test_external_links_need_no_network(self):
        entry = self.website / "index.html"
        entry.write_text(entry.read_text().replace('href="#demo"', 'href="https://example.invalid/releases/latest"'))
        self.validate()

    def test_output_cannot_pollute_source(self):
        with self.assertRaisesRegex(ValueError, "outside"):
            website_module.package(self.website, self.website / "output.zip")

    def test_secrets_and_build_manifests_are_rejected(self):
        for name in (".env", "package.json", "source.ts"):
            with self.subTest(name=name):
                target = self.website / name
                target.write_text("synthetic forbidden content")
                with self.assertRaises(ValueError):
                    self.validate()
                target.unlink()

    def test_symlink_rejected(self):
        (self.website / "assets/link.svg").symlink_to("icon.svg")
        with self.assertRaisesRegex(ValueError, "symlink"):
            self.validate()

    def test_traversal_and_script_urls_rejected(self):
        entry = self.website / "index.html"
        original = entry.read_text()
        for link in ("../outside.html", "javascript:alert(1)"):
            with self.subTest(link=link):
                entry.write_text(original.replace('href="#demo"', 'href="' + link + '"'))
                with self.assertRaises(ValueError):
                    self.validate()

    def test_archive_tampering_rejected(self):
        output = self.root / "bad.zip"
        website_module.package(self.website, output)
        with ZipFile(output, "a") as archive:
            archive.writestr("unexpected.txt", "synthetic payload")
        with self.assertRaisesRegex(ValueError, "exactly match"):
            website_module.verify_archive(output, self.validate())


if __name__ == "__main__":
    unittest.main()
