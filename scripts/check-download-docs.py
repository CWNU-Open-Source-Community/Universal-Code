#!/usr/bin/env python3
"""Check the public download entry points, optionally against Release assets.

Offline: python scripts/check-download-docs.py
Before publishing: add --version TAG --release-json release.json
--allow-draft. release.json must be the GitHub REST Release response after upload.
"""

import argparse
import json
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parents[1]
REPOSITORY = "https://github.com/CWNU-Open-Source-Community/Universal-Code"
DOCUMENTS = ("README.md", "README.en.md", "docs/windows-release.md")
REQUIRED_ASSETS = ("TraverseBoard.exe", "SHA256SUMS")
START, END = "<!-- public-downloads:start -->", "<!-- public-downloads:end -->"
VERSION = r"v[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?"


def require(condition, message):
    if not condition:
        raise ValueError(message)


def check(root, version=None, release=None, allow_draft=False):
    for name in DOCUMENTS:
        text = (root / name).read_text(encoding="utf-8")
        require(text.count(START) == text.count(END) == 1,
                f"{name}: public download block is missing or duplicated")
        block = text.split(START)[1].split(END)[0]
        tags = re.findall(re.escape(REPOSITORY) + r"/releases/tag/([^\s)<>#]+)", block)
        require(tags and all(re.fullmatch(VERSION, tag) for tag in tags),
                f"{name}: explicit public Release tag link is missing or invalid")
        if version is None:
            version = tags[0]
        require(set(tags) == {version}, f"{name}: download tag differs from {version}")
        # Check every Release URL, including accidentally retained old links
        # outside the marked download block. Actions candidates are separate.
        urls = re.findall(r"https://github\.com/[^\s)<>]+/releases/[^\s)<>]+", text)
        prefix = REPOSITORY + "/releases/"
        require(all(url.startswith((prefix + "tag/" + version + "#",
                                    prefix + "download/" + version + "/"))
                    or url == prefix + "tag/" + version for url in urls),
                f"{name}: stale, unpinned or foreign Release URL")
        for asset in REQUIRED_ASSETS:
            require(f"{prefix}download/{version}/{asset})" in block,
                    f"{name}: {asset} download link is missing")

    if release is not None:
        require(release.get("tag_name") == version, "Release tag differs from download documentation")
        require(release.get("draft") is False or (allow_draft and release.get("draft") is True),
                "Release is not public (use --allow-draft only before publishing)")
        assets = release.get("assets", [])
        names = [asset["name"] for asset in assets]
        require(len(names) == len(set(names)), "Release contains duplicate asset names")
        available = {asset["name"] for asset in assets
                     if asset.get("state") == "uploaded" and asset.get("size", 0) > 0}
        require(set(REQUIRED_ASSETS) <= available,
                "Release is missing the Windows EXE or SHA256SUMS")
        for name in DOCUMENTS:
            text = (root / name).read_text(encoding="utf-8")
            linked = re.findall(re.escape(prefix + "download/" + version + "/") + r"([^\s)<>#]+)", text)
            require(set(linked) <= available, f"{name}: linked asset is absent from the Release")
    return version


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=ROOT)
    parser.add_argument("--version")
    parser.add_argument("--release-json", type=Path)
    parser.add_argument("--allow-draft", action="store_true")
    args = parser.parse_args()
    try:
        release = json.loads(args.release_json.read_text(encoding="utf-8-sig")) if args.release_json else None
        version = check(args.root, args.version, release, args.allow_draft)
    except (OSError, ValueError, KeyError, TypeError) as exc:
        print(f"download-docs: {exc}", file=sys.stderr)
        return 1
    print(f"download-docs: all {len(DOCUMENTS)} entry points agree on {version}" +
          ("; Release assets verified" if release is not None else ""))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
