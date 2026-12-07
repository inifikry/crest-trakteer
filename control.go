package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Kontrol overlay Trakteer (Stream Overlay 2.0).
//
// Tombol di halaman Controls Trakteer bukan terhubung langsung ke OBS:
// tiap tombol mengirim HTTPS ke server Trakteer, dan server yang
// meneruskan perintahnya ke widget yang terpasang di OBS. Bentuk yang
// dipakai di sini adalah yang didokumentasikan Trakteer di modal
// "Integrasi ke Stream Deck" tiap widget: plain GET, tanpa body dan
// tanpa header auth, token di query string. Ada juga API lama berbentuk
// POST /api/controls/{action} dengan body {"token_id": ...}, tapi
// bentuk GET inilah yang cocok dengan halaman Controls Overlay 2.0
// yang dipakai sekarang.
//
// Token di sini adalah token dari URL halaman Controls
// (overlay.trakteer.id/control?token=...), yang diawali "trv2-".
// Token ini SAMA sensitifnya dengan password: siapa pun yang
// memilikinya bisa mengontrol stream. Token tidak pernah ditulis ke
// log, dan hanya disimpan di config.json lokal (0600).
//
// Batasan yang diketahui dari dokumentasi Trakteer:
//   - Music Box tidak punya endpoint di modal Stream Deck, jadi
//     kontrol Music Box (play/pause/next/mute) belum bisa lewat sini.
//   - Seek +-5 detik, Volume, dan Mute All juga tidak ada URL-nya
//     di modal itu.

const controlBaseURL = "https://ws.trakteer.id/api/overlay"

// controlActions adalah aksi yang didokumentasikan untuk tiap widget.
// Nama aksi sama dengan yang tampil di modal Stream Deck Trakteer.
var controlActions = map[string]map[string]bool{
	"alert": {
		"play": true, "pause": true, "hold": true, "resume": true,
		"prev": true, "next": true, "clear": true,
		"censor-text": true, "censor-media": true,
	},
	"media-share": {
		"play": true, "pause": true, "hold": true, "resume": true,
		"prev": true, "next": true, "clear": true,
		"censor-text": true, "censor-media": true,
	},
	"soundboard": {
		"play": true, "pause": true, "clear": true, "toggle-hide": true,
	},
}

// buildControlURL merangkai URL perintah kontrol. Token di-escape,
// supaya karakter khusus di token tidak merusak query string.
func buildControlURL(widget, action, token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", errors.New("token kontrol kosong")
	}
	if len(token) > 512 {
		return "", errors.New("token kontrol terlalu panjang")
	}
	actions, ok := controlActions[widget]
	if !ok {
		return "", fmt.Errorf("widget tidak dikenal: %q (pilih: alert, media-share, soundboard)", widget)
	}
	if !actions[action] {
		allowed := make([]string, 0, len(actions))
		for a := range actions {
			allowed = append(allowed, a)
		}
		return "", fmt.Errorf("aksi %q tidak dikenal untuk widget %q (pilih salah satu: %s)", action, widget, strings.Join(allowed, ", "))
	}

	var path string
	query := url.Values{}
	query.Set("token", token)
	switch widget {
	case "alert":
		path = "/alert-queue/control/" + action
	case "media-share":
		path = "/alert-queue/control/" + action
		query.Set("widget_type", "media-share")
	case "soundboard":
		if action == "toggle-hide" {
			// Satu-satunya aksi soundboard yang jalurnya berbeda.
			path = "/soundboard/control/toggle_hide"
		} else {
			path = "/soundboard-queue/control/" + action
		}
	}
	return controlBaseURL + path + "?" + query.Encode(), nil
}

// sendControl mengirim satu perintah kontrol ke Trakteer dan
// mengembalikan pesan dari server bila ada. URL tidak pernah ditulis
// ke log karena mengandung token.
func sendControl(ctx context.Context, widget, action, token string) (string, error) {
	endpoint, err := buildControlURL(widget, action, token)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("gagal menghubungi Trakteer: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Trakteer menolak perintah (HTTP %d)", resp.StatusCode)
	}
	var parsed struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Message != "" {
		return parsed.Message, nil
	}
	return "", nil
}
