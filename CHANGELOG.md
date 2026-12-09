# Changelog

Semua perubahan penting di crest-trakteer dicatat di sini. Format mengikuti
[Keep a Changelog](https://keepachangelog.com/id/1.1.0/), versi mengikuti
[Semantic Versioning](https://semver.org/lang/id/).

## [0.2.1] - 2026-12-09

### Ditambahkan
- Watcher kini juga membuka WebSocket overlay Trakteer
  (`wss://ws.trakteer.id/ws?token=...&widget=alert-control`) di
  samping Pusher, supaya tombol Replay di halaman Controls memicu
  notifikasi Crest juga. Replay dikenali dari pesan `queue:play`
  (prefix `alert-queue:` maupun `media-share-queue:`) untuk item
  yang `queued_at`-nya sudah lebih dari 10 menit dan tanpa pesan
  `queued` untuk item itu dalam 10 menit terakhir; item WS tidak
  membawa `is_replay`, jadi flag itu tidak dipakai. Kartu replay
  memakai format tip yang sama dengan judul "Replay traktiran",
  tanpa agregat burst. Dedup lintas jalur 60 detik mencegah kartu
  ganda bila replay yang sama datang lewat Pusher
  (`new-tip-replay`) dan WebSocket overlay; dedup tip_id 10 menit
  dikecualikan untuk replay. Token diambil dari config yang sudah
  ada (sama seperti perintah `--control`); tanpa token, watcher
  tetap jalan dengan Pusher saja.
- Tombol Replay di tab Latest Gift plugin, hanya pada item tip
  (`type: support`, `templateKey` donation/supportNominal, id
  `alert-queue-<id antrean>`). Saat diklik, plugin mencari
  `widget_type` item lewat daftar `played` di `GET alert-queue`
  (Alert Box vs Media Share), lalu memanggil `POST
  /api/overlay/alert-queue/items/{id}/action` dengan body
  `{stream_key, widget_type, action: "replay"}` lewat `crest.fetch`,
  dan menampilkan status ("Replay terkirim." / "Replay gagal ...").
  Item non-tip tidak mendapat tombol.
- Tab Music Box di plugin Trakteer Controls, dengan tombol Putar,
  Jeda, Tahan, Lanjut, Sebelumnya, Berikutnya, dan Bersihkan yang
  memanggil `GET /api/overlay/musicbox-queue/control/{action}?token=...`,
  pola yang sama seperti tab Alert Box dan Media Share. Endpoint
  Music Box kini diketahui dan terverifikasi merespons (sebelumnya
  tidak ada di modal Stream Deck Trakteer).

### Diperbaiki
- Tab Latest Gift kini benar-benar mengikuti settingan widget
  Activity Trakteer. Respons `GET widget-settings` menaruh semua
  flag di bawah `standalone`, tapi plugin membacanya dari level
  atas, sehingga semua settingan diam-diam tidak diterapkan dan
  baris status tetap bilang "Settingan widget dipakai.". Akibatnya
  item leaderboard tetap muncul padahal template
  `leaderboardRank` sudah dimatikan di dashboard. Sekarang plugin
  mengurai `body.standalone` dulu (fallback `settings`/`data`/body),
  sehingga item leaderboard dan durasi yang templatenya mati
  tersembunyi, jumlah item mengikuti `visibleItemCount`, dan jam
  mengikuti format 12/24 jam dari settingan.
- Replay dari halaman tip (jalur Pusher `new-tip-replay`) yang
  diklik kurang dari 10 menit setelah tip aslinya kini tetap
  diberitahu: sebelumnya dedup tip_id 10 menit membuangnya
  diam-diam, padahal desain rc.1 mengecualikan replay dari dedup
  itu (pengecualian tersebut baru diterapkan di jalur WebSocket).
  Dobelnya tetap dicegah sidik jari lintas jalur 60 detik.
- Koneksi WebSocket (overlay dan Pusher) kini memakai batas baca
  1 MB per pesan, supaya frame raksasa tidak membuat watcher
  menghabiskan memori tanpa batas.
- Goroutine penutup koneksi kini berhenti saat sesi berakhir,
  supaya tidak menumpuk tiap reconnect.
- Tombol Replay di Latest Gift tidak lagi bisa mengirim replay
  kedua bila daftar di-render ulang saat request pertama masih
  jalan.

### Keamanan
- Dependensi `github.com/gorilla/websocket` naik dari v1.5.3 ke
  v1.5.4-0.20240701034025-d67f41855da4 (GO-2026-6278: mask key
  WebSocket memakai PRNG yang lemah secara kriptografi).

## [0.2.0] - 2026-12-07

### Ditambahkan
- GUI kini juga menulis ulang folder plugin Crest saat dijalankan,
  sama seperti CLI. Kode export plugin (beserta file plugin yang
  ter-embed) pindah dari package utama CLI ke `internal/core`,
  sehingga kedua exe memakai fungsi yang sama
  (`core.ExportPlugin`). Update plugin tidak lagi mengharuskan
  membuka CLI: cukup buka GUI atau CLI, mana pun yang terakhir
  dijalankan menentukan isi folder plugin.
- Tab Latest Gift kini mengikuti settingan widget Activity Trakteer
  (endpoint `widget-settings`, token yang sama): tipe yang tampil
  mengikuti saklar showSupport/showLeaderboard/showSoundboard/
  showDuration/showVote dan aktif tidaknya tiap template, teks aksi
  memakai template dari settingan, format dukungan mengikuti
  displayFormat (unit/nominal), jumlah item mengikuti
  visibleItemCount, pesan mengikuti activityShowSupportMessage, jam
  mengikuti activityShowTime dan format 12/24 jam, urutan mengikuti
  newestPlacement. Kalau settingan gagal ditarik, daftar tampil
  seperti biasa. Baris status Latest Gift kini memberitahu apakah
  settingan widget berhasil dipakai atau tidak.
- Footer GUI: "Made with ❤ by inifikry" dengan efek roll text
  Animata pada nama (bukan hyperlink), dan tombol X ke
  x.com/inifikry dengan efek hover interaction (logo X muncul
  melenting di atas label saat hover).
- Tab Latest Gift menampilkan jam terakhir diperbarui
  ("Terakhir diperbarui HH:MM:SS") di samping tombol Muat ulang,
  supaya terlihat kapan riwayat terakhir berhasil ditarik. Jam
  hanya berubah saat tarik data berhasil.
- Tab Latest Gift di plugin Trakteer Controls (menggantikan tab
  Soundboard): menampilkan riwayat hadiah terbaru dari Trakteer
  (tip, Music Box, Mediashare, dan tipe lain) lewat endpoint
  `activity-items` Stream Overlay 2.0, memakai token kontrol yang
  sama, diperbarui tiap 15 detik selagi tab terbuka.
- Saklar Mode debug di GUI (kartu Watcher): menyalakan pencatatan
  `debug.log` tanpa restart, dan pilihannya tersimpan di config
  sehingga berlaku juga untuk CLI. `debug.log` kini mencatat hasil
  tiap pemanggilan `crest-notify` (terkirim atau gagal beserta
  pesannya), supaya kegagalan pengiriman seperti exit 3 bisa
  dilacak tanpa menebak.
- Indikator status field di samping label Channel ID dan Token
  Kontrol di GUI: abu bila belum diisi, merah bila format tidak
  valid, hijau bila valid. Indikator menilai nilai yang tersimpan,
  dan ikut berubah saat mengetik (kosong berarti biarkan yang
  tersimpan).
- Aplikasi GUI native (Wails) untuk Windows: jendela
  pengaturan dengan field Channel ID dan Token Kontrol (password,
  nilainya tidak pernah ditampilkan kembali; kosong saat Simpan
  berarti biarkan yang tersimpan), tombol Mulai/Berhenti watcher,
  status koneksi, log ramah, tombol Tes Notifikasi, dan tombol
  kontrol overlay (Putar, Jeda, Berikutnya, Sebelumnya) untuk
  widget Alert Box, Media Share, dan Soundboard. GUI memakai
  `config.json` yang sama dengan CLI, jadi pengaturan yang disimpan
  di satu aplikasi berlaku di keduanya.
- Refactor: logika inti (config, watcher WebSocket, notify, kontrol,
  format) pindah ke `internal/core`, dipakai bersama oleh CLI dan
  GUI. CLI tetap berfungsi sama seperti sebelumnya.
- CI: exe GUI ikut dibangun di runner Windows (`windows-latest`,
  Wails v2.17.1) dan diunggah sebagai aset kedua di setiap rilis,
  termasuk pre-release.

### Diperbaiki
- Jendela cmd tidak lagi berkedip saat GUI memanggil crest-notify
  (proses anak disembunyikan di Windows).
- Titik indikator Channel ID dan Token Kontrol kini tampil untuk
  semua warna (abu/merah/hijau). Sebelumnya nama class warnanya
  salah ("dot valid" bukan "dot green") sehingga titik transparan
  dan teks Valid tetap putih.
- Label indikator kini rata tengah vertikal: titik, teks label, dan
  tag Valid/Invalid dibungkus flex (`.field-label`) supaya tidak
  miring seperti sebelumnya.
- Versi plugin di manifest tetap 0.2.0 polos. Crest 1.2.2 menolak
  versi dengan suffix rc di manifest ("Invalid version (expected
  1.2.3)"), jadi versi lengkap ditampilkan di dalam UI plugin
  (baris bawah "Trakteer Controls v0.2.0").
- Latest Gift kini menampilkan item terbaru di atas. Respons
  activity-items ternyata urut kronologis (terlama dulu, terbaru
  terakhir), seperti yang dipakai widget Trakteer: plugin mengambil
  N item terbaru dari belakang lalu membaliknya bila item terbaru
  harus di atas (newestPlacement "top"). Sebelumnya plugin
  menampilkan urutan mentah dan memotong N item pertama, sehingga
  item lama yang muncul di atas dan item terbaru bisa terpotong.
- Tab Latest Gift kini membaca bentuk feed item activity-items
  yang benar: nama, dukungan, dan pesan ada di dalam `payload`,
  waktu ada di `at`, dan teks aksi mengikuti `templateKey`.
  Sebelumnya plugin membaca field atas item antrean mentah yang
  tidak ada di respons ini, sehingga semua item tampil sebagai
  "Seseorang" tanpa jumlah, nominal, pesan, atau jam.

### Diubah
- Nama file exe di rilis kini memuat versi, mis.
  `crest-trakteer-gui-v0.2.0-rc.2.exe` dan
  `crest-trakteer-v0.2.0-rc.2.exe`, supaya file dari versi berbeda
  tidak tertukar di Downloads.
- Versi yang ditampilkan GUI dan CLI kini lengkap dengan kode
  kandidat, mis. v0.2.0-rc.4, bukan hanya v0.2.0.
- Pesan dukungan kini tampil di baris yang sama dengan ringkasan
  tip (`Budi • 3 Kopi • Rp30.000: "pesannya"`), bukan di baris
  kedua. Popup live Crest ternyata tidak menampilkan baris kedua
  body, jadi pesan tidak pernah terlihat meski kartunya terkirim.
- Tab Soundboard dihapus dari plugin Trakteer Controls (diganti
  Latest Gift); kontrol Soundboard tetap bisa dipakai lewat CLI
  (`--control --widget soundboard`).
- Tombol "Mulai" memakai efek shining button Animata (bilah kilau
  menyapu tombol saat hover).
- Tombol Simpan, Kirim Notifikasi Tes, dan keempat tombol Kontrol
  Overlay (Putar, Jeda, Berikutnya, Sebelumnya) memakai efek swipe
  button Animata (lapis kedua naik dari bawah saat hover).
- Lencana status watcher di kanan atas diubah tampilannya supaya
  jelas sebagai label, bukan tombol (titik warna + teks, tanpa
  latar pil).
- Data WebView2 GUI kini disimpan di satu folder tetap
  `%APPDATA%\crest-trakteer\webview2` (sama dengan folder config
  CLI). Sebelumnya Wails membuat satu folder per nama exe di
  %APPDATA%, sehingga tiap rc menumpuk folder baru
  (`crest-trakteer-gui-v0.2.0-rc.N.exe`). Folder lama bisa dihapus
  manual setelah GUI ditutup.
- Kartu notifikasi tes di GUI dan CLI kini memakai format kartu tip
  asli, termasuk contoh pesan dukungan di baris kedua. Pesan
  dukungan pada tip asli memang sudah tampil di baris kedua kartu
  sejak awal (maks 120 karakter); kartu tes sebelumnya memakai teks
  hardcoded tanpa pesan.

### Diketahui
- Auto-start belum ada di GUI; tetap lewat shortcut di
  `shell:startup` seperti CLI.
- Folder plugin Crest ditulis ulang oleh exe GUI maupun CLI saat
  dijalankan (isi folder mengikuti versi exe yang terakhir
  dijalankan); update plugin tetap dengan install ulang dari folder
  yang sama lewat Settings -> Plugins -> Folder.
- GUI butuh WebView2 di Windows (sudah ada di Windows 10/11 modern).

## [0.1.7] - 2026-12-07

### Ditambahkan
- Plugin Crest "Trakteer Controls": tombol kontrol overlay di dalam
  notch Crest (tab Alert Box, Media Share, Soundboard; tombol Putar,
  Jeda, Tahan, Lanjut, Sebelumnya, Berikutnya, Bersihkan, Sensor Teks,
  Sensor Media, dan Sembunyikan untuk Soundboard). Tombol memanggil
  endpoint HTTPS Trakteer yang sama seperti `--control`, lewat
  `crest.fetch` ke `ws.trakteer.id`.
- Exe menulis folder plugin (`plugin/` di samping `config.json`) dari
  file yang ter-embed, setiap kali dijalankan, supaya folder yang
  di-import di Crest tidak ketinggalan versi. Flag `--export-plugin
  <dir>` menulis folder plugin ke direktori pilihan lalu keluar.
- Token kontrol di plugin disimpan terpisah di `crest.storage` milik
  plugin (diisi sekali di dalam halaman plugin); exe tidak bisa
  membaca config plugin dan sebaliknya.

### Diketahui
- Plugin hanya hidup saat tool-nya dibuka di notch; saat notch
  tertutup, plugin berhenti (notifikasi dari exe tetap jalan).
- Update plugin: install ulang dari folder yang sama lewat Settings
  -> Plugins -> Folder; file diganti, data plugin (termasuk token)
  tetap tersimpan.

## [0.1.6] - 2026-12-07

### Ditambahkan
- Perintah kontrol overlay Trakteer: `crest-trakteer.exe --control
  <aksi>` mengirim satu perintah ke Trakteer lalu keluar, tanpa
  menjalankan watcher. Aksi untuk Alert Box dan Media Share: play,
  pause, hold, resume, prev, next, clear, censor-text, censor-media;
  Soundboard: play, pause, clear, toggle-hide. Pilih widget dengan
  `--widget alert|media-share|soundboard` (default alert).
- Token kontrol disimpan di `config.json` (0600, tidak pernah ditulis
  ke log). Diisi sekali lewat prompt saat pertama pakai `--control`,
  atau langsung dengan `--control-key <token>`.
- Mekanisme kontrol terverifikasi: tombol Controls Trakteer hanya
  mengirim HTTPS GET ke `ws.trakteer.id`, dan server yang meneruskannya
  ke widget OBS. Endpoint dites dengan token dummy: HTTP 401
  `invalid_stream_key`, yang membuktikan path-nya benar.

### Diketahui
- Music Box belum bisa dikontrol lewat sini: Trakteer tidak
  mengekspos endpoint Music Box di modal Stream Deck-nya. Begitu juga
  Seek +-5 detik, Volume, dan Mute All.

## [0.1.5] - 2026-12-07

### Diperbaiki
- File `config.json` dan `latest-tip.json` kini ditulis secara atomik
  (file sementara lalu rename), supaya OBS tidak pernah membaca file
  setengah tertulis.
- Tip yang sama tidak lagi dikirim dua kali ke Crest: dedup berdasarkan
  `tip_id` selama 10 menit.
- `crest-notify.exe` kini dicari di lokasi resmi Crest dulu, baru PATH.

### Diubah
- Channel ID hasil decode divalidasi: maksimal 128 karakter dan hanya
  boleh berisi huruf, angka, `-`, `_`, `.`.
- Backoff reconnect ditambah jitter kecil, cap 30 detik; setelah 5 kali
  putus cepat berturut-turut, exe memberi petunjuk cek koneksi.
- `debug.log` dirotasi bila sudah lebih dari 5 MB.
- CI: `go test -race`, timeout 10 menit, dan release gagal bila versi
  di `main.go` tidak cocok dengan tag.

## [0.1.4] - 2026-12-07

### Diperbaiki
- Parser kini membaca payload asli Trakteer (terverifikasi dari
  `debug.log`): quantity dan price berupa string (`"1"`, `"0.9"`,
  `"Rp 2.000"`, `"Rp 1.700"`), bukan angka. Sebelumnya tip replay gagal
  dibaca dan dilewati.
- Tipe `new-tip-replay` (tombol Replay di halaman Trakteer) kini
  ditampilkan sebagai tip asli, bukan dilewati.
- Media dengan bentuk tak dikenal (misalnya `music_box`) diabaikan,
  bukan membuat tip gagal dibaca.

### Ditambahkan
- Flag `--debug-log`: mencatat semua frame Pusher mentah ke `debug.log`
  di folder config, Channel ID disensor jadi `***`.

### Diubah
- Ping keepalive dipercepat dari 30 detik ke 15 detik (setengah dari
  `activity_timeout` 30 yang dikirim server).

## [0.1.2] - 2026-12-07

### Diperbaiki
- Koneksi WebSocket tidak lagi putus tiap 60 detik: pong ke server dikirim
  dengan format yang benar, dan exe mengirim ping sendiri tiap 30 detik
  (keepalive Pusher).
- Reconnect tidak lagi menunggu makin lama tanpa alasan: backoff direset
  bila koneksi sempat bertahan lebih dari 60 detik, cap backoff 30 detik.

### Diubah
- Log dibuat ramah dan tersensor: tidak lagi menampilkan Channel ID, nama
  channel lengkap, nama supporter, nominal tip, atau path config. Detail
  teknis hanya muncul dengan `--verbose`.

## [0.1.1] - 2026-12-07

### Diperbaiki
- Parser notifikasi Trakteer tahan variasi bentuk payload: data sebagai
  objek, string JSON ganda, `data.data` bertingkat, dan tip langsung di
  objek notifikasi tanpa field `data`. Sebelumnya tip simulasi gagal dibaca
  dengan error `unexpected end of JSON input`.
- Bila payload tetap tidak bisa dibaca, log menyertakan potongan frame
  mentahnya (hanya di `--verbose` sejak v0.1.2).

## [0.1.0] - 2026-12-07

### Ditambahkan
- Watcher lokal Windows: membaca tip Trakteer lewat WebSocket
  (Laravel Echo / Pusher, channel publik) dan meneruskannya ke Crest
  lewat `crest-notify.exe`.
- Setup pertama: tempel Channel ID sekali, tersimpan di
  `%APPDATA%\crest-trakteer\config.json`.
- Agregasi burst: bila lebih dari 3 tip masuk dalam 20 detik, dikirim satu
  kartu agregat yang di-update di tempat (`-r trakteer`) plus penghitung
  persisten di Crest.
- `latest-tip.json` di samping config sebagai sidecar untuk OBS.
- Flag `--channel`, `--config`, `--test-notify`, `--verbose`, `--version`.
- GitHub Actions: build Windows tiap push ke `main`, dan rilis exe tiap
  tag `v*`.
