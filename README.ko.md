<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="vyos-sflow 로고" width="420"></picture>
</p>

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · **한국어** · [繁體中文](README.zh-TW.md)

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow: 다운로드하고 실행하여 대시보드 열기" src="docs/images/vyos-sflow-quickstart.gif" />

VyOS와 Linux를 위한 로컬 sFlow 트래픽 분석입니다. 브라우저나 SSH를 통해 대역폭, 상위 통신 상대, 최근 플로 레코드를 확인하세요.

**▶ [라이브 데모 사용해 보기(읽기 전용, 시뮬레이션된 트래픽)](https://githubflyideas.github.io/vyos-sflow/demo/)**

[빠른 시작](#빠른-시작) · [추가 설정](#추가-설정) · [터미널 보기](#임시-터미널-보기-tui) · [스크린샷](#스크린샷) · [사용자 매뉴얼](docs/MANUAL.md) · [서비스 설치](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) — vyos-sflow가 유용하다면 여기서 프로젝트를 후원할 수 있습니다.

| 기능 | 세부 사항 |
| --- | --- |
| Web | 대역폭, 장치 자체 카운터에서 가져온 인터페이스 트래픽, 클라이언트/서버 순위, 플로 레코드; 밝은 테마부터 어두운 테마까지 다섯 가지 테마 |
| TUI | SSH를 통한 임시 보기를 위한 명령 하나 |
| History | 2일분(48시간)의 플로 레코드; 디스크가 부족하면 그보다 짧아집니다. `retention-days`를 설정하면 2일 전부터 7일 전까지의 각 날짜에 대해 호스트, 애플리케이션, 프로토콜별 순위와, 120일 동안의 포트 서비스별 시간당 합계. 그 뒤에 있는 요약은 크기가 제한되어 있어 데이터베이스가 디스크를 채울 수 없습니다. DuckDB™로 저장 |
| UI 텍스트 | 15개 인터페이스 언어 |
| 빌드 | VyOS를 포함한 Linux amd64 |

## 빠른 시작

처음 오셨나요? 이 세 단계만 있으면 됩니다. 이 페이지의 나머지는 모두 선택 사항이며 선 아래에 있습니다.

### 1. 트래픽 샘플링 활성화

SSH로 라우터에 연결하세요. `eth0`을 모니터링하려는 인터페이스로, `ROUTER_IP`를 그 인터페이스의 IPv4 주소로 바꾸세요. `ip -4 addr show dev eth0`으로 찾을 수 있습니다. sFlow가 이미 `127.0.0.1:6343`으로 전송 중이면 이 단계를 건너뛰세요.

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

### 2. 다운로드 및 실행

라우터의 쓰기 가능한 디렉터리에서:

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

웹 주소 프롬프트에서는 이 라우터의 LAN 주소가 먼저 표시됩니다. 네트워크에서 대시보드를 열려면 그 번호를 입력하거나 IP 주소를 직접 입력하세요. 이 컴퓨터에만 두려면 **Enter**를 누르세요(`127.0.0.1`); 정말로 모든 인터페이스를 원할 때만 `0.0.0.0`을 선택하세요. 터미널이 없으면(스크립트, 파이프) 프롬프트가 없고 웹 UI는 `127.0.0.1`에 머무릅니다.

시작할 때 두 번 묻습니다. 방금은 웹 주소였습니다. 두 번째는 sFlow 주소인데, 그냥 **Enter**를 누르세요. 이 라우터의 sFlow는 `127.0.0.1`로 전송됩니다. 다른 장치가 이 컴퓨터로 sFlow를 보낼 때만 두 번째에서 LAN IP를 선택하세요.

History 페이지가 2일 전부터 7일 전까지의 각 날짜 순위를 매기기를 원하시나요? `./vyos-sflow serve` 대신 `./vyos-sflow serve -retention-days 7`을 실행하세요(3부터 7 중 하나; [History 일수](#history-페이지가-순위를-매기는-일수) 참조).

### 3. 대시보드 열기

입력한 IP를 사용해 브라우저에서 **`http://ROUTER_IP:8066`**을 여세요. 페이지가 열리지 않으면 VyOS 방화벽을 확인하세요. 라우터 자체로 향하는 TCP 8066(웹)과 UDP 6343(sFlow)을 허용해야 합니다. `127.0.0.1`로 두었다면 먼저 컴퓨터에서 `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP`로 SSH 터널을 연 다음 `http://127.0.0.1:8066`을 여세요. **`admin` / `tryvyossflow66`**으로 로그인하고, 비밀번호를 변경한 다음 **Overview**나 **Top**을 여세요. 샘플링된 트래픽이 도착하면 차트가 채워집니다; **Sources**는 빈 차트를 진단하는 데 도움이 됩니다.

이게 전부입니다: 이제 트래픽 차트, 상위 클라이언트와 서버, 플로 레코드를 볼 수 있습니다. 실행 중에는 터미널을 열어 두세요; 중지하려면 `Ctrl+C`를 누르세요.

---

## 추가 설정

빠른 시작보다 더 많은 것이 필요할 때를 위한 것입니다: 히스토리가 얼마나 오래 보관되는지, 중지와 재시작, 보안, Docker입니다.

### 중지 및 재시작, 데이터 저장 위치

**중지 및 재시작:** 실행 중에는 이 터미널이나 SSH 세션을 열어 두세요. 중지하려면 `Ctrl+C`를 누르고, 계속하려면 같은 디렉터리에서 `./vyos-sflow serve`를 실행하세요. 계정과 히스토리는 `./vyso_sflow_data`에 저장됩니다 — 이 폴더를 보관하세요. (`vyso`라는 철자는 역사적인 것으로, 업그레이드 후 기존 데이터를 찾을 수 있도록 의도적으로 유지됩니다.)

> [!WARNING]
> 웹 UI(TCP `8066`)는 프롬프트에서 주소를 선택하거나 `-addr`/`VYOS_SFLOW_ADDR`로 선택하지 않는 한 `127.0.0.1`에서 수신 대기합니다. sFlow UDP `6343`은 다른 호스트의 라우터가 도달할 수 있도록 모든 인터페이스에서 수신 대기합니다; 익스포터가 이 라우터 자체이면 `-listen 127.0.0.1:6343`을 사용하고, 그렇지 않으면 방화벽으로 UDP를 제한하세요. sFlow는 **한 장치**에서 받습니다: 처음 전송한 주소입니다(이 라우터 자체의 경우 `127.0.0.1`). 다른 주소에서 온 데이터그램은 버려지고 Sources 페이지에 집계됩니다. 다른 장치로 전환하려면 Data cleanup 페이지의 **Accept another UDP source**를 사용하세요. 그 자리는 스스로 비워지는 일이 결코 없습니다: 승인된 소스가 한 시간 넘게 조용한데 다른 소스들이 거부되고 있으면, 페이지는 수집을 조용히 죽은 채로 두지 않고 경고합니다. 웹 UI를 어디든 노출하기 전에 기본 비밀번호를 변경하세요. HTTP는 암호화되지 않습니다; [TLS는 선택 사항입니다](docs/VYOS.md). 1.2.5까지의 릴리스는 기본적으로 웹 UI를 모든 인터페이스에 바인딩했습니다; [변경 로그](CHANGELOG.md)를 참조하세요.

### History 페이지가 순위를 매기는 일수

플로 레코드는 항상 2일(48시간) 보관됩니다. History 페이지는 2일 전부터 7일 전까지의 각 날짜에 대해 호스트, 애플리케이션, 프로토콜의 순위도 매길 수 있습니다; `retention-days`를 원하는 거슬러 올라갈 일수인 3부터 7로 설정하세요. 기본값은 2이며, 날짜 탭이 표시되지 않습니다. 숫자는 가장 오래된 탭입니다: 5이면 2일 전, 3일 전, 4일 전, 5일 전 날짜가 됩니다. 그 뒤에 있는 시간당 합계는 작습니다: 플로마다 한 행이 아니라, 매시간 호스트, 애플리케이션, 프로토콜마다 몇 행입니다. 오늘과 어제는 기본적으로 항상 순위가 표시됩니다。

**바이너리를 직접 실행하는 경우**(위 2단계), 7일 전까지:

```sh
./vyos-sflow serve -retention-days 7
```

**서비스로 설치한 경우**([docs/VYOS.md](docs/VYOS.md)): `/config/vyos-sflow/service.env`에서 `VYOS_SFLOW_RETENTION_DAYS=2`를 `VYOS_SFLOW_RETENTION_DAYS=7`로 변경하고(파일에 그 줄이 없으면 추가하고), 그런 다음 `sudo systemctl restart vyos-sflow.service`를 실행하세요.

**Docker:** [Docker로 실행](#docker로-실행) 아래 두 번째 명령처럼 `-e VYOS_SFLOW_RETENTION_DAYS=7`을 추가하세요.

나중에 숫자를 높이면 모든 것이 유지됩니다. 낮추면 새 숫자보다 오래된 순위가 삭제되므로, 한 번 `-accept-48h-retention`(또는 `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`)이 필요합니다; 먼저 데이터 디렉터리를 백업하세요.

### Docker로 실행

공식 컨테이너 이미지는 GitHub Container Registry에 게시됩니다. 동일한 정적 Linux amd64 바이너리를 실행하며, 계정과 히스토리는 이름이 지정된 볼륨에 보관되어 컨테이너 교체 후에도 유지됩니다.

**2일분의 플로 상세(48시간), 기본값:**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**History 페이지의 날짜별 순위**, 여기서는 7일 전까지입니다. 유일한 차이는 `VYOS_SFLOW_RETENTION_DAYS=7` 줄입니다(3부터 7 중 하나); 플로 레코드는 48시간으로 유지됩니다:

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

둘 중 하나를 실행하세요. 2부터 7까지만 허용됩니다. 기존 컨테이너를 변경하려면 이를 제거하고(`docker rm -f vyos-sflow`) 같은 볼륨으로 다른 명령을 실행하세요: 일수를 늘리면 모든 것이 유지됩니다; 일수를 줄이면 2일보다 오래된 시간당 순위가 영구히 삭제되므로 `-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true`도 필요합니다(먼저 볼륨을 백업하세요).

`http://HOST_IP:8066`을 열고 설정한 비밀번호로 `admin`으로 로그인하세요. 비밀번호는 최소 12자 이상이어야 하며 새 볼륨에만 적용됩니다; 기존 볼륨은 계정을 유지합니다. 라우터의 sFlow를 호스트의 UDP 6343으로 향하게 하세요; 처음 전송한 장치만 허용됩니다. 데이터베이스는 데이터 볼륨에 내장되어 있어 별도로 설치하거나 실행할 데이터베이스 서버가 없습니다. 원한다면 `latest` 대신 릴리스를 고정하세요. 예를 들어 `ghcr.io/githubflyideas/vyos-sflow:1.5.18`입니다.

### 임시 터미널 보기 (TUI)

SSH로 빠르게 확인하려면 명령 하나를 실행하세요:

```sh
./vyos-sflow tui
```

- **로컬 서비스가 실행 중이 아님:** 임시 sFlow 컬렉터를 시작하고 터미널 대시보드를 엽니다. 별도의 `serve` 명령, 브라우저, 서비스 설치가 필요 없습니다.
- **로컬 서비스가 이미 실행 중임:** 두 번째 컬렉터를 시작하는 대신 로컬 자격 증명을 사용해 연결합니다. 서비스는 데이터 디렉터리(`./vyso_sflow_data` 또는 `VYOS_SFLOW_DATA`)에 서비스가 시작 시 기록한 주소가 있고 그 주소가 응답하거나, 무언가가 `127.0.0.1:8066`에서 수신 대기 중일 때 실행 중인 것으로 간주됩니다. `-data`, `-url`는 항상 기존 서비스에 연결합니다.
- **`q` 또는 `Ctrl+C`로 종료:** TUI와 그것이 시작한 임시 컬렉터를 닫습니다. 기존 서비스는 계속 실행됩니다.

독립 실행형 TUI 히스토리는 그 세션 동안만 지속됩니다. 임시 데이터는 종료 시 제거됩니다; 기존 계정과 `./vyso_sflow_data`는 지워지지 않습니다. 지속적인 수집과 영구적인 히스토리를 원할 때는 `serve`나 선택적 시스템 서비스를 계속 사용하세요.

키보드 도움말은 `?`를 누르세요. 터미널 보기는 라우터 자체에서 SSH를 통해 실행되며 서비스 자체 토큰으로 그곳의 서비스에 연결됩니다; `-data DIR`은 기본값이 아닐 때 서비스의 데이터 디렉터리를 지정합니다. 다른 컴퓨터에서는 웹 페이지를 사용하세요. 명시적인 연결 옵션은 연결에 실패해도 대체 컬렉터를 결코 시작하지 않습니다.

### 스크립트용 API

페이지가 표시하는 모든 것은 `/api/v1` 아래의 JSON API이기도 합니다(각 경로의 오래된 `/api` 표기도 여전히 작동합니다). 이를 켜는 설정은 없습니다: 처음 시작할 때 서비스는 데이터 디렉터리에 두 개의 API 토큰을 기록합니다. `api-token`(읽기-쓰기)과 `api-token-readonly`(읽기 전용, 모니터링 시스템에 건네주기 위한 것)입니다. 베어러 토큰으로 하나를 전송하세요:

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

읽기 전용 토큰은 읽기만 할 수 있습니다; 관리자 호출은 그 토큰에 닫힌 채로 유지됩니다. 전체 설명은 `/api/v1/openapi.json`에서 제공되고 [docs/openapi.json](docs/openapi.json)에 보관됩니다; [매뉴얼](docs/MANUAL.md)에 세부 사항이 있습니다.

## 숫자 읽는 법

| 보기 | 숫자의 의미 |
| --- | --- |
| Overview | 상단 지표는 선택한 범위 내의 모든 트래픽을 포함합니다. 기록된 데이터가 없는 분은 0으로 그려지지 않고 차트의 빈틈으로 남으며, 그런 분이 포함된 기간의 합계는 *partial data*로 표시됩니다. 인바운드/아웃바운드 차트 방향은 표시된 익스포터와 인터페이스를 기준으로 하며, 자동으로 WAN 링크인 것은 아닙니다. 인터페이스 트래픽은 장치 자체의 인터페이스 카운터(SNMP가 읽는 것과 같은 값)에서 옵니다. |
| TOP | 상위 33개 클라이언트와 상위 33개 서버는 같은 트래픽에 대한 두 가지 관점입니다. 역할은 추론됩니다; 두 목록을 합치지 마세요. 전체 트래픽 합계에는 순위 밖의 항목도 포함됩니다. |
| 플로 레코드 | 최신 레코드가 먼저 오며, 페이지당 100개, 최대 24시간분입니다. 전역 48시간 선택에서도 마찬가지입니다. 페이지는 유효한 구간을 표시합니다. 추정 승수는 측정된 유효 샘플링 속도입니다; 라우터에 설정된 샘플링 비율이 아닙니다. |
| 진단 | 인터페이스 대조는 각 인터페이스 자체 카운터와 샘플 합계를 비교합니다; 100%에서 멀리 떨어진 방향은 보통 장치에서 샘플링되지 않은 것입니다. |

## 스크린샷

이 캡처들은 UI 목업이 아니라 실행 중인 애플리케이션을 보여줍니다.

### 웹 대시보드

v1.2.9의 네이티브 VyOS 캡처: 라우터 자체의 sFlow가 VM의 VyOS 2026.10.30 rolling live ISO에서 실제 다운로드를 1000분의 1로 샘플링합니다. 아무것도 목업하거나 편집하지 않았습니다; VM은 수신 시 일부 sFlow 패킷을 잃으며, 진단 페이지가 이를 보고합니다.

![VyOS의 Overview](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>클라이언트/서버 순위, 플로 레코드, 인터페이스 대조 보기</summary>

**클라이언트 및 서버 순위**

![VyOS의 TOP 주요 통신 상대](docs/images/screenshots/vyos/web-top.png)

**최근 플로 레코드**

![VyOS의 플로 레코드](docs/images/screenshots/vyos/web-records.png)

**인터페이스 대조**

![VyOS의 인터페이스 대조가 있는 진단](docs/images/screenshots/vyos/web-sources.png)


</details>

### 터미널 UI

컬렉터로 전송된 합성 sFlow로 v1.2.9를 실행 중인 실제 Linux 터미널:

![Top 호스트를 표시하는 터미널 UI](docs/images/screenshots/v1.2.9/tui-top.png)

## 선택 설정

자동 시작을 원하시나요? [서비스로 설치](docs/VYOS.md)하세요. 그렇지 않다면 실행 파일을 직접 계속 실행하세요.

[구성](docs/VYOS.md) · [사용자 매뉴얼](docs/MANUAL.md) · [호환성 및 검증](docs/VALIDATION.md) · [보안 및 다운로드 확인](SECURITY.md)

## 로드맵

- Rust로 다시 작성 — 예정되어 있습니다.

## 라이선스 및 상표

vyos-sflow는 **[Apache License 2.0](LICENSE)**에 따라 라이선스가 부여됩니다. 재배포 시 [NOTICE](NOTICE) 파일을 함께 보관하세요. vyos-sflow는 같은 저작권자의 [Traffic66](https://github.com/githubflyideas/traffic66)에서 파생되었습니다; 이전 커밋에서 Traffic66으로부터 상속된 라이선스 파일은 Apache-2.0으로 교체되었습니다. [upstream-manifest.json](upstream-manifest.json)은 파생 시점의 업스트림 파일에 대한 역사적 출처 기록이며, 이전 라이선스 파일도 포함합니다; 해시는 의도적으로 변경하지 않고 둡니다.

라이선스는 상표권을 부여하지 않습니다. "vyos-sflow"와 "Traffic66"라는 이름과 프로젝트 로고는 유보됩니다; [TRADEMARKS.md](TRADEMARKS.md)를 참조하세요. 타사 라이선스와 고지는 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)에 나열되어 있습니다.

**DuckDB는 DuckDB Foundation의 상표입니다.** 이 프로젝트는 내장 데이터베이스로 DuckDB를 사용합니다. 이는 공식 DuckDB 제품이 아니며 DuckDB Foundation과 제휴하거나, 그 후원을 받거나, 승인을 받은 것이 아닙니다. DuckDB는 MIT 라이선스에 따라 배포됩니다; 소프트웨어 라이선스는 DuckDB 상표나 로고에 대한 권리를 부여하지 않습니다.
