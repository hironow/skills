#!/usr/bin/env python3
"""Regenerate the generated tables of this repository's README from frontmatter.

The README's prose is written by hand; the blocks between marker comments are
generated so they cannot drift from the skills:

    <!-- skills-index:start --> ... <!-- skills-index:end -->
    <!-- credits:start -->      ... <!-- credits:end -->

The index lists every skill with the first sentence of its description and
flags (`user-invoked`, `fork of <repo>`). The credits block has one row per
derived skill: a link to the upstream path at the compared revision, its
license, and what changed here. All of it comes from the provenance contract in
frontmatter (`metadata.provenance`, `metadata.upstream`,
`metadata.upstream-license`, `metadata.changes`). A derived skill missing part
of the contract is an error, never a blank cell.

`scripts/skill_groups.toml` puts every skill into exactly one group, with one line
about it for people. A skill that is missing there is an error.

`--check` compares the regenerated README with the file and exits 1 on drift.
"""

from __future__ import annotations

import argparse
import re
import sys
import tomllib
from collections import Counter
from dataclasses import dataclass
from pathlib import Path

from console import utf8_stdout
from frontmatter import read_skill, skill_dirs

MAX_SUMMARY = 140
# `owner/repo@sha:path` for a GitHub repository, `gist:owner/id@sha:file` for a gist
UPSTREAM_RE = re.compile(
    r"^(?P<gist>gist:)?(?P<repo>[\w.-]+/[\w.-]+)@(?P<sha>[0-9a-f]{7,40}):(?P<path>.+)$"
)


class MissingProvenanceError(ValueError):
    """A derived skill lacks part of the provenance contract."""


class SkillGroupsError(ValueError):
    """`skill_groups.toml` does not list every skill exactly once."""


@dataclass(frozen=True)
class SkillGroup:
    title: str
    summaries: dict[str, str]


@dataclass(frozen=True)
class SkillEntry:
    name: str
    summary: str
    user_invoked: bool
    provenance: str
    upstream: str | None
    upstream_license: str | None
    changes: str | None
    inspired_by: str | None = None


def first_sentence(description: str) -> str:
    text = " ".join(description.split())
    m = re.search(r"(?:\.\s|。)", text)
    sentence = text[: m.end()].strip() if m else text
    if len(sentence) > MAX_SUMMARY:
        sentence = sentence[: MAX_SUMMARY - 3].rstrip() + "…"
    return sentence


def parse_groups(text: str) -> list[SkillGroup]:
    return [
        SkillGroup(title=group["title"], summaries=group["skills"])
        for group in tomllib.loads(text)["group"]
    ]


def collect(root: Path) -> list[SkillEntry]:
    entries: list[SkillEntry] = []
    for skill in skill_dirs(root):
        fm, _ = read_skill(skill)
        meta = fm.get("metadata")
        meta = meta if isinstance(meta, dict) else {}
        entries.append(
            SkillEntry(
                name=skill.name,
                summary=first_sentence(str(fm.get("description", ""))),
                user_invoked=str(fm.get("disable-model-invocation", "")).lower()
                == "true",
                provenance=str(meta.get("provenance") or "unknown"),
                upstream=str(meta["upstream"]) if meta.get("upstream") else None,
                upstream_license=str(meta["upstream-license"])
                if meta.get("upstream-license")
                else None,
                changes=str(meta["changes"]) if meta.get("changes") else None,
                inspired_by=str(meta["inspired-by"])
                if meta.get("inspired-by")
                else None,
            )
        )
    return entries


def _flags(entry: SkillEntry) -> str:
    flags: list[str] = []
    if entry.user_invoked:
        flags.append("user-invoked")
    if entry.provenance == "derived":
        m = UPSTREAM_RE.match(entry.upstream or "")
        if not m:
            flags.append("derived (origin unknown)")
        elif m.group("gist"):
            flags.append(f"fork of {m.group('repo').split('/')[0]} (gist)")
        else:
            flags.append(f"fork of {m.group('repo')}")
    return ", ".join(flags)


def _cell(text: str) -> str:
    return text.replace("|", "\\|")


def _skill_link(name: str) -> str:
    return f"[`{name}`]({name}/SKILL.md)"


def _check_groups(entries: list[SkillEntry], groups: list[SkillGroup]) -> None:
    names = {e.name for e in entries}
    listed = Counter(name for g in groups for name in g.summaries)
    problems = [
        *(f"{n}: not in any group" for n in sorted(names - listed.keys())),
        *(f"{n}: no such skill" for n in sorted(listed.keys() - names)),
        *(f"{n}: in more than one group" for n, count in listed.items() if count > 1),
        *(
            f"{name}: the summary is empty"
            for g in groups
            for name, summary in g.summaries.items()
            if not summary.strip()
        ),
    ]
    if problems:
        raise SkillGroupsError("; ".join(problems))


