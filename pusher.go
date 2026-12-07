package main

import (
	"encoding/json"
	"fmt"
	"log"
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
type Tip struct {
	SupporterName    string `json:"supporter_name"`
	Unit             string `json:"unit"`
	Quantity         int    `json:"quantity"`
	Price            int64  `json:"price"`
	SupporterMessage string `json:"supporter_message"`
	SupporterAvatar  string `json:"supporter_avatar"`
	UnitIcon         string `json:"unit_icon"`
	Media            *Media `json:"media"`
	IsTest           bool   `json:"-"`
	ReceivedAt       string `json:"received_at"`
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
		switch notifType {
		case "new-tip-success", "new-tip-success-approved":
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

// connectAndListen membuka satu koneksi Pusher, subscribe ke channel tip
// asli dan channel tes, lalu memanggil onTip untuk setiap tip. Fungsi ini
// kembali hanya bila koneksi putus atau context dibatalkan; pemanggil yang
// mengatur reconnect dengan backoff.
func connectAndListen(decodedID string, onTip func(Tip)) error {
	dialer := websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
	}
	conn, _, err := dialer.Dial(pusherURL, nil)
	if err != nil {
		return fmt.Errorf("gagal connect ke %s: %w", pusherHost, err)
	}
	defer conn.Close()
	log.Printf("terhubung ke %s", pusherHost)

	realChannel := "creator-stream." + decodedID
	testChannel := "creator-stream-test." + decodedID
	for _, channel := range []string{realChannel, testChannel} {
		if err := subscribe(conn, channel); err != nil {
			return fmt.Errorf("gagal subscribe %s: %w", channel, err)
		}
		log.Printf("subscribe: %s", channel)
	}

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("koneksi putus: %w", err)
		}
		tip, err := parsePusherMessage(raw)
		if err == errPusherPing {
			pong := map[string]string{"event": "pusher:pong", "data": "{}"}
			rawPong, _ := json.Marshal(pong)
			_ = conn.WriteMessage(websocket.TextMessage, rawPong)
			continue
		}
		if err != nil {
			log.Printf("peringatan: %v", err)
			continue
		}
		if tip != nil {
			onTip(*tip)
		}
	}
}
