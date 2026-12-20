<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="vyos-sflow 标志" width="420"></picture>
</p>

[English](README.md) · **简体中文** · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow：下载、运行、打开仪表板" src="docs/images/vyos-sflow-quickstart.gif" />

为 VyOS 和 Linux 做的本地 sFlow 流量分析。在浏览器里或通过 SSH 查看带宽、流量大户和最近的流记录。

**▶ [试用在线演示（只读，模拟流量）](https://githubflyideas.github.io/vyos-sflow/demo/)**

[快速开始](#快速开始) · [更多设置](#更多设置) · [终端视图](#临时终端视图tui) · [截图](#截图) · [用户手册](docs/MANUAL.md) · [服务安装](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) —— 如果 vyos-sflow 对你有用，可以在这里支持这个项目。

| 功能 | 说明 |
| --- | --- |
| Web | 带宽、来自设备自身计数器的接口流量、客户端/服务器排名和流记录；五种从浅到深的主题 |
| TUI | 一条命令，通过 SSH 临时查看 |
| 历史 | 流记录保留 2 天（48 小时）；磁盘紧张时更短。设置 `retention-days` 后，可看 2 到 7 天前每一天按主机、应用、协议的排名，以及按端口服务统计的 120 天逐小时总量。背后的汇总有大小上限，数据库不会填满磁盘。用 DuckDB™ 存储 |
| 界面文字 | 15 种界面语言 |
| 构建 | Linux amd64，包括 VyOS |

## 快速开始

第一次用？这三步就够了。本页其余内容都是可选的，在分隔线下面。

### 1. 开启流量采样

通过 SSH 连上路由器。把 `eth0` 换成你要监控的接口，把 `ROUTER_IP` 换成该接口的 IPv4 地址。用 `ip -4 addr show dev eth0` 查。如果 sFlow 已经在往 `127.0.0.1:6343` 发，跳过这一步。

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

### 2. 下载并运行

在路由器上一个可写的目录里：

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

在 Web 地址提示处，这台路由器的内网地址列在最前面：输入它的编号，或手动输入一个 IP 地址，就能从你的网络打开仪表板。按 **Enter** 则只留在这台机器上（`127.0.0.1`）；只有确实想要所有接口时才选 `0.0.0.0`。没有终端时（脚本、管道）不会有提示，Web 界面留在 `127.0.0.1`。

启动时会问两次：刚才那次是 Web 地址。第二次问的是 sFlow 地址——直接按 **Enter** 就行，因为这台路由器的 sFlow 发到 `127.0.0.1`。只有别的设备往这台机器发 sFlow 时，第二次才选 LAN IP。

想让 History 页面排名 2 到 7 天前的每一天？用 `./vyos-sflow serve -retention-days 7` 代替 `./vyos-sflow serve`（3 到 7 任意值；见 [History 天数](#history-页面排名多少天)）。

### 3. 打开仪表板

在浏览器打开 **`http://ROUTER_IP:8066`**，用你刚输入的 IP。如果页面打不开，检查 VyOS 防火墙：放行到路由器本身的 TCP 8066（Web）和 UDP 6343（sFlow）。如果保留了 `127.0.0.1`，先在你的电脑上开一条 SSH 隧道 `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP`，再打开 `http://127.0.0.1:8066`。用 **`admin` / `tryvyossflow66`** 登录，改掉密码，然后打开 **Overview** 或 **Top**。采样流量到达后图表就会填起来；图表为空时 **Sources** 能帮你排查。

就这些：你已经有流量图表、客户端与服务器排名和流记录了。运行时保持终端开着；按 `Ctrl+C` 停止。

---

## 更多设置

想要比快速开始更多的时候看这里：历史保留多久、停止与重启、安全、Docker。

### 停止与重启，数据在哪

**停止与重启：** 运行时保持这个终端或 SSH 会话开着。按 `Ctrl+C` 停止；在同一目录运行 `./vyos-sflow serve` 继续。账号和历史存在 `./vyso_sflow_data` —— 保留这个文件夹。（`vyso` 这个拼法是历史遗留，故意保留，这样升级后还能找到已有数据。）

> [!WARNING]
> Web 界面（TCP `8066`）监听 `127.0.0.1`，除非你在提示处或用 `-addr`/`VYOS_SFLOW_ADDR` 选了地址。sFlow UDP `6343` 监听所有接口，这样另一台主机上的路由器也能到达；导出设备就是这台路由器时，用 `-listen 127.0.0.1:6343`，否则用防火墙限制 UDP。sFlow 只取自**一台设备**：第一个发送的地址（这台路由器自身是 `127.0.0.1`）。其他地址的数据报会被丢弃并计数，计数在 Sources 页面。要换一台设备，在 Data cleanup 页面用 **Accept another UDP source**。这个位置永远不会自己释放：如果已接受的来源沉默超过一小时、同时其他来源被拒之门外，页面会发出警告，而不是让采集无声地死掉。把 Web 界面暴露到任何地方之前，先改掉默认密码。HTTP 不加密；[TLS 可选](docs/VYOS.md)。1.2.5 及以前的版本默认把 Web 界面绑在所有接口上；见[更新日志](CHANGELOG.md)。

### History 页面排名多少天

流记录始终保留 2 天（48 小时）。History 页面还可以排名 2 到 7 天前每一天的主机、应用、协议；把 `retention-days` 设为你想回看的天数，3 到 7。默认是 2，不显示天数标签。这个数字是最老那个标签：5 给出 2、3、4、5 天前。背后的逐小时总量很小：每小时每个主机、应用、协议只有几行，不是一条流一行。 今天和昨天默认始终有排名。

**直接运行二进制**（上面的第 2 步），回看 7 天：

```sh
./vyos-sflow serve -retention-days 7
```

**安装为服务**（[docs/VYOS.md](docs/VYOS.md)）：在 `/config/vyos-sflow/service.env` 里把 `VYOS_SFLOW_RETENTION_DAYS=2` 改成 `VYOS_SFLOW_RETENTION_DAYS=7`（文件里没有这一行就加上），然后运行 `sudo systemctl restart vyos-sflow.service`。

**Docker：** 加上 `-e VYOS_SFLOW_RETENTION_DAYS=7`，如[用 Docker 运行](#用-docker-运行)里的第二条命令。

之后调大数字，什么都不会丢。调小会删除比新数字更老的排名，所以需要一次性加上 `-accept-48h-retention`（或 `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`）；先备份数据目录。

### 用 Docker 运行

官方容器镜像发布在 GitHub Container Registry。它运行同一个静态 Linux amd64 二进制，账号和历史放在命名卷里，换容器也不丢。

**2 天流明细（48 小时），默认：**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**History 页面逐日排名**，这里回看 7 天。唯一区别是 `VYOS_SFLOW_RETENTION_DAYS=7` 这一行（3 到 7 任意值）；流记录仍是 48 小时：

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

两条命令运行一条。只接受 2 到 7。要改已有容器，删掉它（`docker rm -f vyos-sflow`），用同一个卷运行另一条命令：天数变多什么都不丢；天数变少还需要 `-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true`，因为 2 天以前的逐小时排名会被永久删除（先备份卷）。

打开 `http://HOST_IP:8066`，用 `admin` 和你设的密码登录。密码至少 12 个字符，且只对新卷生效；已有卷保留原有账号。把路由器的 sFlow 指向主机 UDP 6343；第一个发送的设备是唯一被接受的。数据库内嵌在数据卷里，不需要另装或运行数据库服务器。想固定版本而不是 `latest` 也可以，例如 `ghcr.io/githubflyideas/vyos-sflow:1.5.18`。

### 临时终端视图（TUI）

想通过 SSH 快速看一眼，运行一条命令：

```sh
./vyos-sflow tui
```

- **没有本地服务在运行：** 启动一个临时 sFlow 采集器并打开终端仪表板。不需要单独的 `serve` 命令、浏览器或服务安装。
- **本地服务已在运行：** 用它的本地凭据连上去，而不是再启动第二个采集器。服务在运行的判定：数据目录（`./vyso_sflow_data`，或 `VYOS_SFLOW_DATA`）里存着服务启动时写入的地址且该地址有响应，或者有东西在监听 `127.0.0.1:8066`。`-data`、`-url` 始终连接已有服务。
- **用 `q` 或 `Ctrl+C` 退出：** 关闭 TUI 和它启动的临时采集器。已有服务继续运行。

独立 TUI 的历史只存在于本次会话。退出时临时数据会被删除；已有账号和 `./vyso_sflow_data` 不会被清。想要持续采集和持久历史，继续用 `serve` 或可选的系统服务。

按 `?` 看键盘帮助。终端视图在路由器本身上、通过 SSH 运行，用服务自己的令牌连上那里的服务；服务数据目录不是默认位置时，用 `-data DIR` 指定。从另一台机器看，用网页。显式连接选项在连接失败时绝不启动替代采集器。

### 给脚本的 API

页面显示的一切也都是 `/api/v1` 下的 JSON API（每条路由的旧拼写 `/api` 仍然可用）。不需要任何设置开启：首次启动时服务把两个 API 令牌写进数据目录，`api-token`（读写）和 `api-token-readonly`（只读，用来交给监控系统）。以 bearer 令牌发送：

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

只读令牌只能读；管理员调用对它关闭。完整说明在 `/api/v1/openapi.json` 提供，也保存在 [docs/openapi.json](docs/openapi.json)；[手册](docs/MANUAL.md)里有细节。

## 怎么读这些数字

| 视图 | 数字的含义 |
| --- | --- |
| Overview | 顶部指标覆盖所选范围内的全部流量。没有记录数据的分钟在图表里留作缺口，不画成零；包含这种分钟的时间段，其总量会标为 *partial data*。入/出方向相对于显示的导出设备和接口，不是自动指 WAN 链路。接口流量来自设备自身的接口计数器（和 SNMP 读到的是同一组值）。 |
| TOP | 前 33 个客户端和前 33 个服务器是同一份流量的两个视角。角色是推断的；不要把两个列表相加。全流量总量还包括排名之外的条目。 |
| 流记录 | 最新记录在前，每页 100 条，最多 24 小时，即使全局选了 48 小时。页面会显示实际生效的窗口。估计倍数是实测的有效采样率；不是路由器配置的采样比。 |
| 诊断 | 接口对账把每个接口自身的计数器与采样汇总相比；某个方向远低于 100%，通常是设备上没对那个方向采样。 |

## 截图

这些截图是应用真实运行的样子，不是界面模型图。

### Web 仪表板

v1.2.9 在 VyOS 上的原生截图：路由器自身的 sFlow 以 1/1000 采样真实下载，运行在 VM 里的 VyOS 2026.10.30 rolling live ISO 上。没有任何模拟或编辑；VM 接收时丢了一些 sFlow 包，诊断页面有报告。

![VyOS 上的 Overview](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>查看客户端/服务器排名、流记录和接口对账</summary>

**客户端与服务器排名**

![VyOS 上的 TOP 主要流量来源](docs/images/screenshots/vyos/web-top.png)

**最近的流记录**

![VyOS 上的流记录](docs/images/screenshots/vyos/web-records.png)

**接口对账**

![带接口对账的诊断](docs/images/screenshots/vyos/web-sources.png)


</details>

### 终端界面

真实 Linux 终端运行 v1.2.9，采集器收到的是合成 sFlow：

![显示 Top 主机的终端界面](docs/images/screenshots/v1.2.9/tui-top.png)

## 可选安装

想要自动启动？[安装为服务](docs/VYOS.md)。否则，继续直接运行可执行文件。

[配置](docs/VYOS.md) · [用户手册](docs/MANUAL.md) · [兼容性与验证](docs/VALIDATION.md) · [安全与校验下载](SECURITY.md)

## 路线图

- 使用 Rust 语言重写——已排期。

## 许可与商标

vyos-sflow 采用 **[Apache License 2.0](LICENSE)** 许可。再分发时保留 [NOTICE](NOTICE) 文件。vyos-sflow 由同一版权持有者从 [Traffic66](https://github.com/githubflyideas/traffic66) 派生；早期提交中继承自 Traffic66 的许可文件已替换为 Apache-2.0。[upstream-manifest.json](upstream-manifest.json) 是派生时上游文件的历史来源记录，包括那些旧许可文件；其哈希故意保持不变。

本许可不授予商标权。"vyos-sflow" 和 "Traffic66" 名称及项目标志保留所有权利；见 [TRADEMARKS.md](TRADEMARKS.md)。第三方许可与声明列在 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

**DuckDB 是 DuckDB Foundation 的商标。** 本项目使用 DuckDB 作为内嵌数据库。它不是 DuckDB 官方产品，与 DuckDB Foundation 无隶属、赞助或背书关系。DuckDB 以 MIT 许可分发；软件许可不授予 DuckDB 商标或标志的权利。
