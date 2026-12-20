<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="logo vyos-sflow" width="420"></picture>
</p>

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · **Tiếng Việt** · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow: tải xuống, chạy và mở bảng điều khiển" src="docs/images/vyos-sflow-quickstart.gif" />

Phân tích lưu lượng sFlow cục bộ cho VyOS và Linux. Xem băng thông, các đầu mối lưu lượng lớn nhất và các bản ghi luồng gần đây trong trình duyệt của bạn hoặc qua SSH.

**▶ [Thử bản demo trực tiếp (chỉ đọc, lưu lượng mô phỏng)](https://githubflyideas.github.io/vyos-sflow/demo/)**

[Bắt đầu nhanh](#bắt-đầu-nhanh) · [Cài đặt thêm](#cài-đặt-thêm) · [Chế độ xem terminal](#chế-độ-xem-terminal-tạm-thời-tui) · [Ảnh chụp màn hình](#ảnh-chụp-màn-hình) · [Hướng dẫn sử dụng](docs/MANUAL.md) · [Cài đặt dịch vụ](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) — nếu vyos-sflow hữu ích với bạn, bạn có thể ủng hộ dự án tại đây.

| Tính năng | Chi tiết |
| --- | --- |
| Web | Băng thông, lưu lượng giao diện từ bộ đếm của chính thiết bị, bảng xếp hạng máy khách/máy chủ và bản ghi luồng; năm giao diện từ sáng đến tối |
| TUI | Một lệnh cho chế độ xem tạm thời qua SSH |
| History | Bản ghi luồng trong 2 ngày (48 giờ); ít hơn khi đĩa sắp hết. Bảng xếp hạng theo máy chủ, ứng dụng, giao thức cho mỗi ngày trong số các ngày cách đây 2 đến 7 ngày khi bạn đặt `retention-days`, và tổng theo giờ theo dịch vụ cổng trong 120 ngày. Các bản tóm tắt phía sau chúng bị giới hạn kích thước, nên cơ sở dữ liệu không thể làm đầy đĩa. Được lưu trữ bằng DuckDB™ |
| Văn bản giao diện | 15 ngôn ngữ giao diện |
| Bản dựng | Linux amd64, bao gồm VyOS |

## Bắt đầu nhanh

Bạn mới đến đây? Ba bước này là tất cả những gì bạn cần. Mọi thứ khác trên trang này đều tùy chọn và nằm bên dưới đường kẻ.

### 1. Bật lấy mẫu lưu lượng

Kết nối tới bộ định tuyến qua SSH. Thay `eth0` bằng giao diện bạn muốn giám sát và `ROUTER_IP` bằng địa chỉ IPv4 của giao diện đó. Tìm nó bằng `ip -4 addr show dev eth0`. Bỏ qua bước này nếu sFlow đã gửi tới `127.0.0.1:6343`.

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

### 2. Tải xuống và chạy

Trong một thư mục có thể ghi trên bộ định tuyến:

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

Tại lời nhắc địa chỉ Web, các địa chỉ LAN của bộ định tuyến này được liệt kê trước: nhập số của một địa chỉ để mở bảng điều khiển từ mạng của bạn. Nhấn **Enter** để giữ nó chỉ trên máy này (`127.0.0.1`); chỉ chọn `0.0.0.0` nếu bạn thực sự muốn mọi giao diện. Không có terminal (script, pipe) thì không có lời nhắc và giao diện Web vẫn ở `127.0.0.1`.

Khi khởi động, chương trình hỏi hai lần: vừa rồi là địa chỉ Web. Lần thứ hai là địa chỉ sFlow — chỉ cần nhấn **Enter**, vì sFlow của router này gửi tới `127.0.0.1`. Chỉ chọn IP LAN ở đó khi một thiết bị khác gửi sFlow tới máy này.

Bạn muốn trang History xếp hạng mỗi ngày từ cách đây 2 đến 7 ngày? Hãy chạy `./vyos-sflow serve -retention-days 7` thay vì `./vyos-sflow serve` (bất kỳ giá trị nào từ 3 đến 7; xem [Số ngày History](#trang-history-xếp-hạng-bao-nhiêu-ngày)).

### 3. Mở bảng điều khiển

Mở **`http://ROUTER_IP:8066`** trong trình duyệt của bạn, dùng IP bạn đã nhập. Nếu trang không mở, hãy kiểm tra tường lửa VyOS: cho phép TCP 8066 (Web) và UDP 6343 (sFlow) tới chính bộ định tuyến. Nếu bạn giữ `127.0.0.1`, trước tiên hãy mở một đường hầm SSH trên máy tính của bạn bằng `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP`, rồi mở `http://127.0.0.1:8066`. Đăng nhập bằng **`admin` / `tryvyossflow66`**, đổi mật khẩu, rồi mở **Overview** hoặc **Top**. Biểu đồ sẽ đầy dần khi lưu lượng đã lấy mẫu đến; **Sources** giúp chẩn đoán một biểu đồ trống.

Vậy là xong: giờ bạn có biểu đồ lưu lượng, các máy khách và máy chủ hàng đầu, và bản ghi luồng. Hãy giữ terminal mở trong lúc nó chạy; nhấn `Ctrl+C` để dừng.

---

## Cài đặt thêm

Dành cho khi bạn muốn nhiều hơn phần bắt đầu nhanh: lịch sử được giữ bao lâu, dừng và khởi động lại, bảo mật và Docker.

### Dừng và khởi động lại, dữ liệu nằm ở đâu

**Dừng và khởi động lại:** hãy giữ terminal hoặc phiên SSH này mở trong lúc chạy. Nhấn `Ctrl+C` để dừng; chạy `./vyos-sflow serve` từ cùng thư mục để tiếp tục. Tài khoản và lịch sử được lưu trong `./vyso_sflow_data` — hãy giữ thư mục này. (Cách viết `vyso` là lịch sử và được giữ cố ý để dữ liệu hiện có được tìm thấy sau khi nâng cấp.)

> [!WARNING]
> Giao diện Web (TCP `8066`) lắng nghe trên `127.0.0.1` trừ khi bạn chọn một địa chỉ tại lời nhắc hoặc bằng `-addr`/`VYOS_SFLOW_ADDR`. sFlow UDP `6343` lắng nghe trên mọi giao diện để một bộ định tuyến trên máy chủ khác có thể tới được nó; khi bộ xuất là chính bộ định tuyến này, hãy dùng `-listen 127.0.0.1:6343`, nếu không hãy hạn chế UDP bằng tường lửa của bạn. sFlow được nhận từ **một thiết bị**: địa chỉ đầu tiên gửi nó (`127.0.0.1` đối với chính bộ định tuyến này). Các datagram từ bất kỳ địa chỉ nào khác đều bị loại bỏ và được đếm trên trang Sources. Để chuyển sang một thiết bị khác, hãy dùng **Accept another UDP source** trên trang Data cleanup. Vị trí đó không bao giờ tự được giải phóng: nếu nguồn đã được chấp nhận im lặng hơn một giờ trong khi các nguồn khác đang bị từ chối, các trang sẽ cảnh báo về điều đó thay vì để việc thu thập chết lặng. Hãy đổi mật khẩu mặc định trước khi để giao diện Web lộ ra bất cứ đâu. HTTP không được mã hóa; [TLS là tùy chọn](docs/VYOS.md). Các bản phát hành đến 1.2.5 gắn giao diện Web với mọi giao diện theo mặc định; xem [nhật ký thay đổi](CHANGELOG.md).

### Trang History xếp hạng bao nhiêu ngày

Bản ghi luồng luôn được giữ 2 ngày (48 giờ). Trang History cũng có thể xếp hạng máy chủ, ứng dụng, giao thức cho mỗi ngày trong số các ngày cách đây 2 đến 7 ngày; hãy đặt `retention-days` thành số ngày ngược lại bạn muốn, từ 3 đến 7. Mặc định là 2, không hiển thị thẻ ngày nào. Con số là thẻ cũ nhất: 5 cho các ngày cách đây 2, 3, 4 và 5 ngày. Các tổng theo giờ phía sau nó rất nhỏ: vài hàng cho mỗi máy chủ, ứng dụng, giao thức mỗi giờ, không phải một hàng cho mỗi luồng. Hôm nay và hôm qua luôn được xếp hạng theo mặc định.

**Chạy trực tiếp tệp nhị phân** (bước 2 ở trên), ngược lại 7 ngày:

```sh
./vyos-sflow serve -retention-days 7
```

**Đã cài đặt dưới dạng dịch vụ** ([docs/VYOS.md](docs/VYOS.md)): trong `/config/vyos-sflow/service.env`, đổi `VYOS_SFLOW_RETENTION_DAYS=2` thành `VYOS_SFLOW_RETENTION_DAYS=7` (thêm dòng nếu tệp của bạn không có nó), rồi chạy `sudo systemctl restart vyos-sflow.service`.

**Docker:** thêm `-e VYOS_SFLOW_RETENTION_DAYS=7`, như trong lệnh thứ hai dưới [Chạy với Docker](#chạy-với-docker).

Tăng con số sau này sẽ giữ mọi thứ. Giảm nó sẽ xóa các bảng xếp hạng cũ hơn con số mới, nên nó yêu cầu `-accept-48h-retention` (hoặc `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`) một lần; hãy sao lưu thư mục dữ liệu trước.

### Chạy với Docker

Ảnh container chính thức được xuất bản trên GitHub Container Registry. Nó chạy cùng tệp nhị phân Linux amd64 tĩnh, với tài khoản và lịch sử được giữ trong một volume có tên để chúng tồn tại sau khi thay thế container.

**2 ngày chi tiết luồng (48 giờ), mặc định:**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**bảng xếp hạng theo từng ngày trên trang History**, ở đây cho 7 ngày ngược lại. Khác biệt duy nhất là dòng `VYOS_SFLOW_RETENTION_DAYS=7` (bất kỳ giá trị nào từ 3 đến 7); bản ghi luồng vẫn là 48 giờ:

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

Chạy một trong hai lệnh. Chỉ các giá trị từ 2 đến 7 được chấp nhận. Để thay đổi một container hiện có, hãy xóa nó (`docker rm -f vyos-sflow`) và chạy lệnh còn lại với cùng volume: chuyển sang nhiều ngày hơn sẽ giữ mọi thứ; chuyển sang ít ngày hơn cũng cần `-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true`, vì các bảng xếp hạng theo giờ cũ hơn 2 ngày khi đó sẽ bị xóa vĩnh viễn (hãy sao lưu volume trước).

Mở `http://HOST_IP:8066` và đăng nhập với tên `admin` bằng mật khẩu bạn đã đặt. Mật khẩu cần ít nhất 12 ký tự và chỉ áp dụng cho một volume mới; một volume hiện có giữ nguyên các tài khoản của nó. Hãy trỏ sFlow của bộ định tuyến tới UDP 6343 trên máy chủ; thiết bị đầu tiên gửi là thiết bị duy nhất được chấp nhận. Cơ sở dữ liệu được nhúng trong volume dữ liệu, nên không có máy chủ cơ sở dữ liệu riêng nào phải cài đặt hay chạy. Hãy cố định một bản phát hành thay vì `latest` nếu bạn muốn, ví dụ `ghcr.io/githubflyideas/vyos-sflow:1.5.18`.

### Chế độ xem terminal tạm thời (TUI)

Để xem nhanh qua SSH, hãy chạy một lệnh:

```sh
./vyos-sflow tui
```

- **Không có dịch vụ cục bộ nào đang chạy:** khởi động một bộ thu thập sFlow tạm thời và mở bảng điều khiển terminal. Không cần lệnh `serve` riêng, trình duyệt hay cài đặt dịch vụ.
- **Dịch vụ cục bộ đã đang chạy:** kết nối tới nó bằng thông tin đăng nhập cục bộ của nó thay vì khởi động bộ thu thập thứ hai. Một dịch vụ được coi là đang chạy khi thư mục dữ liệu (`./vyso_sflow_data`, hoặc `VYOS_SFLOW_DATA`) chứa địa chỉ dịch vụ đã viết lúc khởi động và địa chỉ đó trả lời, hoặc khi có thứ gì đó lắng nghe trên `127.0.0.1:8066`. `-data`, `-url` luôn kết nối tới một dịch vụ hiện có.
- **Thoát bằng `q` hoặc `Ctrl+C`:** đóng TUI và bất kỳ bộ thu thập tạm thời nào nó đã khởi động. Một dịch vụ hiện có vẫn tiếp tục chạy.

Lịch sử TUI độc lập chỉ kéo dài trong phiên đó. Dữ liệu tạm thời của nó bị xóa khi thoát; các tài khoản hiện có và `./vyso_sflow_data` không bị xóa. Hãy tiếp tục dùng `serve` hoặc dịch vụ hệ thống tùy chọn khi bạn muốn thu thập liên tục và lịch sử bền vững.

Nhấn `?` để xem trợ giúp bàn phím. Chế độ xem terminal chạy trên chính bộ định tuyến, qua SSH, và gắn vào dịch vụ ở đó bằng token của chính dịch vụ; `-data DIR` chỉ định thư mục dữ liệu của dịch vụ khi nó không phải mặc định. Từ một máy khác, hãy dùng trang web. Các tùy chọn kết nối rõ ràng không bao giờ khởi động một bộ thu thập thay thế nếu kết nối thất bại.

### API cho script

Mọi thứ các trang hiển thị cũng là một API JSON dưới `/api/v1` (cách viết cũ hơn `/api` của mỗi tuyến vẫn hoạt động). Không cài đặt nào bật nó: khi khởi động lần đầu, dịch vụ viết hai token API vào thư mục dữ liệu, `api-token` (đọc-ghi) và `api-token-readonly` (chỉ đọc, để trao cho một hệ thống giám sát). Hãy gửi một token dưới dạng bearer token:

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

Token chỉ đọc chỉ có thể đọc; các lệnh gọi của quản trị viên vẫn đóng đối với nó. Mô tả đầy đủ được phục vụ tại `/api/v1/openapi.json` và được giữ trong [docs/openapi.json](docs/openapi.json); [hướng dẫn](docs/MANUAL.md) có các chi tiết.

## Đọc các con số

| Chế độ xem | Các con số có nghĩa là gì |
| --- | --- |
| Overview | Các chỉ số hàng đầu bao gồm mọi lưu lượng trong khoảng đã chọn. Các phút không có dữ liệu được ghi lại được để làm khoảng trống trong biểu đồ, không vẽ thành số không, và các tổng trên một khoảng thời gian có các phút như vậy được đánh dấu *partial data*. Hướng biểu đồ vào/ra là tương đối so với bộ xuất và giao diện được hiển thị, không tự động là một liên kết WAN. Lưu lượng giao diện đến từ bộ đếm giao diện của chính thiết bị (cùng các giá trị SNMP đọc). |
| TOP | 33 máy khách hàng đầu và 33 máy chủ hàng đầu là hai góc nhìn về cùng một lưu lượng. Vai trò được suy ra; đừng cộng hai danh sách lại với nhau. Tổng toàn bộ lưu lượng cũng bao gồm các mục ngoài bảng xếp hạng. |
| Bản ghi luồng | Các bản ghi mới nhất trước, 100 bản ghi một trang, trong tối đa 24 giờ, ngay cả với lựa chọn 48 giờ toàn cục. Trang hiển thị cửa sổ hiệu quả. Hệ số nhân ước tính là tốc độ lấy mẫu hiệu quả đo được; nó không phải tỷ lệ lấy mẫu đã cấu hình của bộ định tuyến. |
| Chẩn đoán | Đối chiếu giao diện so sánh bộ đếm của chính mỗi giao diện với tổng các mẫu cộng lại; một hướng cách xa 100% thường không được lấy mẫu trên thiết bị. |

## Ảnh chụp màn hình

Các ảnh chụp này cho thấy ứng dụng đang chạy, chứ không phải bản mô phỏng giao diện.

### Bảng điều khiển web

Ảnh chụp VyOS gốc của v1.2.9: sFlow của chính bộ định tuyến lấy mẫu các lần tải xuống thật với tỷ lệ 1 trong 1000, trên một ISO live rolling VyOS 2026.10.30 trong một VM. Không có gì bị mô phỏng hay chỉnh sửa; VM mất một số gói sFlow khi nhận, điều mà trang chẩn đoán báo cáo.

![Overview trên VyOS](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>Xem bảng xếp hạng máy khách/máy chủ, bản ghi luồng và đối chiếu giao diện</summary>

**Bảng xếp hạng máy khách và máy chủ**

![Các đầu mối chính TOP trên VyOS](docs/images/screenshots/vyos/web-top.png)

**Bản ghi luồng gần đây**

![Bản ghi luồng trên VyOS](docs/images/screenshots/vyos/web-records.png)

**Đối chiếu giao diện**

![Chẩn đoán với đối chiếu giao diện trên VyOS](docs/images/screenshots/vyos/web-sources.png)


</details>

### Giao diện terminal

Một terminal Linux thật đang chạy v1.2.9 với sFlow tổng hợp được gửi tới bộ thu thập:

![Giao diện terminal hiển thị các máy chủ Top](docs/images/screenshots/v1.2.9/tui-top.png)

## Cài đặt tùy chọn

Bạn muốn khởi động tự động? [Cài đặt dưới dạng dịch vụ](docs/VYOS.md). Nếu không, hãy tiếp tục chạy trực tiếp tệp thực thi.

[Cấu hình](docs/VYOS.md) · [Hướng dẫn sử dụng](docs/MANUAL.md) · [Khả năng tương thích và xác thực](docs/VALIDATION.md) · [Bảo mật và xác minh bản tải xuống](SECURITY.md)

## Lộ trình

- Viết lại bằng Rust — đã lên kế hoạch.

## Giấy phép và nhãn hiệu

vyos-sflow được cấp phép theo **[Apache License 2.0](LICENSE)**. Hãy giữ tệp [NOTICE](NOTICE) khi phân phối lại. vyos-sflow được phái sinh từ [Traffic66](https://github.com/githubflyideas/traffic66) của cùng chủ sở hữu bản quyền; các tệp giấy phép thừa hưởng từ Traffic66 trong các commit trước đã được thay bằng Apache-2.0. [upstream-manifest.json](upstream-manifest.json) là một bản ghi nguồn gốc lịch sử của các tệp thượng nguồn tại thời điểm phái sinh, bao gồm các tệp giấy phép trước đây đó; các hàm băm của nó được cố ý giữ nguyên không đổi.

Giấy phép không cấp quyền nhãn hiệu. Các tên "vyos-sflow" và "Traffic66" và logo dự án được bảo lưu; xem [TRADEMARKS.md](TRADEMARKS.md). Giấy phép và thông báo của bên thứ ba được liệt kê trong [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

**DuckDB là nhãn hiệu của DuckDB Foundation.** Dự án này dùng DuckDB làm cơ sở dữ liệu nhúng của nó. Nó không phải là sản phẩm DuckDB chính thức và không liên kết với, được tài trợ bởi hay được chứng thực bởi DuckDB Foundation. DuckDB được phân phối theo giấy phép MIT; giấy phép phần mềm không cấp quyền đối với nhãn hiệu hoặc logo của DuckDB.
