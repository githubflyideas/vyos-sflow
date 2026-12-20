<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/vyos-sflow-logo-dark.png"><img src="docs/images/vyos-sflow-logo.png" alt="logo vyos-sflow" width="420"></picture>
</p>

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · **Bahasa Indonesia** · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

# vyos-sflow
<img width="1280" height="720" alt="vyos-sflow: unduh, jalankan, dan buka dasbor" src="docs/images/vyos-sflow-quickstart.gif" />

Analisis lalu lintas sFlow lokal untuk VyOS dan Linux. Lihat bandwidth, pengirim lalu lintas teratas, dan catatan aliran terbaru di browser Anda atau melalui SSH.

**▶ [Coba demo langsung (hanya-baca, lalu lintas simulasi)](https://githubflyideas.github.io/vyos-sflow/demo/)**

[Mulai cepat](#mulai-cepat) · [Pengaturan lain](#pengaturan-lain) · [Tampilan terminal](#tampilan-terminal-sementara-tui) · [Tangkapan layar](#tangkapan-layar) · [Panduan pengguna](docs/MANUAL.md) · [Instalasi layanan](docs/VYOS.md)

[Buy Me a Coffee](https://www.buymeacoffee.com/route66traffic66) — jika vyos-sflow bermanfaat bagi Anda, Anda dapat mendukung proyek ini di sini.

| Fitur | Rincian |
| --- | --- |
| Web | Bandwidth, lalu lintas antarmuka dari penghitung perangkat itu sendiri, peringkat klien/server, dan catatan aliran; lima tema dari terang hingga gelap |
| TUI | Satu perintah untuk tampilan sementara melalui SSH |
| History | Catatan aliran selama 2 hari (48 jam); lebih sedikit ketika ruang disk menipis. Peringkat menurut host, aplikasi, protokol untuk setiap hari dari 2 hingga 7 hari yang lalu ketika Anda mengatur `retention-days`, serta total per jam menurut layanan port selama 120 hari. Ringkasan di baliknya terbatas ukurannya, sehingga basis data tidak dapat memenuhi disk. Disimpan dengan DuckDB™ |
| Teks antarmuka | 15 bahasa antarmuka |
| Build | Linux amd64, termasuk VyOS |

## Mulai cepat

Baru di sini? Tiga langkah ini saja yang Anda perlukan. Semua hal lain di halaman ini bersifat opsional dan berada di bawah garis.

### 1. Aktifkan sampling lalu lintas

Hubungkan ke router melalui SSH. Ganti `eth0` dengan antarmuka yang ingin Anda pantau dan `ROUTER_IP` dengan alamat IPv4 antarmuka tersebut. Temukan dengan `ip -4 addr show dev eth0`. Lewati langkah ini jika sFlow sudah mengirim ke `127.0.0.1:6343`.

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

### 2. Unduh dan jalankan

Di direktori yang dapat ditulis pada router:

```sh
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/vyos-sflow-1.5.18-linux-amd64.tar.gz &&
curl -fLO https://github.com/githubflyideas/vyos-sflow/releases/download/v1.5.18/SHA256SUMS &&
sha256sum --ignore-missing -c SHA256SUMS &&
tar -xzf vyos-sflow-1.5.18-linux-amd64.tar.gz &&
cd vyos-sflow-1.5.18-linux-amd64 &&
./vyos-sflow serve
```

Pada prompt alamat Web, alamat LAN router ini tercantum lebih dulu: ketik nomor salah satunya untuk membuka dasbor dari jaringan Anda. Tekan **Enter** untuk mempertahankannya hanya di mesin ini (`127.0.0.1`); pilih `0.0.0.0` hanya jika Anda benar-benar menginginkan semua antarmuka. Tanpa terminal (skrip, pipa) tidak ada prompt dan UI Web tetap di `127.0.0.1`.

Saat mulai, ditanya dua kali: tadi adalah alamat Web. Prompt kedua adalah alamat sFlow — cukup tekan **Enter**, karena sFlow router ini dikirim ke `127.0.0.1`. Pilih IP LAN di sana hanya jika perangkat lain mengirim sFlow ke mesin ini.

Ingin halaman History memberi peringkat setiap hari dari 2 hingga 7 hari yang lalu? Jalankan `./vyos-sflow serve -retention-days 7` alih-alih `./vyos-sflow serve` (nilai mana pun dari 3 hingga 7; lihat [hari History](#jumlah-hari-peringkat-halaman-history)).

### 3. Buka dasbor

Buka **`http://ROUTER_IP:8066`** di browser Anda, menggunakan IP yang Anda ketik. Jika halaman tidak terbuka, periksa firewall VyOS: izinkan TCP 8066 (Web) dan UDP 6343 (sFlow) ke router itu sendiri. Jika Anda mempertahankan `127.0.0.1`, pertama-tama buka terowongan SSH di komputer Anda dengan `ssh -N -L 8066:127.0.0.1:8066 SSH_USER@ROUTER_IP`, lalu buka `http://127.0.0.1:8066`. Masuk dengan **`admin` / `tryvyossflow66`**, ubah kata sandi, lalu buka **Overview** atau **Top**. Grafik terisi saat lalu lintas hasil sampling tiba; **Sources** membantu mendiagnosis grafik yang kosong.

Itu saja: sekarang Anda memiliki grafik lalu lintas, klien dan server teratas, serta catatan aliran. Biarkan terminal tetap terbuka selama berjalan; tekan `Ctrl+C` untuk berhenti.

---

## Pengaturan lain

Untuk saat Anda menginginkan lebih dari mulai cepat: berapa lama riwayat disimpan, berhenti dan memulai lagi, keamanan, dan Docker.

### Berhenti dan mulai lagi, di mana data disimpan

**Berhenti dan mulai lagi:** biarkan terminal atau sesi SSH ini tetap terbuka selama berjalan. Tekan `Ctrl+C` untuk berhenti; jalankan `./vyos-sflow serve` dari direktori yang sama untuk melanjutkan. Akun dan riwayat disimpan di `./vyso_sflow_data` — simpan folder ini. (Ejaan `vyso` bersifat historis dan sengaja dipertahankan agar data yang ada ditemukan setelah peningkatan versi.)

> [!WARNING]
> UI Web (TCP `8066`) mendengarkan di `127.0.0.1` kecuali Anda memilih alamat pada prompt atau dengan `-addr`/`VYOS_SFLOW_ADDR`. sFlow UDP `6343` mendengarkan di semua antarmuka agar router di host lain dapat menjangkaunya; ketika eksportir adalah router ini, gunakan `-listen 127.0.0.1:6343`, jika tidak, batasi UDP dengan firewall Anda. sFlow diambil dari **satu perangkat**: alamat pertama yang mengirimnya (`127.0.0.1` untuk router ini sendiri). Datagram dari alamat lain mana pun dibuang dan dihitung di halaman Sources. Untuk beralih ke perangkat lain, gunakan **Accept another UDP source** di halaman Data cleanup. Tempat itu tidak pernah dibebaskan dengan sendirinya: jika sumber yang diterima diam selama lebih dari satu jam sementara sumber lain ditolak, halaman-halaman memperingatkan tentangnya alih-alih membiarkan pengumpulan mati dalam diam. Ubah kata sandi bawaan sebelum mengekspos UI Web ke mana pun. HTTP tidak terenkripsi; [TLS bersifat opsional](docs/VYOS.md). Rilis hingga 1.2.5 mengikat UI Web ke semua antarmuka secara bawaan; lihat [catatan perubahan](CHANGELOG.md).

### Jumlah hari peringkat halaman History

Catatan aliran selalu disimpan 2 hari (48 jam). Halaman History juga dapat memberi peringkat host, aplikasi, protokol untuk setiap hari dari 2 hingga 7 hari yang lalu; atur `retention-days` ke berapa hari ke belakang yang Anda inginkan, 3 hingga 7. Bawaannya adalah 2, yang tidak menampilkan tab hari. Angkanya adalah tab tertua: 5 memberikan hari 2, 3, 4, dan 5 hari yang lalu. Total per jam di baliknya kecil: beberapa baris per host, aplikasi, protokol setiap jam, bukan satu per aliran. Hari ini dan kemarin selalu diperingkat secara bawaan.

**Menjalankan biner secara langsung** (langkah 2 di atas), 7 hari ke belakang:

```sh
./vyos-sflow serve -retention-days 7
```

**Terinstal sebagai layanan** ([docs/VYOS.md](docs/VYOS.md)): di `/config/vyos-sflow/service.env`, ubah `VYOS_SFLOW_RETENTION_DAYS=2` menjadi `VYOS_SFLOW_RETENTION_DAYS=7` (tambahkan barisnya jika berkas Anda tidak memilikinya), lalu jalankan `sudo systemctl restart vyos-sflow.service`.

**Docker:** tambahkan `-e VYOS_SFLOW_RETENTION_DAYS=7`, seperti pada perintah kedua di bawah [Jalankan dengan Docker](#jalankan-dengan-docker).

Menaikkan angka nanti mempertahankan semuanya. Menurunkannya menghapus peringkat yang lebih lama dari angka baru, sehingga meminta `-accept-48h-retention` (atau `VYOS_SFLOW_ACCEPT_48H_RETENTION=true`) satu kali; cadangkan direktori data terlebih dahulu.

### Jalankan dengan Docker

Image kontainer resmi diterbitkan di GitHub Container Registry. Image ini menjalankan biner Linux amd64 statis yang sama, dengan akun dan riwayat disimpan dalam volume bernama agar bertahan dari penggantian kontainer.

**2 hari rincian aliran (48 jam), bawaan:**

```sh
# HOST_IP: an address of this host (its LAN address; 127.0.0.1 keeps a port to this machine only).
# Never publish these ports on a public address.
docker run -d --name vyos-sflow \
  -p HOST_IP:8066:8066 -p HOST_IP:6343:6343/udp \
  -v vyos-sflow-data:/data \
  -e VYOS_SFLOW_PASSWORD='choose-a-password' \
  ghcr.io/githubflyideas/vyos-sflow:latest
```

**peringkat hari demi hari di halaman History**, di sini untuk 7 hari ke belakang. Satu-satunya perbedaan adalah baris `VYOS_SFLOW_RETENTION_DAYS=7` (nilai mana pun dari 3 hingga 7); catatan aliran tetap 48 jam:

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

Jalankan salah satu dari keduanya. Hanya 2 hingga 7 yang diterima. Untuk mengubah kontainer yang ada, hapus kontainer itu (`docker rm -f vyos-sflow`) dan jalankan perintah lain dengan volume yang sama: beralih ke lebih banyak hari mempertahankan semuanya; beralih ke lebih sedikit hari juga memerlukan `-e VYOS_SFLOW_ACCEPT_48H_RETENTION=true`, karena peringkat per jam yang lebih lama dari 2 hari kemudian dihapus selamanya (cadangkan volume terlebih dahulu).

Buka `http://HOST_IP:8066` dan masuk sebagai `admin` dengan kata sandi yang Anda atur. Kata sandi memerlukan setidaknya 12 karakter dan hanya berlaku untuk volume baru; volume yang ada mempertahankan akunnya. Arahkan sFlow router Anda ke UDP 6343 di host; perangkat pertama yang mengirim adalah satu-satunya yang diterima. Basis data tertanam dalam volume data, sehingga tidak ada server basis data terpisah untuk diinstal atau dijalankan. Sematkan rilis alih-alih `latest` jika Anda mau, misalnya `ghcr.io/githubflyideas/vyos-sflow:1.5.18`.

### Tampilan terminal sementara (TUI)

Untuk melihat sekilas melalui SSH, jalankan satu perintah:

```sh
./vyos-sflow tui
```

- **Tidak ada layanan lokal yang berjalan:** memulai kolektor sFlow sementara dan membuka dasbor terminal. Tidak diperlukan perintah `serve` terpisah, browser, atau instalasi layanan.
- **Layanan lokal sudah berjalan:** terhubung ke layanan itu menggunakan kredensial lokalnya alih-alih memulai kolektor kedua. Suatu layanan dianggap berjalan ketika direktori data (`./vyso_sflow_data`, atau `VYOS_SFLOW_DATA`) menyimpan alamat yang ditulis layanan saat mulai dan alamat itu menjawab, atau ketika sesuatu mendengarkan di `127.0.0.1:8066`. `-data`, `-url` selalu terhubung ke layanan yang ada.
- **Keluar dengan `q` atau `Ctrl+C`:** menutup TUI dan kolektor sementara apa pun yang dimulainya. Layanan yang ada tetap berjalan.

Riwayat TUI mandiri hanya bertahan selama sesi itu. Data sementaranya dihapus saat keluar; akun yang ada dan `./vyso_sflow_data` tidak dibersihkan. Terus gunakan `serve` atau layanan sistem opsional ketika Anda menginginkan pengumpulan terus-menerus dan riwayat yang persisten.

Tekan `?` untuk bantuan papan ketik. Tampilan terminal berjalan di router itu sendiri, melalui SSH, dan melekat pada layanan di sana dengan token layanan itu sendiri; `-data DIR` menyebutkan direktori data layanan ketika bukan bawaannya. Dari mesin lain, gunakan halaman web. Opsi koneksi eksplisit tidak pernah memulai kolektor pengganti jika koneksi gagal.

### API untuk skrip

Semua yang ditampilkan halaman juga merupakan API JSON di bawah `/api/v1` (ejaan lama `/api` untuk setiap rute masih berfungsi). Tidak ada pengaturan yang mengaktifkannya: pada awal pertama layanan menulis dua token API ke direktori data, `api-token` (baca-tulis) dan `api-token-readonly` (hanya-baca, untuk diberikan ke sistem pemantauan). Kirim salah satunya sebagai token bearer:

```sh
curl -H "Authorization: Bearer $(cat ./vyso_sflow_data/api-token-readonly)" \
  http://127.0.0.1:8066/api/v1/status
```

Token hanya-baca hanya dapat membaca; panggilan administrator tetap tertutup baginya. Deskripsi lengkap disajikan di `/api/v1/openapi.json` dan disimpan di [docs/openapi.json](docs/openapi.json); [panduan](docs/MANUAL.md) memiliki rinciannya.

## Membaca angka-angkanya

| Tampilan | Arti angka-angkanya |
| --- | --- |
| Overview | Indikator teratas mencakup semua lalu lintas dalam rentang yang dipilih. Menit tanpa data tercatat dibiarkan sebagai celah dalam grafik, tidak digambar sebagai nol, dan total selama periode dengan menit seperti itu ditandai *partial data*. Arah masuk/keluar grafik relatif terhadap eksportir dan antarmuka yang ditampilkan, tidak otomatis tautan WAN. Lalu lintas antarmuka berasal dari penghitung antarmuka perangkat itu sendiri (nilai yang sama yang dibaca SNMP). |
| TOP | 33 klien teratas dan 33 server teratas adalah dua perspektif pada lalu lintas yang sama. Peran disimpulkan; jangan jumlahkan kedua daftar itu. Total semua lalu lintas juga mencakup entri di luar peringkat. |
| Flow records | Catatan terbaru terlebih dahulu, 100 per halaman, selama paling lama 24 jam, bahkan dengan pilihan global 48 jam. Halaman menunjukkan jendela efektif. Pengganda perkiraan adalah laju sampling efektif yang terukur; itu bukan rasio sampling yang dikonfigurasi router. |
| Diagnostics | Rekonsiliasi antarmuka membandingkan penghitung setiap antarmuka sendiri dengan jumlah sampel; arah yang jauh dari 100% biasanya tidak di-sampling pada perangkat. |

## Tangkapan layar

Tangkapan ini menunjukkan aplikasi yang berjalan, bukan maket UI.

### Dasbor web

Tangkapan VyOS asli v1.2.9: sFlow router itu sendiri mengambil sampel unduhan nyata 1 dari 1000, pada ISO live rolling VyOS 2026.10.30 dalam VM. Tidak ada yang dimaketkan atau disunting; VM kehilangan beberapa paket sFlow saat penerimaan, yang dilaporkan halaman diagnostik.

![Overview di VyOS](docs/images/screenshots/vyos/web-overview.png)

<details>
<summary>Lihat peringkat klien/server, catatan aliran, dan rekonsiliasi antarmuka</summary>

**Peringkat klien dan server**

![Pengirim lalu lintas utama TOP di VyOS](docs/images/screenshots/vyos/web-top.png)

**Catatan aliran terbaru**

![Catatan aliran di VyOS](docs/images/screenshots/vyos/web-records.png)

**Rekonsiliasi antarmuka**

![Diagnostics dengan rekonsiliasi antarmuka di VyOS](docs/images/screenshots/vyos/web-sources.png)


</details>

### Antarmuka terminal

Terminal Linux nyata yang menjalankan v1.2.9 dengan sFlow sintetis yang dikirim ke kolektor:

![Antarmuka terminal yang menunjukkan host Top](docs/images/screenshots/v1.2.9/tui-top.png)

## Pengaturan opsional

Ingin memulai otomatis? [Instal sebagai layanan](docs/VYOS.md). Jika tidak, terus jalankan berkas yang dapat dieksekusi secara langsung.

[Konfigurasi](docs/VYOS.md) · [Panduan pengguna](docs/MANUAL.md) · [Kompatibilitas dan validasi](docs/VALIDATION.md) · [Keamanan dan memverifikasi unduhan](SECURITY.md)

## Peta jalan

- Penulisan ulang dalam Rust — terjadwal.

## Lisensi dan merek dagang

vyos-sflow dilisensikan di bawah **[Apache License 2.0](LICENSE)**. Simpan berkas [NOTICE](NOTICE) bersama redistribusi. vyos-sflow diturunkan dari [Traffic66](https://github.com/githubflyideas/traffic66) oleh pemegang hak cipta yang sama; berkas lisensi yang diwarisi dari Traffic66 dalam commit sebelumnya telah diganti dengan Apache-2.0. [upstream-manifest.json](upstream-manifest.json) adalah catatan asal-usul historis berkas hulu pada saat penurunan, termasuk berkas lisensi lama tersebut; hash-nya sengaja dibiarkan tidak berubah.

Lisensi tidak memberikan hak merek dagang. Nama "vyos-sflow" dan "Traffic66" serta logo proyek dilindungi; lihat [TRADEMARKS.md](TRADEMARKS.md). Lisensi dan pemberitahuan pihak ketiga tercantum di [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

**DuckDB adalah merek dagang DuckDB Foundation.** Proyek ini menggunakan DuckDB sebagai basis data tertanamnya. Ini bukan produk resmi DuckDB dan tidak berafiliasi dengan, disponsori oleh, atau didukung oleh DuckDB Foundation. DuckDB didistribusikan di bawah lisensi MIT; lisensi perangkat lunak tidak memberikan hak atas merek dagang atau logo DuckDB.
