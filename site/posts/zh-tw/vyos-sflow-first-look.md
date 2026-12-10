---
title: VyOS 流量到底被誰吃掉了？裝上這個小工具，一眼看清😭
date: 2026-12-09
summary: 對外網路一到上班尖峰就卡，又不知道誰在吃頻寬？一個執行檔搞定：頻寬、Top 排行、流量紀錄全都有，支援 sFlow 的設備都能用，瀏覽器和終端機都能看，30 秒裝完。
---

先說痛點👇

辦公室對外這台 VyOS 跑了很久。
一到上班尖峰，網路就卡。
誰在吃頻寬？不知道。
哪台機器、連的哪台伺服器？也不知道。
全靠猜。問就是「重開機試試」🙂

其實 VyOS 能開 sFlow，把流量取樣匯出。
交換器、別的牌子的路由器、伺服器，大多也能開。

但匯出之後呢？沒地方看❌
市面上的工具，要嘛另外架一台伺服器，要嘛資料庫加儀表板裝一整套。
就為了看一眼自己的流量，太重了。

所以我自己寫了個小工具，叫 vyos-sflow✨
一個執行檔。
裝在路由器上直接跑也行；
裝在一台 Linux 上，收設備發來的 sFlow 也行。

## 📦 安裝只要 3 步

先在 VyOS 裡開 sFlow（已經開著的跳過）：

```
configure
set system sflow interface eth0
set system sflow server 127.0.0.1 port 6343
commit
save
exit
```

設備不是 VyOS 也一樣：把它的 sFlow 發到這台機器的 6343 連接埠，下面照走。

然後下載、執行：

```
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.14/vyos-sflow-1.5.14-linux-amd64.tar.gz
tar -xzf vyos-sflow-1.5.14-linux-amd64.tar.gz
cd vyos-sflow-1.5.14-linux-amd64 && ./vyos-sflow serve
```

啟動時會問兩次。第一次（Web 位址）選 1（LAN IP），才能用瀏覽器開啟路由器 IP；第二次（sFlow 位址）直接按 Enter 就行——這台路由器的 sFlow 送到 127.0.0.1。只有別的設備往這台機器送 sFlow 時，第二次才也選 LAN IP。

瀏覽器開啟 `http://路由器IP:8066`，用 admin / tryvyossflow66 登入，進去先改密碼。
就這三步，圖就出來了。

![總覽頁](assets/img/screenshots/vyos/web-overview.png)

## 👀 打開就能看懂

✅ 現在頻寬多少，最近 48 小時的曲線長什麼樣

✅ Top 排行：哪個用戶端、哪台伺服器最吃流量，一目瞭然

✅ 介面流量用的是設備自己的計數器，和取樣估算擺在一起，數字對不對得上自己看

✅ 一條一條的流量紀錄，圖上的尖峰點進去能查到是誰

✅ 圖要是空的，Sources 頁會告訴你為什麼，不用自己猜

![Top 排行](assets/img/screenshots/vyos/web-top.png)

## 🖥️ 不想開瀏覽器也行

SSH 登入路由器，敲一行：

```
./vyos-sflow tui
```

終端機裡直接看同樣的圖，看完按 q 離開。
不裝服務，不佔地方，臨時看一眼特別方便。

還有個小的：介面有 15 種語言、5 個主題，深色淺色都有。

## ⚠️ 先說缺點，不吹

- 只支援 sFlow。NetFlow、IPFIX 不行
- 歷史只存 48 小時。它是用來看「現在」和「剛發生什麼」的，不是長期報表系統
- 只有 Linux amd64 版。VyOS 和普通 Linux 伺服器夠用，Windows、macOS 沒有

能接受這三條，它就很順手。

## 🔗 連結

免費開源，Apache-2.0。
GitHub 搜尋 vyos-sflow 就能找到，網站上也有下載。
裝錯了不要緊，刪掉資料夾就乾淨了，路由器本身什麼都不改。

辦公室對外、網咖閘道這種地方在用 VyOS 的，真的建議試一下。
以前那種「流量去哪了」的抓瞎感，沒了。

你們那邊對外的流量都用什麼看？留言區說說👇

#VyOS #網路維運 #開源工具 #sFlow #路由器 #維運日常
