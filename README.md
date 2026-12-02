# ~/desk

Dashboard desktop bergaya pegboard untuk Plash: kalender bulanan + Google Calendar, pomodoro, launcher app, project terbaru di `~/Work/Codebase`, `today.md`, status Bluetooth, dan koneksi jaringan (Ethernet/Wi-Fi).

Isinya satu daemon kecil, `deskd` (Go, tanpa dependency eksternal), yang jalan di `127.0.0.1:7777` dan menyajikan halaman dashboard-nya sendiri.

```
Plash ──► http://127.0.0.1:7777 ──► deskd
                                    ├─ server     handler HTTP tipis + guard keamanan
                                    ├─ dashboard  merangkai /api/state dari semua service
                                    ├─ pomodoro   timer di server (tetap jalan walau halaman reload)
                                    ├─ calendar   Google Calendar API (OAuth2 + PKCE), cache 5 menit
                                    ├─ apps       launcher (allowlist dari config), deteksi app yang jalan
                                    ├─ projects   scan ~/Work/Codebase, deteksi Android/Go/Tizen/JS
                                    ├─ today      baca/centang today.md
                                    ├─ scratch    catatan cepat (scratchpad.md), anti-bentrok
                                    ├─ ssh        shortcut SSH (ssh.json), buka di Terminal
                                    └─ system     Bluetooth, koneksi Ethernet/Wi-Fi, device ADB, port service lokal
```

## Install

Butuh Go 1.22+, Xcode Command Line Tools (untuk `swiftc`), dan Plash.

```sh
cd ~/Work/desk
make install      # test, build, pasang deskd + helper baterai Bluetooth, jalan otomatis saat login (launchd)
make doctor       # cek app, folder, koneksi, Google, Shortcuts
```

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

Browser akan terbuka untuk login. Akses yang diminta adalah lihat dan ubah event (`calendar.events`), tidak termasuk pengaturan atau berbagi kalender. Token disimpan di `~/.config/desk/google-token.json` (chmod 600). deskd langsung memakainya tanpa restart.

### Menambah, mengedit, dan menghapus jadwal

- **Tambah:** klik **+ Event** di atas kalender. Tanggal otomatis terisi dengan tanggal yang sedang dipilih. Isi judul, jam, dan durasi (30m, 1j, 1,5j, 2j, atau Seharian), lalu centang **Google Meet** kalau perlu link Meet.
- **Edit:** klik baris event di daftar. Hanya event yang kamu buat (atau yang tamunya boleh mengubah) yang bisa diklik; undangan dari orang lain tetap diubah di Google Calendar. Untuk event berulang, perubahan hanya berlaku ke tanggal itu saja.
- **Hapus:** buka form edit, klik **Hapus**, lalu klik sekali lagi untuk konfirmasi.
- **Esc** menutup form tanpa menyimpan.

Kalau sebelumnya kamu login dengan izin baca saja, jalankan `make auth` sekali lagi supaya izin tulis aktif. Sebelum itu, tombol **+ Event** akan memberi tahu bahwa izin tulis belum ada.

### Melihat tanggal lain

Di dashboard (Browsing Mode aktif), klik tanggal mana pun untuk melihat acaranya; tombol **Today** kembali ke "Up next". Hari Minggu dan hari libur nasional (termasuk cuti bersama) berwarna merah, diambil dari kalender publik Google "Hari libur di Indonesia". Perayaan yang bukan hari libur (misalnya Malam Tahun Baru) ditandai titik abu-abu.

## Focus mode saat pomodoro

deskd menjalankan dua shortcut saat sesi fokus mulai dan selesai. Buat di app **Shortcuts**:

- **Desk Focus On** → action *Set Focus* → pilih Focus (misalnya *Work* atau *Do Not Disturb*) → **Turn On** sampai dimatikan.
- **Desk Focus Off** → action *Set Focus* → **Turn Off**.

Atur di **System Settings → Focus** app mana yang dibungkam (misalnya WhatsApp dan Slack).
Notifikasi "Focus selesai / Break selesai" dikirim lewat `osascript`; kalau tidak muncul, izinkan notifikasi untuk **Script Editor** di System Settings → Notifications.

## today.md

Lokasi default `~/.config/desk/today.md` (tombol pensil di kartu Today membukanya di VS Code). Format:

```md
- [x] Fix refresh token expiry
- [ ] Review PR #142 aptavisupdater
- [ ] Deploy aptacomv2 ke staging
next: tulis test untuk auth middleware
```

Semua bisa diedit langsung dari dashboard (Browsing Mode Plash harus aktif):

