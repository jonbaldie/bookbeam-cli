# Exploratory testing report for BookBeam CLI

Date: 2026-12-05 UTC. Build: `main` at `d065c34163dd58a281b8da7bfad15af7c45d6144`, Go 1.26.3, macOS arm64. The supported interface was the built `bin/bookbeam` binary (`bookbeam version dev`, sha256 `bb1ca1ee600af1259a2fb1ac782ebf468587fd8da6d4930a18762e2d336385be`).

Three journeys used a local HTTP fixture and synthetic data. No real account, API token, subscriber data, or production service was used. Isolated config directories were passed with `BOOKBEAM_CONFIG_DIR`. The live config at `~/.config/bookbeam/config.json` was not opened for editing. Its sha256 before the journeys and after this report was drafted is `a488da2b03fe0582c61df018ca8e2e5d8bbb0729becf16ec812a02fc9428bac1`. See [live-config.txt](2026-12-05-evidence/live-config.txt).

## Setup and evidence

[setup.log](2026-12-05-evidence/setup.log) records `go mod download` and `go mod verify` succeeding against the checked-in `go.mod` and `go.sum`. Both checksums stayed unchanged. The log does not record `GOFLAGS`. The binary was built in this workspace. [setup.log](2026-12-05-evidence/setup.log) records `GOCACHE=/Users/jonathanbaldie/.fleet/caches/go-build` and an empty `GOMODCACHE`. With `GOMODCACHE` still unset after the run, `go env GOMODCACHE` was `/Users/jonathanbaldie/go/pkg/mod`, outside this workspace. See [go-env.txt](2026-12-05-evidence/go-env.txt). The fixture and logs stayed in the scratch directory.

Scratch directory: `/Users/jonathanbaldie/.fleet/events/scratch/427c6cf5ef746988246b569039b20f347c652d862a6a47ef4d2f11cabadb00c0/et.r2cjS8`. One path, `/tmp/et-scratch-path`, was written outside that directory during setup and then removed. No check was rerun from that path. Later commands used the scratch directory.

Published evidence:

- [driver.out](2026-12-05-evidence/driver.out) — journey 1 and 2 check results. The full request transcript for those journeys was overwritten when a later replay reopened the session log. That is a tool failure, recorded below. The check output in this file is what remains.
- [journey3.out](2026-12-05-evidence/journey3.out) — subscriber and activity journey after the fixture route bug was fixed.
- [progress-replay.log](2026-12-05-evidence/progress-replay.log) — two 180 KB upload replays.
- [progress-size.log](2026-12-05-evidence/progress-size.log) — 2 MB and 8 MB upload replays.
- [probe-and-limit.txt](2026-12-05-evidence/probe-and-limit.txt) — progress-callback probe and two `--limit 0` replays.
- [live-config.txt](2026-12-05-evidence/live-config.txt) — live config hash before the journeys and after the report draft.
- [go-env.txt](2026-12-05-evidence/go-env.txt) — effective module cache after the run.
- [logs-help.txt](2026-12-05-evidence/logs-help.txt) — `logs --help` from the built binary.

## Journeys

### Publish a book and a signup link

Goal: an author signs in, creates a book, sets its description, cover, and newsletter routing, publishes a signup link, and signs out. This follows the README auth, projects, and links sections.

Starting state: empty isolated config, no token, fixture host passed with `--host`.

- Unauthenticated `whoami` exited 1 with `Not authenticated. Run 'bookbeam auth login'` and sent no request.
- `auth login --token … --json` saved the synthetic token in mode `0600`. The saved host stayed `https://bookbeam.app`. The one-off `--host` was not written back, which matches the closed #42 rule that overrides are not persisted.
- `whoami --json` sent the fixture bearer token. The JSON masked both nested credential sentinels as `********` and added `api_host`. A `--token` override was sent and not saved. `ftp://example.com` was rejected before a request.
- Creating a project without a title made no request. A titled create returned the project. Padded and path-like ids were rejected locally.
- Updating the title and clearing the description sent `{"title":"The Quantum Paradox Revised","description":null}`. A later get showed an empty description. An update with no flags sent `{}` and left the title in place.
- `--cover` together with `--remove-cover` was rejected before a request. A cover upload used the `cover_image` field and a later get showed the cover URL. `--remove-cover` sent `{"remove_cover_image":true}` and the next get showed an empty cover URL.
- Newsletter setup sent `{"newsletter_list_id":"lst_123","newsletter_tags":"sci-fi,readers"}`. The tags-only check failed with `null`. The request transcript that would explain that value was overwritten, so the published evidence does not show which request it came from. The following get-json check passed.
- A link created with a title and consent text appeared in the table and in JSON, including `public_url`. A title-only update kept the consent text. Clearing consent sent `opt_in_text: null`. The link-delete cancel check passed and printed `Cancelled.` The published line does not show which answer was typed. The cancelled link was still listed.
- `projects delete --json` deleted without a prompt. That matches the JSON-as-consent behavior from closed #50. A later list showed the project gone. A prompted delete with an empty answer cancelled; `--force` deleted.
- `auth logout --json` removed the token and left the host. The next `whoami` sent no request.
- Device login, with `open` replaced by a PATH shim so no system browser launched, printed the verification URL. A fixture denial failed with `authorization failed` and saved no token. A fixture approval on the second poll saved a token. The published check does not record that file's mode. The human approval click was simulated by the fixture. That limit is stated below.

