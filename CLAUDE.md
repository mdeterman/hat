# hat

Go CLI that switches a shell between orgs by exporting per-tool env vars
(see README). Layout:

- `cmd/hat`: main
- `internal/cli`: cobra commands. `__auto` is the cd hook, so it must stay
  fast, never fail and only print shell code on stdout.
- `internal/config`: YAML config, folder matching, embedded starter template
- `internal/envx`: works out what changes between orgs, and how to restore
  the user's values afterwards (the `HAT_VARS` / `HAT_ORIG_*` bookkeeping)
- `internal/shell`: zsh/bash hook and export/unset quoting
- `internal/provider`: one provider per tool (claude, kube, github, ...)

Rules:

- Never write global tool state (`~/.kube/config`, `~/.claude.json`, the
  global `gh` hosts file). Isolation is done only through env vars and
  per-org folders.
- A provider's `Prepare` runs on every switch: keep it quick, quiet and
  idempotent.
- Before committing, run `mise run test`. gofmt must report no files (CI
  enforces this).
- Work on branches in `.worktrees/<branch>` per the global CLAUDE.md, and
  open PRs with `gh` (the repo is on GitHub: mdeterman/hat).
- The repo is meant to go public: keep real employer, client, cluster and
  account names out of code, tests, docs and commits. Use made-up ones
  (acme, personal, BigCo).
- Releases: tag `vX.Y.Z` → `.github/workflows/release.yml` → GoReleaser.
  Archive names `hat_<os>_<arch>.tar.gz` (no version) are relied on by
  `install.sh` and `internal/update`.
