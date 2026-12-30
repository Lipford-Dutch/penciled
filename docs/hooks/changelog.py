"""Fills the Changelog page from CHANGELOG.md, without its "Unreleased" part.

MkDocs loads this file (hooks: in mkdocs.yml). The site describes the release
people have, so changes that are merged but not released stay off the page.
"""

import re
from pathlib import Path

PAGE = "reference/changelog.md"
MARKER = "<!-- CHANGELOG.md -->"


def released(text):
    """Drop the "## Unreleased" (or "## [Unreleased]") section, up to the next version."""
    return re.sub(r"(?ims)^## \[?unreleased\b.*?(?=^## |\Z)", "", text)


def on_page_markdown(markdown, page, config, files):
    if page.file.src_uri != PAGE:
        return markdown
    source = Path(config.config_file_path).parent / "CHANGELOG.md"
    return markdown.replace(MARKER, released(source.read_text(encoding="utf-8")))


def on_serve(server, config, builder):
    server.watch(str(Path(config.config_file_path).parent / "CHANGELOG.md"))
    return server
