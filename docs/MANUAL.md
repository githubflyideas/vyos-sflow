# vyos-sflow operator manual

## First use

Follow the three steps in the repository README: configure your exporter, extract and run the executable, and open the dashboard. Sign in with the initial account and change its password before using analytics.

## Read your traffic

- **Overview:** the top indicators describe all traffic in the selected range. The chart can show all traffic, inbound or outbound. Direction is relative to the exporter/interface shown beside the chart, selected as the busiest interface in that range; it is not automatically the WAN interface and may change with the range. Below it, the device card and the interface table: each interface's speed, utilisation and traffic in and out as the device itself counts them, busiest first, with whether the samples match.
- **TOP:** the main talkers show the top 33 clients and top 33 servers side by side, or a table by host, application, protocol or AS. The AS table lists the external end's AS number as the router reports it in sFlow; routers without BGP routes report none, and the table is then empty. Client/server roles are inferred, not necessarily the packet source and destination. Both lists describe the same traffic from different perspectives: do not add their totals. The all-traffic total includes entries outside the displayed ranking.
- **History:** traffic by port service, stacked like the overview. With `retention-days` set from 3 to 7 (default 2), there are tabs from 3 days ago back to that many days: each opens that calendar day, on the browser's clock, as twelve two-hour stretches, ranked as on the TOP page: hosts as the two lists of who sent and fetched the most and who served the most, 33 each; application, protocol or AS as its table. Today and yesterday are on the TOP page, which keeps 15 minutes up to 48 hours. The rankings are built from hourly totals, so no filter applies. With the default 2 days there is no ranking, as the range bar already covers it. The chart shows the last 120 days, one point an hour; where the chart is narrower than the hours, each point is the busiest hour of its group, and the tooltip says so. An hour with nothing recorded is left blank. Neither follows the range bar or any filter.
- **Flow records:** the newest records first, 100 to a page (use Previous/Next), over at most 24 hours, optionally for one host. The page shows its effective time window even when the global selection is 48 hours. Traffic and packet counts are estimates; the multiplier is the measured effective sampling rate and is not the exporter's configured sampling ratio.
- **Diagnostics:** received samples, configured stream identity, reception diagnostics and interface reconciliation: each interface's own counters against what the samples add up to. A direction far below 100% is usually not sampled on the device; enable sFlow counter polling for this table.

Select a time range from 15 minutes to 48 hours. The default is one hour. Traffic values are estimates derived from samples, not exact interface counters. Port/application labels describe service ports rather than deep packet inspection. Choose your preferred interface language from the language selector, and one of five themes, from light to dark, with the five round buttons next to the page title: each button is a theme, and a click (or the arrow keys) switches to it.

## Receiving samples

The default UDP listener is `0.0.0.0:6343`. Configure the exporter to send sFlow v5 to this machine; on the same VyOS router use `127.0.0.1:6343`. No setup is needed to choose the device: sFlow is taken from **one device**, the first address that sends it, and kept in `sflow-device.txt` in the data directory, so a restart keeps it. On the router itself that is `127.0.0.1`. Datagrams from any other address are dropped on arrival and counted; the Sources page shows the device and the count. To use another device (the router moved to a new address, or vyos-sflow now serves a different one), open **Data cleanup** and choose **Accept another device**: the next device that sends takes the place, and stored data is kept. The device is the UDP source address; a UDP source address can be forged by anyone who can reach the port, so restrict UDP access to the device as well.

## Temporary terminal view

Run `./vyos-sflow tui` over SSH for a one-command session. It looks for a running service first: the address a service writes into its data directory at start (`./vyso_sflow_data`, or `VYOS_SFLOW_DATA`) when that address answers, else `127.0.0.1:8066`. Options `-data` or `-url` always connect to an existing service on this machine, with the token the service keeps in its data directory; the terminal view does not sign in from other machines (use the web page there). If no local service is running, it starts a temporary collector, stores session data in a private temporary directory and connects the TUI through a loopback-only API. It still receives sFlow on UDP `0.0.0.0:6343`; configure sampling as described in the README and restrict UDP access to trusted devices.

Press `q` or `Ctrl+C` to exit. The session's collector stops and its temporary data is removed; this does not clear existing persistent history or accounts. If TUI connected to an already running service, that service continues running after you quit. For an explicit service address and account, use `./vyos-sflow tui -url http://ROUTER_IP:8066 -user admin`. Existing account restrictions still apply.

Use `serve` or an installed service for continuous collection and rolling history between viewing sessions.

## Clear history

Administrators can clear all historical flow records and summaries through the cleanup control. Confirm both prompts. This also clears the latest records and the 120-day hourly totals. Accounts, configuration and the accepted device's place remain intact. Back up first: this operation cannot be undone by the application.

## Data and accounts

