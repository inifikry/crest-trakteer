# crest-trakteer

Watcher lokal untuk Windows: membaca tip Trakteer yang masuk lewat
WebSocket, lalu meneruskannya sebagai notifikasi ke
[Crest](https://github.com/andrealo20/crest) lewat `crest-notify.exe`.

Satu file exe, tanpa server, tanpa install. Channel ID cuma disimpan
lokal di PC pemakai.

> Proyek ini tidak terafiliasi dengan Trakteer atau Crest.

## Cara kerja

```
Trakteer (WebSocket, Laravel Echo / Pusher)
  -> crest-trakteer.exe (di PC streamer)
  -> crest-notify.exe
  -> Crest (notch, 6 detik per kartu)
```

- Koneksi: `wss://socket.trakteer.id`, protokol Pusher 7, channel publik
  `creator-stream.<id>` untuk tip asli dan
  `creator-stream-test.<id>` untuk simulasi. Channel ID dari halaman
  Trakteer di-base64-decode dulu sebelum dipakai sebagai nama channel.
- Tiap tip dikirim satu kartu: `Nama • 3 Kopi • Rp30.000`, ditambah
  pesan supporter bila ada.
- Kalau tip datang beruntun (lebih dari 3 dalam 20 detik), kartu
  digabung jadi satu kartu agregat yang di-update di tempat
  (`crest-notify -r trakteer`), supaya tidak menumpuk.
- Tip terakhir juga ditulis ke `latest-tip.json` di sebelah config,
  supaya OBS atau tool lain bisa membacanya tanpa server.
- Kalau koneksi putus, exe mencoba lagi sendiri dengan backoff
  (2 detik, naik sampai 30 detik, plus jitter kecil). Kalau putus
  5 kali cepat berturut-turut, exe memberi petunjuk untuk cek
  koneksi internet.
- Tip yang sama tidak dikirim dua kali: tip dengan `tip_id` yang sama
  dalam 10 menit hanya diberitahu sekali, supaya reconnect atau
  kirim ulang server tidak jadi kartu ganda di Crest.

## Download

Buka halaman **Releases** di repo ini, download
`crest-trakteer-v0.2.0.exe` untuk Windows (amd64). Tidak perlu
install, cukup jalankan. Nama file di rilis selalu memuat versi,
mis. `crest-trakteer-v0.2.0-rc.2.exe` untuk versi uji.

Ada juga versi GUI: `crest-trakteer-gui-v0.2.0.exe`, jendela pengaturan
dengan tombol, tanpa perlu terminal. Lihat bagian
[Aplikasi GUI](#aplikasi-gui-windows) di bawah.

## Aplikasi GUI (Windows)

`crest-trakteer-gui-v0.2.0.exe` adalah aplikasi jendela native (dibangun
dengan Wails v2), untuk yang lebih nyaman mengatur tanpa terminal.
Fungsinya sama dengan CLI, dan memakai `config.json` yang sama, jadi
pengaturan yang disimpan di GUI berlaku juga di CLI, dan sebaliknya.

Cara pakai:

1. Jalankan `crest-trakteer-gui-v0.2.0.exe`.
2. Isi **Channel ID** (dari
   https://trakteer.id/manage/webhook/websocket) dan **Token
   Kontrol** (dari URL halaman Controls, bila mau memakai tombol
   kontrol), lalu tekan **Simpan**. Field selalu mulai kosong:
   nilai yang sudah tersimpan tidak pernah ditampilkan kembali,
   dan nilai kosong saat Simpan berarti biarkan yang tersimpan.
3. Tekan **Mulai**. Status berubah menjadi "Menunggu tip..." dan
   log menampilkan koneksi serta tip yang masuk.
4. Tombol **Kirim Notifikasi Tes** mengirim satu kartu tes ke Crest.
   Tombol **Putar / Jeda / Berikutnya / Sebelumnya** mengontrol
   widget overlay yang dipilih (Alert Box, Media Share, atau
   Soundboard).

Catatan: log di GUI sama ramahnya dengan log CLI, nama supporter
dan nominal tip tidak ditampilkan di sana (hanya penghitung tip).
Auto-start belum ada di GUI; tetap lewat shortcut di
`shell:startup` seperti CLI.

## Cara pakai

1. Di Crest, nyalakan **Settings -> Notices -> Live notices**.
   Tanpa ini, `crest-notify` tidak akan terkirim. Matikan juga
   **Windows Do Not Disturb** saat live, karena DnD membuat notice
   cuma masuk history, tidak pop up.
2. Buka https://trakteer.id/manage/webhook/websocket, salin
   **Channel ID** kamu.
3. Jalankan `crest-trakteer.exe` (double-click). Saat pertama jalan,
   tempel Channel ID di prompt, lalu Enter. Channel ID tersimpan di
   `%APPDATA%\crest-trakteer\config.json` di PC kamu saja.
4. Biarkan exe jalan selama live. Tutup dengan Ctrl+C.

Tes cepat tanpa menunggu tip asli:

```
crest-trakteer.exe --test-notify
```

Ini cuma mengirim satu notice tes ke Crest, tanpa connect ke Trakteer.

Untuk tes end-to-end, pakai tombol simulasi / test di halaman
websocket Trakteer. Exe mendengarkan channel tes juga, jadi simulasi
itu harus muncul sebagai kartu "Tes Traktiran" di Crest.

## Kontrol overlay (pause/resume/skip)

Exe ini juga bisa mengirim perintah kontrol ke widget overlay
Trakteer yang sedang jalan di OBS, misalnya untuk pause atau skip
media livetip. Perintahnya dikirim langsung lewat HTTPS ke Trakteer,
yang meneruskannya ke widget, jadi tidak perlu browser atau Crest.

```
crest-trakteer.exe --control pause
crest-trakteer.exe --control next --widget media-share
crest-trakteer.exe --control play --widget soundboard
```

Aksi yang tersedia: `play`, `pause`, `hold`, `resume`, `prev`,
`next`, `clear`, `censor-text`, `censor-media` untuk widget `alert`
dan `media-share`; Soundboard memakai `play`, `pause`, `clear`,
`toggle-hide`. Widget dipilih dengan `--widget
alert|media-share|soundboard` (default `alert`).

Saat pertama dipakai, exe meminta token kontrol sekali lalu
menyimpannya di `config.json` di samping Channel ID. Token didapat
dari URL halaman Controls Trakteer
(`overlay.trakteer.id/control?token=...`, nilai yang diawali
`trv2-`). Token bisa juga disimpan langsung tanpa mengirim perintah:

```
crest-trakteer.exe --control-key <token>
```

Peringatan: token kontrol sama sensitifnya dengan password. Siapa
pun yang memilikinya bisa mengontrol stream kamu. Jangan dibagikan,
dan bila bocor, segera Renew Control Key di dashboard Trakteer
(token lama langsung tidak valid). Token tidak pernah ditulis ke log
exe ini.

Music Box bisa dikontrol lewat tab Music Box di plugin Crest
(endpoint kontrolnya kini diketahui, lihat bagian Plugin di
bawah). Lewat `--control` di CLI belum bisa; begitu juga Seek,
Volume, dan Mute All. Untuk itu tetap pakai halaman Controls
bawaan Trakteer.

## Plugin Crest: tombol kontrol di notch

Selain perintah di atas, exe ini membawa plugin Crest **Trakteer
Controls**: halaman tombol di dalam notch, dengan tab Alert Box,
Media Share, Music Box, dan Latest Gift. Tombol kontrol memanggil endpoint
yang sama seperti `--control`, lewat `crest.fetch` ke
`ws.trakteer.id`. Tab Latest Gift menampilkan riwayat hadiah
terbaru (tip, Music Box, Mediashare, dan tipe lain) dari endpoint
`activity-items` Stream Overlay 2.0, memakai token kontrol yang
sama sebagai `stream_key`, diperbarui tiap 15 detik selagi tab
terbuka. Item tip di Latest Gift punya tombol Replay yang memutar
ulang tip itu lewat endpoint action antrean. Isi tab mengikuti settingan widget Activity yang diatur
di dashboard Trakteer (endpoint `widget-settings`): tipe yang
tampil, teks template, format unit/nominal, jumlah item, tampil
pesan/jam, dan urutan (item terbaru di atas, kecuali settingan
newestPlacement-nya "bottom"). Kalau settingan gagal ditarik, daftar
tampil seperti biasa dan baris status memberitahunya. Versi plugin
di manifest tetap 0.2.1 (Crest hanya menerima versi X.Y.Z polos);
versi lengkap ditampilkan di dalam UI plugin, di baris bawah.
Folder plugin ditulis ulang oleh GUI maupun CLI saat dijalankan,
jadi update tidak lagi mengharuskan membuka CLI. Tab Soundboard tidak ada lagi di plugin; kontrol
Soundboard tetap bisa dipakai lewat `--control --widget
soundboard`.

Pasang sekali:

1. Jalankan exe (versi baru) sekali, supaya folder plugin ditulis di
   `%APPDATA%\crest-trakteer\plugin\`. Atau pakai
   `crest-trakteer.exe --export-plugin <folder>` untuk menulisnya ke
   folder pilihan.
2. Di Crest: Settings → Plugins → Folder…, pilih folder `plugin`
   itu, tekan Install.
3. Buka tool Trakteer Controls dari toolbar notch, tempel token
   kontrol sekali di halaman plugin. Token tersimpan di penyimpanan
   plugin (terpisah dari `config.json` exe), dan hanya dikirim ke
   `ws.trakteer.id`.

Update plugin: jalankan exe versi baru, lalu install ulang dari
folder yang sama lewat Settings → Plugins → Folder. File diganti,
data plugin (termasuk token) tetap tersimpan, dan Crest menampilkan
versi yang diganti.

Catatan: plugin hanya hidup saat tool-nya dibuka. Saat notch
tertutup, plugin berhenti, tapi notifikasi tip dari exe tetap jalan
seperti biasa.

## Auto-start (opsional)

Supaya exe jalan sendiri tiap Windows nyala:

1. Tekan `Win+R`, ketik `shell:startup`, Enter.
2. Buat shortcut ke `crest-trakteer.exe` di folder itu.

## Opsi command line

```
crest-trakteer.exe --channel <Channel ID>
crest-trakteer.exe --config <path config.json>
crest-trakteer.exe --test-notify
crest-trakteer.exe --verbose
crest-trakteer.exe --debug-log
crest-trakteer.exe --version
```

`--debug-log` mencatat semua frame Pusher mentah ke `debug.log` di
folder config, dengan Channel ID disensor jadi `***`. Pakai ini bila
ada tip yang tidak muncul, lalu kirim `debug.log` saat melapor.
File ini dirotasi bila sudah lebih dari 5 MB.

## Build dari source

Butuh Go 1.25 atau lebih baru.

```
go test ./...
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o crest-trakteer.exe .
```

Rilis resmi dibangun otomatis oleh GitHub Actions tiap ada tag
`v*` (lihat `.github/workflows/release.yml`).

### Build GUI dari source

GUI tinggal di `gui/` (modul Go terpisah, memakai `internal/core`
dari modul utama). Butuh Go 1.26, Wails CLI v2, dan compiler
mingw-w64 untuk target Windows.

```
cd gui
go install github.com/wailsapp/wails/v2/cmd/wails@latest
wails build -platform windows/amd64
```

Hasilnya di `gui/build/bin/crest-trakteer-gui.exe`. Frontend GUI
adalah HTML/CSS/JS biasa tanpa build step npm (file di
`gui/frontend/dist/`), jadi `wails build` tidak menjalankan
`npm install` atau `npm run build`.

## Staging dan production

Repo ini memakai dua jalur yang sederhana:

- **Staging: branch `staging`.** Semua fitur baru masuk ke sini dulu.
  Setiap push ke `staging` menjalankan build dan tes yang sama seperti
  `main`. Versi uji dirilis dengan tag seperti `v0.2.0-rc.1`, dan
  GitHub menandainya sebagai pre-release.
- **Production: branch `main` dan rilis final.** Yang masuk `main`
  hanya yang sudah dites di staging. Rilis final ditandai `v0.2.0`
  (tanpa `-rc`), dan itulah exe yang dipakai sehari-hari.

Aturan tesnya: jangan pernah mengetes dengan config produksi.
Pakai config sementara (`--config` ke folder lain) dan token dummy,
supaya Channel ID dan token asli tidak ketimpa.

## Penandatanganan (SignPath)

Exe rilis ditandatangani dengan sertifikat code signing dari
[SignPath Foundation](https://about.signpath.io/product/open-source),
gratis untuk proyek open source. Penandatanganan jalan di GitHub
Actions, sesudah build dan sebelum rilis dibuat. Kalau secret dan
variabel SignPath belum diisi, langkah penandatanganan dilewati dan
rilis tetap dibuat dengan exe yang belum ditandatangani.

Cara mengaktifkannya (cuma maintainer yang bisa):

1. Daftar di https://about.signpath.io/product/open-source dengan
   repo ini (public, lisensi MIT). Tunggu persetujuan, biasanya
   1-2 hari kerja.
2. Di konsol SignPath setelah disetujui: buat Project
   `crest-trakteer`, buat Signing Policy `release-signing` yang
   memakai sertifikat Foundation, aktifkan Trusted Build System
   GitHub Actions, lalu buat CI User dan salin API token-nya.
   Catat juga Organization ID (GUID) dari dashboard.
3. Di repo ini, **Settings -> Secrets and variables -> Actions**:
   - Secret `SIGNPATH_API_TOKEN`: token CI user dari langkah 2.
   - Variable `SIGNPATH_ORGANIZATION_ID`: Organization ID.
   - Variable `SIGNPATH_PROJECT_SLUG`: `crest-trakteer`
     (ini default di workflow, boleh tidak diisi).
   - Variable `SIGNPATH_SIGNING_POLICY_SLUG`: `release-signing`
     (ini default di workflow, boleh tidak diisi).
4. Rilis berikutnya (tag `v*` baru) akan otomatis ditandatangani.
   Sertifikatnya OV dari SignPath, jadi peringatan SmartScreen
   "Unknown publisher" hilang, tapi SmartScreen tetap bisa memberi
   peringatan di awal sampai reputasi publisher terbentuk dari
   jumlah download.

## Batasan yang perlu diketahui

- `crest-notify` di Crest 1.2.2 (versi Microsoft Store) sudah
  terverifikasi jalan. Plugin Crest (`crest.notify`, limit 3/menit)
  sengaja tidak dipakai di sini, karena limit itu yang jadi
  bottleneck. Jalur `crest-notify` punya batas 200 notice / 10 detik.
- Kartu notice di notch cuma tampil 6 detik, lalu masuk history
  di halaman Notices Crest.
- Pemakaian WebSocket Trakteer dari luar browser ini direplikasi
  dari script publik Trakteer (`trws.min.js` dan `settings.js`),
  bukan dari dokumentasi resmi Trakteer. Kalau Trakteer mengubah
  endpoint atau protokolnya, exe ini perlu di-update.
- Channel ID bukan token webhook HTTP. Webhook HTTP Trakteer adalah
  fitur terpisah dan tidak dibutuhkan di sini.

## Lisensi

MIT, lihat `LICENSE`.
