# Handover

**Last updated:** 2026-12-02 23:30 (JST)
**Updated by:** Claude Code session 71fc108e-0be3-4cf2-a18f-061f07a5603e (working in hironow/skills)

## Current State

45 skill directories, each with a `SKILL.md`; `README.md` indexes them in generated tables and credits the upstream of every derived skill. `just check` (ruff, ty, tests, `audit`, `readme-check`) passed on `main` at `3bfa5cf` (#43). The repository has been public since 2026-09-07.

The repository is switching to trunk-based development with a commit queue (#44, owner ruling 2026-12-02): no pull requests; commits land on `main` only through `queue/*` refs that `tbd-verify` (`just check`) checks before a bot fast-forwards `main`. The adoption commit goes in as the last pull request, after the owner's review. Draft PR #42 (`feat/code-ssot-governance`) was closed and its branch deleted on the owner's decision. Dependabot is removed with the adoption commit; dependency updates are ordinary commits.

`provable-glossary` arrived in #18 and was reworked in #19–#30 (2026-11-13 and 2026-11-14). Its source of truth is the private repository `m4k3-co/spec-ddd` (`skills/provable-glossary/`); this copy is written by `just skill-export` there and must not be edited here first. Its contract tests are `tests/unit/test_provable_glossary_contract.py`.

The history before 2026-11 (de-cruft pass, English rewrites, provenance of the derived skills, tooling move from dotfiles) is in `git log` and the merged pull requests #2–#17.

## In Progress

Trunk-based development adoption (#44). Remaining steps, all the owner's:

1. Review and squash-merge the adoption pull request.
2. In the local checkout: `git switch main && git pull --rebase && bash .tbd/bin/setup-local.sh`.
3. `bash .tbd/bin/apply-github.sh` (disables pull requests and Dependabot security updates, creates the rulesets and labels).
4. Check that an unverified push to `main` and a new branch are both rejected, then land the first change through the queue: delete `.github/workflows/ci.yaml` (its `just check` now runs in `tbd-queue`) with `Closes #44`, approve it with `/tbd approve <sha>` on #44, and check that `last-green` moves to the new `main`.

## Next Actions

1. When `provable-glossary` changes, change `m4k3-co/spec-ddd` first, run `just skill-export <this checkout>` there, then land the result here with `git land`. An export over `TBD_MAX_LINES` / `TBD_MAX_FILES` waits in the queue for the owner's `/tbd approve`, or the owner adds both `TBD-Large-Change:` and `Reviewed-by:` trailers (an agent's commit carries `Assisted-by:`, so `TBD-Large-Change:` alone is not enough).
2. After any land, refresh the agent homes from dotfiles: `just skills-update`, then `just audit-consumers` here (0 findings expected).
3. `develop-web-game` ships an Apache-2.0 `LICENSE.txt` whose origin is unknown (`upstream: unknown`); name the source if it ever turns up.

## Known Risks / Blockers

- `docs/intent.md` still describes a dotfiles `skills/` submodule and an open question about going public. Both are out of date (the submodule was retired by dotfiles ADR 0043; the repository is public). Updating the intent is the requester's call; only the pull-request constraint was changed (2026-12-02, #44).
- Agents push with the owner's GitHub account. GitHub cannot tell agent from owner, so `Reviewed-by:` and `/tbd approve` are kept human-only by the git hooks and the Claude Code guard alone, and pi, Codex, and Gemini do not get the Claude Code guard (the git hooks and the queue still apply). A machine account listed in `TBD_AGENT_LOGINS` would close this.
- Dependabot is gone: nothing proposes dependency or GitHub Actions pin updates any more. The seven-day release-age limit in `pyproject.toml` still applies to uv.
- `.tbd/bin/build.sh` runs `tbd-verify` and post-land builds once, without the skill's default retry (owner rule: no retries in CI). A flaky test turns the queue or the trunk red instead of being reported as flaky.
- `bunx skills check` and `update` rewrite the store copy of any skill the CLI tracks, including forks it once installed. Compare a fork against a scratch clone of its upstream before running them.
- `just audit-consumers` can only run on the machine that hosts the agent homes; CI does not run it.
- A `: ` inside a frontmatter value makes Claude Code drop that skill's frontmatter. Quote the value or rephrase it (#13). The `provable-glossary` checks in spec-ddd do not catch this.

## Context the Next Actor Needs

- Each skill is self-contained: `<skill-name>/SKILL.md` with YAML frontmatter (`name`, `description`, optional `license`, `metadata.provenance` / `upstream` / `changes`); some include `references/`, `templates/`, `assets/`, `scripts/`.
- Third-party skills live outside this repository (installed with `bunx skills`, declared in dotfiles `dump/harness/skill-lock.json`). A lock-managed name reappearing here fails `just skills-lock-check` in dotfiles.
- Changing a description changes the generated `README.md`; run `just readme-index` and commit both, or `readme-check` fails in CI (#30).
- Every change, Markdown included, runs the full `just check` in the queue (`TBD_SKIP_BUILD_PATHS` is empty), because the skills are Markdown.
- Routing between overlapping skills is measured in a fresh session (`claude -p` or `pi -p`); a session that already discussed a skill keeps naming it.
- `cloudflare-deploy/references/` is vendored Cloudflare documentation and is exempt from the emoji rule.

## Relevant Files and Commands

- `README.md` — conventions, the "Changing a skill" steps, the "Maintaining" recipe table, and the generated index and credits tables.
- `<skill-name>/SKILL.md` — skill definition.
- `.tbd/config` — the trunk-based development policy; `.tbd/bin/land.sh` (`git land`) is the only way onto `main`.
- `just check` — the full local gate (the same command `tbd-verify` runs).
- `just compare <fork> /abs/upstream` — fork-versus-upstream pass.
- `just audit-consumers` — are the agent homes up to date?
- In dotfiles: `just skills-update`, `just skills-place`, `just dump-skills-lock`, `just skills-lock-check`, and `docs/agents/skills-maintenance.md`.
