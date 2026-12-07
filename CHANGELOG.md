# Changelog

Semua perubahan penting di crest-trakteer dicatat di sini. Format mengikuti
[Keep a Changelog](https://keepachangelog.com/id/1.1.0/), versi mengikuti
[Semantic Versioning](https://semver.org/lang/id/).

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
