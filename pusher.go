package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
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

// logVerbose hanya mencetak bila --verbose dipakai. Log default sengaja
// ramah dan tidak menampilkan Channel ID, nama channel, atau detail
// teknis, supaya aman bila jendela cmd tidak sengaja tampil di layar.
func logVerbose(format string, args ...interface{}) {
	if verbose {
		log.Printf(format, args...)
	}
}

// connectAndListen membuka satu koneksi Pusher, subscribe ke channel tip
// asli dan channel tes, lalu memanggil onTip untuk setiap tip. Fungsi ini
// kembali hanya bila koneksi putus atau context dibatalkan; pemanggil yang
// mengatur reconnect dengan backoff.
//
// Keepalive: server Pusher menutup koneksi yang diam setelah
// activity_timeout (di Trakteer terlihat 60 detik). Karena itu klien
// harus (1) menjawab pusher:ping dari server dengan pusher:pong, dan
// (2) mengirim ping sendiri secara berkala. v0.1.0/v0.1.1 hanya melakukan
// (1), dan pong-nya dikirim dengan data string "{}" yang tidak dikenali,
// sehingga server tetap menutup koneksi tiap 60 detik (close 1006).
// Di sini pong dikirim dengan data objek kosong, dan ping dikirim tiap
// 15 detik, setengah dari activity_timeout 30 yang dikirim server di
// pusher:connection_established.
func connectAndListen(decodedID string, onTip func(Tip)) error {
	dialer := websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
	}
	conn, _, err := dialer.Dial(pusherURL, nil)
	if err != nil {
		return fmt.Errorf("gagal connect: %w", err)
	}
	defer conn.Close()
	log.Println("Terhubung ke Trakteer.")
	logVerbose("terhubung ke %s", pusherHost)

	writeMu := &sync.Mutex{}
	writeJSON := func(v interface{}) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(v)
	}
	sendPong := func() error {
		return writeJSON(map[string]interface{}{"event": "pusher:pong", "data": map[string]interface{}{}})
	}
	sendPing := func() error {
		return writeJSON(map[string]interface{}{"event": "pusher:ping", "data": map[string]interface{}{}})
	}

	// Ping level WebSocket juga dijawab otomatis oleh gorilla bila tidak
	// ada handler, tapi set eksplisit supaya deadline baca ikut reset.
	conn.SetPongHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		return nil
	})
	_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))

	realChannel := "creator-stream." + decodedID
	testChannel := "creator-stream-test." + decodedID
	for _, channel := range []string{realChannel, testChannel} {
		if err := subscribe(conn, channel); err != nil {
			return fmt.Errorf("gagal subscribe: %w", err)
		}
		logVerbose("subscribe: %s", maskChannel(channel))
	}
	log.Println("Menunggu tip...")

	// Kirim ping sendiri tiap 15 detik. Server Trakteer mengirim
	// activity_timeout 30 di pusher:connection_established, jadi ping
	// harus lebih cepat dari itu supaya koneksi tidak dianggap diam.
	// Berhenti saat koneksi ditutup.
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := sendPing(); err != nil {
					logVerbose("ping gagal: %v", err)
					return
				}
				logVerbose("ping terkirim")
			}
		}
	}()

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("koneksi putus: %w", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		debugLogFrame(raw)
		tip, err := parsePusherMessage(raw)
		if err == errPusherPing {
			if err := sendPong(); err != nil {
				return fmt.Errorf("gagal kirim pong: %w", err)
			}
			logVerbose("pong terkirim (menjawab ping server)")
			continue
		}
		if err != nil {
			log.Printf("Peringatan: pesan '%s' dari Trakteer tidak bisa dibaca, dilewati.", frameEventName(raw))
			debugLogf("PARSE GAGAL: %v", err)
			logVerbose("peringatan: %v", err)
			continue
		}
		if tip != nil {
			debugLogf("TIP TERBACA: supporter=%s unit=%s qty=%d price=%d test=%v", tip.SupporterName, tip.Unit, tip.Quantity, tip.Price, tip.IsTest)
			onTip(*tip)
		}
	}
}