- Klik kotak untuk mencentang.
- Klik teks task untuk mengedit. Enter menyimpan, Esc membatalkan, mengosongkan teks lalu Enter menghapus task.
- Tombol × (muncul saat hover) menghapus task, tombol + di judul kartu menambah task.
- Klik teks setelah **Next** untuk mengubah langkah berikutnya.

- Tombol daftar di ujung baris **Next** memindahkan isi Next menjadi task baru, lalu mengosongkan Next. Ini hanya terjadi kalau kamu klik.

Saat hari berganti, task yang sudah dicentang dipindahkan dari `today.md` ke `~/.config/desk/done.md` di bawah judul tanggalnya (misalnya `## 2026-12-01`), jadi riwayatnya tetap ada. Task yang belum selesai dan baris Next tidak diubah. Ini terjadi otomatis pertama kali dashboard membaca `today.md` di hari yang baru.

Perubahan langsung ditulis ke `today.md`. Kalau file itu sedang diubah di editor pada saat yang sama, dashboard menolak perubahan yang bentrok, jadi isi file tidak tertimpa. Ikon dipilih dari kata kunci (fix/bug, review/PR, deploy, test, ...).

## Konfigurasi

`~/.config/desk/config.json` dibuat otomatis saat pertama jalan. Setelah mengubahnya, jalankan `make restart`.

| Field | Isi |
|---|---|
| `apps` | Daftar launcher: `id`, `name`, `path` (.app), `icon` (nama ikon Lucide), `group`, `muteInFocus` |
| `folders` | Kotak folder di bagian Work |
| `projectsRoot`, `projectsLimit` | Sumber daftar project terbaru |
| `hiddenProjects` | Project yang tidak pernah tampil (default: `aptacomv2`) |
| `todayFile`, `editorApp` | Lokasi today.md dan editor untuk membuka project |
| `doneFile` | Arsip task selesai per tanggal (default `~/.config/desk/done.md`) |
| `focusOnShortcut`, `focusOffShortcut` | Nama shortcut Focus (kosongkan untuk mematikan) |
| `calendarId` | Default `primary` |
| `holidayCalendarId` | Default `id.indonesian#holiday@group.v.calendar.google.com`; kosongkan untuk mematikan hari libur |
| `port` | Default `7777` (ubah juga URL di Plash) |
| `adbPath`, `scrcpyPath` | adb dari Android SDK (sama dengan Android Studio) dan scrcpy untuk tombol Mirror; tombol Logcat membuka Android Studio (Logcat); tombol + untuk `adb connect` (port default 5555). deskd tidak menyalakan adb server sendiri karena macOS memblokir akses jaringan lokal server yang dijalankan launchd; pakai tombol Start (Terminal) atau Android Studio |
| `apkInstallScript` | Script untuk tombol Install APK di tab Android (kosong = tombol disembunyikan); dijalankan di Terminal dari foldernya sendiri |
| `services` | Port service lokal yang selalu ditampilkan di tab Services, juga saat mati (default MySQL 3306, PostgreSQL 5432, Redis 6379) |
| `dockerSocket` | Socket Docker Engine; container yang jalan otomatis muncul di tab Services (default `/var/run/docker.sock`, OrbStack dan Docker Desktop) |
| `scratchFile` | File kartu Notes (default `~/.config/desk/scratchpad.md`) |

Shortcut SSH (tab SSH) disimpan di `~/.config/desk/ssh.json`; tombol Connect membuka Terminal dengan `ssh -p <port> -- <user>@<ip>` dan langsung menyimpannya.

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

## Keamanan

- Hanya listen di `127.0.0.1`. Header `Host` dicek untuk mencegah DNS rebinding.
- Semua `/api/*` butuh token acak (`~/.config/desk/token`, chmod 600) yang hanya bisa dibaca oleh halaman dari deskd sendiri.
- POST ditolak kalau `Origin`/`Sec-Fetch-Site` bukan dari deskd.
- Launcher hanya membuka app/folder yang ada di config dan project yang benar-benar ada di `projectsRoot` (tidak menerima path bebas).
- CSP ketat: tanpa inline script/style, tanpa resource eksternal.

## Development

```sh
make test
DESK_HOME=/tmp/desk-dev DESK_LOG_LEVEL=debug go run ./cmd/deskd
```

`DESK_HOME` memindahkan folder config/state supaya tidak mengganggu instalasi utama. Kalau daemon utama sedang jalan, ganti `port` di `/tmp/desk-dev/config.json` dulu.

Font: Archivo (SIL OFL, `web/assets/fonts/OFL.txt`). Ikon: Lucide (ISC).
