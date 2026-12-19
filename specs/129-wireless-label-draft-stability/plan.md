# Plan: Wireless operator-label draft survives live snapshots

Spec: [spec.md](spec.md) | Status: Draft — implemented locally; checks recorded | Author: agent draft | Updated: 2026-12-19
Constitutions: parent 1.0.0; frontend 1.0.0 (both Proposed)

## Context and design

`ObservationFocus.vue` holds `labelDraft` and resets it from an immediate watch over a
getter returning `[props.identity.key, props.identity.label]`. A getter returning a new array
changes reference whenever any snapshot replaces the identity object, even when key and
label are unchanged, so the watcher clears the input during live updates.

Smallest design: use Vue's multi-source watch directly on the two getters
(`[() => props.identity.key, () => props.identity.label]`), which compares each source with
`Object.is` and invokes the callback only when a source actually changes. Keep the
immediate reset on mount and the existing explicit Save/Escape flow untouched. Alternative:
a string signature watch; multi-source is clearer and keeps the key/label distinction typed.
No shared helper or contract change is warranted for a single component-local draft.

## Constitution Check

| Rule | Design/verification evidence | Before implementation | Before merge |
| --- | --- | --- | --- |
| NH-01 | Spec 129 records reproduction, scope, and AC-01..03 before code edits | PASS planned | PASS: artifacts precede code; review pending |
| NH-02 | No device, command, persistence, or automation semantics change | PASS design | PASS: diff is component watch + regression test |
| NH-03 | No new routes, secrets, or browser persistence; labels remain existing snapshot data | PASS design | PASS: no transport/storage edits |
| NH-04 | Component-local reactive draft fix; no contracts/dependencies added | PASS design | PASS: only `ObservationFocus.vue`, e2e test, spec docs |
| NH-05 | AC-01..03 mapped to Playwright regression and existing suite checks | PASS planned | PASS: regression reproduced then passed; checks below recorded |
| NH-06 | No persistence change; explicit Save remains authoritative and Escape preserves draft | PASS design | PASS: Save/Escape Playwright cases pass |
| FE-01 | Presentation-only fix in existing component; state ownership unchanged | PASS design | PASS: no store/contract changes |
| FE-02 | No API/WS payload or parser change | N/A | N/A |
| FE-03 | No new network action; pending Save state unchanged | PASS design | PASS: save/pending flow untouched |
| FE-04 | Existing accessible Operator label input, focus, and Escape behavior preserved | PASS design | PASS: wireless desktop/mobile Playwright pass |
| FE-05 | No secrets or household data persistence introduced | PASS design | PASS: no storage/log changes |

## Contracts, data, rollout

N/A: no HTTP/WS/MQTT/MCP schema, configuration, or storage change. Older/newer snapshots
continue to parse and render as before.

## Traceability and verification

| Requirement/acceptance IDs | Paths | Test/manual procedure | Actual result |
| --- | --- | --- | --- |
| FR-01, AC-01..03, SC-01 | `frontend/src/components/wireless/ObservationFocus.vue`, `frontend/e2e/wireless.spec.ts` | Playwright `operator label draft survives observation snapshots while typing`; wireless desktop+mobile; Jest/lint/build/type-check | PASS: regression failed before fix (expected "Kitchen tracker", received "Hallway tracker"), passed after; Playwright wireless desktop 18/18 + mobile 2/2; `npm run build` and `type-check:e2e` pass; `npm run lint` 0 errors (113 pre-existing warnings, none in changed files); full Jest 183 suites/1,343 tests pass, same 6 unrelated pre-existing environment failures as spec 128 |

## Debt, risks, exceptions

No approved exceptions. A confirmed label change for the same selected device still updates
the draft; remote edits during an unsaved local edit are intentionally not merged.

## Completion

Pending implementation and check results. Versioning: PATCH fix; leave `frontend/package.json`
for the merge workflow.
