# Security Policy

## Reporting a vulnerability

Report a vulnerability privately through [GitHub's security advisories](https://github.com/nao1215/gomagi/security/advisories/new), not in a public issue. Include the gomagi version (`gomagi --version`), the command you ran, and what happened.

## Supported versions

Security fixes go into the latest release only. Upgrade with `go install github.com/nao1215/gomagi/cmd/gomagi@latest` or the release archives.

## What gomagi runs

gomagi builds and runs the tests of the module you point it at, with mutants switched on, in your package directories. Run it only on code you would run `go test` on. It removes what mutants write into those directories when it finishes and stops the test processes it started, so a report of files or processes left behind is a bug worth reporting too.
