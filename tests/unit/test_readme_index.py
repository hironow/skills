"""Unit tests for scripts/readme_index.py (README blocks from frontmatter).

The skills README keeps its prose by hand; the blocks between the marker
comments are generated from each skill's frontmatter so they cannot drift:
the index (name, first sentence of the description, flags) and the credits
(derived skills with upstream repository, license, and what changed; the
skills whose origin is unconfirmed; the confirmed originals). A derived skill
that lacks the provenance contract is an error, never a blank cell.
"""

from pathlib import Path

import pytest
from readme_index import (
    MissingProvenanceError,
    SkillEntry,
    SkillGroup,
    SkillGroupsError,
    collect,
    main,
    parse_groups,
    render_credits,
    render_index,
    replace_between_markers,
)

DERIVED_MIT = (
    "license: MIT\nmetadata:\n  provenance: derived\n"
    "  upstream: owner/repo@abc1234:skills/beta\n  upstream-license: MIT\n  changes: trimmed\n"
)


def _skill(root: Path, name: str, frontmatter: str) -> None:
    d = root / name
    d.mkdir(parents=True)
    (d / "SKILL.md").write_text(
        f"---\n{frontmatter}---\n\n# {name}\n", encoding="utf-8"
    )


def _entry(name: str, *, user_invoked: bool = False) -> SkillEntry:
    return SkillEntry(
        name=name,
        summary="Does it.",
        user_invoked=user_invoked,
        provenance="original",
        upstream=None,
        upstream_license=None,
        changes=None,
    )


def test_collect_reads_first_sentence_flags_and_provenance(tmp_path: Path) -> None:
    _skill(
        tmp_path,
        "alpha",
        "name: alpha\ndescription: First sentence. Second sentence.\ndisable-model-invocation: true\n",
    )
    _skill(
        tmp_path,
        "beta",
        "name: beta\ndescription: 日本語の一文目。二文目。\n" + DERIVED_MIT,
    )
    entries = collect(tmp_path)
    assert [e.name for e in entries] == ["alpha", "beta"]
    alpha, beta = entries
    assert alpha == SkillEntry(
        name="alpha",
        summary="First sentence.",
        user_invoked=True,
        provenance="unknown",
        upstream=None,
        upstream_license=None,
        changes=None,
    )
    assert beta.summary == "日本語の一文目。"
    assert beta.provenance == "derived"
    assert beta.upstream == "owner/repo@abc1234:skills/beta"
    assert beta.upstream_license == "MIT"
    assert beta.changes == "trimmed"


def test_render_index_links_each_skill_and_marks_flags(tmp_path: Path) -> None:
    _skill(
        tmp_path,
        "alpha",
        "name: alpha\ndescription: Does A.\ndisable-model-invocation: true\n",
    )
    _skill(tmp_path, "beta", "name: beta\ndescription: Does B.\n" + DERIVED_MIT)
    groups = [SkillGroup(title="G", summaries={"alpha": "A.", "beta": "B."})]
    table = render_index(collect(tmp_path), groups)
    assert "| [`alpha`](alpha/SKILL.md) | Does A. | user-invoked |" in table
    assert "| [`beta`](beta/SKILL.md) | Does B. | fork of owner/repo |" in table


def test_parse_groups_keeps_the_order_of_groups() -> None:
    groups = parse_groups(
        '[[group]]\ntitle = "Second letter first"\n[group.skills]\nbeta = "Does B."\n'
        '[[group]]\ntitle = "Then the first"\n[group.skills]\nalpha = "Does A."\n'
    )
    assert groups == [
        SkillGroup(title="Second letter first", summaries={"beta": "Does B."}),
        SkillGroup(title="Then the first", summaries={"alpha": "Does A."}),
    ]


