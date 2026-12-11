# Security

hat handles your account switching, so security reports are welcome.

## Reporting a vulnerability

Please report it privately through GitHub's
[private vulnerability reporting](https://github.com/mdeterman/hat/security/advisories/new),
not in a public issue. Include what you found, how to reproduce it, and
which version (`hat --version`) you ran.

You'll get a reply within a week. Fixes ship as a new release; run
`hat update` to get it.

## What hat does with your credentials

hat never reads, stores or sends tokens itself. It sets environment
variables that point each tool (kubectl, gh, claude, az, ...) at a per-org
config folder under `~/.local/share/hat/`, and those tools keep using
their own credential stores. `hat update` and `install.sh` download
releases from GitHub and check them against the release's `checksums.txt`
before installing.

## Supported versions

Only the latest release gets fixes.
