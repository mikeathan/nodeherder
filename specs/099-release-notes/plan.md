# Plan: GitHub Release notes on main merges

Spec: [spec.md](spec.md) | Status: Implemented | Author: engineering | Updated: 2026-12-08
Constitutions: parent 1.0.0 (proposed); backend/frontend N/A (CI-only)

## Context and design

`tag` pushes the auto-incremented `vX.Y.Z`; `publish` builds both images. A third job can
use the same `GITHUB_TOKEN` to create the Release without another trigger. `gh release
create` creates a missing tag by default, so `--verify-tag` is required to keep the git
tag the single source.

Design:

1. Add `release` after `publish` in `ci.yml`:
   - `needs: [tag, publish]`; `if: github.event_name == 'push' && github.ref ==
     'refs/heads/main'`; job-level `permissions: contents: write`; `timeout-minutes: 5`.
   - `GH_TOKEN: ${{ github.token }}` and `GH_REPO: ${{ github.repository }}`.
   - Checkout the run commit with tags (`fetch-depth: 0`) and resolve `TAG` from
     `git tag --points-at HEAD` so a rerun of only this job does not depend on `tag` outputs.
   - If `gh release view "$TAG"` succeeds, `gh release edit "$TAG" --title "$TAG"`;
     otherwise `gh release create "$TAG" --verify-tag --generate-notes --title "$TAG"`.
     The release URL is written to the job summary.
2. Checkout the run commit with tags (`fetch-depth: 0`) and resolve the tag from
   `git tag --points-at HEAD`; the job never creates or updates a tag ref and reruns of only
   this job do not depend on another job output.
3. Keep `tag` and `publish` unchanged, including their existing permissions.
4. Docs: `docs/ci.md` table, permissions sentence, rerun guidance and local inspection;
   `docs/improvement-plans/06-ci-tooling.md` status, design and traceability; and the
   CI plan index in `docs/improvement-plans/README.md`.
5. Version: PATCH (CI/docs only); no manual bump; the merge workflow tags as usual.

Alternatives: tag-triggered workflow (unreliable with `GITHUB_TOKEN`); a third-party
release action (new pinned dependency and failure surface); `gh release upload` (no
assets exist); custom note grouping/`CHANGELOG.md` (DOC-05, separate work).

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec/plan/tasks; new CI job only | PASS (artifacts) | PASS (local) |
| NH-02 | No device behavior change | N/A | N/A |
| NH-03 | Short-lived `GITHUB_TOKEN`; `contents: write` only on `release`; no stored secret; no new entry point | PASS (design) | PASS (review) |
| NH-04 | Release/tag contract documented; no app contract change | PASS (design) | PASS (local) |
| NH-05 | `actionlint`, `git diff --check`, expression review; live run UNRUN | PASS (plan) | PASS (local), live UNRUN |
| NH-06 | No persistence change; release failure does not move the tag | PASS (design) | PASS (review) |

## Contracts, data, rollout

- New external artifact: a GitHub Release for each `vX.Y.Z` created by this workflow.
- Tag creation and naming are unchanged; the release job verifies the tag and never
  creates, deletes or moves it.
- Rollout is the next main merge. Rollback is reverting the workflow; existing releases
  remain readable.
- No configuration, storage or HTTP/WS/MQTT/MCP compatibility impact.

## Traceability and verification

| IDs | Paths | Procedure | Actual result |
| --- | --- | --- | --- |
| AC-01, AC-02, AC-04, AC-05 | `.github/workflows/ci.yml` | Inspect `release` job; YAML parse for `needs`, `permissions`, `if`; `actionlint` | PASS (local): release after tag/publish, `contents: write` job-only, `--verify-tag`, edit-on-rerun |
| AC-03, AC-06 | `.github/workflows/ci.yml` | Review event guard and `needs` chain | PASS (local): `push` to `main` only; `needs: [tag, publish]` |
| AC-07 | `.github/workflows/ci.yml` | `/tmp/opencode/bin/actionlint .github/workflows/ci.yml`; `bash -n` on the extracted release step; `git diff --check` | PASS: actionlint exit 0; `bash -n` exit 0; diff check exit 0 |
| AC-08 | `docs/ci.md`, `docs/improvement-plans/06-ci-tooling.md`, `docs/improvement-plans/README.md` | Docs review against the job | PASS (local) |
| SC-01 | GitHub Actions | Next main merge creates the Release | UNRUN (no workflow run performed here) |

Commands actually run on 2026-12-08:

```bash
/tmp/opencode/bin/actionlint .github/workflows/ci.yml   # exit 0
bash -n /tmp/opencode/release-step.sh                   # exit 0 (extracted run block)
git diff --check                                        # exit 0
python3 -c 'import yaml; ...'                           # parsed job; needs/permissions match
# relative markdown links in the new/changed docs resolve (checked with Python)
```

Local `shellcheck` is not installed, so the inline run block was syntax-checked but not
shellchecked here; `actionlint` passed the workflow structure and expressions.

## Debt, risks, exceptions

- Generated notes depend on commit messages and GitHub's previous-release heuristic;
  custom grouping and `CHANGELOG.md` (DOC-05) remain out of scope.
- The release runs only after both image entries succeed. A publish failure therefore
  delays the release until the failed jobs are rerun.
- Rerunning refreshes the title but preserves existing notes; it does not regenerate them
  after a manual edit.
- Tags created outside this workflow and tags that predate the job get no Release.
- The live release has not been observed; it is recorded as UNRUN until the next main
  merge and must not be claimed as a passed check.
- No exceptions; constitutions are proposals.

## Completion

Implemented on branch `ops/098-release-readiness` and committed on this branch. Local
verification: `actionlint` clean, `git diff --check` clean, YAML/expression review
recorded above. Unrun: the next main-push release, `gh release view` verification in the
real repository, and any notes-generation behaviour that depends on repository history.
