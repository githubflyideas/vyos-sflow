<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="vyos-sflow 標誌" width="420"></picture>
</p>

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · **繁體中文**

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow：下載、執行、開啟儀表板" src="docs/images/vyos-sflow-quickstart.gif" />

為 VyOS 和 Linux 做的本機 sFlow 流量分析。在瀏覽器裡或透過 SSH 查看頻寬、流量大戶和最近的流量紀錄。

**▶ [試用線上展示（唯讀，模擬流量）](https://githubflyideas.github.io/vyos-sflow/demo/)**

[快速開始](#快速開始) · [更多設定](#更多設定) · [終端機檢視](#臨時終端機檢視tui) · [截圖](#截圖) · [使用者手冊](docs/MANUAL.md) · [服務安裝](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) —— 如果 vyos-sflow 對你有用，可以在這裡支持這個專案。

| 功能 | 說明 |
| --- | --- |
| Web | 頻寬、來自裝置自身計數器的介面流量、用戶端/伺服器排名和流量紀錄；五種從淺到深的主題 |
| TUI | 一條指令，透過 SSH 臨時查看 |
| 歷史 | 流量紀錄保留 2 天（48 小時）；磁碟吃緊時更短。設定 `retention-days` 後，可看 2 到 7 天前每一天按主機、應用程式、協定的排名，以及按連接埠服務統計的 120 天逐小時總量。背後的彙總有大小上限，資料庫不會填滿磁碟。用 DuckDB™ 儲存 |
| 介面文字 | 15 種介面語言 |
| 建置 | Linux amd64，包括 VyOS |

## 快速開始

第一次用？這三步就夠了。本頁其餘內容都是可選的，在分隔線下面。

### 1. 開啟流量取樣

透過 SSH 連上路由器。把 `eth0` 換成你要監控的介面，把 `ROUTER_IP` 換成該介面的 IPv4 位址。用 `ip -4 addr show dev eth0` 查。如果 sFlow 已經在往 `127.0.0.1:6343` 送，跳過這一步。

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

### 2. 下載並執行

在路由器上一個可寫的目錄裡：

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

在 Web 位址提示處，這台路由器的內網位址列在最前面：輸入它的編號，或手動輸入一個 IP 位址，就能從你的網路開啟儀表板。按 **Enter** 則只留在這台機器上（`127.0.0.1`）；只有確實想要所有介面時才選 `0.0.0.0`。沒有終端機時（腳本、管線）不會有提示，Web 介面留在 `127.0.0.1`。

啟動時會問兩次：剛才那次是 Web 位址。第二次問的是 sFlow 位址——直接按 **Enter** 就行，因為這台路由器的 sFlow 送到 `127.0.0.1`。只有別的設備往這台機器送 sFlow 時，第二次才選 LAN IP。

想讓 History 頁面排名 2 到 7 天前的每一天？用 `./vyos-sflow serve -retention-days 7` 代替 `./vyos-sflow serve`（3 到 7 任意值；見 [History 天數](#history-頁面排名多少天)）。

### 3. 開啟儀表板

在瀏覽器開啟 **`http://ROUTER_IP:8066`**，用你剛輸入的 IP。如果頁面打不開，檢查 VyOS 防火牆：放行到路由器本身的 TCP 8066（Web）和 UDP 6343（sFlow）。如果保留了 `127.0.0.1`，先在你的電腦上開一條 SSH 通道 `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP`，再開啟 `http://127.0.0.1:8066`。用 **`admin` / `tryvyossflow66`** 登入，改掉密碼，然後開啟 **Overview** 或 **Top**。取樣流量到達後圖表就會填起來；圖表為空時 **Sources** 能幫你排查。

就這些：你已經有流量圖表、用戶端與伺服器排名和流量紀錄了。執行時保持終端機開著；按 `Ctrl+C` 停止。

---

## 更多設定

想要比快速開始更多的時候看這裡：歷史保留多久、停止與重新啟動、安全、Docker。

### 停止與重新啟動，資料在哪

**停止與重新啟動：** 執行時保持這個終端機或 SSH 工作階段開著。按 `Ctrl+C` 停止；在同一目錄執行 `./vyos-sflow serve` 繼續。帳號和歷史存在 `./vyso_sflow_data` —— 保留這個資料夾。（`vyso` 這個拼法是歷史遺留，故意保留，這樣升級後還能找到既有資料。）

> [!WARNING]
> Web 介面（TCP `8066`）監聽 `127.0.0.1`，除非你在提示處或用 `-addr`/`VYOS_SFLOW_ADDR` 選了位址。sFlow UDP `6343` 監聽所有介面，這樣另一台主機上的路由器也能到達；匯出裝置就是這台路由器時，用 `-listen 127.0.0.1:6343`，否則用防火牆限制 UDP。sFlow 只取自**一台裝置**：第一個傳送的位址（這台路由器自身是 `127.0.0.1`）。其他位址的資料報會被丟棄並計數，計數在 Sources 頁面。要換一台裝置，在 Data cleanup 頁面用 **Accept another UDP source**。這個位置永遠不會自己釋放：如果已接受的來源沉默超過一小時、同時其他來源被拒於門外，頁面會發出警告，而不是讓收集無聲地死掉。把 Web 介面暴露到任何地方之前，先改掉預設密碼。HTTP 不加密；[TLS 可選](docs/VYOS.md)。1.2.5 及以前的版本預設把 Web 介面綁在所有介面上；見[更新日誌](CHANGELOG.md)。

### History 頁面排名多少天

流量紀錄始終保留 2 天（48 小時）。History 頁面還可以排名 2 到 7 天前每一天的主機、應用程式、協定；把 `retention-days` 設為你想回看的天數，3 到 7。預設是 2，不顯示天數標籤。這個數字是最舊那個標籤：5 給出 2、3、4、5 天前。背後的逐小時總量很小：每小時每個主機、應用程式、協定只有幾行，不是一條流量一行。 今天和昨天預設始終有排名。

**直接執行二進位檔**（上面的第 2 步），回看 7 天：

```sh
./vyos-sflow serve -retention-days 7
```

**安裝為服務**（[docs/VYOS.md](docs/VYOS.md)）：在 `/config/vyos-sflow/service.env` 裡把 `VYOS_SFLOW_RETENTION_DAYS=2` 改成 `VYOS_SFLOW_RETENTION_DAYS=7`（檔案裡沒有這一行就加上），然後執行 `sudo systemctl restart vyos-sflow.service`。

**Docker：** 加上 `-e VYOS_SFLOW_RETENTION_DAYS=7`，如[用 Docker 執行](#用-docker-執行)裡的第二條指令。

之後調大數字，什麼都不會遺失。調小會刪除比新數字更舊的排名，所以需要一次性加上 `-accept-48h-retention`（或 `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`）；先備份資料目錄。

### 用 Docker 執行

官方容器映像發布在 GitHub Container Registry。它執行同一個靜態 Linux amd64 二進位檔，帳號和歷史放在命名磁碟區裡，換容器也不遺失。

**2 天流量明細（48 小時），預設：**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**History 頁面逐日排名**，這裡回看 7 天。唯一差別是 `VYOS_SFLOW_RETENTION_DAYS=7` 這一行（3 到 7 任意值）；流量紀錄仍是 48 小時：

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

兩條指令執行一條。只接受 2 到 7。要改既有容器，刪掉它（`docker rm -f vyos-sflow`），用同一個磁碟區執行另一條指令：天數變多什麼都不遺失；天數變少還需要 `-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true`，因為 2 天以前的逐小時排名會被永久刪除（先備份磁碟區）。

開啟 `http://HOST_IP:8066`，用 `admin` 和你設的密碼登入。密碼至少 12 個字元，且只對新磁碟區生效；既有磁碟區保留原有帳號。把路由器的 sFlow 指向主機 UDP 6343；第一個傳送的裝置是唯一被接受的。資料庫內嵌在資料磁碟區裡，不需要另裝或執行資料庫伺服器。想固定版本而不是 `latest` 也可以，例如 `ghcr.io/githubflyideas/vyos-sflow:1.5.18`。

### 臨時終端機檢視（TUI）

想透過 SSH 快速看一眼，執行一條指令：

```sh
./vyos-sflow tui
```

- **沒有本機服務在執行：** 啟動一個臨時 sFlow 收集器並開啟終端機儀表板。不需要單獨的 `serve` 指令、瀏覽器或服務安裝。
- **本機服務已在執行：** 用它的本機憑證連上去，而不是再啟動第二個收集器。服務在執行的判定：資料目錄（`./vyso_sflow_data`，或 `VYOS_SFLOW_DATA`）裡存著服務啟動時寫入的位址且該位址有回應，或者有東西在監聽 `127.0.0.1:8066`。`-data`、`-url` 始終連接既有服務。
- **用 `q` 或 `Ctrl+C` 離開：** 關閉 TUI 和它啟動的臨時收集器。既有服務繼續執行。

獨立 TUI 的歷史只存在於本次工作階段。離開時臨時資料會被刪除；既有帳號和 `./vyso_sflow_data` 不會被清。想要持續收集和持久歷史，繼續用 `serve` 或可選的系統服務。

按 `?` 看鍵盤說明。終端機檢視在路由器本身上、透過 SSH 執行，用服務自己的權杖連上那裡的服務；服務資料目錄不是預設位置時，用 `-data DIR` 指定。從另一台機器看，用網頁。明確連接選項在連接失敗時絕不啟動替代收集器。

### 給腳本的 API

頁面顯示的一切也都是 `/api/v1` 下的 JSON API（每條路由的舊拼寫 `/api` 仍然可用）。不需要任何設定開啟：首次啟動時服務把兩個 API 權杖寫進資料目錄，`api-token`（讀寫）和 `api-token-readonly`（唯讀，用來交給監控系統）。以 bearer 權杖傳送：

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

唯讀權杖只能讀；管理員呼叫對它關閉。完整說明在 `/api/v1/openapi.json` 提供，也保存在 [docs/openapi.json](docs/openapi.json)；[手冊](docs/MANUAL.md)裡有細節。

## 怎麼讀這些數字

| 檢視 | 數字的含義 |
| --- | --- |
| Overview | 頂部指標涵蓋所選範圍內的全部流量。沒有紀錄資料的分鐘在圖表裡留作缺口，不畫成零；包含這種分鐘的時段，其總量會標為 *partial data*。入/出方向相對於顯示的匯出裝置和介面，不是自動指 WAN 連結。介面流量來自裝置自身的介面計數器（和 SNMP 讀到的是同一組值）。 |
| TOP | 前 33 個用戶端和前 33 個伺服器是同一份流量的兩個視角。角色是推斷的；不要把兩個清單相加。全流量總量還包括排名之外的項目。 |
| 流量紀錄 | 最新紀錄在前，每頁 100 條，最多 24 小時，即使全域選了 48 小時。頁面會顯示實際生效的窗口。估計倍數是實測的有效取樣率；不是路由器設定的取樣比。 |
| 診斷 | 介面對帳把每個介面自身的計數器與取樣彙總相比；某個方向遠低於 100%，通常是裝置上沒對那個方向取樣。 |

## 截圖

這些截圖是應用程式真實執行的樣子，不是介面模型圖。

### Web 儀表板

v1.2.9 在 VyOS 上的原生截圖：路由器自身的 sFlow 以 1/1000 取樣真實下載，執行在 VM 裡的 VyOS 2026.10.30 rolling live ISO 上。沒有任何模擬或編輯；VM 接收時丟了一些 sFlow 封包，診斷頁面有報告。

![VyOS 上的 Overview](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>查看用戶端/伺服器排名、流量紀錄和介面對帳</summary>

**用戶端與伺服器排名**

![VyOS 上的 TOP 主要流量來源](docs/images/screenshots/vyos/web-top.png)

**最近的流量紀錄**

![VyOS 上的流量紀錄](docs/images/screenshots/vyos/web-records.png)

**介面對帳**

![帶介面對帳的診斷](docs/images/screenshots/vyos/web-sources.png)


</details>

### 終端機介面

真實 Linux 終端機執行 v1.2.9，收集器收到的是合成 sFlow：

![顯示 Top 主機的終端機介面](docs/images/screenshots/v1.2.9/tui-top.png)

## 可選安裝

想要自動啟動？[安裝為服務](docs/VYOS.md)。否則，繼續直接執行可執行檔。

[設定](docs/VYOS.md) · [使用者手冊](docs/MANUAL.md) · [相容性與驗證](docs/VALIDATION.md) · [安全與校驗下載](SECURITY.md)

## 路線圖

- 使用 Rust 語言重寫——已排期。

## 授權與商標

vyos-sflow 採用 **[Apache License 2.0](LICENSE)** 授權。再散布時保留 [NOTICE](NOTICE) 檔案。vyos-sflow 由同一著作權持有者從 [Traffic66](https://github.com/githubflyideas/traffic66) 衍生；早期提交中繼承自 Traffic66 的授權檔案已替換為 Apache-2.0。[upstream-manifest.json](upstream-manifest.json) 是衍生時上游檔案的歷史來源紀錄，包括那些舊授權檔案；其雜湊故意保持不變。

本授權不授予商標權。"vyos-sflow" 和 "Traffic66" 名稱及專案標誌保留所有權利；見 [TRADEMARKS.md](TRADEMARKS.md)。第三方授權與聲明列在 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

**DuckDB 是 DuckDB Foundation 的商標。** 本專案使用 DuckDB 作為內嵌資料庫。它不是 DuckDB 官方產品，與 DuckDB Foundation 無隸屬、贊助或背書關係。DuckDB 以 MIT 授權散布；軟體授權不授予 DuckDB 商標或標誌的權利。