@pytest.mark.parametrize(
    ("listed", "message"),
    [
        ([{"alpha": "Does A."}], "beta: not in any group"),
        ([{"alpha": "A.", "beta": "B.", "gone": "G."}], "gone: no such skill"),
        ([{"alpha": "A.", "beta": "B."}, {"beta": "B."}], "beta: in more than one"),
        ([{"alpha": " ", "beta": "B."}], "alpha: the summary is empty"),
    ],
)
def test_every_skill_is_in_exactly_one_group(
    listed: list[dict[str, str]], message: str
) -> None:
    groups = [SkillGroup(title="G", summaries=summaries) for summaries in listed]
    with pytest.raises(SkillGroupsError, match=message):
        render_index([_entry("alpha"), _entry("beta")], groups)


def test_render_credits_gives_each_derived_skill_its_own_row(tmp_path: Path) -> None:
    _skill(tmp_path, "beta", "name: beta\ndescription: Does B.\n" + DERIVED_MIT)
    assert render_credits(collect(tmp_path)).splitlines()[:3] == [
        "| skill | based on | license | what changed here |",
        "|---|---|---|---|",
        "| [`beta`](beta/SKILL.md) | [owner/repo@abc1234]"
        "(https://github.com/owner/repo/tree/abc1234/skills/beta) | MIT | trimmed |",
    ]


def test_render_credits_sorts_rows_by_upstream_then_skill(tmp_path: Path) -> None:
    """Skills from one upstream stay together; an unknown upstream comes last."""
    for name, upstream in {
        "alpha": "unknown",
        "beta": "owner/repo@abc1234:skills/beta",
        "gamma": "other/repo@0123456:gamma",
        "zeta": "other/repo@0123456:zeta",
    }.items():
        _skill(
            tmp_path,
            name,
            f"name: {name}\ndescription: Does it.\nmetadata:\n"
            f"  provenance: derived\n  upstream: {upstream}\n"
            "  upstream-license: MIT\n  changes: none\n",
        )
    out = render_credits(collect(tmp_path))
    rows = [line.split("|")[1] for line in out.splitlines() if "SKILL.md" in line]
    assert rows == [
        f" [`{n}`]({n}/SKILL.md) " for n in ("gamma", "zeta", "beta", "alpha")
    ]


def test_render_credits_counts_originals_and_names_unconfirmed(tmp_path: Path) -> None:
    for name in ("gamma", "omega"):
        _skill(
            tmp_path,
            name,
            f"name: {name}\ndescription: Does it.\nmetadata:\n  provenance: original\n",
        )
    out = render_credits(collect(tmp_path))
    assert "Skills that are original work: 2." in out
    assert "Origin not confirmed yet" not in out
    _skill(tmp_path, "delta", "name: delta\ndescription: Does D.\n")
    out = render_credits(collect(tmp_path))
    assert "Skills that are original work: 2." in out
    assert "Origin not confirmed yet: `delta`." in out


def test_unknown_upstream_is_rendered_as_unknown(tmp_path: Path) -> None:
    _skill(
        tmp_path,
        "delta",
        "name: delta\ndescription: Does D.\nlicense: Apache-2.0\nmetadata:\n  provenance: derived\n"
        "  upstream: unknown\n  upstream-license: Apache-2.0\n  changes: origin not found\n",
    )
    assert (
        "| [`delta`](delta/SKILL.md) | unknown | Apache-2.0 | origin not found |"
        in render_credits(collect(tmp_path))
    )


def test_gist_upstreams_link_to_the_gist_revision(tmp_path: Path) -> None:
    """`gist:<owner>/<id>@<sha>:<file>` renders gist links, not github.com/tree."""
    _skill(
        tmp_path,
        "jtw",
        "name: jtw\ndescription: Does J.\nmetadata:\n  provenance: derived\n"
        "  upstream: gist:k16shikano/fd287c3133457c4fd8f5601d34aa817d@5ed08e447536:SKILL.md\n"
        "  upstream-license: none\n  changes: frontmatter added\n",
    )
    assert (
        "| [`jtw`](jtw/SKILL.md) | [k16shikano (gist fd287c3@5ed08e447536)]"
        "(https://gist.github.com/k16shikano/fd287c3133457c4fd8f5601d34aa817d/5ed08e447536)"
        " | none | frontmatter added |"
    ) in render_credits(collect(tmp_path))


