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

// notification adalah objek yang dikirim Echo lewat event
// Illuminate\Notifications\Events\BroadcastNotificationCreated.
// Field Data di wire berupa string JSON, bukan objek langsung.
type notification struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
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
		// Data di sini string JSON yang berisi objek notifikasi.
		var dataStr string
		if err := json.Unmarshal(msg.Data, &dataStr); err != nil {
			return nil, fmt.Errorf("data notifikasi bukan string JSON: %w", err)
		}
		var notif notification
		if err := json.Unmarshal([]byte(dataStr), &notif); err != nil {
			return nil, fmt.Errorf("notifikasi bukan JSON: %w", err)
		}
		var tip Tip
		if err := json.Unmarshal(notif.Data, &tip); err != nil {
			return nil, fmt.Errorf("payload tip bukan JSON: %w", err)
		}
		switch notif.Type {
		case "new-tip-success", "new-tip-success-approved":
			tip.IsTest = false
		case "new-tip-simulation":
			tip.IsTest = true
		default:
			return nil, nil
		}
		tip.ReceivedAt = time.Now().Format(time.RFC3339)
		return &tip, nil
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