def render_index(entries: list[SkillEntry], groups: list[SkillGroup]) -> str:
    _check_groups(entries, groups)
    rows = [
        f"| {_skill_link(e.name)} | {_cell(e.summary)} | {_flags(e)} |" for e in entries
    ]
    return "| skill | what it does | notes |\n|---|---|---|\n" + "\n".join(rows)


def _upstream_link(upstream: str) -> str:
    """`[owner/repo@sha](url of the compared path)`, or `unknown`."""
    m = UPSTREAM_RE.match(upstream)
    if not m:
        return "unknown"
    repo, sha, path = m.group("repo"), m.group("sha"), m.group("path")
    if not m.group("gist"):
        return f"[{repo}@{sha}](https://github.com/{repo}/tree/{sha}/{path})"
    owner, gist_id = repo.split("/", 1)
    page = (
        f"#gistcomment-{path.removeprefix('comment-')}"
        if path.startswith("comment-")
        else f"/{sha}"
    )
    return f"[{owner} (gist {gist_id[:7]}@{sha})](https://gist.github.com/{repo}{page})"


def _upstream_order(entry: SkillEntry) -> tuple[bool, str, str]:
    """Skills from one upstream stay together; unknown upstreams come last."""
    m = UPSTREAM_RE.match(entry.upstream or "")
    return (m is None, m.group("repo").lower() if m else "", entry.name)


def _credits_row(entry: SkillEntry) -> str:
    if not (entry.upstream and entry.upstream_license and entry.changes):
        raise MissingProvenanceError(
            f"{entry.name}: a derived skill needs metadata.upstream, "
            "metadata.upstream-license, and metadata.changes"
        )
    return (
        f"| {_skill_link(entry.name)} | {_upstream_link(entry.upstream)} "
        f"| {_cell(entry.upstream_license)} | {_cell(entry.changes)} |"
    )


def render_credits(entries: list[SkillEntry]) -> str:
    """One row per derived skill, then the originals and where their ideas came from."""
    derived = [e for e in entries if e.provenance == "derived"]
    unconfirmed = [f"`{e.name}`" for e in entries if e.provenance == "unknown"]
    originals = sum(e.provenance == "original" for e in entries)
    inspired = [
        f"- {_skill_link(e.name)}: "
        + ", ".join(f"<{url.strip()}>" for url in e.inspired_by.split(";"))
        for e in entries
        if e.inspired_by
    ]
    blocks: list[str] = []
    if derived:
        rows = [_credits_row(e) for e in sorted(derived, key=_upstream_order)]
        header = (
            "| skill | based on | license | what changed here |\n|---|---|---|---|\n"
        )
        blocks.append(header + "\n".join(rows))
    if unconfirmed:
        blocks.append(f"Origin not confirmed yet: {', '.join(unconfirmed)}.")
    blocks.append(f"Skills that are original work: {originals}.")
    if inspired:
        blocks.append("Original skills whose idea came from a public post or article:")
        blocks.append("\n".join(inspired))
    return "\n\n".join(blocks)


def replace_between_markers(doc: str, marker: str, content: str) -> str:
    start, end = f"<!-- {marker}:start -->\n", f"<!-- {marker}:end -->"
    i, j = doc.find(start), doc.find(end)
    if i < 0 or j < 0 or j < i:
        raise ValueError(f"README is missing the {marker} markers")
    return doc[: i + len(start)] + content.rstrip("\n") + "\n" + doc[j:]


def render_readme(doc: str, entries: list[SkillEntry], groups: list[SkillGroup]) -> str:
    doc = replace_between_markers(doc, "skills-index", render_index(entries, groups))
    return replace_between_markers(doc, "credits", render_credits(entries))


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    root = Path(__file__).resolve().parents[1]
    parser.add_argument("--skills-dir", type=Path, default=root)
    parser.add_argument(
        "--readme", type=Path, default=None, help="defaults to <skills-dir>/README.md"
    )
    parser.add_argument(
        "--check", action="store_true", help="exit 1 if the README would change"
    )
    args = parser.parse_args(argv)
    readme: Path = args.readme or args.skills_dir / "README.md"
    current = readme.read_text(encoding="utf-8")
    groups_file: Path = args.skills_dir / "scripts" / "skill_groups.toml"
    try:
        rendered = render_readme(
            current,
            collect(args.skills_dir),
            parse_groups(groups_file.read_text(encoding="utf-8")),
        )
    except SkillGroupsError as e:
        sys.stdout.write(f"❌ {groups_file}: {e}\n")
        return 1
    if args.check:
        if rendered != current:
            sys.stdout.write(f"❌ {readme} is out of date; run `just readme-index`\n")
            return 1
        sys.stdout.write(f"✅ {readme} matches the skills\n")
        return 0
    if rendered != current:
        readme.write_text(rendered, encoding="utf-8")
    sys.stdout.write(f"✅ regenerated tables in {readme}\n")
    return 0


if __name__ == "__main__":
    utf8_stdout()
    sys.exit(main())