No new bug was confirmed in this journey.

### Upload a book and download the signed copy

Goal: an author uploads an EPUB and downloads it back, including a signed redirect to storage on another port. This follows the README file commands, the progress promise, and the download safety expected after #86 and #108.

Starting state: fresh isolated config, logged in with the synthetic token, one project.

- `.txt` was rejected before a request.
- A 200,000-byte upload exited 0, stored 200,000 bytes, and printed no `Transferred` line. The published transcript does not include how long that upload took. `--quiet` and `--json` on the same slow upload printed no progress text. Those two results do not prove suppression, because the normal run also printed none. Empty-file upload exited 0 with `file_size` 0. `files list` showed the uploads.
- A same-origin redirect kept `Authorization` on the second hop and saved the bytes.
- A different-port signed redirect reached storage with no `Authorization` header and with `X-Amz-Signature=signed-object`. The download exited 0 and the explicit destination held the uploaded bytes. This is the #108 case; the credential was not forwarded.
- A `Content-Disposition` filename of `../../traversal-sample.epub` was saved as `traversal-sample.epub` inside the working directory, not outside it. A `filename*=UTF-8''my%20book.epub` disposition saved `my book.epub`.
- A short download failed, left the previous destination as `previous complete book`, and the temp-file check returned `[]`. A replay-preserves check also showed `previous complete book`. The transcript does not show a second failure exit, a second temp-file check, the advertised length, the bytes received, or the error text after the usage block.
- SIGINT during a slow download exited 1, left the previous destination unchanged, and left no temp file. The published stderr starts with the usage block and is truncated before the error line, so the exact error text is not in the evidence.
- A redirect loop failed, and the previous destination was unchanged.
- A symlink passed to `--output` was replaced by a regular file. The symlink target was not overwritten. Export rejects symlinks; download does not document that case. Left as an observation.
- Cancelling a file delete sent no DELETE. `--force` printed success. The following absence check failed. The published list still contains a `novel.epub` row, and it does not isolate the deleted id.

The missing progress on the slow 200 KB upload was suspected, then replayed. See the confirmed finding below.

### Review subscribers and activity

Goal: an author lists downloaders, exports the CSV, and reads activity. This follows the README downloader and logs sections, and checks the failed-write safety that #46 required.

Starting state: fresh isolated config whose saved host was the fixture, so later commands did not use `--host` and did not contact `bookbeam.app`.

- `downloaders list` showed both fixture rows and `Page 1 of 1`. Page 9 printed `Page 9 is past the last page.` and did not say that no downloaders exist.
- A JSON export wrote 195 bytes matching the fixture and reported that count. `-o -` wrote the same bytes to stdout and the confirmation to stderr.
- The symlink, directory, and FIFO export checks were rejected. The published symlink check does not record the target file.
- The limited-export check failed. The preserves check and the replay-preserves check both showed `previous complete export\n`. One temp-file check returned `[]`. The transcript does not show a second failure exit, a second temp-file check, the limit value, or the signal setting. A later export replaced the file with the CSV bytes. The published checks do not show a previous export replaced by a partial file.
- A truncated stdout export exited 1. No stdout file was involved.
- `logs --limit 1` sent `per_page=1`. The table showed one data row. The driver's row-count check failed because it also counted the page footer. `logs --limit 500` sent `per_page=100`. `logs --event signup` printed a signup-only table. The published transcript does not include that request's query, so it does not show whether `event` was sent. The matching `--json` check passed. The published JSON is truncated after the second event's slug, so it does not by itself show every event type. The built binary's `logs --help` says `--json` stays unfiltered. See [logs-help.txt](2026-12-05-evidence/logs-help.txt).
- When the fixture ignored `per_page` and returned three rows for `--limit 1`, the CLI printed three rows. That is an observation about a non-compliant API, not a confirmed product bug. A compliant `per_page=1` response showed one row.
- `logs --page 9` printed the past-the-end notice. `metrics` and `metrics --json` showed the fixture totals.
- `logs --limit 0` is the second confirmed finding.

