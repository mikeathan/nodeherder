# SEC-01 runbook: rotate credentials and purge exposure history

Status: Maintainer/operations procedure. This is **not** executed by agents.
Related: [SECURITY.md](../../SECURITY.md), [SEC-01 plan](../improvement-plans/01-security.md),
[spec 109](../../specs/109-household-data-cleanup/spec.md).

## Why this exists

Spec 109 cleaned the current tree: synthetic IDs, labels, timestamps and mock metrics,
and removed the legacy household recipes. The old values still exist in Git history,
clones, forks, CI artifacts and any backup taken before the cleanup. Rotation is the
real security fix; a history rewrite only limits further copies.

Do this after the cleanup PR is merged so `main` already contains the synthetic tree.
Never paste old credentials, device IDs, household names or metric values into an
issue, PR, chat, terminal recording or log.

## Roles and preconditions

- **Maintainer/repo admin:** owns the rewrite, force-push, GitHub support request and
  final approval.
- **Deployment operator:** owns broker/Z2M/JWT rotation and the running stack.
- **Incident record:** private ticket or private channel; record dates and actions, not
  secret values.

Before starting:

- [ ] The cleanup PR is merged and `main` is green.
- [ ] The worktree is clean (`git status`).
- [ ] A maintenance/announcement window is agreed.
- [ ] Every collaborator with a clone/fork is identified.
- [ ] A full offline/encrypted backup exists (see below).

## 1. Rotate secrets first

Do this before the history rewrite. A rewrite does not make a leaked credential safe.

1. **MQTT broker password**
   - Back up `backend/.env` and the broker password file.
   - Generate a new password and update the broker password file, `MQTT_PASS` in
     `backend/.env`, `mqtt.password` in the Zigbee2MQTT configuration, and any other
     LAN MQTT client.
   - `backend/scripts/setup-backend.sh` can regenerate credentials and patch Z2M; it
     prints the generated password, so run it in a private session and do not share
     the output.
2. **Zigbee2MQTT UI token/auth**, if enabled.
3. **`JWT_SECRET_KEY`**, if a JWT/secret was ever committed or shared. Rotating it
   invalidates existing sessions.
4. **Service/MCP/API tokens** that may have appeared in old docs, logs or examples.
5. Restart broker, Zigbee2MQTT and backend. Verify:
   - the broker rejects the old password;
   - Z2M and the backend connect with the new credentials;
   - a known device reports and a benign command still works;
   - sign-in works (and old sessions are invalid if JWT was rotated).

Record the rotation date and ticket. Do not record the values.

## 2. Back up Git before rewriting

Work from a **mirror clone**, not the live checkout:

```bash
git clone --mirror <repo-url> nodeherder-mirror.git
git bundle create nodeherder-before-purge.bundle --all
```

Keep the mirror and bundle offline/encrypted until verification is complete. Confirm
the mirror can be cloned and its refs match the live repository.

Freeze merges and scheduled workflows during the rewrite. Announce that clones must be
replaced afterwards; old clones and forks keep the old objects.

## 3. Inventory the exposure privately

Run these in a private session; their output is sensitive:

```bash
# Files/paths that carried dumps, recipes, captured metrics or legacy secrets.
git log --all --name-only --pretty=format: -- \
  docs/device_bridge.json docs/hub_state.json docs/device_context.json \
  docs/hue_dial.json docs/dashboard-groups.json \
  backend/configs/automations frontend/tools/metrics | sort -u

# Candidate values (do not paste the output into a ticket).
git show <pre-cleanup-commit>:docs/hub_state.json
git show <pre-cleanup-commit>:docs/device_bridge.json
git show <pre-cleanup-commit>:backend/configs/automations/<old-id>.json

# Large blobs and path history, written under .git/filter-repo/analysis.
git filter-repo --analyze
```

Build a **private** replacement map from the old values to the current synthetic values
(or to neutral placeholders such as `<redacted-device-id>`). Keep that file outside the
repository and delete it securely after verification. Include device/automation/room
labels, `last_seen` timestamps and captured metric series, not only IDs.

## 4. Rewrite a test clone first

Never test the rewrite on the live repository.

Preferred approach for this repository:

1. Use `git filter-repo --replace-text private-replacements.txt` on a test mirror.
   The file uses lines such as `old-value==>replacement`; keep it private.
2. For whole captured fixtures that cannot be meaningfully value-replaced (for example
   large metric dumps), use `--invert-paths` to remove those files from history:
   ```bash
   git filter-repo --invert-paths \
     --path docs/device_context.json \
     --path docs/hue_dial.json \
     --path docs/dashboard-groups.json \
     --path frontend/tools/metrics/_presence.json
   ```
3. Inspect the rewritten test clone:
   - the current `main` tree should match the merged cleanup tree (or contain only
     intentional differences);
   - `git fsck` is clean;
   - `git log --all --oneline` has the expected history;
   - `git filter-repo --analyze` shows no sensitive path/name;
   - a clone of the rewritten mirror builds/tests at `main`.

Alternative: BFG (`--replace-text`, `--delete-files`) if the team already uses it.
Avoid `git filter-branch` unless there is no alternative.

If the rewrite changes the current tree, reapply the synthetic fixture files from the
merged cleanup commit and record that as a separate commit. Do not leave the tip tree
different from the reviewed `main`.

## 5. Publish and coordinate

From the verified mirror:

```bash
git push --force --all
git push --force --tags
```

Then:

- Tell every collaborator to delete/re-clone; old clones and forks retain the data.
- Ask fork owners to delete/recreate their forks; you cannot purge someone else's fork.
- Delete CI artifacts/logs that may contain old dumps or logs.
- Contact GitHub Support about cached objects/commit views; force-push alone does not
  guarantee immediate cache removal.
- If the exposure is severe, consider deleting/recreating the repository or making it
  private during cleanup; treat that as a separate decision.

## 6. Verify

Run checks that return a status without printing the sensitive values:

```bash
# Current tree must be clean.
if git grep -I -l -e '<old-value>' -- . >/dev/null; then echo 'EXPOSED'; exit 1; fi

# All refs: repeat the private-value list, but report only pass/fail.
for value in $(cat private-values.txt); do
  if git rev-list --all | xargs -r git grep -I -l -e "$value" -- >/dev/null; then
    echo 'EXPOSED'; exit 1
  fi
done

# Full-history secret scan and repository size.
gitleaks detect --source . --redact
git count-objects -vH
```

Also verify:

- [ ] a fresh clone has no old values;
- [ ] the broker rejects the old password and accepts the new one;
- [ ] Z2M/backend are healthy and devices report;
- [ ] old sessions are invalid if JWT rotated;
- [ ] `main` still builds and the CI matrix is green;
- [ ] SEC-01 result is updated in the security plan and the issue is closed.

## 7. Rollback

The mirror/bundle is the rollback source. A force-push rewrite is irreversible for
anyone who fetched it; if verification fails, restore the mirror, rotate again if a
credential was exposed during the attempt, and announce the rollback. Never discard the
mirror until the full verification above is complete.

## Do not

- Do not run the rewrite on a dirty or unbacked-up checkout.
- Do not put old values or new secrets in the replacement file inside the repository.
- Do not assume a force-push removes GitHub caches, forks or downloaded clones.
- Do not rotate only the broker; rotate every credential that appeared in history.
- Do not rewrite tags/branches without telling everyone who clones or builds from them.
