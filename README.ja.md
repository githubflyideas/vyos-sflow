<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="vyos-sflow のロゴ" width="420"></picture>
</p>

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · **日本語** · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow：ダウンロードして実行し、ダッシュボードを開く" src="docs/images/vyos-sflow-quickstart.gif" />

VyOS と Linux のためのローカルな sFlow トラフィック分析。帯域幅、上位の通信相手、最近のフローレコードをブラウザまたは SSH 経由で確認できます。

**▶ [ライブデモを試す（読み取り専用、シミュレートされたトラフィック）](https://githubflyideas.github.io/vyos-sflow/demo/)**

[クイックスタート](#クイックスタート) · [その他の設定](#その他の設定) · [ターミナル表示](#一時的なターミナル表示-tui) · [スクリーンショット](#スクリーンショット) · [ユーザーマニュアル](docs/MANUAL.md) · [サービスとしてのインストール](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) — vyos-sflow が役に立つ場合は、ここでプロジェクトを支援できます。

| 機能 | 詳細 |
| --- | --- |
| Web | 帯域幅、デバイス自身のカウンターによるインターフェースのトラフィック、クライアント／サーバーのランキング、フローレコード。明るいものから暗いものまで 5 つのテーマ |
| TUI | SSH 経由の一時的な表示のための 1 つのコマンド |
| History | 2 日分（48 時間）のフローレコード。ディスクが不足する場合はそれより短くなります。`retention-days` を設定すると、2 日前から 7 日前までの各日について、ホスト、アプリケーション、プロトコルによるランキングと、120 日分のポートサービス別の時間ごとの合計。背後にある要約はサイズが制限されているため、データベースがディスクを埋めることはありません。DuckDB™ で保存 |
| UI テキスト | 15 のインターフェース言語 |
| ビルド | VyOS を含む Linux amd64 |

## クイックスタート

初めてですか？必要なのはこの 3 つのステップだけです。このページの残りはすべて任意で、線の下にあります。

### 1. トラフィックサンプリングを有効にする

SSH でルーターに接続します。`eth0` を監視したいインターフェースに、`ROUTER_IP` をそのインターフェースの IPv4 アドレスに置き換えてください。`ip -4 addr show dev eth0` で確認できます。sFlow がすでに `127.0.0.1:6343` へ送信している場合は、このステップをスキップしてください。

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

### 2. ダウンロードして実行する

ルーター上の書き込み可能なディレクトリで：

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

Web アドレスのプロンプトでは、このルーターの LAN アドレスが先に表示されます。ネットワークからダッシュボードを開くには、その番号を入力するか、IP アドレスを手入力してください。このマシンだけにとどめるには **Enter** を押してください（`127.0.0.1`）。本当にすべてのインターフェースが必要な場合にのみ `0.0.0.0` を選んでください。ターミナルがない場合（スクリプト、パイプ）はプロンプトがなく、Web UI は `127.0.0.1` のままです。

起動時に2回聞かれます。今のは Web アドレスです。2回目は sFlow アドレスで、**Enter** を押すだけです。このルーターの sFlow は `127.0.0.1` へ送られます。別の機器がこのマシンへ sFlow を送る場合にだけ、2回目に LAN IP を選んでください。

History ページで 2 日前から 7 日前までの各日をランキングしたいですか？`./vyos-sflow serve` の代わりに `./vyos-sflow serve -retention-days 7` を実行してください（3 から 7 のいずれか。[History の日数](#history-ページがランキングする日数) を参照）。

### 3. ダッシュボードを開く

入力した IP を使って、ブラウザで **`http://ROUTER_IP:8066`** を開いてください。 ページが開かない場合は VyOS のファイアウォールを確認してください。ルーター自体への TCP 8066（Web）と UDP 6343（sFlow）を許可します。`127.0.0.1` のままにした場合は、まず自分のコンピューターで `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP` で SSH トンネルを開き、次に `http://127.0.0.1:8066` を開いてください。**`admin` / `tryvyossflow66`** でサインインし、パスワードを変更してから、**Overview** または **Top** を開いてください。サンプリングされたトラフィックが到着するとグラフが埋まります。**Sources** は空のグラフの診断に役立ちます。

これで完了です。トラフィックのグラフ、上位のクライアントとサーバー、フローレコードが使えるようになりました。実行中はターミナルを開いたままにしてください。停止するには `Ctrl+C` を押してください。

---

## その他の設定

クイックスタート以上のことが必要な場合のためです。履歴がどれだけ保持されるか、停止と再起動、セキュリティ、Docker についてです。

### 停止と再起動、データの保存場所

**停止と再起動：** 実行中はこのターミナルまたは SSH セッションを開いたままにしてください。停止するには `Ctrl+C` を押し、続けるには同じディレクトリから `./vyos-sflow serve` を実行してください。アカウントと履歴は `./vyso_sflow_data` に保存されます。このフォルダーを保持してください。（`vyso` という綴りは歴史的なもので、アップグレード後に既存のデータが見つかるよう、意図的に保持されています。）

> [!WARNING]
> Web UI（TCP `8066`）は、プロンプトでアドレスを選ぶか `-addr`／`VYOS_SFLOW_ADDR` で選ばない限り、`127.0.0.1` で待ち受けます。sFlow UDP `6343` は、別のホスト上のルーターが到達できるよう、すべてのインターフェースで待ち受けます。エクスポーターがこのルーターである場合は `-listen 127.0.0.1:6343` を使い、そうでない場合はファイアウォールで UDP を制限してください。sFlow は**1 台のデバイス**から受け取ります。最初に送信したアドレスです（このルーター自身の場合は `127.0.0.1`）。他のアドレスからのデータグラムは破棄され、Sources ページで数えられます。別のデバイスに切り替えるには、Data cleanup ページの **Accept another UDP source** を使ってください。その場所が自然に解放されることは決してありません。受け付けた送信元が 1 時間を超えて沈黙し、他の送信元が拒否されている場合、ページは収集を黙って止まったままにせず警告します。Web UI をどこかに公開する前に、デフォルトのパスワードを変更してください。HTTP は暗号化されていません。[TLS は任意です](docs/VYOS.md)。1.2.5 までのリリースはデフォルトで Web UI をすべてのインターフェースにバインドしていました。[変更履歴](CHANGELOG.md) を参照してください。

### History ページがランキングする日数

フローレコードは常に 2 日（48 時間）保持されます。History ページでは、2 日前から 7 日前までの各日について、ホスト、アプリケーション、プロトコルをランキングすることもできます。`retention-days` を、遡りたい日数（3 から 7）に設定してください。デフォルトは 2 で、日ごとのタブは表示されません。その数字が最も古いタブです。5 なら 2 日前、3 日前、4 日前、5 日前の日になります。背後にある時間ごとの合計は小さいものです。フローごとに 1 行ではなく、毎時間、ホスト、アプリケーション、プロトコルごとに数行です。 今日と昨日はデフォルトで常にランキング表示されます。

**バイナリを直接実行する場合**（上のステップ 2）、7 日前まで：

```sh
./vyos-sflow serve -retention-days 7
```

**サービスとしてインストールした場合**（[docs/VYOS.md](docs/VYOS.md)）：`/config/vyos-sflow/service.env` で `VYOS_SFLOW_RETENTION_DAYS=2` を `VYOS_SFLOW_RETENTION_DAYS=7` に変更し（ファイルにその行がなければ追加し）、次に `sudo systemctl restart vyos-sflow.service` を実行してください。

**Docker：** [Docker で実行する](#docker-で実行する) の 2 番目のコマンドのように、`-e VYOS_SFLOW_RETENTION_DAYS=7` を追加してください。

後で数字を増やすと、すべてが保持されます。減らすと、新しい数字より古いランキングが削除されるため、一度 `-accept-48h-retention`（または `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`）が必要になります。先にデータディレクトリをバックアップしてください。

### Docker で実行する

公式コンテナイメージは GitHub Container Registry で公開されています。同じ静的な Linux amd64 バイナリを実行し、アカウントと履歴は名前付きボリュームに保持されるため、コンテナの交換後も残ります。

**2 日分のフローの詳細（48 時間）、デフォルト：**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**History ページの日ごとのランキング**、ここでは 7 日前まで。唯一の違いは `VYOS_SFLOW_RETENTION_DAYS=7` の行です（3 から 7 のいずれか）。フローレコードは 48 時間のままです：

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

どちらか 1 つを実行してください。2 から 7 だけが受け付けられます。既存のコンテナを変更するには、それを削除し（`docker rm -f vyos-sflow`）、同じボリュームで他方のコマンドを実行してください。日数を増やす場合はすべてが保持されます。日数を減らす場合は、2 日より古い時間ごとのランキングが完全に削除されるため、`-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true` も必要です（先にボリュームをバックアップしてください）。

`http://HOST_IP:8066` を開き、設定したパスワードで `admin` としてサインインしてください。パスワードは少なくとも 12 文字必要で、新しいボリュームにのみ適用されます。既存のボリュームはそのアカウントを保持します。ルーターの sFlow をホストの UDP 6343 に向けてください。最初に送信したデバイスだけが受け付けられます。データベースはデータボリュームに組み込まれているため、別途インストールしたり実行したりするデータベースサーバーはありません。好みに応じて、`latest` の代わりにリリースを固定してください。たとえば `ghcr.io/githubflyideas/vyos-sflow:1.5.18` です。

### 一時的なターミナル表示 (TUI)

SSH 経由で手早く確認するには、1 つのコマンドを実行してください：

```sh
./vyos-sflow tui
```

- **ローカルサービスが実行されていない場合：** 一時的な sFlow コレクターを起動し、ターミナルのダッシュボードを開きます。別途 `serve` コマンド、ブラウザ、サービスのインストールは必要ありません。
- **ローカルサービスがすでに実行されている場合：** 2 つ目のコレクターを起動する代わりに、そのローカルの認証情報を使って接続します。サービスは、データディレクトリ（`./vyso_sflow_data`、または `VYOS_SFLOW_DATA`）にサービスが起動時に書いたアドレスがあり、そのアドレスが応答する場合、または何かが `127.0.0.1:8066` で待ち受けている場合に、実行中とみなされます。`-data`、`-url` は常に既存のサービスに接続します。
- **`q` または `Ctrl+C` で終了：** TUI と、それが起動した一時的なコレクターを閉じます。既存のサービスは実行され続けます。

スタンドアロンの TUI の履歴は、そのセッションの間だけ続きます。その一時データは終了時に削除されます。既存のアカウントと `./vyso_sflow_data` は消去されません。継続的な収集と永続的な履歴が必要な場合は、`serve` または任意のシステムサービスを使い続けてください。

キーボードのヘルプには `?` を押してください。ターミナル表示はルーター自体で SSH 経由で実行され、サービス自身のトークンでそこのサービスに接続します。`-data DIR` は、デフォルトでない場合にサービスのデータディレクトリを指定します。別のマシンからは Web ページを使ってください。明示的な接続オプションは、接続に失敗しても代替のコレクターを決して起動しません。

### スクリプト用 API

ページが表示するものはすべて、`/api/v1` の下の JSON API でもあります（各ルートの古い `/api` という綴りもまだ機能します）。有効にする設定はありません。初回起動時にサービスはデータディレクトリに 2 つの API トークンを書きます。`api-token`（読み書き可能）と `api-token-readonly`（読み取り専用、監視システムに渡すため）です。ベアラートークンとして 1 つを送信してください：

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

読み取り専用トークンは読むことしかできません。管理者の呼び出しはそれに対して閉じたままです。完全な説明は `/api/v1/openapi.json` で提供され、[docs/openapi.json](docs/openapi.json) に保持されています。詳細は[マニュアル](docs/MANUAL.md)にあります。

## 数値の読み方

| 表示 | 数値の意味 |
| --- | --- |
| Overview | 上部の指標は、選択した範囲内のすべてのトラフィックをカバーします。記録されたデータがない分は、ゼロとして描かれるのではなく、グラフの隙間として残され、そのような分を含む期間の合計は *partial data* とマークされます。受信／送信グラフの方向は、表示されたエクスポーターとインターフェースに対するもので、自動的に WAN リンクであるわけではありません。インターフェースのトラフィックは、デバイス自身のインターフェースカウンター（SNMP が読むのと同じ値）から来ます。 |
| TOP | 上位 33 のクライアントと上位 33 のサーバーは、同じトラフィックに対する 2 つの視点です。役割は推測されます。2 つのリストを合計しないでください。全トラフィックの合計には、ランキング外の項目も含まれます。 |
| フローレコード | 新しいレコードが先で、1 ページに 100 件、最大 24 時間分です。全体で 48 時間が選択されていても同様です。ページには有効なウィンドウが表示されます。推定の乗数は、測定された有効なサンプリングレートです。ルーターに設定されたサンプリング比率ではありません。 |
| 診断 | インターフェースの照合は、各インターフェース自身のカウンターと、サンプルの合計を比較します。100% から大きく離れた方向は、通常デバイスでサンプリングされていません。 |

## スクリーンショット

これらのキャプチャは、UI のモックアップではなく、実行中のアプリケーションを示しています。

### Web ダッシュボード

v1.2.9 のネイティブな VyOS キャプチャ：ルーター自身の sFlow が、VM 上の VyOS 2026.10.30 rolling live ISO で、実際のダウンロードを 1000 分の 1 でサンプリングしています。何もモックや編集はされていません。VM は受信時に一部の sFlow パケットを失い、それを診断ページが報告します。

![VyOS 上の Overview](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>クライアント／サーバーのランキング、フローレコード、インターフェースの照合を見る</summary>

**クライアントとサーバーのランキング**

![VyOS 上の TOP の主な通信相手](docs/images/screenshots/vyos/web-top.png)

**最近のフローレコード**

![VyOS 上のフローレコード](docs/images/screenshots/vyos/web-records.png)

**インターフェースの照合**

![VyOS 上のインターフェース照合付き診断](docs/images/screenshots/vyos/web-sources.png)


</details>

### ターミナル UI

コレクターに送信された合成 sFlow で v1.2.9 を実行している実際の Linux ターミナル：

![Top ホストを表示するターミナル UI](docs/images/screenshots/v1.2.9/tui-top.png)

## オプション設定

自動起動が必要ですか？[サービスとしてインストール](docs/VYOS.md)してください。そうでない場合は、実行ファイルを直接実行し続けてください。

[設定](docs/VYOS.md) · [ユーザーマニュアル](docs/MANUAL.md) · [互換性と検証](docs/VALIDATION.md) · [セキュリティとダウンロードの検証](SECURITY.md)

## ロードマップ

- Rust での書き直しを予定しています。

## ライセンスと商標

vyos-sflow は **[Apache License 2.0](LICENSE)** の下でライセンスされています。再配布の際は [NOTICE](NOTICE) ファイルを保持してください。vyos-sflow は、同じ著作権者による [Traffic66](https://github.com/githubflyideas/traffic66) から派生したものです。以前のコミットで Traffic66 から継承されたライセンスファイルは Apache-2.0 に置き換えられました。[upstream-manifest.json](upstream-manifest.json) は、派生時点のアップストリームファイルの歴史的な出所記録であり、それらの以前のライセンスファイルも含まれます。そのハッシュは意図的に変更されていません。

このライセンスは商標権を付与しません。「vyos-sflow」と「Traffic66」という名前とプロジェクトのロゴは留保されています。[TRADEMARKS.md](TRADEMARKS.md) を参照してください。第三者のライセンスと通知は [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) に記載されています。

**DuckDB は DuckDB Foundation の商標です。** このプロジェクトは組み込みデータベースとして DuckDB を使用しています。これは公式の DuckDB 製品ではなく、DuckDB Foundation と提携しておらず、同財団から後援も承認も受けていません。DuckDB は MIT ライセンスの下で配布されています。ソフトウェアライセンスは DuckDB の商標やロゴに対する権利を付与しません。
