package core

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestFormatIDR(t *testing.T) {
	cases := map[int64]string{
		0:       "0",
		5000:    "5.000",
		30000:   "30.000",
		1000000: "1.000.000",
	}
	for in, want := range cases {
		if got := FormatIDR(in); got != want {
			t.Errorf("FormatIDR(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatTipBody(t *testing.T) {
	tip := Tip{SupporterName: "Budi", Unit: "Kopi", Quantity: 3, Price: 30000}
	if got := FormatTipBody(tip); got != "Budi • 3 Kopi • Rp30.000" {
		t.Errorf("FormatTipBody = %q", got)
	}
	// Pesan dukungan tampil di baris yang sama dengan ringkasan,
	// di dalam tanda kutip (popup live Crest tidak menampilkan
	// baris kedua body).
	tip.SupporterMessage = "Semangat terus, bang!"
	if got := FormatTipBody(tip); got != "Budi • 3 Kopi • Rp30.000: \"Semangat terus, bang!\"" {
		t.Errorf("FormatTipBody dengan pesan = %q", got)
	}
	// Pesan panjang dipotong 120 karakter supaya kartu tetap ringkas.
	tip.SupporterMessage = strings.Repeat("a", 150)
	if got := FormatTipBody(tip); got != "Budi • 3 Kopi • Rp30.000: \""+strings.Repeat("a", 120)+"…\"" {
		t.Errorf("FormatTipBody pesan panjang = %q", got)
	}
}

func TestDecodeChannelID(t *testing.T) {
	// Channel ID di Trakteer adalah base64 dari nilai aslinya.
	encoded := base64.StdEncoding.EncodeToString([]byte("creator-123"))
	decoded, err := DecodeChannelID(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded != "creator-123" {
		t.Errorf("decoded = %q, want creator-123", decoded)
	}
	if _, err := DecodeChannelID("!!!bukan-base64!!!"); err == nil {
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
	// Dua payload asli dari debug.log, 7 Des 2026 10:28 WIB, dengan nama dan ID dianonimkan.
	// Kuncinya: quantity dan price berupa string, tipe new-tip-replay,
	// media kedua berupa objek music_box yang harus diabaikan.
	frames := []struct {
		raw      string
		quantity float64
		price    int64
		body     string
	}{
		{
			raw:      `{"channel":"creator-stream.abc","event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","data":"{\"tip_id\":\"test-tip-001\",\"supporter_name\":\"inifikry\",\"unit\":\"Bunga lily\",\"quantity\":\"1\",\"supporter_message\":\"[ Replay ] hai\",\"supporter_avatar\":\"https://edge-cdn.trakteer.id/images/mix/default-avatar.png\",\"unit_icon\":\"https://trakteer.id/images/v2/unit.png\",\"price\":\"Rp 2.000\",\"media\":null,\"id\":\"11111111-1111-1111-1111-111111111111\",\"type\":\"new-tip-replay\"}"}`,
			quantity: 1,
			price:    2000,
			body:     "inifikry • 1 Bunga lily • Rp2.000: \"[ Replay ] hai\"",
		},
		{
			raw:      `{"channel":"creator-stream.abc","event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","data":"{\"tip_id\":\"test-tip-002\",\"supporter_name\":\"inifikry\",\"unit\":\"Bunga lily\",\"quantity\":\"0.9\",\"supporter_message\":\"[ Replay ] \",\"supporter_avatar\":\"https://edge-cdn.trakteer.id/images/mix/default-avatar.png\",\"unit_icon\":\"https://trakteer.id/images/v2/unit.png\",\"price\":\"Rp 1.700\",\"media\":{\"on_livetip\":\"true\",\"music_box\":{\"video_id\":\"OjoLYGcbJcI\",\"title\":\"Monitoring\",\"artist\":\"DECO*27\"}},\"id\":\"22222222-2222-2222-2222-222222222222\",\"type\":\"new-tip-replay\"}"}`,
			quantity: 0.9,
			price:    1700,
			body:     "inifikry • 0.9 Bunga lily • Rp1.700: \"[ Replay ]\"",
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
		if got := FormatTipBody(*tip); got != f.body {
			t.Errorf("frame %d: body = %q, want %q", i, got, f.body)
		}
	}
}

func TestSeenTipsDedup(t *testing.T) {
	seen := newSeenTips(10 * time.Minute)
	tip := Tip{TipID: "abc123", SupporterName: "Budi"}
	if seen.isDuplicate(tip) {
		t.Error("first tip should not be a duplicate")
	}
	if !seen.isDuplicate(tip) {
		t.Error("same tip_id within retention should be a duplicate")
	}
	other := Tip{TipID: "def456", SupporterName: "Budi"}
	if seen.isDuplicate(other) {
		t.Error("different tip_id should not be a duplicate")
	}
	noID := Tip{SupporterName: "Budi"}
	if seen.isDuplicate(noID) || seen.isDuplicate(noID) {
		t.Error("tips without tip_id should never be deduped")
	}
}

func TestDecodeChannelIDValidation(t *testing.T) {
	valid, err := DecodeChannelID("dGVzdC1kdW1teS0xMjM=")
	if err != nil || valid != "test-dummy-123" {
		t.Errorf("valid ID: got %q, err %v", valid, err)
	}
	// Hasil decode mengandung spasi: ditolak.
	bad := "aGVsbG8gd29ybGQ=" // "hello world"
	if _, err := DecodeChannelID(bad); err == nil {
		t.Error("decoded ID with a space should be rejected")
	}
	// Input terlalu panjang: ditolak sebelum decode.
	if _, err := DecodeChannelID(strings.Repeat("A", 600)); err == nil {
		t.Error("overlong input should be rejected")
	}
	if _, err := DecodeChannelID("bukan-base64!!!"); err == nil {
		t.Error("invalid base64 should be rejected")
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