The first subscriber attempt failed in the fixture. The published error is `API error (500): invalid literal for int() with base 10: 'export-downloaders'`. That was a fixture bug. The journey above is the rerun after the route was fixed. No product conclusion was taken from the 500.

## Confirmed findings

**[#109](https://github.com/jonbaldie/bookbeam-cli/issues/109): a slow upload of a few hundred KB prints no progress.**

A reader-sized EPUB on a slow link still looks hung. The README and closed #88 ask for intermediate progress on a throttled upload, including captured non-TTY output. #100 fixed the large-file case. This gap remains.

Replay: local server, 180,000-byte `.epub`, `bookbeam files upload`. Two fresh configs. The published log records `rcvbuf=4096` and 178 server reads spanning about 26 seconds. It does not record the read size, or whether 4096 was the listener buffer or the accepted socket buffer.

Expected: at least one `Transferred` line before success.

Actual: both replays exited 0 after 26.278 s and 26.854 s. Stdout was the start line and `✓ Uploaded file #9 (novel.epub) successfully.` The server read the body across those 26 seconds. See [progress-replay.log](2026-12-05-evidence/progress-replay.log).

A direct `PostMultipartWithProgress` call against the same kind of server got all six byte callbacks within 2 ms, then blocked 19.21 s for the response. See [probe-and-limit.txt](2026-12-05-evidence/probe-and-limit.txt). In `cmd/files.go`, the upload command prints a progress line only when at least one second has passed since the previous update, so a burst that arrives inside that first second is not printed.

The same binary printed progress for a 2,000,000-byte upload (5 lines, first at 622592 bytes) and an 8,000,000-byte upload (27 lines). See [progress-size.log](2026-12-05-evidence/progress-size.log). The failure is specific to a transfer the local transport accepts before the one-second display gate.

**[#110](https://github.com/jonbaldie/bookbeam-cli/issues/110): `logs --limit 0` shows the API default page.**

The flag help says "Maximum number of log events to show (capped at 100)". Two fresh replays of `bookbeam logs --limit 0` exited 0, requested `GET /api/v1/logs?page=1` with no `per_page`, and printed both events the fixture returned. See [probe-and-limit.txt](2026-12-05-evidence/probe-and-limit.txt).

## Observations left unresolved

- Local validation errors and local IO errors print the command usage block after the error. A 422 from link create printed `The title field is required. (and 1 more error)` and dropped the extra field detail. Both are already tracked by open [#44](https://github.com/jonbaldie/bookbeam-cli/issues/44). No duplicate was filed.
- `projects delete --json` deleted without a prompt. That matches the JSON-as-consent behavior landed for closed #50.
- `auth login --host http://127.0.0.1:…` saved the token and left the stored host at `https://bookbeam.app`. That matches closed #42. A later command without `--host` would use the stored host. This pass did not run that command while the stored host was production.
- A download `--output` that is a symlink became a regular file. The target file was not changed. No README promise covers this. Not filed.
- The CLI does not trim a logs page when a fixture ignores `per_page` and returns more rows than `--limit`. A fixture that honored `per_page` showed the requested one row. Not filed.

## Blocked or unexplored

- No production `bookbeam.app` account was used. Billing, newsletter webhook setup, and a real browser approval of device login were not exercised. The device-flow CLI path was exercised with a PATH shim and a fixture that approved or denied the code.
- HTTPS redirects and a different hostname that resolves to loopback were not tested. Different-port signed download was tested and kept the signature while dropping `Authorization`.
- Download progress is outside the #88 fix and is not promised. It was not judged as a bug.
- The fixture returned CSV and file bytes directly. It does not show how production sanitizes CSV fields or signs storage URLs.

## Tool failures

- The first driver crashed while logging multipart bytes. That was the driver, not the CLI. The cover upload itself had exited 0.
- The first subscriber run hit a fixture route bug. The published error is `API error (500): invalid literal for int() with base 10: 'export-downloaders'`. The journey was rerun after the fixture was fixed. That 500 is not a product bug.
- Reimporting the driver truncated `session.log`, so the request-level transcript for journeys 1 and 2 was lost. [driver.out](2026-12-05-evidence/driver.out) keeps the check results from that run. A follow-up newsletter replay was discarded because the fixture was wrong. It is not evidence for or against a product bug.
- `/tmp/et-scratch-path` was created and removed, as noted above.
