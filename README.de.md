<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="vyos-sflow-Logo" width="420"></picture>
</p>

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · **Deutsch** · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow: herunterladen, ausführen und das Dashboard öffnen" src="docs/images/vyos-sflow-quickstart.gif" />

Lokale sFlow-Traffic-Analyse für VyOS und Linux. Sehen Sie sich Bandbreite, die größten Traffic-Verursacher und aktuelle Flow-Datensätze in Ihrem Browser oder über SSH an.

**▶ [Live-Demo ausprobieren (schreibgeschützt, simulierter Traffic)](https://githubflyideas.github.io/vyos-sflow/demo/)**

[Schnellstart](#schnellstart) · [Weitere Einstellungen](#weitere-einstellungen) · [Terminalansicht](#temporäre-terminalansicht-tui) · [Screenshots](#screenshots) · [Benutzerhandbuch](docs/MANUAL.md) · [Dienstinstallation](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) — wenn vyos-sflow für Sie nützlich ist, können Sie das Projekt hier unterstützen.

| Funktion | Details |
| --- | --- |
| Web | Bandbreite, Interface-Traffic aus den eigenen Zählern des Geräts, Client-/Server-Ranglisten und Flow-Datensätze; fünf Themes von hell bis dunkel |
| TUI | Ein Befehl für eine temporäre Ansicht über SSH |
| History | Flow-Datensätze für 2 Tage (48 Stunden); weniger, wenn der Speicherplatz knapp wird. Ranglisten nach Host, Anwendung, Protokoll für jeden der Tage vor 2 bis 7 Tagen, wenn Sie `retention-days` setzen, und stündliche Summen nach Port-Dienst für 120 Tage. Die zugrunde liegenden Zusammenfassungen sind größenbegrenzt, sodass die Datenbank die Festplatte nicht füllen kann. Gespeichert mit DuckDB™ |
| UI-Text | 15 Sprachen der Oberfläche |
| Build | Linux amd64, einschließlich VyOS |

## Schnellstart

Neu hier? Diese drei Schritte sind alles, was Sie brauchen. Alles andere auf dieser Seite ist optional und steht unter der Linie.

### 1. Traffic-Sampling aktivieren

Verbinden Sie sich über SSH mit dem Router. Ersetzen Sie `eth0` durch das Interface, das Sie überwachen möchten, und `ROUTER_IP` durch die IPv4-Adresse dieses Interface. Finden Sie sie mit `ip -4 addr show dev eth0`. Überspringen Sie diesen Schritt, wenn sFlow bereits an `127.0.0.1:6343` sendet.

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

### 2. Herunterladen und ausführen

In einem beschreibbaren Verzeichnis auf dem Router:

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

Bei der Abfrage der Web-Adresse stehen die LAN-Adressen dieses Routers zuerst in der Liste: Geben Sie die Nummer einer Adresse ein, um das Dashboard aus Ihrem Netzwerk zu öffnen. Drücken Sie **Enter**, um es nur auf diesem Rechner zu lassen (`127.0.0.1`); wählen Sie `0.0.0.0` nur, wenn Sie wirklich jedes Interface möchten. Ohne Terminal (Skripte, Pipes) gibt es keine Abfrage und die Web-UI bleibt auf `127.0.0.1`.

Beim Start wird zweimal gefragt: Das war die Web-Adresse. Die zweite Abfrage ist die sFlow-Adresse — drücken Sie dort einfach **Enter**, denn das sFlow dieses Routers geht an `127.0.0.1`. Wählen Sie dort die LAN-IP nur, wenn ein anderes Gerät sFlow an diese Maschine sendet.

Soll die History-Seite jeden Tag von vor 2 bis 7 Tagen auswerten? Führen Sie `./vyos-sflow serve -retention-days 7` statt `./vyos-sflow serve` aus (irgendein Wert von 3 bis 7; siehe [History-Tage](#wie-viele-tage-die-history-seite-auswertet)).

### 3. Dashboard öffnen

Öffnen Sie **`http://ROUTER_IP:8066`** in Ihrem Browser, mit der IP, die Sie eingegeben haben. Öffnet sich die Seite nicht, prüfen Sie die VyOS-Firewall: Erlauben Sie TCP 8066 (Web) und UDP 6343 (sFlow) zum Router selbst. Wenn Sie `127.0.0.1` behalten haben, öffnen Sie zuerst auf Ihrem Computer einen SSH-Tunnel mit `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP` und öffnen Sie dann `http://127.0.0.1:8066`. Melden Sie sich mit **`admin` / `tryvyossflow66`** an, ändern Sie das Passwort und öffnen Sie dann **Overview** oder **Top**. Die Diagramme füllen sich, sobald gesampelter Traffic eintrifft; **Sources** hilft bei der Diagnose eines leeren Diagramms.

Das ist alles: Sie haben jetzt Traffic-Diagramme, die Top-Clients und -Server und Flow-Datensätze. Lassen Sie das Terminal offen, während es läuft; drücken Sie `Ctrl+C` zum Stoppen.

---

## Weitere Einstellungen

Für den Fall, dass Sie mehr als den Schnellstart möchten: wie lange die History aufbewahrt wird, Stoppen und neu Starten, Sicherheit und Docker.

### Stoppen und neu starten, wo die Daten liegen

**Stoppen und neu starten:** Lassen Sie dieses Terminal oder diese SSH-Sitzung offen, während es läuft. Drücken Sie `Ctrl+C` zum Stoppen; führen Sie `./vyos-sflow serve` aus demselben Verzeichnis aus, um fortzufahren. Konten und History werden in `./vyso_sflow_data` gespeichert — behalten Sie diesen Ordner. (Die Schreibweise `vyso` ist historisch und wird absichtlich beibehalten, damit vorhandene Daten nach einem Upgrade gefunden werden.)

> [!WARNING]
> Die Web-UI (TCP `8066`) hört auf `127.0.0.1`, sofern Sie keine Adresse bei der Abfrage oder mit `-addr`/`VYOS_SFLOW_ADDR` wählen. sFlow UDP `6343` hört auf allen Interfaces, damit ein Router auf einem anderen Host es erreichen kann; wenn der Exporter dieser Router ist, verwenden Sie `-listen 127.0.0.1:6343`, andernfalls beschränken Sie UDP mit Ihrer Firewall. sFlow wird von **einem Gerät** angenommen: der ersten Adresse, die es sendet (`127.0.0.1` für diesen Router selbst). Datagramme von jeder anderen Adresse werden verworfen und auf der Sources-Seite gezählt. Um zu einem anderen Gerät zu wechseln, verwenden Sie **Accept another UDP source** auf der Data cleanup-Seite. Der Platz wird nie von selbst freigegeben: Wenn die akzeptierte Quelle über eine Stunde still bleibt, während andere Quellen abgewiesen werden, warnen die Seiten davor, statt die Sammlung still tot zu lassen. Ändern Sie das Standardpasswort, bevor Sie die Web-UI irgendwo exponieren. HTTP ist unverschlüsselt; [TLS ist optional](docs/VYOS.md). Releases bis 1.2.5 banden die Web-UI standardmäßig an alle Interfaces; siehe das [Changelog](CHANGELOG.md).

### Wie viele Tage die History-Seite auswertet

Flow-Datensätze werden immer 2 Tage (48 Stunden) aufbewahrt. Die History-Seite kann außerdem Hosts, Anwendungen, Protokolle für jeden der Tage vor 2 bis 7 Tagen auswerten; setzen Sie `retention-days` auf die Anzahl der Tage zurück, die Sie möchten, 3 bis 7. Der Standardwert ist 2, was keine Tages-Tabs zeigt. Die Zahl ist der älteste Tab: 5 ergibt die Tage vor 2, 3, 4 und 5 Tagen. Die stündlichen Summen dahinter sind klein: ein paar Zeilen pro Host, Anwendung, Protokoll jede Stunde, nicht eine pro Flow. Heute und gestern werden standardmäßig immer gerankt.

**Die Binärdatei direkt ausführen** (Schritt 2 oben), 7 Tage zurück:

```sh
./vyos-sflow serve -retention-days 7
```

**Als Dienst installiert** ([docs/VYOS.md](docs/VYOS.md)): Ändern Sie in `/config/vyos-sflow/service.env` `VYOS_SFLOW_RETENTION_DAYS=2` zu `VYOS_SFLOW_RETENTION_DAYS=7` (fügen Sie die Zeile hinzu, wenn Ihre Datei sie nicht hat), und führen Sie dann `sudo systemctl restart vyos-sflow.service` aus.

**Docker:** Fügen Sie `-e VYOS_SFLOW_RETENTION_DAYS=7` hinzu, wie im zweiten Befehl unter [Mit Docker ausführen](#mit-docker-ausführen).

Das spätere Erhöhen der Zahl behält alles. Das Verringern löscht die Ranglisten, die älter als die neue Zahl sind, daher verlangt es einmal `-accept-48h-retention` (oder `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`); sichern Sie zuerst das Datenverzeichnis.

### Mit Docker ausführen

Das offizielle Container-Image wird in der GitHub Container Registry veröffentlicht. Es führt dieselbe statische Linux-amd64-Binärdatei aus, mit Konten und History in einem benannten Volume, sodass sie den Austausch des Containers überstehen.

**2 Tage Flow-Detail (48 Stunden), der Standard:**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**tagesweise Ranglisten auf der History-Seite**, hier für 7 Tage zurück. Der einzige Unterschied ist die Zeile `VYOS_SFLOW_RETENTION_DAYS=7` (irgendein Wert von 3 bis 7); Flow-Datensätze bleiben 48 Stunden:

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

Führen Sie einen der beiden aus. Nur 2 bis 7 werden akzeptiert. Um einen vorhandenen Container zu ändern, entfernen Sie ihn (`docker rm -f vyos-sflow`) und führen Sie den anderen Befehl mit demselben Volume aus: Zu mehr Tagen zu gehen behält alles; zu weniger Tagen zu gehen braucht außerdem `-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true`, weil stündliche Ranglisten, die älter als 2 Tage sind, dann endgültig gelöscht werden (sichern Sie zuerst das Volume).

Öffnen Sie `http://HOST_IP:8066` und melden Sie sich als `admin` mit dem Passwort an, das Sie gesetzt haben. Das Passwort braucht mindestens 12 Zeichen und gilt nur für ein frisches Volume; ein vorhandenes Volume behält seine Konten. Richten Sie das sFlow Ihres Routers auf UDP 6343 auf dem Host; das erste Gerät, das sendet, ist das einzige akzeptierte. Die Datenbank ist im Daten-Volume eingebettet, sodass es keinen separaten Datenbankserver zu installieren oder auszuführen gibt. Fixieren Sie ein Release statt `latest`, wenn Sie möchten, zum Beispiel `ghcr.io/githubflyideas/vyos-sflow:1.5.18`.

### Temporäre Terminalansicht (TUI)

Für einen schnellen Blick über SSH führen Sie einen Befehl aus:

```sh
./vyos-sflow tui
```

- **Kein lokaler Dienst läuft:** startet einen temporären sFlow-Kollektor und öffnet das Terminal-Dashboard. Kein separater `serve`-Befehl, Browser oder Dienstinstallation ist nötig.
- **Lokaler Dienst läuft bereits:** verbindet sich mit ihm mit seinen lokalen Anmeldedaten, statt einen zweiten Kollektor zu starten. Ein Dienst gilt als laufend, wenn das Datenverzeichnis (`./vyso_sflow_data` oder `VYOS_SFLOW_DATA`) die Adresse enthält, die der Dienst beim Start geschrieben hat, und diese Adresse antwortet, oder wenn etwas auf `127.0.0.1:8066` hört. `-data`, `-url` verbinden sich immer mit einem vorhandenen Dienst.
- **Beenden mit `q` oder `Ctrl+C`:** schließt die TUI und jeden temporären Kollektor, den sie gestartet hat. Ein vorhandener Dienst läuft weiter.

Die History der eigenständigen TUI dauert nur für diese Sitzung. Ihre temporären Daten werden beim Beenden entfernt; vorhandene Konten und `./vyso_sflow_data` werden nicht gelöscht. Verwenden Sie weiterhin `serve` oder den optionalen Systemdienst, wenn Sie kontinuierliche Sammlung und dauerhafte History möchten.

Drücken Sie `?` für Tastaturhilfe. Die Terminalansicht läuft auf dem Router selbst, über SSH, und hängt sich dort mit dem eigenen Token des Dienstes an den Dienst; `-data DIR` nennt das Datenverzeichnis des Dienstes, wenn es nicht der Standard ist. Von einem anderen Rechner aus verwenden Sie die Webseite. Explizite Verbindungsoptionen starten nie einen Ersatz-Kollektor, wenn die Verbindung fehlschlägt.

### API für Skripte

Alles, was die Seiten zeigen, ist auch eine JSON-API unter `/api/v1` (die ältere Schreibweise `/api` jeder Route funktioniert noch). Keine Einstellung schaltet sie ein: Beim ersten Start schreibt der Dienst zwei API-Tokens in das Datenverzeichnis, `api-token` (lesen-schreiben) und `api-token-readonly` (schreibgeschützt, zur Weitergabe an ein Monitoring-System). Senden Sie eines als Bearer-Token:

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

Das schreibgeschützte Token kann nur lesen; die Administrator-Aufrufe bleiben für es geschlossen. Die vollständige Beschreibung wird unter `/api/v1/openapi.json` bereitgestellt und in [docs/openapi.json](docs/openapi.json) aufbewahrt; das [Handbuch](docs/MANUAL.md) hat die Details.

## Die Zahlen verstehen

| Ansicht | Was die Zahlen bedeuten |
| --- | --- |
| Overview | Die Top-Kennzahlen umfassen den gesamten Traffic im ausgewählten Bereich. Minuten ohne aufgezeichnete Daten werden als Lücken im Diagramm gelassen, nicht als null gezeichnet, und Summen über einen Zeitraum mit solchen Minuten werden als *partial data* markiert. Die Richtungen des eingehenden/ausgehenden Diagramms sind relativ zum angezeigten Exporter und Interface, nicht automatisch eine WAN-Verbindung. Interface-Traffic kommt aus den eigenen Interface-Zählern des Geräts (dieselben Werte, die SNMP liest). |
| TOP | Die Top-33-Clients und Top-33-Server sind zwei Perspektiven auf denselben Traffic. Rollen werden abgeleitet; addieren Sie die beiden Listen nicht zusammen. Die Summe des gesamten Traffics umfasst auch Einträge außerhalb der Rangliste. |
| Flow-Datensätze | Die neuesten Datensätze zuerst, 100 pro Seite, über höchstens 24 Stunden, selbst bei einer globalen 48-Stunden-Auswahl. Die Seite zeigt das effektive Fenster. Der geschätzte Multiplikator ist die gemessene effektive Sampling-Rate; er ist nicht das konfigurierte Sampling-Verhältnis des Routers. |
| Diagnostik | Der Interface-Abgleich vergleicht die eigenen Zähler jedes Interface mit dem, was die Samples ergeben; eine Richtung weit von 100 % wird auf dem Gerät normalerweise nicht gesampelt. |

## Screenshots

Diese Aufnahmen zeigen die laufende Anwendung, keine UI-Mockups.

### Web-Dashboard

Native VyOS-Aufnahme von v1.2.9: Das eigene sFlow des Routers sampelt echte Downloads mit 1 von 1000, auf einer VyOS 2026.10.30 Rolling-Live-ISO in einer VM. Nichts ist gemockt oder bearbeitet; die VM verliert beim Empfang einige sFlow-Pakete, was die Diagnostik-Seite meldet.

![Overview auf VyOS](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>Client-/Server-Ranglisten, Flow-Datensätze und Interface-Abgleich ansehen</summary>

**Client- und Server-Ranglisten**

![TOP-Hauptverursacher auf VyOS](docs/images/screenshots/vyos/web-top.png)

**Aktuelle Flow-Datensätze**

![Flow-Datensätze auf VyOS](docs/images/screenshots/vyos/web-records.png)

**Interface-Abgleich**

![Diagnostik mit Interface-Abgleich auf VyOS](docs/images/screenshots/vyos/web-sources.png)


</details>

### Terminal-UI

Ein echtes Linux-Terminal, das v1.2.9 mit synthetischem sFlow ausführt, das an den Kollektor gesendet wird:

![Terminal-UI, die Top-Hosts zeigt](docs/images/screenshots/v1.2.9/tui-top.png)

## Optionale Einrichtung

Möchten Sie einen automatischen Start? [Als Dienst installieren](docs/VYOS.md). Führen Sie andernfalls die ausführbare Datei weiterhin direkt aus.

[Konfiguration](docs/VYOS.md) · [Benutzerhandbuch](docs/MANUAL.md) · [Kompatibilität und Validierung](docs/VALIDATION.md) · [Sicherheit und Überprüfung eines Downloads](SECURITY.md)

## Roadmap

- Neuschreibung in Rust — geplant.

## Lizenz und Marken

vyos-sflow ist unter der **[Apache License 2.0](LICENSE)** lizenziert. Behalten Sie die [NOTICE](NOTICE)-Datei bei Weiterverbreitungen bei. vyos-sflow ist von [Traffic66](https://github.com/githubflyideas/traffic66) desselben Urheberrechtsinhabers abgeleitet; die von Traffic66 in früheren Commits geerbten Lizenzdateien wurden durch Apache-2.0 ersetzt. [upstream-manifest.json](upstream-manifest.json) ist ein historischer Herkunftsnachweis der Upstream-Dateien zum Zeitpunkt der Ableitung, einschließlich jener früheren Lizenzdateien; seine Hashes werden absichtlich unverändert gelassen.

Die Lizenz gewährt keine Markenrechte. Die Namen "vyos-sflow" und "Traffic66" und das Projektlogo sind vorbehalten; siehe [TRADEMARKS.md](TRADEMARKS.md). Lizenzen und Hinweise Dritter sind in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) aufgeführt.

**DuckDB ist eine Marke der DuckDB Foundation.** Dieses Projekt verwendet DuckDB als seine eingebettete Datenbank. Es ist kein offizielles DuckDB-Produkt und ist nicht mit der DuckDB Foundation verbunden, von ihr gesponsert oder gebilligt. DuckDB wird unter der MIT-Lizenz vertrieben; Softwarelizenzen gewähren keine Rechte an DuckDB-Marken oder -Logos.
