<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="vyos-sflow logo" width="420"></picture>
</p>

**English** · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow: download, run and open the dashboard" src="docs/images/vyos-sflow-quickstart.gif" />

Local sFlow traffic analysis for VyOS and Linux. View bandwidth, top talkers and recent flow records in your browser or over SSH.

<br>

### ▶ [Try the live demo (read-only, simulated traffic)](https://githubflyideas.github.io/vyos-sflow/demo/)

<br>

[Quick start](#quick-start) · [More settings](#more-settings) · [Terminal view](#temporary-terminal-view-tui) · [Screenshots](#screenshots) · [User manual](docs/MANUAL.md) · [Service installation](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) — if vyos-sflow is useful to you, you can support the project here.

| Feature | Details |
| --- | --- |
| Web | Bandwidth, interface traffic from the device’s own counters, client/server rankings and flow records; five themes from light to dark |
| TUI | One command for a temporary view over SSH |
| History | Flow records for 2 days (48 hours); less when the disk runs short. Rankings by host, application and protocol for today and yesterday, for each of the days 2 to 7 days ago when you set `retention-days`, and hourly totals by port service for 120 days. The summaries behind them are bounded in size, so the database cannot fill the disk. Stored with DuckDB™ |
| UI text | 15 interface languages |
| Build | Linux amd64, including VyOS |

## Quick start

New here? These three steps are all you need. Everything else on this page is optional and sits below the line.

### 1. Enable traffic sampling

Connect to the router over SSH. Replace `eth0` with the interface you want to monitor and `ROUTER_IP` with that interface's IPv4 address. Find it with `ip -4 addr show dev eth0`. Skip this step if sFlow already sends to `127.0.0.1:6343`.

```sh
configure
set system sflow interface eth0
set system sflow agent-address ROUTER_IP
set system sflow sampling-rate 1000
set system sflow polling 30
set system sflow server 127.0.0.1 port 6343
commit
save
exit
```

### 2. Download and run

In a writable directory on the router:

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

At the Web address prompt, the router's LAN address is listed first: type its number — or type an IP address — to open the dashboard from your network. Press **Enter** to keep it on this machine only (`127.0.0.1`); choose `0.0.0.0` only if you really want every interface. Without a terminal (scripts, pipes) there is no prompt and the Web UI stays on `127.0.0.1`.

Startup asks twice: that was the Web address. The second prompt is the sFlow address — just press **Enter** there, because this router's sFlow goes to `127.0.0.1`. Choose the LAN IP there only if another device sends sFlow to this machine.

Want the History page to rank each day from 2 to 7 days ago? Run `./vyos-sflow serve -retention-days 7` instead of `./vyos-sflow serve` (any of 3 to 7; see [History days](#how-many-days-the-history-page-ranks)).

### 3. Open the dashboard

Open **`http://ROUTER_IP:8066`** in your browser, using the address you chose. If the page does not open, check the VyOS firewall: allow TCP 8066 (web) and UDP 6343 (sFlow) to the router itself. If you kept `127.0.0.1`, first open an SSH tunnel on your computer with `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP`, then open `http://127.0.0.1:8066`. Sign in with **`admin` / `tryvyossflow66`**, change the password, then open **Overview** or **Top**. Charts fill as sampled traffic arrives; **Sources** helps diagnose an empty chart.

That is all: you now have traffic charts, top clients and servers, and flow records. Keep the terminal open while it runs; press `Ctrl+C` to stop.

---

## More settings

For when you want more than the quick start: how long history is kept, stopping and restarting, security, and Docker.

### Stop and restart, where the data lives

**Stop and restart:** keep this terminal or SSH session open while running. Press `Ctrl+C` to stop; run `./vyos-sflow serve` from the same directory to continue. Accounts and history are stored in `./vyso_sflow_data` — keep this folder. (The spelling `vyso` is historical and kept on purpose so existing data is found after an upgrade.)

> [!WARNING]
> The Web UI (TCP `8066`) listens on `127.0.0.1` unless you choose addresses at the prompt or with `-addr`/`VYOS_SFLOW_ADDR` (comma-separated for several). The sFlow UDP address (`6343`) is chosen the same way at an interactive start: Enter keeps this machine only, which is where this router's own sFlow arrives; pick the LAN address for a router on another host. `-listen`/`VYOS_SFLOW_LISTEN` set it without a question. A service, a container or a script is never asked and listens on all interfaces, so bind it with `-listen` or restrict UDP with your firewall. sFlow is taken from **one device**: the first address that sends it (`127.0.0.1` for this router itself). Datagrams from any other address are dropped and counted on the Sources page. To switch to another device, use **Accept another UDP source** on the Data cleanup page. The place is never freed on its own: if the accepted source goes silent for over an hour while other sources are being turned away, the pages warn about it instead of leaving collection silently dead. Change the default password before exposing the Web UI anywhere. HTTP is unencrypted; [TLS is optional](docs/VYOS.md). Releases up to 1.2.5 bound the Web UI to all interfaces by default; see the [changelog](CHANGELOG.md).

### How many days the History page ranks

Flow records are always kept 2 days (48 hours). The History page ranks hosts, applications and protocols for today and yesterday by default, opening on yesterday when it has traffic. It can also rank each of the days 2 to 7 days ago; set `retention-days` to how many days back you want, 3 to 7. The default is 2, which keeps today and yesterday. The number is the oldest tab: 5 gives today, yesterday and the days 2, 3, 4 and 5 days ago. The hourly totals behind it are small: a few rows per host, application and protocol each hour, not one per flow.

**Running the binary directly** (step 2 above), 7 days back:

```sh
./vyos-sflow serve -retention-days 7
```

**Installed as a service** ([docs/VYOS.md](docs/VYOS.md)): in `/config/vyos-sflow/service.env`, change `VYOS_SFLOW_RETENTION_DAYS=2` to `VYOS_SFLOW_RETENTION_DAYS=7` (add the line if your file does not have it), then run `sudo systemctl restart vyos-sflow.service`.

**Docker:** add `-e VYOS_SFLOW_RETENTION_DAYS=7`, as in the second command under [Run with Docker](#run-with-docker).

Raising the number later keeps everything. Lowering it deletes the rankings older than the new number, so it asks for `-accept-48h-retention` (or `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`) once; back up the data directory first.

### Run with Docker

The official container image is published on the GitHub Container Registry. It runs the same static Linux amd64 binary, with accounts and history kept in a named volume so they survive container replacement.

**2 days of flow detail (48 hours), the default:**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**day-by-day rankings on the History page**, here for 7 days back. The only difference is the `VYOS_SFLOW_RETENTION_DAYS=7` line (any of 3 to 7); flow records stay 48 hours:

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  -e VYOS_SFLOW_RETENTION_DAYS=7 \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

Run one of the two. Only 2 to 7 are accepted. To change an existing container, remove it (`docker rm -f vyos-sflow`) and run the other command with the same volume: going to more days keeps everything; going to fewer days needs `-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true` as well, because hourly rankings older than 2 days are then deleted for good (back up the volume first).

Replace `HOST_IP` with the address of this host that your browser and your router reach (`127.0.0.1` keeps a port to this machine only). Docker publishes a port on every interface of the host unless you give it an address, and it can do so around host firewall tools such as ufw, so a port written without an address may be open to the Internet. Open `http://HOST_IP:8066` and sign in as `admin` with the password you set. The password needs at least 12 characters and only applies to a fresh volume; an existing volume keeps its accounts. Point your router's sFlow at UDP 6343 on the host; the first device that sends is the only one accepted. The database is embedded in the data volume, so there is no separate database server to install or run. Pin a release instead of `latest` if you prefer, for example `ghcr.io/githubflyideas/vyos-sflow:1.5.18`.

### Temporary terminal view (TUI)

For a quick look over SSH, run one command:

```sh
./vyos-sflow tui
```

- **No local service running:** starts a temporary sFlow collector and opens the terminal dashboard. No separate `serve` command, browser or service installation is needed.
- **Local service already running:** connects to it using its local credentials instead of starting a second collector. A service counts as running when the data directory (`./vyso_sflow_data`, or `VYOS_SFLOW_DATA`) holds the address the service wrote at start and that address answers, or when something listens on `127.0.0.1:8066`. `-data`, `-url` always connect to an existing service.
- **Quit with `q` or `Ctrl+C`:** closes the TUI and any temporary collector it started. An existing service keeps running.

Standalone TUI history lasts only for that session. Its temporary data is removed on exit; existing accounts and `./vyso_sflow_data` are not cleared. Keep using `serve` or the optional system service when you want continuous collection and persistent history.

Press `?` for keyboard help. The terminal view runs on the router itself, over SSH, and attaches to the service there with the service's own token; `-data DIR` names the service's data directory when it is not the default. From another machine, use the web page. Explicit connection options never start a replacement collector if the connection fails.

### API for scripts

Everything the pages show is also a JSON API under `/api/v1` (the older `/api` spelling of each route still works). No setting turns it on: on first start the service writes two API tokens into the data directory, `api-token` (read-write) and `api-token-readonly` (read-only, for handing to a monitoring system). Send one as a bearer token:

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

The read-only token can only read; the administrator calls stay closed to it. The full description is served at `/api/v1/openapi.json` and kept in [docs/openapi.json](docs/openapi.json); the [manual](docs/MANUAL.md) has the details.

## Reading the numbers

| View | What the numbers mean |
| --- | --- |
| Overview | Top indicators cover all traffic in the selected range. Minutes with no recorded data are left as gaps in the chart, not drawn as zero, and totals over a period with such minutes are marked *partial data*. Inbound/outbound chart directions are relative to the displayed exporter and interface, not automatically a WAN link. Interface traffic comes from the device’s own interface counters (the same values SNMP reads). |
| TOP | The top 33 clients and top 33 servers are two perspectives on the same traffic. Roles are inferred; do not add the two lists together. The all-traffic total also includes entries outside the ranking. |
| Flow records | The newest records first, 100 to a page, over at most 24 hours, even with a global 48-hour selection. The page shows the effective window. The estimated multiplier is the measured effective sampling rate; it is not the router's configured sampling ratio. |
| Diagnostics | Interface reconciliation compares each interface’s own counters with what the samples add up to; a direction far from 100% is usually not sampled on the device. |

## Screenshots

These captures show the application running, rather than UI mockups.

### Web dashboard

Native VyOS capture of v1.2.9: the router's own sFlow samples real downloads at 1 in 1000, on a VyOS 2026.10.30 rolling live ISO in a VM. Nothing is mocked or edited; the VM loses some sFlow packets on receipt, which the diagnostics page reports.

![Overview on VyOS](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>View client/server rankings, flow records and interface reconciliation</summary>

**Client and server rankings**

![TOP main talkers on VyOS](docs/images/screenshots/vyos/web-top.png)

**Recent flow records**

![Flow records on VyOS](docs/images/screenshots/vyos/web-records.png)

**Interface reconciliation**

![Diagnostics with interface reconciliation on VyOS](docs/images/screenshots/vyos/web-sources.png)


</details>

### Terminal UI

A real Linux terminal running v1.2.9 with synthetic sFlow sent to the collector:

![Terminal UI showing Top hosts](docs/images/screenshots/v1.2.9/tui-top.png)

## Optional setup

Want automatic startup? [Install as a service](docs/VYOS.md). Otherwise, keep running the executable directly.

[Configuration](docs/VYOS.md) · [User manual](docs/MANUAL.md) · [Compatibility and validation](docs/VALIDATION.md) · [Security and verifying a download](SECURITY.md)

## Roadmap

- Rust rewrite — scheduled.

## License and trademarks

vyos-sflow is licensed under the **[Apache License 2.0](LICENSE)**. Keep the [NOTICE](NOTICE) file with redistributions. vyos-sflow is derived from [Traffic66](https://github.com/githubflyideas/traffic66) by the same copyright holder; the license files inherited from Traffic66 in earlier commits have been replaced by Apache-2.0. [upstream-manifest.json](upstream-manifest.json) is a historical provenance record of the upstream files at the time of derivation, including those former license files; its hashes are intentionally left unchanged.

The license does not grant trademark rights. The names "vyos-sflow" and "Traffic66" and the project logo are reserved; see [TRADEMARKS.md](TRADEMARKS.md). Third-party licenses and notices are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

**DuckDB is a trademark of the DuckDB Foundation.** This project uses DuckDB as its embedded database. It is not an official DuckDB product and is not affiliated with, sponsored by or endorsed by the DuckDB Foundation. DuckDB is distributed under the MIT license; software licenses do not grant rights to DuckDB trademarks or logos.
