package main

import (
	"encoding/base64"
	"testing"
)

func TestFormatIDR(t *testing.T) {
	cases := map[int64]string{
		0:       "0",
		5000:    "5.000",
		30000:   "30.000",
		1000000: "1.000.000",
	}
	for in, want := range cases {
		if got := formatIDR(in); got != want {
			t.Errorf("formatIDR(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatTipBody(t *testing.T) {
	tip := Tip{SupporterName: "Budi", Unit: "Kopi", Quantity: 3, Price: 30000}
	if got := formatTipBody(tip); got != "Budi • 3 Kopi • Rp30.000" {
		t.Errorf("formatTipBody = %q", got)
	}
}

func TestDecodeChannelID(t *testing.T) {
	// Channel ID di Trakteer adalah base64 dari nilai aslinya.
	encoded := base64.StdEncoding.EncodeToString([]byte("creator-123"))
	decoded, err := decodeChannelID(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded != "creator-123" {
		t.Errorf("decoded = %q, want creator-123", decoded)
	}
	if _, err := decodeChannelID("!!!bukan-base64!!!"); err == nil {
		t.Error("expected error for invalid base64")
	}
}

func TestParsePusherNotification(t *testing.T) {
	// Frame Pusher untuk tip: event Laravel, data berupa string JSON.
	raw := []byte(`{"event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","channel":"creator-stream.abc","data":"{\"type\":\"new-tip-success\",\"data\":{\"supporter_name\":\"Budi\",\"unit\":\"Kopi\",\"quantity\":3,\"price\":30000,\"supporter_message\":\"halo\"}}"}`)
	tip, err := parsePusherMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	if tip == nil {
		t.Fatal("expected a tip, got nil")
	}
	if tip.SupporterName != "Budi" || tip.Quantity != 3 || tip.Price != 30000 {
		t.Errorf("tip = %+v", tip)
	}
	if tip.IsTest {
		t.Error("expected IsTest=false for new-tip-success")
	}
}

func TestParsePusherPing(t *testing.T) {
	raw := []byte(`{"event":"pusher:ping","data":"{}"}`)
	_, err := parsePusherMessage(raw)
	if err != errPusherPing {
		t.Errorf("expected errPusherPing, got %v", err)
	}
}

func TestParseRealReplayPayloads(t *testing.T) {
	// Dua payload asli dari debug.log fikry, 7 Des 2026 10:28 WIB.
	// Kuncinya: quantity dan price berupa string, tipe new-tip-replay,
	// media kedua berupa objek music_box yang harus diabaikan.
	frames := []struct {
		raw      string
		quantity float64
		price    int64
		body     string
	}{
		{
			raw:      `{"channel":"creator-stream.abc","event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","data":"{\"tip_id\":\"eml73oyjxago4d9q\",\"supporter_name\":\"inifikry\",\"unit\":\"Bunga lily\",\"quantity\":\"1\",\"supporter_message\":\"[ Replay ] hai\",\"supporter_avatar\":\"https://example.invalid/a.png\",\"unit_icon\":\"https://example.invalid/u.png\",\"price\":\"Rp 2.000\",\"media\":null,\"id\":\"12c54dee-13b4-4b2f-9e95-dcac61c4ef63\",\"type\":\"new-tip-replay\"}"}`,
			quantity: 1,
			price:    2000,
			body:     "inifikry • 1 Bunga lily • Rp2.000\n[ Replay ] hai",
		},
		{
			raw:      `{"channel":"creator-stream.abc","event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","data":"{\"tip_id\":\"zdex5mexoa9j3kmg\",\"supporter_name\":\"inifikry\",\"unit\":\"Bunga lily\",\"quantity\":\"0.9\",\"supporter_message\":\"[ Replay ] \",\"supporter_avatar\":\"https://example.invalid/a.png\",\"unit_icon\":\"https://example.invalid/u.png\",\"price\":\"Rp 1.700\",\"media\":{\"on_livetip\":\"true\",\"music_box\":{\"video_id\":\"OjoLYGcbJcI\",\"title\":\"Monitoring\",\"artist\":\"DECO*27\"}},\"id\":\"c73da290-d0b8-48c5-a2c2-723ebff8f751\",\"type\":\"new-tip-replay\"}"}`,
			quantity: 0.9,
			price:    1700,
			body:     "inifikry • 0.9 Bunga lily • Rp1.700\n[ Replay ]",
		},
	}
	for i, f := range frames {
		tip, err := parsePusherMessage([]byte(f.raw))
		if err != nil {
			t.Fatalf("frame %d: unexpected error: %v", i, err)
		}
		if tip == nil {
			t.Fatalf("frame %d: expected a tip, got nil", i)
		}
		if tip.Quantity != f.quantity || tip.Price != f.price {
			t.Errorf("frame %d: quantity=%v price=%d, want %v/%d", i, tip.Quantity, tip.Price, f.quantity, f.price)
		}
		if tip.IsTest {
			t.Errorf("frame %d: replay should not be marked as test", i)
		}
		if got := formatTipBody(*tip); got != f.body {
			t.Errorf("frame %d: body = %q, want %q", i, got, f.body)
		}
	}
}

func TestParsePusherNotificationVariants(t *testing.T) {
	// Varian yang menyebabkan bug v0.1.0: notifikasi tanpa field data,
	// dan data yang dibungkus string dua kali / bertingkat.
	variants := []string{
		// Tanpa field data, tip langsung di objek notifikasi.
		`{"event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","channel":"creator-stream-test.abc","data":"{\"type\":\"new-tip-simulation\",\"supporter_name\":\"Budi\",\"unit\":\"Kopi\",\"quantity\":1,\"price\":5000}"}`,
		// Data sebagai string JSON di dalam data string.
		`{"event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","channel":"creator-stream.abc","data":"{\"type\":\"new-tip-success\",\"data\":\"{\\\"supporter_name\\\":\\\"Budi\\\",\\\"unit\\\":\\\"Kopi\\\",\\\"quantity\\\":2,\\\"price\\\":10000}\"}"}`,
		// Data bertingkat data.data.
		`{"event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","channel":"creator-stream.abc","data":"{\"type\":\"new-tip-success\",\"data\":{\"data\":{\"supporter_name\":\"Budi\",\"unit\":\"Kopi\",\"quantity\":1,\"price\":5000}}}"}`,
		// Data sebagai objek langsung, bukan string.
		`{"event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","channel":"creator-stream.abc","data":{"type":"new-tip-success","data":{"supporter_name":"Budi","unit":"Kopi","quantity":1,"price":5000}}}`,
	}
	for i, raw := range variants {
		tip, err := parsePusherMessage([]byte(raw))
		if err != nil {
			t.Errorf("varian %d: unexpected error: %v", i, err)
			continue
		}
		if tip == nil {
			t.Errorf("varian %d: expected a tip, got nil", i)
			continue
		}
		if tip.SupporterName != "Budi" || tip.Price == 0 {
			t.Errorf("varian %d: tip = %+v", i, tip)
		}
	}
}
