"""Manage the entries of the Upgrading guide that wait for a release.

Each entry is a file of docs/content/docs/upgrading/next, so that pull
requests that add one do not conflict.

Usage, from the root of the repository:
  python3 .github/scripts/upgrading_guide.py check
      fail when an entry waits for a release
  python3 .github/scripts/upgrading_guide.py prepare v0.21.0
      move the entries to the section of a version
"""

import re
import sys
from pathlib import Path

GUIDE = Path("docs/content/docs/upgrading")
VERSION = re.compile(r"v0\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)")
FENCE = re.compile(r"( {0,3})(`{3,}|~{3,})(.*)")
# What these start depends on the lists and quotes around them.
NESTED = re.compile(r"(?: {4}|\s*\t|\s*(?:[-*+>]|[0-9]+[.)])\s)\s*(?:`{3}|~{3}|#{1,6}\s)")
HEADING = re.compile(r" {0,3}(#{1,6})(\s|$)")
UNDERLINE = re.compile(r" {0,3}(=+|-+)\s*")
NAME = re.compile(r"[a-z0-9]+(-[a-z0-9]+)*\.md")
LINK = re.compile(r"""\{\{[<%]\s*(?:rel)?ref\s+(?:path\s*=\s*)?["'`]?([^"'`\s>%]*)""")


def read(path):
    return path.read_text(encoding="utf-8")


def write(path, text):
    path.write_text(text, encoding="utf-8", newline="\n")


def headings(text):
    """Return the level and the line number of each heading outside code."""
    lines = text.splitlines()
    start = lines.index("---", 1) + 1 if lines[:1] == ["---"] and "---" in lines[1:] else 0
    found, fence, indent, previous = [], "", "", ""
    for number, line in enumerate(lines[start:], start):
        match = FENCE.match(line)
        if fence:
            if match and match[2].startswith(fence) and not match[3].strip():
                if match[1] != indent:
                    raise ValueError("close a code block with the indentation that it starts with")
                fence = previous = ""
            continue
        if match and not (match[2][0] == "`" and "`" in match[3]):
            indent, fence = match[1], match[2]
            continue
        if NESTED.match(line):
            raise ValueError("start a heading or a code block in a line of its own, indented by three spaces at most")
        if "<!--" in line and "-->" not in line:
            raise ValueError("write a comment in one line")
        if match := HEADING.match(line):
            found.append((len(match[1]), number))
        elif previous and UNDERLINE.fullmatch(line):
            raise ValueError("write a heading with #, and leave a blank line before a rule")
        previous = line.strip()
    if fence:
        raise ValueError("a code block is not closed")
    return found


def pending(guide):
    """Return the files that hold changes not moved to a version yet."""
    index = guide / "next" / "index.md"
    if not index.is_file():
        raise ValueError(f"{index.as_posix()} does not exist")
    files = sorted(path for path in (guide / "next").rglob("*") if path.is_file() and path != index)
    if headings(read(index)):
        files.append(index)
    if (guide / "next.md").exists():
        files.append(guide / "next.md")
    return files


def entries(guide):
    """Return the text of each pending entry by its file, all of them valid."""
    found = {}
    for path in pending(guide):
        try:
            if path.parent != guide / "next" or path.name == "index.md" or not NAME.fullmatch(path.name):
                raise ValueError("an entry is a file of its own in next, named like errors-before-null-data.md")
            text = read(path).strip("\n") + "\n"
            levels = [level for level, _ in headings(text)]
            if not text.startswith("### ") or min(levels) < 3 or levels.count(3) > 1:
                raise ValueError("an entry starts with its title, its only ### heading, and has none above it")
            if links := [link for link in LINK.findall(text) if not link.startswith("/")]:
                raise ValueError(f"link from the root, as in /docs/upgrading/v0.19#v0192, since the entry moves: {links[0]}")
        except ValueError as error:
            raise ValueError(f"{path.as_posix()}: {error}") from error
        found[path] = text
    return found


def prepare(guide, version):
    """Move the entries to the section of version; return the page and the files moved."""
    match = VERSION.fullmatch(version)
    if not match:
        raise ValueError(f"{version} must look like v0.MINOR.PATCH")
    files = entries(guide)
    if not files:
        raise ValueError("no entry waits for a release")
    minor = int(match[1])
    page = guide / f"v0.{minor}.md"
    if page.exists():
        lines = read(page).splitlines()
    else:
        lines = [
            "---",
            f"title: v0.{minor}",
            f'description: "Behaviour changes in gql-go/graphql v0.{minor}: who is affected, what changed and how to adjust."',
            f"weight: {100 - minor}",
            "---",
        ]
    # Newer versions come first. A section that exists, after an earlier
    # candidate, gets the entries at its end.
    text = "\n".join(lines)
    sections = [number for level, number in headings(text) if level == 2]
    existing = [number for number in sections if lines[number].strip() == f"## {version}"]
    added = "\n".join(files.values()).splitlines()
    if existing:
        at = next((number for number in sections if number > existing[0]), len(lines))
    else:
        patches = ((number, VERSION.fullmatch(lines[number].strip(" #"))) for number in sections)
        at = next((number for number, found in patches if found and int(found[2]) < int(match[2])), len(lines))
        added = [f"## {version}", "", *added]
    before, after = "\n".join(lines[:at]).rstrip("\n"), "\n".join(lines[at:]).strip("\n")
    parts = [before, "\n".join(added), after]
    write(page, "\n\n".join(part for part in parts if part) + "\n")
    for path in files:
        path.unlink()
    return page, list(files)


def main(args, guide=GUIDE):
    try:
        if args == ["check"]:
            files = pending(guide)
            if files:
                names = ", ".join(path.as_posix() for path in files)
                print(
                    "::error::Behaviour changes wait for a release in the Upgrading guide: "
                    f"{names}. Move them to the version in a pull request, with "
                    "python3 .github/scripts/upgrading_guide.py prepare vX.Y.Z, then release."
                )
            return int(bool(files))
        if len(args) == 2 and args[0] == "prepare":
            page, files = prepare(guide, args[1])
            print(f"Moved {len(files)} entries to {page.as_posix()}.")
            return 0
    except ValueError as error:
        print(f"::error::{error}.")
        return 1
    print(__doc__, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
