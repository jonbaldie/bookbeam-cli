# Changelog

## Unreleased

- Require HTTPS except on loopback. Login and saved tokens now require the configured API host. For another host, set up a separate configuration directory as described in the README.
- Require explicit `--output` to replace existing books. Limit buffered responses to 16 MiB, books to 64 MiB and 30 minutes, and CSV exports to 1 GiB. Save CSV exports with owner-only permissions on Unix.
- Restrict browser destinations, redact credential fields, and keep terminal fields on one line.
- Require Go 1.26.12 or later to build.

## v0.1.13

- Report file upload progress while bytes are transferred to the HTTP transport. Success is reported after the server responds. ([#100](https://github.com/jonbaldie/bookbeam-cli/pull/100))
- Refactor downloader CSV export without changing its output or destination behavior. ([#102](https://github.com/jonbaldie/bookbeam-cli/pull/102))
