package core

import (
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// Endpoint dan key ini dibaca dari script publik Trakteer
// https://stream.trakteer.id/utility/settings.js dan
// https://assets.trakteer.id/js/trws.min.js (Laravel Echo di atas Pusher JS
// v5.1.1, protokol 7, self-hosted, tanpa cluster). Key ini adalah public
// client key, bukan rahasia akun: key yang sama ada di halaman web Trakteer
// untuk semua kreator.
const (
	pusherHost = "socket.trakteer.id"
	pusherKey  = "2ae25d102cc6cd41100a"
	pusherURL  = "wss://socket.trakteer.id/app/" + pusherKey + "?protocol=7&client=js&version=5.1.1&flash=false"
)

// Tip adalah isi payload di bawah "data" dari event notifikasi Trakteer.
//
// Bentuk asli di wire (terverifikasi dari debug.log fikry, 7 Des 2026)
// ternyata berbeda dari contoh di halaman web Trakteer:
//   - quantity dan price berupa STRING, bukan angka:
//     quantity "1" atau "0.9", price "Rp 2.000" atau "Rp 1.700".
//   - tipe notifikasi bisa "new-tip-replay" (tombol Replay di halaman
//     Trakteer), bukan hanya new-tip-success / new-tip-simulation.
//   - media bisa berupa objek dengan music_box / livetip, bukan hanya
//     gif/video/voice, dan harus diabaikan bila tidak dikenal.
//
// Karena itu Tip memakai UnmarshalJSON sendiri yang lentur.
type Tip struct {
	SupporterName    string `json:"supporter_name"`
	Unit             string `json:"unit"`
	Quantity         float64
	Price            int64
	SupporterMessage string `json:"supporter_message"`
	SupporterAvatar  string `json:"supporter_avatar"`
	UnitIcon         string `json:"unit_icon"`
	Media            *Media
	IsTest           bool `json:"-"`
	// IsReplay menandai tip ini berasal dari tombol Replay
	// (tipe notifikasi Pusher new-tip-replay, atau pesan play
	// WebSocket overlay yang dikenali sebagai replay). Dipakai
	// dedup lintas jalur supaya replay tidak diberitahu dua kali.
	IsReplay   bool   `json:"-"`
	ReceivedAt string `json:"received_at"`
	TipID      string `json:"tip_id"`
}

func (t *Tip) UnmarshalJSON(b []byte) error {
	var wire struct {
		SupporterName    string          `json:"supporter_name"`
		Unit             string          `json:"unit"`
		Quantity         json.RawMessage `json:"quantity"`
		Price            json.RawMessage `json:"price"`
		SupporterMessage string          `json:"supporter_message"`
		SupporterAvatar  string          `json:"supporter_avatar"`
		UnitIcon         string          `json:"unit_icon"`
		Media            json.RawMessage `json:"media"`
		ReceivedAt       string          `json:"received_at"`
		TipID            string          `json:"tip_id"`
	}
	if err := json.Unmarshal(b, &wire); err != nil {
		return err
	}
	t.SupporterName = wire.SupporterName
	t.Unit = wire.Unit
	t.SupporterMessage = wire.SupporterMessage
	t.SupporterAvatar = wire.SupporterAvatar
	t.UnitIcon = wire.UnitIcon
	t.ReceivedAt = wire.ReceivedAt
	t.TipID = wire.TipID
	if len(wire.Quantity) > 0 {
		q, err := parseFlexibleFloat(wire.Quantity)
		if err != nil {
			return fmt.Errorf("quantity tidak bisa dibaca: %w", err)
		}
		t.Quantity = q
	}
	if len(wire.Price) > 0 {
		p, err := parseFlexiblePrice(wire.Price)
		if err != nil {
			return fmt.Errorf("price tidak bisa dibaca: %w", err)
		}
		t.Price = p
	}
	if len(wire.Media) > 0 && string(wire.Media) != "null" {
		var media Media
		if err := json.Unmarshal(wire.Media, &media); err == nil {
			t.Media = &media
		}
		// Media dengan bentuk tak dikenal diabaikan, bukan error.
	}
	return nil
}

// parseFlexibleFloat membaca angka yang bisa berupa JSON number
// (1, 0.9) atau string ("1", "0.9").
func parseFlexibleFloat(raw json.RawMessage) (float64, error) {
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return 0, err
		}
		return strconv.ParseFloat(strings.TrimSpace(str), 64)
	}
	return strconv.ParseFloat(s, 64)
}

// parseFlexiblePrice membaca harga yang bisa berupa JSON number (5000)
// atau string ("Rp 2.000", "2000", "Rp 1.700"): semua karakter selain
// digit dibuang, lalu dibaca sebagai rupiah.
func parseFlexiblePrice(raw json.RawMessage) (int64, error) {
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return 0, err
		}
		s = str
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if digits == "" {
		return 0, fmt.Errorf("tidak ada digit di %q", s)
	}
	return strconv.ParseInt(digits, 10, 64)
}

type Media struct {
	GIF   string `json:"gif"`
	Video *Video `json:"video"`
	Voice string `json:"voice"`
}

type Video struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Start int    `json:"start"`
}

// decodeDataField mengembalikan isi sebuah field Pusher yang bisa berupa
// objek JSON langsung, atau string yang berisi JSON (Pusher sering
// mengirim data sebagai string JSON, dan Trakteer membungkusnya lagi).
func decodeDataField(raw json.RawMessage) ([]byte, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		return []byte(s), nil
	}
	return raw, nil
}

