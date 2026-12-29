# ~/desk

Dashboard desktop bergaya pegboard untuk Plash: kalender bulanan + Google Calendar, pomodoro, pull request Bitbucket, limit dan task Claude, launcher app, project terbaru di `~/Work/Codebase`, task hari ini, catatan, status Bluetooth, dan koneksi jaringan (Ethernet/Wi-Fi).

Isinya satu daemon kecil, `deskd`, dibangun dengan [Laravel for Go](https://github.com/laravel/go) (`go.laravel.com` v0.3.0). Daemon ini jalan di `127.0.0.1:7777` dan menyajikan halaman dashboard-nya sendiri (HTML/CSS/JS biasa, tanpa build Node). Data fitur disimpan di SQLite (`~/.config/desk/desk.sqlite`); `config.json` tetap berupa file.

```
Plash ──► http://127.0.0.1:7777 ──► deskd
                                    ├─ routes/, handlers/  handler HTTP tipis per resource
                                    ├─ support/api         guard keamanan (Host, token, Origin) dan format error JSON
                                    ├─ services/           merangkai semua service + tick (polling) di server
                                    ├─ internal/dashboard  merangkai /api/state dari semua service
                                    ├─ internal/pomodoro   timer di server (tetap jalan walau halaman reload)
                                    ├─ internal/calendar   Google Calendar API (OAuth2 + PKCE), cache 5 menit
                                    ├─ internal/bitbucket  pull request milik sendiri dan yang menunggu review, dibaca tiap 5 menit
                                    ├─ internal/claude     limit paket dan task Claude dari file yang ditulis app Claude
                                    ├─ internal/apps       launcher (allowlist dari config), deteksi app yang jalan
                                    ├─ internal/projects   scan ~/Work/Codebase, deteksi Android/Go/Tizen/JS
                                    ├─ internal/today      task hari ini + arsip task selesai
                                    ├─ internal/scratch    catatan cepat, anti-bentrok
                                    ├─ internal/system     Bluetooth, koneksi Ethernet/Wi-Fi, port service lokal
                                    └─ models/, database/  tabel SQLite dan migrasinya
```

## Install

Butuh Go 1.27+, Xcode Command Line Tools (untuk `swiftc`), dan Plash.

```sh
cd ~/Work/Codebase/desk
make install      # test, build, migrasi database, pasang deskd + helper baterai Bluetooth, jalan otomatis saat login (launchd)
make doctor       # cek app, folder, database, koneksi, Google, Shortcuts
```

`make install` menyalin `public/` ke `~/.local/share/desk` (folder kerja daemon) dan menjalankan migrasi ke `~/.config/desk/desk.sqlite` (chmod 600).

### Pindah dari deskd versi file

Versi sebelumnya menyimpan data di `pomodoro.json`, `today.md`, `done.md`, `scratchpad.md`, dan `google-token.json`. Sekali saja, sebelum `make install`:

```sh
make import       # hentikan deskd lama, migrasi, lalu salin isi file-file itu ke database
make install
```

Import hanya membaca file lama (tidak mengubah atau menghapusnya) dan menampilkan ringkasan per sumber. Tabel yang sudah berisi dilewati; `make import ARGS=--force` menimpanya. Baris `today.md` selain task dan `next:` (judul, catatan) tidak ikut diimpor dan jumlahnya disebutkan di ringkasan.

Lalu di Plash: **Add Website** → `http://127.0.0.1:7777/`.
Klik di dashboard hanya jalan saat **Browsing Mode** Plash aktif. Pasang shortcut keyboard untuk Browsing Mode di setting Plash supaya cepat toggle.

Perintah lain: `make restart`, `make logs`, `make uninstall`.

## Google Calendar

1. Buka https://console.cloud.google.com → buat project baru (misalnya `desk`).
2. **APIs & Services → Library** → aktifkan **Google Calendar API**.
3. **OAuth consent screen** → user type **External** (atau **Internal** kalau akun Google Workspace). Isi nama app dan email.
   Setelah selesai, ubah **Publishing status** ke **In production**. Kalau dibiarkan *Testing*, Google mencabut login setiap 7 hari.
   Saat login nanti akan muncul peringatan "Google hasn't verified this app"; itu normal untuk app pribadi → **Advanced → Go to desk**.
4. **Credentials → Create credentials → OAuth client ID** → application type **Desktop app** → **Download JSON**.
5. Simpan file itu sebagai `~/.config/desk/google-client.json`, lalu:

```sh
make auth
```

Browser akan terbuka untuk login. Akses yang diminta adalah lihat dan ubah event (`calendar.events`), tidak termasuk pengaturan atau berbagi kalender. Token disimpan di database (`desk.sqlite`, chmod 600). deskd langsung memakainya tanpa restart.

### Menambah, mengedit, dan menghapus jadwal

- **Tambah:** klik **+ Event** di atas kalender. Tanggal otomatis terisi dengan tanggal yang sedang dipilih. Isi judul, jam, dan durasi (30m, 1j, 1,5j, 2j, atau Seharian), lalu centang **Google Meet** kalau perlu link Meet.
- **Edit:** klik baris event di daftar. Hanya event yang kamu buat (atau yang tamunya boleh mengubah) yang bisa diklik; undangan dari orang lain tetap diubah di Google Calendar. Untuk event berulang, perubahan hanya berlaku ke tanggal itu saja.
- **Hapus:** buka form edit, klik **Hapus**, lalu klik sekali lagi untuk konfirmasi.
- **Esc** menutup form tanpa menyimpan.

Kalau sebelumnya kamu login dengan izin baca saja, jalankan `make auth` sekali lagi supaya izin tulis aktif. Sebelum itu, tombol **+ Event** akan memberi tahu bahwa izin tulis belum ada.

### Melihat tanggal lain

Di dashboard (Browsing Mode aktif), klik tanggal mana pun untuk melihat acaranya; tombol **Today** kembali ke "Up next". Hari Minggu dan hari libur nasional (termasuk cuti bersama) berwarna merah, diambil dari kalender publik Google "Hari libur di Indonesia". Perayaan yang bukan hari libur (misalnya Malam Tahun Baru) ditandai titik abu-abu.

## Bitbucket

Kartu **Pull requests** menampilkan pull request kamu yang masih terbuka dan yang menunggu review kamu. Yang butuh tindakan ada di atas: perlu direview, pipeline gagal, konflik, atau ada permintaan perubahan. Klik satu baris untuk membukanya di browser.

Setiap baris menampilkan jumlah reviewer yang sudah approve, misalnya `1/3 approval`. Status **Approved** baru muncul kalau semua reviewer sudah approve. Pull request kamu yang sudah merged atau declined tetap tampil 7 hari di bawah yang masih terbuka. Pull request orang lain hilang begitu merged atau declined.

1. Buka https://id.atlassian.com/manage-profile/security/api-tokens → **Create API token with scopes** → pilih app **Bitbucket**.
2. Pilih scope `read:user:bitbucket` dan `read:pullrequest:bitbucket`. Masa berlaku token paling lama 1 tahun.
3. Simpan sebagai `~/.config/desk/bitbucket.json`, lalu batasi aksesnya:

```json
{
  "email": "email akun Atlassian",
  "token": "API token",
  "workspace": "nama workspace di alamat bitbucket.org",
  "repos": ["repo-satu", "repo-dua"]
}
```

```sh
chmod 600 ~/.config/desk/bitbucket.json
```

`repos` adalah repo yang dicek untuk pull request yang menunggu review kamu. Pull request milik sendiri selalu diambil dari seluruh workspace. File ini dibaca ulang setiap 5 menit, jadi tidak perlu restart. deskd hanya membaca dari Bitbucket, tapi scope `read:pullrequest:bitbucket` juga mengizinkan pemegang token menulis komentar, jadi jaga token ini seperti password.

## Claude

Kartu **Claude** menampilkan pemakaian limit paket (5 jam dan mingguan) dan task dari board project Claude. deskd tidak login ke Claude dan tidak membaca percakapan. Datanya berasal dari dua file di `~/.config/desk` yang ditulis scheduled task di app Claude setiap jam:

| File | Isi |
|---|---|
| `claude-usage.json` | `{"five": {"percentUsed": 7, "resetsAt": "2026-01-01T05:00:00Z"}, "week": {"percentUsed": 6, "resetsAt": "2026-01-05T02:00:00Z"}}` |
| `claude-board.json` | Salinan dokumen `board/state` dari board project |

Scheduled task hanya jalan saat app Claude terbuka. Kalau data lebih tua dari 3 jam, kartu menampilkan ikon peringatan di samping jam update. Task yang selesai hilang dari kartu setelah 7 hari. Isi `claudeProject` di `config.json` supaya task bisa diklik.

## Focus mode saat pomodoro

deskd menjalankan dua shortcut saat sesi fokus mulai dan selesai. Buat di app **Shortcuts**:

- **Desk Focus On** → action *Set Focus* → pilih Focus (misalnya *Work* atau *Do Not Disturb*) → **Turn On** sampai dimatikan.
- **Desk Focus Off** → action *Set Focus* → **Turn Off**.

Atur di **System Settings → Focus** app mana yang dibungkam (misalnya WhatsApp dan Slack).
Notifikasi "Focus selesai / Break selesai" dikirim lewat `osascript`; kalau tidak muncul, izinkan notifikasi untuk **Script Editor** di System Settings → Notifications.

## Today

Task hari ini dan langkah **Next** disimpan di database. Semua diedit langsung dari dashboard (Browsing Mode Plash harus aktif):

- Klik kotak untuk mencentang.
- Klik teks task untuk mengedit. Enter menyimpan, Esc membatalkan, mengosongkan teks lalu Enter menghapus task.
- Tombol × (muncul saat hover) menghapus task, tombol + di judul kartu menambah task.
- Klik teks setelah **Next** untuk mengubah langkah berikutnya.

- Tombol daftar di ujung baris **Next** memindahkan isi Next menjadi task baru, lalu mengosongkan Next. Ini hanya terjadi kalau kamu klik.

Saat hari berganti, task yang sudah dicentang dipindahkan ke arsip task selesai di bawah tanggalnya, jadi riwayatnya tetap ada. Task yang belum selesai dan Next tidak diubah. Ini terjadi otomatis pertama kali dashboard membaca daftar di hari yang baru. Tombol **Notes** membuka catatan cepat, yang tersimpan otomatis. Tombol History membuka panel berisi arsip itu, dikelompokkan per tanggal dengan hari terbaru di atas, 3 hari per halaman. Di panel itu task bisa dicari, difilter dengan rentang tanggal (dari–sampai), diedit (klik teksnya), dan dihapus (tombol ×); status selesainya tidak bisa diubah.

Kalau daftar berubah dari tab lain di antara dua klik, dashboard menolak perubahan yang bentrok dan minta refresh. Ikon dipilih dari kata kunci (fix/bug, review/PR, deploy, test, ...).

## Konfigurasi

`~/.config/desk/config.json` dibuat otomatis saat pertama jalan. Setelah mengubahnya, jalankan `make restart`. Port diatur lewat `SERVER_PORT` di plist launchd (default `7777`), bukan lagi lewat `config.json`.

| Field | Isi |
|---|---|
| `apps` | Daftar launcher: `id`, `name`, `path` (.app), `icon` (nama ikon Lucide), `group`, `muteInFocus` |
| `folders` | Kotak folder di bagian Work |
| `projectsRoot`, `projectsLimit` | Sumber daftar project terbaru |
| `hiddenProjects` | Project yang tidak pernah tampil (default: `aptacomv2`) |
| `editorApp` | Editor untuk membuka project dan riwayat task selesai |
| `focusOnShortcut`, `focusOffShortcut` | Nama shortcut Focus (kosongkan untuk mematikan) |
| `calendarId` | Default `primary` |
| `holidayCalendarId` | Default `id.indonesian#holiday@group.v.calendar.google.com`; kosongkan untuk mematikan hari libur |
| `claudeProject` | Bagian `chan_...` dari alamat project di claude.ai, dipakai untuk membuka task Claude (default kosong) |
| `services` | Port service lokal yang selalu ditampilkan di daftar Services, juga saat mati (default MySQL 3306, PostgreSQL 5432, Redis 6379) |
| `dockerSocket` | Socket Docker Engine; container yang jalan otomatis muncul di daftar Services (default `/var/run/docker.sock`, OrbStack dan Docker Desktop) |

Kalau path app berbeda (misalnya NetBird terpasang dengan nama lain), `make doctor` akan menandainya `MISSING`.

## Bluetooth

Nama dan status perangkat dibaca dari `system_profiler` setiap 30 detik. Keyboard Essential75-2 dan mouse ATLAS-BT tidak melaporkan baterai lewat `system_profiler`, jadi level baterainya dibaca langsung dari perangkat (Battery Service BLE) oleh helper kecil:

- `DeskBluetooth.app` (`tools/btbattery`, Swift) dipasang ke `~/.local/share/desk/` dan dijalankan launchd (`dev.desk.bluetooth`) setiap 5 menit.
- Helper menulis `~/.config/desk/bt-battery.json`; deskd mencocokkan nama perangkat dan mengabaikan data yang lebih tua dari 15 menit.
- Saat pertama jalan, macOS meminta izin Bluetooth untuk **Desk Bluetooth** → **Allow**. Izin ini perlu diulang kalau source helper berubah (build ulang = signature baru).
- Persentase merah di bawah 20%. Cek status dengan `make doctor`, log di `~/Library/Logs/desk-bt.log`.

## Koneksi

Kartu di pojok kanan bawah menunjukkan Mac tersambung lewat **Ethernet** atau **Wi-Fi**, IP lokalnya, dan apakah internet bisa dijangkau. Data diambil dari `route`, `networksetup`, dan `ifconfig` setiap 10 detik. Kalau VPN (misalnya NetBird) memegang default route, yang ditampilkan tetap koneksi fisiknya (Ethernet didahulukan). Cek internet dilakukan dengan membuka koneksi TCP singkat ke `1.1.1.1:443` atau `8.8.8.8:443` tanpa mengirim data.

| Status | Arti |
|---|---|
| Lampu hijau, "Online" | Tersambung dan internet jalan |
| Lampu merah, "Tanpa internet" | Tersambung ke jaringan lokal, tapi internet tidak terjangkau |
| Lampu merah, "Offline" | Tidak ada Ethernet atau Wi-Fi yang aktif |

Baris **Services** di kartu yang sama merangkum berapa service lokal yang jalan. Klik untuk melihat daftarnya dan menyalin alamatnya.

## Keamanan

- Hanya listen di `127.0.0.1`. Header `Host` dicek untuk mencegah DNS rebinding.
- Database `~/.config/desk/desk.sqlite` (chmod 600) berisi token Google; jangan dibagikan.
- `~/.config/desk/bitbucket.json` berisi token Bitbucket; harus chmod 600 (`make doctor` mengeceknya) dan tidak pernah dikirim ke halaman.
- `claude-usage.json` dan `claude-board.json` berisi judul task Claude; keduanya hanya ada di `~/.config/desk`, bukan di repo.
- Semua `/api/*` butuh token acak (`~/.config/desk/token`, chmod 600) yang hanya bisa dibaca oleh halaman dari deskd sendiri.
- POST ditolak kalau `Origin`/`Sec-Fetch-Site` bukan dari deskd.
- Launcher hanya membuka app/folder yang ada di config dan project yang benar-benar ada di `projectsRoot`, plus pull request dan task yang sedang tampil di kartu (tidak menerima path bebas).
- CSP ketat: tanpa inline script/style, tanpa resource eksternal.

## Development

```sh
make test
make dev          # http://127.0.0.1:7778, config dan database di storage/desk-dev
```

`make dev` memakai `DESK_HOME=storage/desk-dev`, port 7778, dan database sendiri, jadi tidak mengganggu instalasi utama. `LOG_LEVEL=debug make dev` menampilkan log detail. Perintah lain: `go run . route:list`, `go run . list`.

Font: Archivo (SIL OFL, `public/assets/fonts/OFL.txt`). Ikon: Lucide (ISC).