def test_gist_comment_upstreams_link_to_the_comment(tmp_path: Path) -> None:
    """A path of `comment-<id>` on a gist upstream links to that comment."""
    _skill(
        tmp_path,
        "age",
        "name: age\ndescription: Does A.\nmetadata:\n  provenance: derived\n"
        "  upstream: gist:k16shikano/fd287c3133457c4fd8f5601d34aa817d@5ed08e447536:comment-5678\n"
        "  upstream-license: Unlicense\n  changes: none\n",
    )
    assert (
        "[k16shikano (gist fd287c3@5ed08e447536)]"
        "(https://gist.github.com/k16shikano/fd287c3133457c4fd8f5601d34aa817d#gistcomment-5678)"
    ) in render_credits(collect(tmp_path))


def test_inspired_by_sources_are_credited_for_original_skills(tmp_path: Path) -> None:
    """`metadata.inspired-by` (URLs separated by `; `) is listed under the credits."""
    _skill(
        tmp_path,
        "loop",
        "name: loop\ndescription: Does L.\nlicense: MIT\nmetadata:\n"
        "  provenance: original\n"
        '  inspired-by: "https://example.com/post; https://example.org/review"\n',
    )
    entries = collect(tmp_path)
    assert (
        entries[0].inspired_by == "https://example.com/post; https://example.org/review"
    )
    assert (
        "Original skills whose idea came from a public post or article:\n\n"
        "- [`loop`](loop/SKILL.md): <https://example.com/post>, <https://example.org/review>"
    ) in render_credits(entries)


def test_derived_skill_without_contract_is_an_error(tmp_path: Path) -> None:
    _skill(
        tmp_path,
        "beta",
        "name: beta\ndescription: Does B.\nmetadata:\n  provenance: derived\n",
    )
    with pytest.raises(MissingProvenanceError, match="beta"):
        render_credits(collect(tmp_path))


def test_replace_between_markers_keeps_prose() -> None:
    doc = "intro\n<!-- skills-index:start -->\nold\n<!-- skills-index:end -->\noutro\n"
    out = replace_between_markers(doc, "skills-index", "new")
    assert (
        out
        == "intro\n<!-- skills-index:start -->\nnew\n<!-- skills-index:end -->\noutro\n"
    )


def test_replace_between_markers_requires_both_markers() -> None:
    with pytest.raises(ValueError, match="skills-index"):
        replace_between_markers("no markers here\n", "skills-index", "new")


def test_main_writes_and_check_detects_drift(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    _skill(tmp_path, "alpha", "name: alpha\ndescription: Does A.\n")
    groups = tmp_path / "scripts" / "skill_groups.toml"
    groups.parent.mkdir()
    listed = '[[group]]\ntitle = "All"\n[group.skills]\nalpha = "Does A."\n'
    groups.write_text(listed, encoding="utf-8")
    readme = tmp_path / "README.md"
    readme.write_text(
        "# skills\n\n<!-- skills-index:start -->\n<!-- skills-index:end -->\n\n"
        "<!-- credits:start -->\n<!-- credits:end -->\n",
        encoding="utf-8",
    )
    args = ["--skills-dir", str(tmp_path), "--readme", str(readme)]
    assert main(args) == 0
    assert "[`alpha`](alpha/SKILL.md)" in readme.read_text(encoding="utf-8")
    assert main([*args, "--check"]) == 0
    _skill(tmp_path, "zeta", "name: zeta\ndescription: Does Z.\n")
    assert main([*args, "--check"]) == 1
    assert "zeta: not in any group" in capsys.readouterr().out
    groups.write_text(listed + 'zeta = "Does Z."\n', encoding="utf-8")
    assert main([*args, "--check"]) == 1
    assert main(args) == 0
    assert main([*args, "--check"]) == 0


def test_collect_reads_metadata_with_a_trailing_comment(tmp_path: Path) -> None:
    _skill(
        tmp_path,
        "beta",
        "name: beta\ndescription: Does B.\nmetadata: # provenance\n  provenance: original\n",
    )
    assert collect(tmp_path)[0].provenance == "original"