// parseTipPayload mencoba membaca Tip dari berbagai bentuk payload yang
// pernah terlihat dari Trakteer, karena bentuk pastinya ternyata
// bervariasi antara tip asli dan simulasi:
//  1. {"type": "...", "data": {"supporter_name": ...}}
//  2. {"type": "...", "data": "{\"supporter_name\": ...}"} (string ganda)
//  3. {"type": "...", "data": {"data": {"supporter_name": ...}}}
//  4. {"type": "...", "supporter_name": ...} (tanpa field data sama sekali)
func parseTipPayload(notifBytes []byte) (*Tip, string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(notifBytes, &fields); err != nil {
		return nil, "", fmt.Errorf("notifikasi bukan JSON: %w", err)
	}
	var notifType string
	if rawType, ok := fields["type"]; ok {
		_ = json.Unmarshal(rawType, &notifType)
	}
	var candidates [][]byte
	if rawData, ok := fields["data"]; ok {
		decoded, err := decodeDataField(rawData)
		if err == nil && len(decoded) > 0 {
			candidates = append(candidates, decoded)
			// Unwrap satu lapis lagi bila data masih membungkus data.
			var inner map[string]json.RawMessage
			if json.Unmarshal(decoded, &inner) == nil {
				if rawInner, ok := inner["data"]; ok {
					if decodedInner, err := decodeDataField(rawInner); err == nil && len(decodedInner) > 0 {
						candidates = append(candidates, decodedInner)
					}
				}
			}
		}
	}
	// Fallback terakhir: seluruh objek notifikasi dibaca sebagai Tip.
	candidates = append(candidates, notifBytes)
	for _, candidate := range candidates {
		var tip Tip
		if err := json.Unmarshal(candidate, &tip); err != nil {
			continue
		}
		if tip.SupporterName != "" || tip.Unit != "" || tip.Price != 0 || tip.Quantity != 0 {
			return &tip, notifType, nil
		}
	}
	return nil, notifType, fmt.Errorf("payload tip tidak berisi field tip yang dikenal: %s", truncateForLog(notifBytes, 500))
}

// maskChannel menyensor nama channel: hanya 3 karakter pertama yang
// ditampilkan, sisanya "***". Channel ID adalah pengenal akun kreator,
// jadi tidak boleh tampil utuh di log yang bisa terlihat di layar.
func maskChannel(channel string) string {
	if len(channel) <= 6 {
		return "***"
	}
	return channel[:3] + "***"
}

func truncateForLog(b []byte, max int) string {
	s := strings.TrimSpace(string(b))
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

type pusherMessage struct {
	Event   string          `json:"event"`
	Data    json.RawMessage `json:"data"`
	Channel string          `json:"channel"`
}

// parsePusherMessage mengubah satu frame Pusher menjadi Tip bila itu
// event notifikasi tip. Mengembalikan tip=nil bila frame itu bukan tip
// (misalnya connection_established, ping, atau subscription_succeeded).
func parsePusherMessage(raw []byte) (*Tip, error) {
	var msg pusherMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, fmt.Errorf("frame Pusher bukan JSON: %w", err)
	}
	switch msg.Event {
	case "pusher:ping":
		return nil, errPusherPing
	case "pusher:connection_established", "pusher_internal:subscription_succeeded":
		return nil, nil
	case "pusher:error":
		return nil, fmt.Errorf("pusher error: %s", strings.TrimSpace(string(msg.Data)))
	case `Illuminate\Notifications\Events\BroadcastNotificationCreated`:
		// Data di wire biasanya string JSON yang berisi objek notifikasi,
		// tapi bisa juga objek langsung. decodeDataField menangani keduanya.
		notifBytes, err := decodeDataField(msg.Data)
		if err != nil || len(notifBytes) == 0 {
			return nil, fmt.Errorf("data notifikasi kosong atau bukan JSON: %v", err)
		}
		tip, notifType, err := parseTipPayload(notifBytes)
		if err != nil {
			return nil, fmt.Errorf("payload tip bukan JSON: %w (frame: %s)", err, truncateForLog(raw, 1000))
		}
		tip.IsReplay = notifType == "new-tip-replay"
		switch notifType {
		case "new-tip-success", "new-tip-success-approved", "new-tip-replay":
			// Replay adalah tip lama yang diputar ulang dari halaman
			// Trakteer; tetap tampilkan sebagai tip asli.
			tip.IsTest = false
		case "new-tip-simulation":
			tip.IsTest = true
		default:
			// Tipe tidak dikenal tapi payload tip terbaca: perlakukan
			// sebagai tip asli bila datang dari channel tip, sebagai tes
			// bila dari channel tes. Channel ada di msg.Channel.
			tip.IsTest = strings.Contains(msg.Channel, "-test.")
		}
		tip.ReceivedAt = time.Now().Format(time.RFC3339)
		return tip, nil
	default:
		return nil, nil
	}
}

var errPusherPing = fmt.Errorf("pusher ping")

func subscribe(conn *websocket.Conn, channel string) error {
	msg := map[string]interface{}{
		"event": "pusher:subscribe",
		"data": map[string]string{
			"channel": channel,
		},
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return conn.WriteMessage(websocket.TextMessage, raw)
}

// Verbose mengaktifkan log detail (dipakai CLI dengan --verbose;
// GUI membiarkannya mati supaya log tetap ramah).
var Verbose bool

// logVerbose hanya mencetak bila Verbose menyala. Dipakai untuk log
// teknis yang tidak boleh tampil di log default.
func logVerbose(format string, args ...interface{}) {
	if Verbose {
		log.Printf(format, args...)
	}
}