For the README foreground command, history and accounts are in `./vyso_sflow_data` relative to the directory where you launch the process. Keep that directory when restarting or replacing the executable. An installed service uses `/config/vyos-sflow/data` by default. Flow records are kept 48 hours; the hourly rankings behind the History page are kept 2 days by default, or longer with `retention-days` (3 to 7). The service removes what has expired once an hour. When the file system holding the data has less than a tenth free (counted as at least 1 GB and at most 5 GB), the oldest flow records are removed early, never the last hour, and the collection status shows in red how far records now go back: how much they take depends on the traffic and on the router's sampling rate. The hourly rankings are not touched by this. They are bounded in size: each hour names at most a fixed number of hosts, applications and AS numbers, and anything past that is counted in an `__other__` row, so totals stay exact. Only when free space is critically low (a sixteenth of the file system, counted as at least 4 MB and at most 64 MB) are the oldest rankings removed, and then the oldest of the 125 days of hourly totals, never the last day. One total per hour and port service is kept for 125 days, for the 120-day chart. Stop the service before backing up the entire directory, including account files and Parquet data. Keep backups private.

## Audit trail

Signing in and out, failed sign-ins and lock-outs (five failures from one address lock it out for a minute), password changes and resets, accounts created and deleted, and deleted data each write one line to the service log, starting with `audit:` and naming the account it concerns, who did it (`by`, `local` for the terminal view on this machine) and the address it came from. Passwords never appear in it. For an installed service:

```sh
sudo journalctl -u vyos-sflow.service --no-pager | grep audit:
```

The journal keeps these lines as long as the system's journal settings keep its logs; keep them longer by forwarding the journal to your log server.

The installer refuses nonempty existing data directories. Follow the installation guide for upgrades; never delete a data directory merely to get past a warning. Existing accounts are not reset. Restart after changing a password with the command-line tool to revoke existing sessions.

## Troubleshooting

Healthy HTTP alone does not prove samples are arriving. Check Sources, exporter destination and firewall rules when charts remain empty. For direct execution, inspect output in the running terminal. For an installed service, check status and logs:

```sh
sudo systemctl status vyos-sflow.service
sudo journalctl -u vyos-sflow.service -n 50 --no-pager
```

For direct execution the Web UI listens on `127.0.0.1:8066` unless an address is chosen at the prompt or with `-addr`; the sFlow UDP listener uses all interfaces. The installed service uses the addresses in its `service.env` (all interfaces in the shipped template). Restrict management access to a private network; HTTP is unencrypted and TLS is optional. Over TLS the dashboard asks browsers to keep using HTTPS for a year (HSTS); a browser ignores that while it has not accepted the certificate. See the installation guide for configuration and the validation document for compatibility limits.

## How the numbers are counted

- **Sampling.** Each sampled packet counts as the sampling rate's worth of packets and bytes. The rate used is measured from the agent's sample pool every 30 seconds once 30 samples have arrived; until then, and right after the agent's configured rate changes, the configured rate is used. A measured rate outside half to four times the configured one is not trusted and the configured rate is used instead.
- **Lost exports.** Gaps in an agent's sequence numbers are reported as loss on the diagnostics page. The measured rate makes up for lost samples from the next measurement on; samples counted before it are not corrected afterwards, so the first half minute of a lossy agent reads low.
- **Duplicates.** A datagram repeated straight after itself (same sequence number and pool) is dropped. A copy that arrives later, after other datagrams, is counted again: sFlow carries nothing that would tell a replay from new data.
- **Sampling rate 0.** Treated as 1 in 1 and shown as 1:0; such an agent is misconfigured.
- **Impossible values.** A sample with a frame larger than 65,599 bytes, a sampling rate above 1 in 16,777,216, or a record above 64 TiB is refused; the count is in the log and in the status data as `implausible`.
- **Recent minutes.** Data for a minute keeps arriving for about a minute after it; until then the minute is shown as received so far. *Bandwidth (5-min avg)* is the average over the last five complete minutes, so it reads 0 for the first minutes after start.
- **Minutes with no data.** A minute in which nothing was recorded — the device silent, the collector down, the data deleted — is left as a gap in the chart, not drawn as zero traffic: no data is not the same as no traffic. Totals and rankings over a period that has such minutes are marked *partial data*.

## Name lookups

The rankings and the flow records show each address with its reverse DNS (PTR) name, internal addresses included. The names are asked of the resolver this machine is configured to use, the same one its other programs use, at most 50 a second, and an answer is kept for ten minutes; an address without a PTR record is shown as it is. Private addresses are asked about too, so a resolver outside your network would learn which internal addresses were looked up; point the system at an internal resolver if that matters. The terminal view shows addresses only.

## Deleting one device's data

**Data cleanup** lists the devices with stored traffic. Deleting one removes its flow records, its minute and hourly summaries and its 120-day hourly totals, for a device whose traffic should not count (forged or broken exports, or a test device). Its reception diagnostics are forgotten too. Data that arrives while the deletion runs is discarded with the rest; if the device keeps sending afterwards, that new data is stored again. Deleting data does not free the accepted device's place and does not block the device: use **Accept another device** to change which device is taken from. With one device accepted, another device's data is stored only if it arrived before an upgrade to a version with this rule, or while that device had the place. If a device keeps sending, you can also block it: stop the service, add the device's address on a line of its own to `blocked.txt` in the data directory, and start the service again; its datagrams are then dropped on arrival. (The running service writes counts back into that file, so an edit made while it runs is lost.) A flow that another device also reported keeps counting through that device's copy. Summaries written before they were kept per device are rebuilt from the flow records that remain; aggregate history older than the flow records cannot be separated by device, so a long range overlapping it may be refused, and the 120-day chart leaves a gap there, rather than showing totals that still hold the deleted device.
