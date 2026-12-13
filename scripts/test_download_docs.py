"""Regression coverage for stale links and missing public download assets."""

import copy
import importlib.util
from pathlib import Path
import tempfile
import unittest

SPEC = importlib.util.spec_from_file_location("download_docs", Path(__file__).with_name("check-download-docs.py"))
docs = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(docs)


class DownloadDocsTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        for name in docs.DOCUMENTS:
            path = self.root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text((docs.ROOT / name).read_text(encoding="utf-8"), encoding="utf-8")
        self.version = docs.check(self.root)
        self.release = {"tag_name": self.version, "draft": False, "assets": [
            {"name": name, "state": "uploaded", "size": 1} for name in docs.required_assets(self.version)]}

    def test_published_release_and_assets_match(self):
        self.assertEqual(docs.check(self.root, release=self.release), self.version)

    def test_only_the_published_preview_uses_the_historical_executable(self):
        preview = "v1.0.0-preview.20261020"
        historical = "TraverseBoard.exe"
        current = "Universal-Code.exe"
        originals = {name: (self.root / name).read_text(encoding="utf-8") for name in docs.DOCUMENTS}
        for tag, expected, wrong in ((preview, historical, current),
                                     (preview + ".1", current, historical),
                                     ("v1.0.0", current, historical)):
            with self.subTest(tag=tag):
                release = copy.deepcopy(self.release)
                release["tag_name"] = tag
                release["assets"][0]["name"] = expected
                for name, original in originals.items():
                    text = original.replace(self.version, tag).replace(docs.required_assets(self.version)[0], expected)
                    (self.root / name).write_text(text, encoding="utf-8")
                self.assertEqual(docs.check(self.root, tag, release), tag)
                release["assets"][0]["name"] = wrong
                with self.assertRaisesRegex(ValueError, "missing the Windows EXE"):
                    docs.check(self.root, tag, release)
                path = self.root / "README.md"
                with path.open("a", encoding="utf-8") as handle:
                    handle.write(f"\n[Extra]({docs.REPOSITORY}/releases/download/{tag}/{wrong})\n")
                with self.assertRaisesRegex(ValueError, "unexpected Windows executable"):
                    docs.check(self.root, tag)

    def test_each_stale_translation_or_platform_guide_is_rejected(self):
        for name in docs.DOCUMENTS:
            with self.subTest(name=name):
                path = self.root / name
                original = path.read_text(encoding="utf-8")
                path.write_text(original.replace(self.version, "v0.1.0-old"), encoding="utf-8")
                with self.assertRaises(ValueError):
                    docs.check(self.root, version=self.version)
                path.write_text(original, encoding="utf-8")

    def test_next_release_requires_documentation_update(self):
        with self.assertRaisesRegex(ValueError, "tag differs"):
            docs.check(self.root, version="v1.0.0-next")

    def test_missing_or_empty_asset_is_rejected(self):
        for index in range(len(self.release["assets"])):
            for field, value in (("size", 0), ("state", "new")):
                with self.subTest(index=index, field=field):
                    release = copy.deepcopy(self.release)
                    release["assets"][index][field] = value
                    with self.assertRaises(ValueError):
                        docs.check(self.root, release=release)

    def test_draft_needs_explicit_prepublish_mode(self):
        self.release["draft"] = True
        with self.assertRaisesRegex(ValueError, "not public"):
            docs.check(self.root, release=self.release)
        docs.check(self.root, release=self.release, allow_draft=True)

    def test_each_entry_requires_exe_and_checksum_links(self):
        for name in docs.DOCUMENTS:
            path = self.root / name
            original = path.read_text(encoding="utf-8")
            for asset in docs.required_assets(self.version):
                with self.subTest(name=name, asset=asset):
                    path.write_text(original.replace("/" + asset + ")", "/missing)"), encoding="utf-8")
                    with self.assertRaisesRegex(ValueError, "download link is missing"):
                        docs.check(self.root)
            path.write_text(original, encoding="utf-8")

    def test_old_link_outside_download_block_is_rejected(self):
        path = self.root / "README.en.md"
        with path.open("a", encoding="utf-8") as handle:
            handle.write(f"\n[Old download]({docs.REPOSITORY}/releases/tag/v0.1.0-old)\n")
        with self.assertRaisesRegex(ValueError, "stale"):
            docs.check(self.root)

    def test_latest_alias_cannot_hide_prereleases(self):
        path = self.root / "README.md"
        text = path.read_text(encoding="utf-8")
        path.write_text(text.replace("/tag/" + self.version, "/latest"), encoding="utf-8")
        with self.assertRaises(ValueError):
            docs.check(self.root)


if __name__ == "__main__":
    unittest.main()
