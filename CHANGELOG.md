# Changelog

## 1.5.18

- Disk-pressure handling is strengthened: when free space runs critically low, new records are turned away and counted instead of filling the disk, the status API reports the count as `disk_dropped` with `disk_short` showing the pressure, and recording resumes by itself once space returns.
- Samples that are refused are now counted and shown, and interface counters are judged per direction, so a counter that only moves one way is no longer treated the same as one that moves both ways.
- A new transparent logo is used everywhere, with a dark variant for dark themes, and the History page now opens with the rankings in view.
- Development: dead code and unused interface strings are removed, and the black-box acceptance tests move to the separate vyos-sflow-verify repository, which runs them against published releases; this repository keeps its unit tests and one packaged quick-start smoke test.
- The release version now has one source of truth, the `VERSION` file at the repository root: the binary embeds it, and CI, the Docker image, the packaging scripts and the tests read it instead of carrying their own copies. The places that must name the version in text (the localized READMEs, the VyOS guide, the website posts, the demo recording) are synced by `scripts/version.sh bump`, and `scripts/version.sh check` runs in CI and fails if any copy was missed. No behaviour change.
- Cleanup and history copy now matches the retention it describes: clearing all history says it includes the latest 8 days (the summaries' window; flow records stay 48 hours, rankings reach the days 2 to 7 days ago), and the API's named ranges run to `8d` instead of stopping at `5d`, with the refusal naming the same 8-day maximum. The API description lists the longer ranges too.

## 1.5.17

- The Linux amd64 binary is now pinned to the baseline x86-64 instruction set (`GOAMD64=v1`, in the release build and in the Docker image), and the release build runs the exact binary it is about to publish on an emulated baseline CPU (`qemu-x86_64 -cpu qemu64`) before packaging: if a toolchain or library ever moves above baseline, the build fails instead of shipping a binary that dies with `Illegal instruction` on a small VyOS box or a baseline KVM guest. The build runner stays pinned to `ubuntu-22.04`, never `ubuntu-latest`. No behaviour change; the 48-hour detail design is unchanged.

## 1.5.16

- The README (all 16 languages) now has a Roadmap section: a Rust rewrite is scheduled. Nothing changes in the program.
- API description: `by` on `/series` is now marked required, as the server has always treated it; a call without it is refused with `400` and error code `bad_request`. Nothing changes in the program.
- Hardening, no behaviour change in normal use: files in the data directory are replaced through randomly named temporary files; if the read-write and read-only API token files hold the same value, the read-only tier is disabled with a log line until they differ; stored-data deletion refuses paths outside the data directory; an unusable line in `blocked.txt` is logged at startup instead of silently ignored.
- Development: code, comments, pull requests and this changelog are now English only, checked by a CI guard. The localized READMEs and interface strings are unchanged.

## 1.5.15

- Built with Go 1.27.5, which fixes standard-library security issues. No behaviour change; upgrading is recommended.

## 1.5.14

- The Docker commands in the README (all 16 languages) and in the VyOS guide no longer publish the Web and sFlow ports on every interface of the host (`-p 8066:8066 -p 6343:6343/udp`): they are written `-p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp`, so an address has to be chosen. Nothing changes in the image or the program; an existing container keeps running as it is.
- At an interactive start, the sFlow listen address is chosen just like the Web address: the router's LAN address first, then `127.0.0.1` and `0.0.0.0`, and Enter keeps this machine only (where the router's own sFlow arrives). A router on another host needs its LAN address (or `0.0.0.0`) picked here, or `-listen` / `VYOS_SFLOW_LISTEN`. Nothing changes for a service, a container, a script or an explicit `-listen`: they are never asked, and the default stays `0.0.0.0:6343`. The port is not asked; a custom one is kept.

## 1.5.13

