# skills

![trunk-based: queue](.tbd/badge.svg) [![tbd-trunk](https://github.com/hironow/skills/actions/workflows/tbd-trunk.yaml/badge.svg)](https://github.com/hironow/skills/actions/workflows/tbd-trunk.yaml)

A personal collection of agent skills: 49 skills, one directory each, with a `SKILL.md` (YAML frontmatter plus instructions) and, where useful, `references/`, `templates/`, `assets/`, or `scripts/`. They follow the [Agent Skills](https://agentskills.io/specification) layout and are read by Claude Code, pi, Codex, and Gemini. The top-level `scripts/`, `tests/`, and `docs/` directories are not skills; they hold the maintenance tooling (see [Maintaining](#maintaining)) and the repository docs.

## How this repository is used

Every agent home consumes this repository through the [`bunx skills`](https://skills.sh/) CLI, like any other skills source: `bunx skills add hironow/skills -g -s '*' -y -a universal` puts the skills into the CLI store (`~/.agents/skills`, which pi reads directly), and [hironow/dotfiles](https://github.com/hironow/dotfiles) declares them in `dump/harness/skill-lock.json` and links each one into `~/.claude*/skills`, `~/.codex/skills`, and `~/.gemini/skills` with `just skills-place` (relative symlinks into the store; tracked copies where symlinks are unavailable). After a change merges here, `just skills-update` in dotfiles refreshes the store and re-places the homes. When a third-party skill has the same name as one of ours, ours wins (dotfiles ADR 0043). dotfiles no longer carries this repository as a submodule.

Third-party skills are not vendored here; they are declared in the same lock. The skills here that started as a copy of an upstream skill record the compared upstream revision in `metadata.upstream` so the next comparison has a baseline (see [Credits](#credits)).

## Conventions

- Skills are written in English. The Japanese-writing skills (`japanese-tech-writing`, `argument-gap-edit`, `fallacy-check`) are the exception and stay in Japanese.
- Anything the skill prints or fills in for a person stays in the language that person reads: `templates/`, `assets/`, Slack message bodies, user-facing report formats, and setup notices are Japanese where the teams are Japanese. Japanese trigger phrases inside a `description` are kept so the skill still fires on Japanese requests.
- `name` matches the directory name. `description` says what the skill does and when to use it, names the sibling skill when two could compete for the same request, and stays under 1024 characters.
- `disable-model-invocation: true` marks skills that are only run when the user invokes them by name.
- No emoji in instruction text; markers are words (for example "(gate)", "Score 0/1/2").
- Commands follow the operator's tooling rules: `uv` for Python, `bun` / `bunx` for Node, `just` as the task runner.
- Style reference for writing a skill: [`writing-great-skills`](writing-great-skills/SKILL.md). Creating or iterating on a skill with test cases is delegated to the upstream anthropics `skill-creator`, installed via `bunx skills`.

## Changing a skill

1. Work on `main` (no branches; run `bash .tbd/bin/tbd setup` once after cloning), edit, and run `just check` (see [Maintaining](#maintaining)). After adding or removing a skill, update `scripts/skill_groups.toml`. After that, or after re-sourcing a skill, run `just readme-index` and commit the regenerated tables with the change.
2. Land small commits that reference an issue with `git land` (`.tbd/bin/tbd land`): it pushes to a `queue/*` ref, CI (`tbd-verify`) runs the same `just check` on that exact commit, and a bot fast-forwards `main`. This repository uses trunk-based development: no pull requests, and `main` is not pushed to directly. Commits that touch a path in `policy.sensitive_paths` (`.tbd/config.yaml`) or exceed the size limit need the owner's approval: they wait in the queue until the owner comments `/tbd approve <sha>` (all 40 digits) on the issue, unless the owner already added a `Reviewed-by:` trailer (plus `TBD-Large-Change:` for size).
3. In dotfiles run `just skills-update` (store refresh + re-place); `just audit-consumers` here shows whether every home resolves to the new bytes.
4. When a skill overlaps with an installed third-party skill, compare the two (`just compare <fork> <upstream-clone>`, then an independent reader) and keep one, or make the two descriptions mutually exclusive.

## Maintaining

The tooling lives in `scripts/` and is stdlib-only, so a plain `python3 scripts/audit.py` works in any clone; `uv sync` adds pytest, and the `just` recipes bring in ruff and ty (the `lint` dependency group) when they run them. This repository's uv project and committed lock use public PyPI, with a relative seven-day release-age limit except for the pinned Ruff and ty quality gates. Public metadata and hashes do not certify any older Flatt artifact as malware-free. The earlier mirror requirement cited dotfiles ADR 0028; this repository's change does not itself supersede that separate Accepted record.

| recipe | what it does |
|---|---|
| `just check` | the local gate CI runs: `lint` + `test` + `audit` + `readme-check` |
| `just audit` | structural audit of every skill: frontmatter (`name` = directory, `description` ≤ 1024 chars, parseable YAML), relative links and `#anchors`, balanced code fences, emoji markers, the language rule, and the provenance contract (`metadata.provenance` / `upstream` / `upstream-license` / `changes`, bundled LICENSE) |
| `just audit-consumers` | the audit plus a byte comparison against every agent home (through the symlinks the dotfiles `skills-place` recipe creates), and dangling-symlink detection; depends on the machine, so it is not part of `check` |
| `just readme-index` / `just readme-check` | regenerate the generated blocks below from frontmatter and `scripts/skill_groups.toml` / fail if they are stale |
| `just compare <dir>...` | quantitative comparison of skill versions (fork first, then upstream copies): sizes, description length, tooling-rule violations, body diff |
| `just test`, `just lint`, `just fmt` | the tooling's own unit tests, ruff + ty (warnings are errors), ruff format |

The procedure around these recipes (judging a fork against its upstream, retiring a skill from the agent homes, the provenance contract in detail) is documented in dotfiles as `docs/agents/skills-maintenance.md`.

### Refreshing the agent homes

The homes are symlinks into the CLI store, so nothing is copied by hand: `just skills-update` in dotfiles (or `bunx skills update -g -y` followed by `just skills-place`) brings every home to the merged revision. `just audit-consumers` then confirms that each home resolves every skill to bytes identical to this checkout and reports dangling links.

## Skills

Generated by `just readme-index` from `scripts/skill_groups.toml` and each skill's frontmatter; do not edit by hand.

<!-- skills-index:start -->
49 skills. An agent starts a skill by itself when your request matches it. A skill marked *By name only* starts only when you name it.

### Plan and design

| skill | what it does |
|---|---|
| [`decision-mapping`](decision-mapping/SKILL.md) | Turn a loose idea into an ordered map of tickets, then settle them one at a time. *By name only.* |
| [`decision-record-governance`](decision-record-governance/SKILL.md) | Write and replace decision records (ADR, PDR), and check them against each other. |
| [`design-an-interface`](design-an-interface/SKILL.md) | Compare several very different interface designs for one module. |
| [`provable-glossary`](provable-glossary/SKILL.md) | Turn a business glossary into a specification that Lean and Quint check. |
| [`reframe`](reframe/SKILL.md) | Learn the expert words for what you are building, and rewrite its description with them. *By name only.* |
| [`request-refactor-plan`](request-refactor-plan/SKILL.md) | Plan a refactor in tiny commits through an interview, and file it as a GitHub issue. |
| [`to-issues`](to-issues/SKILL.md) | Split a plan, spec, or PRD into issues that can each be picked up on their own. *By name only.* |
| [`to-prd`](to-prd/SKILL.md) | Turn the current conversation into a PRD in the issue tracker. *By name only.* |
| [`ubiquitous-language`](ubiquitous-language/SKILL.md) | Extract a glossary of domain terms from the conversation, and flag ambiguous ones. *By name only.* |
| [`zoom-out`](zoom-out/SKILL.md) | Get a map of the code around the part you are looking at. *By name only.* |

### Build and deploy

| skill | what it does |
|---|---|
| [`cloudflare-deploy`](cloudflare-deploy/SKILL.md) | Deploy apps and infrastructure to Cloudflare. |
| [`develop-web-game`](develop-web-game/SKILL.md) | Build a web game in small steps, and test each step with Playwright. |
| [`gcp-serverless-appdev`](gcp-serverless-appdev/SKILL.md) | Design, write, and deploy serverless apps on Google Cloud. |
| [`gcp-serverless-tf`](gcp-serverless-tf/SKILL.md) | Write Terraform or OpenTofu configuration for serverless systems on Google Cloud. |
| [`jupyter-notebook`](jupyter-notebook/SKILL.md) | Create and edit Jupyter notebooks for experiments and tutorials. |
| [`openai-docs`](openai-docs/SKILL.md) | Answer questions about OpenAI products from the official docs, with citations. |
| [`xcodebuildmcp-cli`](xcodebuildmcp-cli/SKILL.md) | Build, test, run, and debug apps for Apple platforms with the XcodeBuildMCP CLI. |

### Test, debug, and review

| skill | what it does |
|---|---|
| [`core-shell-gate`](core-shell-gate/SKILL.md) | Check in CI that core packages stay pure and that shell packages make no hidden decisions. |
| [`diagnose`](diagnose/SKILL.md) | Find the cause of a hard bug or a slowdown, and fix it with a regression test. |
| [`dogfood`](dogfood/SKILL.md) | Explore a running web app in a browser, and report problems with screenshots and videos. |
| [`mutation-sweep`](mutation-sweep/SKILL.md) | Break the code's comparisons one at a time to see whether the tests notice. |
| [`playwright-cli`](playwright-cli/SKILL.md) | Control a browser from the command line: click, fill in forms, take screenshots, read data. |
| [`qa`](qa/SKILL.md) | Report bugs in conversation, and let the agent file them as GitHub issues. |
| [`review`](review/SKILL.md) | Review the changes since a commit or branch against the coding standards and against the spec. |
| [`verification-discipline`](verification-discipline/SKILL.md) | Check work without fooling yourself: your own, a reviewer's, or another agent's. |

### Security

| skill | what it does |
|---|---|
| [`add-guard-protection`](add-guard-protection/SKILL.md) | Protect code that no HTTP request reaches, such as agent tools and queue workers, with Arcjet. |
| [`add-request-protection`](add-request-protection/SKILL.md) | Protect HTTP routes with Arcjet: rate limits, bot detection, email validation. |
| [`security-best-practices`](security-best-practices/SKILL.md) | Review Python, JavaScript/TypeScript, or Go code against security best practices. |
| [`security-ownership-map`](security-ownership-map/SKILL.md) | Find out from the git history who knows the sensitive code, and where only one person does. |
| [`security-threat-model`](security-threat-model/SKILL.md) | Write a threat model of a repository: trust boundaries, assets, abuse paths, mitigations. |

### Git and GitHub

| skill | what it does |
|---|---|
| [`gh-address-comments`](gh-address-comments/SKILL.md) | Work through the review comments on the current branch's pull request. |
| [`gh-fix-ci`](gh-fix-ci/SKILL.md) | Find out why a pull request's GitHub Actions checks fail, and fix them once you approve the plan. |
| [`trunk-based-development`](trunk-based-development/SKILL.md) | Run a GitHub repository without pull requests: changes reach `main` through a commit queue. |
| [`update-submodule-changelog`](update-submodule-changelog/SKILL.md) | Update `docs/changelogs.md` after git submodules change. |
| [`yeet`](yeet/SKILL.md) | Stage, commit, push, and open a pull request in one go. |

### Writing and notes

| skill | what it does |
|---|---|
| [`argument-gap-edit`](argument-gap-edit/SKILL.md) | Repair weak arguments and gaps in a Japanese book manuscript. |
| [`brand-legal-review`](brand-legal-review/SKILL.md) | Review company statements and policies for legal risk without losing the community's trust. |
| [`edit-article`](edit-article/SKILL.md) | Restructure and tighten an article draft. *By name only.* |
| [`fallacy-check`](fallacy-check/SKILL.md) | Point out logical fallacies in a text without rewriting it. |
| [`japanese-tech-writing`](japanese-tech-writing/SKILL.md) | Write and polish Japanese technical documents and books by a fixed style guide. |
| [`obsidian-vault`](obsidian-vault/SKILL.md) | Find, create, and organize notes in an Obsidian vault. |

### Working with agents

| skill | what it does |
|---|---|
| [`agents-md-triage`](agents-md-triage/SKILL.md) | Audit `AGENTS.md`, `CLAUDE.md`, and similar files, and plan how to shorten them. |
| [`caveman`](caveman/SKILL.md) | Make the agent answer in very few words and stay technically exact. |
| [`intent-handover-governance`](intent-handover-governance/SKILL.md) | Keep two files that carry work from one session to the next: why we do it, and where it stands. |
| [`manager-loop`](manager-loop/SKILL.md) | Run a build that takes hours: one agent manages, another implements phase by phase. |
| [`writing-great-skills`](writing-great-skills/SKILL.md) | Learn how to write a skill that behaves predictably. *By name only.* |

### Images and screenshots

| skill | what it does |
|---|---|
| [`hatch-pet`](hatch-pet/SKILL.md) | Create and repair animated pets for Codex. |
| [`imagegen`](imagegen/SKILL.md) | Generate and edit images with the OpenAI Image API. |
| [`screenshot`](screenshot/SKILL.md) | Take a screenshot of the desktop, a window, or a region. |
<!-- skills-index:end -->

## Credits

Skills that started from someone else's work keep that work's license file in their directory and record the compared upstream revision, its license, and what changed here in frontmatter (`metadata.provenance`, `metadata.upstream`, `metadata.upstream-license`, `metadata.changes`). Files that differ from the upstream revision carry a modification notice at the top. Everything else is original work (`metadata.provenance: original`, `license: MIT`) released under the [MIT License](LICENSE); an original skill whose idea came from a public post or article names it in `metadata.inspired-by` and is listed below the table. This block is generated from that frontmatter, one row per skill; each row links to the exact upstream path and revision the skill was compared against.

<!-- credits:start -->
| skill | based on | license | what changed here |
|---|---|---|---|
| [`add-guard-protection`](add-guard-protection/SKILL.md) | [arcjet/arcjet-plugin@2c95022](https://github.com/arcjet/arcjet-plugin/tree/2c95022/plugins/arcjet/skills/add-guard-protection) | Apache-2.0 | description made mutually exclusive with add-request-protection; bunx / bun add / uv add instead of npx / npm install / pip install; content predates the current upstream layout |
| [`add-request-protection`](add-request-protection/SKILL.md) | [arcjet/arcjet-plugin@2c95022](https://github.com/arcjet/arcjet-plugin/tree/2c95022/plugins/arcjet/skills/protect-route) | Apache-2.0 | description made mutually exclusive with add-guard-protection; bunx instead of npx; content predates the current upstream layout, where the skill is now named protect-route |
| [`xcodebuildmcp-cli`](xcodebuildmcp-cli/SKILL.md) | [cameroncooke/XcodeBuildMCP@e6ef59b](https://github.com/cameroncooke/XcodeBuildMCP/tree/e6ef59b/skills/xcodebuildmcp-cli) | MIT | bun add -g instead of npm install -g; otherwise identical to the official CLI skill |
| [`reframe`](reframe/SKILL.md) | [cursor/plugins@67f6abc](https://github.com/cursor/plugins/tree/67f6abc/pstack/skills/reframe) | MIT | unchanged apart from the provenance frontmatter; user-invoked upstream (/reframe) |
| [`caveman`](caveman/SKILL.md) | [JuliusBrussee/caveman@5184b3d](https://github.com/JuliusBrussee/caveman/tree/5184b3d/skills/caveman) | MIT | SKILL.md rewritten and de-crufted; only the skill is vendored, not the caveman tooling |
| [`argument-gap-edit`](argument-gap-edit/SKILL.md) | [k16shikano (gist fd287c3@5ed08e447536)](https://gist.github.com/k16shikano/fd287c3133457c4fd8f5601d34aa817d#gistcomment-6201959) | Unlicense | identical to the skill k16shikano posted as a comment on the japanese-tech-writing gist (2026-06-16) except the description, which gained trigger phrases and the sibling pointers in #7 |
| [`japanese-tech-writing`](japanese-tech-writing/SKILL.md) | [k16shikano (gist fd287c3@5ed08e447536)](https://gist.github.com/k16shikano/fd287c3133457c4fd8f5601d34aa817d/5ed08e447536) | Unlicense | identical to the gist revision (which already carries the frontmatter) except the description, which gained the pointer to the sibling edit-article skill in #7 |
| [`decision-mapping`](decision-mapping/SKILL.md) | [mattpocock/skills@b38badf](https://github.com/mattpocock/skills/tree/b38badf/skills/in-progress/decision-mapping) | MIT | keeps three ticket types (upstream later added Task); 'sized to one 100K token session' became 'resolvable within a single agent session'; renamed upstream to wayfinder |
| [`design-an-interface`](design-an-interface/SKILL.md) | [mattpocock/skills@f958fa1](https://github.com/mattpocock/skills/tree/f958fa1/skills/deprecated/design-an-interface) | MIT | harness-neutral sub-agent spawning (one Agent call each, in a single message), one 'don't' bullet dropped, the effort criterion reworded; deprecated upstream |
| [`diagnose`](diagnose/SKILL.md) | [mattpocock/skills@3cca18b](https://github.com/mattpocock/skills/tree/3cca18b/skills/engineering/diagnosing-bugs) | MIT | from diagnosing-bugs: de-crufted, then Redact / loop completion gate / Minimise ported back; glossary grounding instead of CONTEXT.md; guarded architecture hand-off |
| [`edit-article`](edit-article/SKILL.md) | [mattpocock/skills@f958fa1](https://github.com/mattpocock/skills/tree/f958fa1/skills/personal/edit-article) | MIT | description names the Japanese sibling skills; the 240-characters-per-paragraph rule became 'keep paragraphs short, one idea per paragraph' |
| [`obsidian-vault`](obsidian-vault/SKILL.md) | [mattpocock/skills@f958fa1](https://github.com/mattpocock/skills/tree/f958fa1/skills/personal/obsidian-vault) | MIT | the vault root comes from $OBSIDIAN_VAULT (asked once if unset) instead of the hardcoded /mnt/d/Obsidian Vault/AI Research/ path |
| [`qa`](qa/SKILL.md) | [mattpocock/skills@f958fa1](https://github.com/mattpocock/skills/tree/f958fa1/skills/deprecated/qa) | MIT | the interview step asks only the questions needed to file a reproducible issue instead of capping at 2-3, and the 'do NOT over-interview' line was dropped (2026-09-02 de-cruft); deprecated upstream |
| [`request-refactor-plan`](request-refactor-plan/SKILL.md) | [mattpocock/skills@f958fa1](https://github.com/mattpocock/skills/tree/f958fa1/skills/deprecated/request-refactor-plan) | MIT | shorter wording of the interview step and of the plan output (2026-09-02 de-cruft); deprecated upstream |
| [`review`](review/SKILL.md) | [mattpocock/skills@3cca18b](https://github.com/mattpocock/skills/tree/3cca18b/skills/engineering/code-review) | MIT | from code-review: PRD vocabulary, harness-neutral spawn wording, ask-the-user fallback for the issue tracker, trimmed description; the sub-agent word budgets were ported back |
| [`to-issues`](to-issues/SKILL.md) | [mattpocock/skills@c5a4a8c](https://github.com/mattpocock/skills/tree/c5a4a8c/skills/engineering/to-issues) | MIT | taken before upstream's Process/Reference split: vertical-slice rules inline, no wide-refactor expand-contract section, no native sub-issue linking; deleted upstream in #464 |
| [`to-prd`](to-prd/SKILL.md) | [mattpocock/skills@3cca18b](https://github.com/mattpocock/skills/tree/3cca18b/skills/engineering/to-spec) | MIT | renamed from to-spec: the artifact is a PRD published to the project tracker; lightly edited |
| [`ubiquitous-language`](ubiquitous-language/SKILL.md) | [mattpocock/skills@f958fa1](https://github.com/mattpocock/skills/tree/f958fa1/skills/deprecated/ubiquitous-language) | MIT | unchanged apart from the provenance frontmatter; deprecated upstream |
| [`writing-great-skills`](writing-great-skills/SKILL.md) | [mattpocock/skills@6bcbcb0](https://github.com/mattpocock/skills/tree/6bcbcb0/skills/productivity/writing-great-skills) | MIT | unchanged apart from the provenance frontmatter (SKILL.md, GLOSSARY.md, agents/openai.yaml identical); renamed upstream to writing-for-agents in #763 |
| [`zoom-out`](zoom-out/SKILL.md) | [mattpocock/skills@801a01c](https://github.com/mattpocock/skills/tree/801a01c/skills/engineering/zoom-out) | MIT | body identical; description rewritten to state when to use it; removed upstream in 47bde84 |
| [`playwright-cli`](playwright-cli/SKILL.md) | [microsoft/playwright-cli@655530f](https://github.com/microsoft/playwright-cli/tree/655530f/skills/playwright-cli) | Apache-2.0 | SKILL.md and the bundled references edited in the 2026-09-02 prompt audit; the PATH fallback names @playwright/cli (2026-10-21, @playwright/mcp ships no playwright-cli bin) |
| [`cloudflare-deploy`](cloudflare-deploy/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/cloudflare-deploy) | Apache-2.0 | SKILL.md edited in the 2026-09-02 prompt audit; the bundled reference docs are unchanged |
| [`develop-web-game`](develop-web-game/SKILL.md) | [openai/skills@30444ae](https://github.com/openai/skills/tree/30444ae/skills/.curated/develop-web-game) | Apache-2.0 | installed through Codex's skill-installer from openai/skills .curated (opt-in, not bundled; added 0ed635a, removed upstream in 11c6438); SKILL.md only: description no longer says Codex, the screenshot-verification paragraph is condensed, and Playwright MCP is installed with bun add -g instead of npm install -g; the other six files are byte-identical |
| [`gh-address-comments`](gh-address-comments/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/gh-address-comments) | Apache-2.0 | unchanged apart from frontmatter; kept as the single copy for gh comment triage |
| [`gh-fix-ci`](gh-fix-ci/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/gh-fix-ci) | Apache-2.0 | SKILL.md edited in the 2026-09-02 prompt audit; the description points at an organisation's CI-hub skill first when one is installed |
| [`hatch-pet`](hatch-pet/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/hatch-pet) | Apache-2.0 | SKILL.md edited in the 2026-09-02 prompt audit; assets and scripts unchanged |
| [`imagegen`](imagegen/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.system/imagegen) | Apache-2.0 | SKILL.md, references, agents/openai.yaml and scripts/image_gen.py edited in the 2026-09-02 prompt audit (from the .system/imagegen skill) |
| [`jupyter-notebook`](jupyter-notebook/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/jupyter-notebook) | Apache-2.0 | SKILL.md edited in the 2026-09-02 prompt audit; templates and scripts unchanged |
| [`openai-docs`](openai-docs/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/openai-docs) | Apache-2.0 | SKILL.md and agents/openai.yaml edited in the 2026-09-02 prompt audit |
| [`screenshot`](screenshot/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/screenshot) | Apache-2.0 | SKILL.md edited in the 2026-09-02 prompt audit; scripts unchanged |
| [`security-best-practices`](security-best-practices/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/security-best-practices) | Apache-2.0 | SKILL.md edited in the 2026-09-02 prompt audit; references unchanged |
| [`security-ownership-map`](security-ownership-map/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/security-ownership-map) | Apache-2.0 | SKILL.md edited in the 2026-09-02 prompt audit; scripts unchanged |
| [`security-threat-model`](security-threat-model/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/security-threat-model) | Apache-2.0 | SKILL.md edited in the 2026-09-02 prompt audit; references/prompt-template.md gained the closing code fence the upstream file lacks |
| [`yeet`](yeet/SKILL.md) | [openai/skills@49f948f](https://github.com/openai/skills/tree/49f948f/skills/.curated/yeet) | Apache-2.0 | SKILL.md edited in the 2026-09-02 prompt audit |
| [`dogfood`](dogfood/SKILL.md) | [vercel-labs/agent-browser@4726ece](https://github.com/vercel-labs/agent-browser/tree/4726ece/skill-data/dogfood) | Apache-2.0 | SKILL.md edited in the 2026-09-02 prompt audit; references and templates unchanged |

Skills that are original work: 14.

Original skills whose idea came from a public post or article:

- [`fallacy-check`](fallacy-check/SKILL.md): <https://dic.nicovideo.jp/a/詭弁の特徴のガイドライン>, <https://ja.wikipedia.org/wiki/詭弁>
- [`manager-loop`](manager-loop/SKILL.md): <https://x.com/mattshumer_/status/2095723177389232540>, <https://somethingbig.ai/astra-review>
<!-- credits:end -->

## Repository docs

- `docs/intent.md` — why this repository exists and what is in and out of scope (owned by the requester).
- `docs/handover.md` — where things stand and what comes next.
