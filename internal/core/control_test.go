package core

import (
	"strings"
	"testing"
)

func TestBuildControlURL(t *testing.T) {
	// Token dummy: bentuknya mirip token asli (awalan trv2-), tapi
	// bukan token siapa pun.
	token := "trv2-test-dummy-token"

	// Alert Box: play tanpa widget_type.
	u, err := BuildControlURL("alert", "play", token)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u, "https://ws.trakteer.id/api/overlay/alert-queue/control/play?") {
		t.Errorf("alert play URL = %q", u)
	}
	if !strings.Contains(u, "token=trv2-test-dummy-token") {
		t.Errorf("token hilang dari URL: %q", u)
	}

	// Media Share: pause dengan widget_type=media-share.
	u, err = BuildControlURL("media-share", "pause", token)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(u, "/alert-queue/control/pause?") || !strings.Contains(u, "widget_type=media-share") {
		t.Errorf("media-share pause URL = %q", u)
	}

	// Soundboard: toggle-hide memakai path yang berbeda.
	u, err = BuildControlURL("soundboard", "toggle-hide", token)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u, "https://ws.trakteer.id/api/overlay/soundboard/control/toggle_hide?") {
		t.Errorf("soundboard toggle-hide URL = %q", u)
	}

	// Token dengan karakter khusus harus di-escape, bukan merusak URL.
	u, err = BuildControlURL("alert", "next", "trv2-a+b/c=d")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(u, "trv2-a+b/c=d") || !strings.Contains(u, "token=trv2-a%2Bb%2Fc%3Dd") {
		t.Errorf("token tidak di-escape dengan benar: %q", u)
	}
}

func TestBuildControlURLInvalid(t *testing.T) {
	token := "trv2-test-dummy-token"
	cases := []struct{ widget, action, token string }{
		{"alert", "seek", token},                    // aksi tidak ada
		{"alert", "play", ""},                       // token kosong
		{"music-box", "play", token},                // widget tidak ada (Music Box belum punya endpoint)
		{"tidak-ada", "play", token},                // widget tidak dikenal
		{"soundboard", "next", token},               // next tidak ada untuk soundboard
		{"alert", "play", strings.Repeat("x", 600)}, // token terlalu panjang
	}
	for _, c := range cases {
		if _, err := BuildControlURL(c.widget, c.action, c.token); err == nil {
			t.Errorf("BuildControlURL(%q, %q, ...) seharusnya gagal", c.widget, c.action)
		}
	}
}