- The startup Web address prompt is now three numbered choices: the LAN address first, then 127.0.0.1 and 0.0.0.0, and typing an IP address manually also works. Enter still keeps 127.0.0.1 only, so exposing the Web UI takes an explicit choice. `-addr`/`VYOS_SFLOW_ADDR` accept a comma-separated list to listen on several addresses at once. Startup now prints the address to open in your browser, a VyOS firewall reminder, and a short SSH-tunnel hint when listening on 127.0.0.1 only.
- The AS ranking is removed. Typical exporters (VyOS's hsflowd among them) send no AS data, so the table was empty for most users while the documentation claimed it. The TOP and History pages now rank by host, application and protocol. This is a breaking API change: `dim=as` on the topn endpoint is refused with `400` and error code `bad_request`, like any unknown dimension. Existing stored data is untouched; old AS summary rows simply stop being written and age out with the rest.

## 1.5.12

- Time ranges now run from 15 minutes to 2 days in eleven steps: 15m, 30m, 1h, 2h, 4h, 6h, 8h, 12h, 18h, 1d and 2d. The steps are finer near the present, so today's traffic can be looked at in more detail.

## 1.5.11

- On the History page, the day's two-hour stretches now all start collapsed; open the stretch you want to see its rankings. This applies to every ranking view: hosts, applications, protocols and AS numbers.

## 1.5.10

- The History page's daily rankings now start from 2 days ago instead of 3, so the day just outside the 48-hour detail window has its own ranking tab like the days after it.

## 1.5.9

- The HTTP API is now a formal, versioned interface for scripts: every route answers under `/api/v1/` (the old `/api/` spelling keeps working), and the API description is served by the program itself at `GET /api/v1/openapi.json`. Two token files are created in the data directory on first start, `api-token` (read-write) and `api-token-readonly` (read-only); a read-only token can query everything and change nothing, so monitoring systems and scripts no longer need an administrator login. Existing deployments need no change: the tokens appear on their own, and clearing a token file disables that tier.
- The README now comes in 16 languages, with a language switch line at the top of each. The manual stays in English and was brought up to date: a terminal-view example that could not run as written is corrected, and page and button names now match the interface.

## 1.5.8

- Deleting one exporter address's stored data now removes its summaries and its 120-day hourly totals as well as its flow records, and data arriving while the deletion runs does not come back afterwards. The cleanup page's stored-data list is administrator-only to read, as deleting already was, and `/api/me` now reports the local token as `local: true` with `admin: false` instead of claiming administrator.
- Minutes with no recorded data are left as gaps in the chart instead of being drawn as zero traffic, and totals and rankings over a period with such minutes are marked *partial data*. The bandwidth figure is labelled *Bandwidth (5-min avg)*, which is what it has always been.
- When the accepted UDP source has been silent for over an hour while datagrams from other sources are being turned away, the pages warn about it, with how long it has been silent and how much was turned away. Its place is still never freed on its own; freeing it stays the administrator's choice on the cleanup page.
- The summaries behind the charts and the History rankings are now bounded in size. Host and dimension totals are kept in five-minute buckets and merge into one row per bucket instead of a row per flush. Each hour names at most a fixed number of hosts, applications and AS numbers; anything past that is counted in an `__other__` row, so totals stay exact. The disk guard still removes only flow records when space runs short, but when free space is critically low it now also removes the oldest summaries, and then the oldest hourly totals, so the database cannot fill the disk. The status JSON gets `summary_guard_cut` and `summary_folded`. Upgrading merges duplicate summary rows once, at the first start.
- The Sources page, the status and sign-in stay responsive when very many agents are listed: the listing no longer holds the collector or the session lock while it is worked out. The status and Sources answers now carry `state_limited`, the count of new agents and sampling states refused at the tracking limits.
- Rankings and pages asked for all at once queue instead of failing: the database connection pool is bounded, and a connection opened after a large query has used the temporary directory comes up ready.
- The too-short-password error now states the 12-character minimum.
- In the terminal view, opening Trends in the browser now opens the Overview chart explicitly instead of asking for a web page that does not exist.
- The dark-theme logo is now actually dark. Logos are cached for a day and revalidated with an ETag instead of being checked on every visit.
- The manual's counting description now matches the program: the declared sampling rate is used, sequence gaps do not compensate traffic, only agent-reported drops raise the multiplier, a rate of 0 is dropped, and the frame-length limit is 524,288 bytes.
- The API description now gives real response schemas for status, TOP, records, sources and cleanup; documents that records are truncated to the latest 24 hours; states administrator requirements in `x-admin-required`; and documents the retained manual-image route as answering 404 because no manual images are shipped.
- The accepted UDP source address and the agent/exporter address in the sFlow header are now labelled distinctly in the web and terminal views and in the API (`stream.source_address`, `sources[].agent_address`, `exporters[].exporter_address`; the old field names remain). Deleting stored exporter data does not change the accepted UDP source.
- Empty API collections now answer `[]` instead of `null`.

## 1.5.7

- The Sources page no longer stalls the collector when many agents are listed: the sampling states are grouped in one pass instead of being scanned again for every agent (10,000 agents with 65,536 states took about 9 seconds with the lock held; it is now instant). The page and the status asked for it every few seconds.
- The password rule beside the field said 8 characters in every language; the server has always required 12. It now says 12.
- When the accepted sFlow device is on the blocklist (`blocked.txt`), the Sources page, the web status and the terminal view say so and say how to fix it: nothing is received from a blocked device, and before this the page was just empty. The status JSON gets `stream.blocked`.

## 1.5.6

- **sFlow is taken from one device: the first that sends it.** vyos-sflow is for the router it runs on, whose sFlow comes from `127.0.0.1`, or for one router when it runs elsewhere. The first source address to send sFlow takes the place and keeps it across restarts (`sflow-device.txt` in the data directory); datagrams from any other address are dropped before they are decoded and counted. The Sources page and the status show the device, or that the first one to send will be taken. **Accept another device** on the Data cleanup page (administrator) frees the place for the next device that sends; stored data is kept. It replaces the header-identity rule (agent and sub-agent set in the configuration), which was not used. Upgrading: the first device to send after the upgrade takes the place; a second device that was sending before is from then on refused.
- Lighter on the router's CPU: a signed-in page no longer runs a password check with every request (each one cost a full PBKDF2 and held the session lock).
- `/healthz` reports unhealthy for 5 minutes after a write error, not until a restart.
- Fixed in the docs: the Korean History title and the manual said 98 days (it is 120); the README now says how small the hourly totals are more accurately; the API description listed HTTP Basic, which is not taken, missed the `30m` and `12h` ranges, and gave the wrong types for the manual.
- Tests no longer depend on the size of the disk they run on; the demo build refuses to empty the root, the repository or the home directory; CI runs the race detector on the API and DNS packages too.

## 1.5.5

- `retention-days` is now any number from 2 to 7 (2, the 48 hours, stays the default). The History page's day-by-day rankings get one tab for each day from 3 days ago back to the number you set (they were fixed at 3 to 5). Settings of 5 (1.5.1) and 6 (1.5.2, 1.5.3) still start and now mean 5 and 6 days back; nothing is deleted when you raise the number. Hourly totals are kept one day more than the number, so the oldest tab is a whole day.

## 1.5.3

- The History page's day-by-day rankings now look like the TOP page's: hosts are the two lists, clients and servers, 33 each, with the rank; application, protocol and AS are its table, up to 66. They were one merged list of ten. Clients and servers can now be ranked from the hourly totals.

## 1.5.2

- The History page is day by day: tabs for 3, 4 and 5 days ago, each opening that calendar day on the browser's clock as twelve two-hour stretches with a bar for the stretch's traffic and the top ten by host, application, protocol or AS. The busiest stretch opens first. It reads the hourly totals only, so it is quick on a small box and no filter applies. This replaces the 3/4/5-day cumulative ranking of 1.5.1. Today and yesterday stay on the TOP page.
- `retention-days` is now 2 or 6 (was 2 or 5), so that 5 days ago is a whole day. A service or container started with `retention-days 5` must be changed to 6. Going from 5 to 6 deletes nothing.
- With 2 days kept, the History page says what the day-by-day rankings need (`retention-days 6`). No new API: the page asks `/api/topn` for each two hours, and a short range that lies past the flow records is now answered from the hourly totals.
- Fixed in the docs: the API description of the long chart said 98 days; it is 120.

## 1.5.1

- The History page ranks the last 3, 4 or 5 days by host, application, protocol or AS number, with three buttons and nothing else, when `retention-days 5` is set. The rankings are built from hourly totals, so they are quick and light on a small box, and no filter applies. The TOP page stays capped at 48 hours; asking it for more is refused.
- The 3/4/5-day stacked chart is gone; the long chart now shows 120 days (kept 125).
- Flow records are always kept 48 hours. `retention-days` (2 or 5) now sets how long the hourly rankings are kept. The disk guard trims only flow records and leaves the rankings and the 120-day chart alone.
- Upgrading a database that kept 5 days of flow records (1.4.1, or 1.5.0 with `retention-days 5`) needs `-accept-48h-retention` once, because the records older than 48 hours expire.

## 1.5.0

- Flow detail is kept 2 days (48 hours) by default, as before. Keeping 5 days is opt-in: `-retention-days 5`, or `VYOS_SFLOW_RETENTION_DAYS=5` for the service or the container. Only 2 and 5 are accepted. How much detail takes depends on the traffic and on the router's sampling rate, so a small or low-storage VyOS box can leave it at the default. Lengthening deletes nothing; shortening needs `-accept-48h-retention`. A database that ran on 1.4.1, which kept 5 days, needs `VYOS_SFLOW_RETENTION_DAYS=5` to stay as it is, or that flag to go back to 48 hours.
- The disk is guarded: when the file system holding the data has less than a tenth free (counted as at least 1 GB and at most 5 GB), the oldest flow detail is removed early, never the last hour. The collection status shows how far detail goes back, in red with the reason when it was cut short.
- A History page: traffic by port service over the last 98 days, one point an hour, stacked like the overview. One total per hour and port service is kept for 100 days; flow detail, hosts and clients are not. An hour with nothing recorded is left blank. With 5 days of detail turned on, the page also has a chart of the last 3, 4 or 5 days. The main range bar stays at 15 minutes to 48 hours.
- Clearing all flow data on the cleanup page clears the hourly totals as well.

## 1.3.7

- TOP can rank traffic by AS number, next to host, application and protocol. The AS is the one the router reports for the external end of a flow in its sFlow export, so it needs a router that has BGP routes; without them the list stays empty. Only the number is shown.
- The extended_gateway AS path is read in full. A path longer than 64 ASes in one segment no longer shifts the reading of the rest of the record.
- The hourly Pages deploy waits a minute and retries once after a transient GitHub error.

## 1.3.6

- vyos-sflow now ships as an official container image on the GitHub Container Registry (`ghcr.io/githubflyideas/vyos-sflow`): the same static Linux amd64 binary, with accounts and history in a data volume. See "Run with Docker" in the README.

## 1.3.5

- The README demo is a new full walkthrough GIF: download, unpack, point VyOS sFlow at the collector, then the terminal and web views.
- vyos-sflow is now on Buy Me a Coffee — see the link at the top of the README or the Sponsor button if you want to support the project.
- Docs: the validation notes now state plainly that ARM64 is out of scope — releases ship for Linux amd64 only — instead of listing it among things not yet validated.

## 1.3.4

- The web page footer, the terminal help box and the --help text now carry a "Powered by githubflyideas/traffic66" line.

## 1.3.3

- An sFlow sample that declares a sampling rate of zero is dropped instead of being counted at face value: 1-in-0 is not a rate, and the sample carries no measurement.

## 1.3.2

- The API description is back: docs/openapi.json ships with the release again, and a test holds it equal to the routes the server registers and to the error code table.
- A wrong method on an API route is answered 405 with an Allow header and the JSON error, for GET as for every other method.
- /tls.crt with no certificate to download answers the JSON error, like the API routes.

## 1.3.1

- Navigation labels are back on one line.
- Themes are picked from five round buttons beside the page title, one per theme; a click or the arrow keys switches. The 48-hour retention note sits next to them as plain text.

## 1.3.0

- The overview chart and the collection status list fit their cards at every width, from a 320px phone to an ultrawide screen; no page scrolls sideways.
- Themes are picked from five rings, one per theme, no taller than the logo; it works with a click or the arrow keys.
- Navigation labels take two lines, broken only between words, so the top bar fits on one row from 1280px in every language.
- The device card moves to the bottom of the overview.
- The time range buttons' screen reader names start with the label shown (WCAG 2.5.3).

## 1.2.23

- Over HTTPS the account page shows the certificate in use: what it is valid for, its expiry and its SHA-256 fingerprint, with a download link.
- /tls.crt also serves a certificate given with -tls-cert, and only its certificates, never a key kept in the same file.
- /api/manual answers a missing file with the JSON error.

## 1.2.22

- Traffic is counted at the sampling rate the switch declares, raised only by the samples it reports dropping. Gaps in sequence numbers are shown, not counted in: on H3C they appear with nothing lost.
- The in and out charts add up every port sFlow is enabled on, so a link of several member ports is shown whole.
- New ranges: 30 minutes and 12 hours.
- TOP replaces Top 66; the main talkers list 33 clients and 33 servers.
- The API is for the web page and the terminal view only: HTTP Basic is no longer accepted, and the terminal view runs on the router itself.
- Sessions end a week after sign-in; a user keeps at most 32.
- Errors carry a fixed code and a message; a wrong method answers 405.
- With -tls-cert the status shows the certificate in use.

## 1.2.21

- Traffic and the interface check are scaled by the sampling rate the switch declares, raised only by datagrams lost on the way and samples the switch reports dropped. On switches that number the samples of their samplers in one series (H3C), 1.2.20 took the gaps for lost samples and counted about twice the traffic.
- Losses on the way are reported from the datagram sequence numbers.

## 1.2.20

- Traffic is scaled by the sampling rate the switch declares, raised only by samples lost on the way or dropped by the switch. The switch's sample_pool is no longer used for it.
- Every page and the sign-in page say that only the last 48 hours are kept.

## 1.2.19

- A larger, wide logo in the header.
- "Runtime diagnostics" is now "Collection status", and the overview's collection panel "Collection overview".
- The grey theme is now light green, the default as before.
- Expired data is removed once an hour.

## 1.2.18

- The interface list shows only the ports sFlow is enabled on.
- Addresses in the rankings and flow records are shown with their reverse DNS names, internal ones included.

## 1.2.17

- The overview opens in a fraction of a second at 24 and 48 hours, where it took many seconds.
- A 6-hour chart is drawn minute by minute instead of in 5-minute averages, so short bursts show at their real height.

## 1.2.16

- Every Go module is on its newest version, as are the build's GitHub Actions; `govulncheck` no longer reports the known vulnerability the old module set carried. DuckDB stays on 1.5.
- Each release is now tested by upgrading a data directory written by the latest published release.

## 1.2.15

- Sign-ins, failed sign-ins and lock-outs, sign-outs, password changes and resets, accounts created and deleted, sources blocked and unblocked, and deleted data are written to the service log as `audit:` lines naming who did it and from where. Clearing all history used to leave no trace at all.
- A sign-in with a name that has no account takes as long to refuse as one with a wrong password, so the time a refusal takes no longer tells which names exist.
- Over TLS the dashboard sends `Strict-Transport-Security`.
- Releases carry a signature for `SHA256SUMS` (Sigstore, made by the release workflow) and a software bill of materials (CycloneDX); `SECURITY.md` says how to verify them and how to report a vulnerability.
- Every change is scanned with `govulncheck` before a release; CodeQL and Dependabot watch the code and its dependencies.
- The manual describes the audit trail and how host-name lookups are made.

## 1.2.14

- Samples from hosts that sample after receive offload (frames over 64 KB) are counted again.

## 1.2.13

- Data cleanup can delete one device's stored data.
- Accessibility improvements for screen readers and keyboard use.
- Documentation of how the numbers are counted and how `tui` finds a service.

## 1.2.12

- Stricter checks on incoming samples; refused records are logged and counted.
- Works behind a reverse proxy that passes the host name on (see docs/VYOS.md).
- Account changes from `passwd` and the web UI at the same time are all kept; `passwd` accepts a piped password.
- Smaller fixes to sign-in, user names and the terminal UI.

## 1.2.11

- Build with Go 1.27.4.

## 1.2.10

- Security and robustness fixes for incoming data and account management.
- `tui` without options finds a running service on another port.
- Minimum password length is 12 characters everywhere.
- Better contrast in all themes; text fixes.

## 1.2.9

- Terminal UI: `tui -data` attaches to the running service on whatever port it uses; the third tab has its name again.
- Messages name vyos-sflow instead of traffic66.

## 1.2.8

- Users: resetting a user's password signs that user out everywhere; DELETE /api/users also takes the name in a JSON body.
- `passwd` says whether it added a user or changed a password.
- /api/overview answers 400 for a `dir` other than `in` or `out`.
- Text fixes.

## 1.2.7

- Users: adding a name that already exists no longer changes that user's password; use Reset password instead.

## 1.2.6

- Security: `./vyos-sflow serve` keeps the Web UI on `127.0.0.1:8066` unless an address is chosen. At the interactive prompt, Enter now means loopback only; type a private local IP for LAN access or `0.0.0.0`/`::` for all interfaces. Noninteractive starts without `-addr` or `VYOS_SFLOW_ADDR` also use `127.0.0.1`. **Compatibility:** wrappers that relied on the old all-interfaces default must pass `-addr 0.0.0.0:8066` (or a private IP) or set `VYOS_SFLOW_ADDR`. Installed services keep the address in their `service.env`. The sFlow listener default `0.0.0.0:6343` is unchanged, so remote exporters keep working.
- The startup log explains how to reach a loopback-only Web UI (choose `-addr` or use an SSH tunnel).
- Security: every Web response carries a Content-Security-Policy (same-origin scripts, no framing), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and `Cross-Origin-Opener-Policy: same-origin`.
- Release archives store files with owner and group 0 instead of the build user's IDs.
- The Go module path and the service installation download links use the current repository name `githubflyideas/vyos-sflow`; the help page links to this repository instead of traffic66. The TLS certificate download is named `vyos-sflow.crt`.
- License: vyos-sflow is licensed under Apache-2.0 only. The inherited PolyForm Noncommercial `LICENSE.md` and `ADDITIONAL-USE-GRANT.md` are removed; the Apache-2.0 `LICENSE` text is unchanged. New `NOTICE` (copyright and Traffic66 attribution) and `TRADEMARKS.md` (names and logo reserved, Apache-2.0 section 6) are shipped in release archives. `upstream-manifest.json` remains a historical provenance record.
- Documentation: the development build command embeds the commit so `./vyos-sflow version` matches the source. The legacy names `./vyso_sflow_data` and `traffic66.duckdb` are kept deliberately so existing data is still found.

## 1.2.5

- The top bar fits narrower windows: account and sign-out are never cut off.

## 1.2.4

- New look: navigation at the top, device and interface traffic on the overview, five themes from light to dark.
- Flow records are shown 100 to a page.

## 1.2.3

- Traffic is counted as in 1.1.2 again.
- Sources: interface reconciliation, each interface's own counters against the sampled traffic.

## 1.2.2

- sFlow: traffic is counted in full from devices that send two samplers' samples under one interface.

## 1.2.1

- Ignore repeated samples and keep sampling diagnostics stable when samples arrive out of order.
- Isolate loss compensation across exporter restarts and manual history cleanup.
- Preserve accepted in-memory history when downstream cleanup fails.
- Explain chart direction, ranking totals, estimated record multipliers and effective record windows in all 15 languages.
- Keep download, verification and extraction instructions consistent with the release.

## 1.2.0

- Overview: total, inbound and outbound bandwidth.
- Top 66: main talkers are back.
- Flow records page; the trends page is removed.
- More accurate traffic figures when sFlow samples are lost.

## 1.1.2

- Use the vyos-sflow project logo on the login screen and dashboard, with proportions preserved.

## 1.1.1

- Open a temporary terminal dashboard with `./vyos-sflow tui`; no separate service command is required.
- Stop owned collection and remove session-only data when quitting, without changing existing service history or accounts.
- Reuse an existing local service when available and preserve explicit connection options.

## 1.1.0

- Start directly with `./vyos-sflow serve` and an optional Web listen-address prompt.
- Keep accounts and rolling 48-hour history in `./vyso_sflow_data` by default.
- Receive sFlow v5 from reachable exporters without sender-identity setup.
- Browse traffic trends and Top IP, port and protocol rankings in 15 languages.
- Use the optional offline Shell installer for automatic systemd startup.
- Build and validate releases with Shell, Node.js, Go and Expect tooling.
