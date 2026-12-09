package core

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// WebSocket overlay Trakteer (Stream Overlay 2.0, WidgetClient).
//
// Ini jalur live KEDUA di samping Pusher creator-stream, dan keduanya
// tidak saling berhubungan: halaman Controls Trakteer membuka WebSocket
// polos ke ws.trakteer.id, sementara watcher mendengarkan Pusher.
// Tombol Replay di halaman Controls hanya disiarkan lewat jalur ini,
// jadi tanpa koneksi ini watcher tidak pernah tahu ada replay.
//
// URL: wss://ws.trakteer.id/ws?token=<token kontrol>&widget=alert-control
// Satu koneksi ini menerima pesan alert-queue:* maupun
// media-share-queue:* (terverifikasi live 7 Des 2026, dua klik Replay).
//
// Yang dipakai watcher dari jalur ini HANYA pesan play untuk replay:
//   - Replay TIDAK memicu pesan queued, langsung play.
//   - Item di pesan play TIDAK membawa is_replay (field itu hanya ada
//     di pemetaan daftar antrean REST, bukan di payload WS).
//   - Jadi replay dikenali dari umur queued_at (sudah lama) DAN tidak
//     ada pesan queued untuk item itu dalam 10 menit terakhir.
//   - forcePlay menyertai kedua replay yang dites, tapi belum
//     terverifikasi untuk tip baru, jadi hanya dicatat di debug,
//     bukan syarat.
//
// Token TIDAK PERNAH ditulis ke log: URL koneksi mengandung token,
// dan pesan `authenticated` mengandung room yang juga membawa token,
// jadi pesan mentah tidak pernah dicatat; hanya ringkasan yang sudah
// diparsing.

const overlayWSBaseURL = "wss://ws.trakteer.id/ws"

// overlayReplayAge adalah ambang umur queued_at untuk menganggap
// sebuah play sebagai replay (sama dengan jendela dedup tip_id).
// crossPathWindow adalah jendela dedup lintas jalur: bila jalur lain
// (Pusher new-tip-replay) sudah memberitahu tip yang sama dalam
// jendela ini, jalur WS diam, dan sebaliknya.
const (
	overlayReplayAge = 10 * time.Minute
	crossPathWindow  = 60 * time.Second
)

// overlayQueueItem adalah satu item antrean dari pesan play WebSocket
// overlay. Bentuknya terverifikasi dari log ws-sniffer 7 Des 2026:
// quantity dan price berupa angka JSON (bukan string seperti di
// Pusher), tapi dibaca lentur untuk jaga-jaga.
type overlayQueueItem struct {
	ID             int64
	SourceID       int64
	SupporterName  string
	Quantity       float64
	Price          int64
	UnitName       string
	SupportMessage string
	QueuedAt       string
	PlayedAt       string
}

func (item *overlayQueueItem) UnmarshalJSON(b []byte) error {
	var wire struct {
		ID             int64           `json:"id"`
		SourceID       int64           `json:"source_id"`
		SupporterName  string          `json:"supporter_name"`
		Quantity       json.RawMessage `json:"quantity"`
		Price          json.RawMessage `json:"price"`
		UnitName       string          `json:"unit_name"`
		SupportMessage string          `json:"support_message"`
		QueuedAt       string          `json:"queued_at"`
		PlayedAt       string          `json:"played_at"`
	}
	if err := json.Unmarshal(b, &wire); err != nil {
		return err
	}
	item.ID = wire.ID
	item.SourceID = wire.SourceID
	item.SupporterName = wire.SupporterName
	item.UnitName = wire.UnitName
	item.SupportMessage = wire.SupportMessage
	item.QueuedAt = wire.QueuedAt
	item.PlayedAt = wire.PlayedAt
	if len(wire.Quantity) > 0 {
		q, err := parseFlexibleFloat(wire.Quantity)
		if err != nil {
			return fmt.Errorf("quantity tidak bisa dibaca: %w", err)
		}
		item.Quantity = q
	}
	if len(wire.Price) > 0 {
		p, err := parseFlexiblePrice(wire.Price)
		if err != nil {
			return fmt.Errorf("price tidak bisa dibaca: %w", err)
		}
		item.Price = p
	}
	return nil
}

// toTip mengubah item antrean overlay menjadi Tip, supaya format
// notifikasi dan pengiriman ke Crest-nya sama dengan tip Pusher.
// TipID diisi source_id (id tip asli) bila ada, kalau tidak id antrean.
func (item overlayQueueItem) toTip() Tip {
	tipID := strconv.FormatInt(item.SourceID, 10)
	if item.SourceID == 0 {
		tipID = strconv.FormatInt(item.ID, 10)
	}
	return Tip{
		SupporterName:    item.SupporterName,
		Unit:             item.UnitName,
		Quantity:         item.Quantity,
		Price:            item.Price,
		SupporterMessage: item.SupportMessage,
		TipID:            tipID,
		IsReplay:         true,
		ReceivedAt:       time.Now().Format(time.RFC3339),
	}
}

type overlayEventKind int

const (
	overlayOther overlayEventKind = iota
	overlayAuthenticated
	overlayPong
	overlayPresence
	overlayQueued
	overlayPlay
	overlayError
)

type overlayEvent struct {
	kind      overlayEventKind
	item      overlayQueueItem
	itemID    int64
	forcePlay bool
	errText   string
}

// parseOverlayMessage mengubah satu frame WebSocket overlay menjadi
// event yang dikenali watcher. Frame yang bukan tip/play diabaikan
// pemanggil (pong, presence, pause, queue-changed, progress-sync,
// dan lain-lain bukan urusan watcher).
func parseOverlayMessage(raw []byte) (overlayEvent, error) {
	var msg struct {
		Status    string          `json:"status"`
		Type      string          `json:"type"`
		Error     string          `json:"error"`
		Item      json.RawMessage `json:"item"`
		ItemID    int64           `json:"item_id"`
		ForcePlay bool            `json:"forcePlay"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return overlayEvent{}, fmt.Errorf("pesan overlay bukan JSON: %w", err)
	}
	// Pesan auth membawa room yang berisi token, jadi tidak pernah
	// dicatat mentah; pemanggil hanya mencatat "authenticated".
	if msg.Status == "authenticated" {
		return overlayEvent{kind: overlayAuthenticated}, nil
	}
	if msg.Error != "" {
		return overlayEvent{kind: overlayError, errText: msg.Error}, nil
	}
	switch msg.Type {
	case "pong":
		return overlayEvent{kind: overlayPong}, nil
	case "room:presence":
		return overlayEvent{kind: overlayPresence}, nil
	case "alert-queue:queued", "media-share-queue:queued":
		return overlayEvent{kind: overlayQueued, itemID: msg.ItemID}, nil
	case "alert-queue:play", "media-share-queue:play":
		if len(msg.Item) == 0 || string(msg.Item) == "null" {
			return overlayEvent{}, fmt.Errorf("pesan play overlay tanpa item")
		}
		var item overlayQueueItem
		if err := json.Unmarshal(msg.Item, &item); err != nil {
			return overlayEvent{}, fmt.Errorf("item play overlay bukan JSON: %w", err)
		}
		return overlayEvent{kind: overlayPlay, item: item, forcePlay: msg.ForcePlay}, nil
	default:
		return overlayEvent{kind: overlayOther}, nil
	}
}

// replayFingerprint adalah identitas satu replay untuk dedup lintas
// jalur (Pusher new-tip-replay vs WebSocket overlay). Dipakai isi
// tipnya, bukan id, karena id tip Pusher dan id antrean overlay
// memakai namespace yang berbeda.
func replayFingerprint(tip Tip) string {
	return fmt.Sprintf("%s|%s|%d|%s", tip.SupporterName, FormatQuantity(tip.Quantity), tip.Price, tip.Unit)
}

// replayNotifiedRecently melaporkan apakah replay ini sudah diberitahu
// lewat jalur lain dalam jendela lintas jalur. Entri kedaluwarsa
// dibersihkan sekalian.
func (w *Watcher) replayNotifiedRecently(fp string) bool {
	w.replayMu.Lock()
	defer w.replayMu.Unlock()
	now := time.Now()
	if t, ok := w.recentReplays[fp]; ok && now.Sub(t) < crossPathWindow {
		return true
	}
	for k, t := range w.recentReplays {
		if now.Sub(t) >= crossPathWindow {
			delete(w.recentReplays, k)
		}
	}
	return false
}

func (w *Watcher) recordReplay(fp string) {
	w.replayMu.Lock()
	defer w.replayMu.Unlock()
	w.recentReplays[fp] = time.Now()
}

// recordOverlayQueued mengingat item yang baru masuk antrean di sesi
// ini, beserta waktunya. Dipakai isOverlayReplay untuk membedakan
// play asli (baru saja queued) dari replay (tidak ada queued baru).
func (w *Watcher) recordOverlayQueued(itemID int64) {
	if itemID == 0 {
		return
	}
	w.queuedMu.Lock()
	defer w.queuedMu.Unlock()
	w.queued[itemID] = time.Now()
}

// isOverlayReplay memutuskan apakah pesan play ini adalah replay.
// Syaratnya dua-duanya:
//  1. queued_at item sudah lama (lebih dari overlayReplayAge), dan
//  2. tidak ada pesan queued untuk item itu dalam overlayReplayAge
//     terakhir.
//
// Syarat kedua dibatasi jendela waktu, bukan "tidak pernah ada di
// sesi ini": tip yang masuk saat watcher sudah jalan lalu di-replay
// sejam kemudian tetap harus diberitahu, dan queued sejam lalu
// tidak lagi menjelaskan play yang sekarang. Play asli selalu
// didahului queued beberapa detik sebelumnya, jadi tetap tersaring
// oleh syarat pertama (umurnya baru) maupun kedua.
func (w *Watcher) isOverlayReplay(item overlayQueueItem) bool {
	queuedAt, err := time.Parse(time.RFC3339, strings.TrimSpace(item.QueuedAt))
	if err != nil {
		DebugLogf("OVERLAY play tanpa queued_at valid: item=%d queued_at=%q", item.ID, item.QueuedAt)
		return false
	}
	if time.Since(queuedAt) <= overlayReplayAge {
		return false
	}
	w.queuedMu.Lock()
	defer w.queuedMu.Unlock()
	now := time.Now()
	if t, ok := w.queued[item.ID]; ok && now.Sub(t) <= overlayReplayAge {
		return false
	}
	for id, t := range w.queued {
		if now.Sub(t) > overlayReplayAge {
			delete(w.queued, id)
		}
	}
	return true
}

// handleOverlayPlay memproses satu pesan play dari WebSocket overlay.
// Play yang bukan replay (tip baru) dilewati diam-diam: tip baru
// sudah diberitahu lewat Pusher, jadi jalur ini tidak boleh
// mengirimnya dua kali.
func (w *Watcher) handleOverlayPlay(item overlayQueueItem, forcePlay bool) {
	if !w.isOverlayReplay(item) {
		w.emitLog("verbose", fmt.Sprintf("overlay play dilewati (bukan replay): item=%d", item.ID))
		DebugLogf("OVERLAY play bukan replay: item=%d forcePlay=%v queued_at=%s", item.ID, forcePlay, item.QueuedAt)
		return
	}
	DebugLogf("OVERLAY play replay: item=%d supporter=%s unit=%s qty=%s price=%d forcePlay=%v", item.ID, item.SupporterName, item.UnitName, FormatQuantity(item.Quantity), item.Price, forcePlay)
	w.handleOverlayReplay(item.toTip())
}

// handleOverlayReplay memproses satu replay dari WebSocket overlay:
// cegah dobel dengan jalur Pusher, tulis latest-tip, kirim satu kartu
// ke Crest (tanpa agregat burst), lalu catat supaya jalur Pusher
// yang datang belakangan diam. Replay dikecualikan dari dedup tip_id
// 10 menit, karena replay memang memakai id tip yang sama dengan
// tip aslinya.
func (w *Watcher) handleOverlayReplay(tip Tip) {
	fp := replayFingerprint(tip)
	if w.replayNotifiedRecently(fp) {
		w.emitLog("verbose", "replay sudah diberitahu lewat jalur lain, dilewati")
		return
	}
	w.emitLog("info", "Replay diterima, mengirim ke Crest...")
	w.emitLog("verbose", fmt.Sprintf("replay masuk: %s • %s %s • Rp%s", tip.SupporterName, FormatQuantity(tip.Quantity), tip.Unit, FormatIDR(tip.Price)))
	WriteLatestTip(w.configPath, tip)
	w.emit(Event{Kind: "tip", Tip: &tip})
	if err := NotifyReplay(context.Background(), w.source, tip); err != nil {
		w.emitLog("info", "Gagal mengirim ke Crest, cek Live notices di Crest.")
		w.emitLog("verbose", fmt.Sprintf("gagal kirim notice replay: %v", err))
		return
	}
	w.recordReplay(fp)
}

// runOverlayWS menjalankan loop koneksi WebSocket overlay dengan
// reconnect dan backoff sendiri, di samping loop Pusher. Berhenti
// saat context dibatalkan. Bila token tidak valid, berhenti mencoba
// karena reconnect tidak ada gunanya.
func (w *Watcher) runOverlayWS(ctx context.Context) {
	backoff := 2 * time.Second
	announced := false
	for {
		if ctx.Err() != nil {
			return
		}
		start := time.Now()
		err, authFailed := w.overlaySession(ctx, &announced)
		if authFailed {
			w.emitLog("info", "Token kontrol tidak valid, notifikasi replay dari Controls tidak aktif.")
			return
		}
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > 60*time.Second {
			backoff = 2 * time.Second
		}
		delay := backoff + time.Duration(rand.Intn(1000))*time.Millisecond
		w.emitLog("verbose", fmt.Sprintf("koneksi overlay terputus, mencoba lagi dalam %d detik: %v", int(delay.Seconds()), err))
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}

// overlaySession membuka satu koneksi WebSocket overlay, menjawab
// keepalive, lalu membaca pesan sampai koneksi putus atau context
// dibatalkan. Mengembalikan authFailed=true bila server menolak
// token (invalid_token/missing_token/auth_timeout).
func (w *Watcher) overlaySession(ctx context.Context, announced *bool) (error, bool) {
	token := w.controlToken()
	if token == "" {
		return fmt.Errorf("token kontrol kosong"), false
	}
	endpoint := overlayWSBaseURL + "?token=" + url.QueryEscape(token) + "&widget=alert-control"
	dialer := websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
	}
	conn, _, err := dialer.Dial(endpoint, nil)
	if err != nil {
		return fmt.Errorf("gagal connect overlay: %w", err), false
	}
	defer conn.Close()
	// Batas ukuran pesan: frame raksasa dari server (atau perantara
	// yang rusak) tidak boleh membuat watcher menghabiskan memori
	// tanpa batas; frame play asli hanya beberapa KB.
	conn.SetReadLimit(1 << 20)
	// done ditutup saat overlaySession kembali; dipakai goroutine
	// penutup dan ping.
	done := make(chan struct{})
	defer close(done)
	// Tutup koneksi segera bila context dibatalkan, supaya
	// ReadMessage tidak menunggu sampai server menutup sendiri.
	// Goroutine ini ikut berhenti saat done ditutup, supaya tidak
	// menumpuk tiap reconnect.
	go func() {
		select {
		case <-ctx.Done():
		case <-done:
		}
		conn.Close()
	}()
	if !*announced {
		w.emitLog("info", "Terhubung ke overlay Trakteer (notifikasi replay aktif).")
		*announced = true
	} else {
		w.emitLog("verbose", "terhubung ulang ke overlay Trakteer")
	}
	DebugLogf("OVERLAY terhubung (widget alert-control)")

	writeMu := &sync.Mutex{}
	sendPing := func() error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(map[string]interface{}{"type": "ping"})
	}
	conn.SetPongHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		return nil
	})
	_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))

	// Keepalive: server WidgetClient memakai ping tiap 30 detik.
	// Berhenti saat koneksi ditutup (done sudah dibuat di atas).
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := sendPing(); err != nil {
					logVerbose("overlay ping gagal: %v", err)
					return
				}
				logVerbose("overlay ping terkirim")
			}
		}
	}()

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("koneksi overlay putus: %w", err), false
		}
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		ev, err := parseOverlayMessage(raw)
		if err != nil {
			DebugLogf("OVERLAY pesan tidak bisa dibaca: %v", err)
			logVerbose("overlay: pesan tidak bisa dibaca: %v", err)
			continue
		}
		switch ev.kind {
		case overlayAuthenticated:
			w.emitLog("verbose", "overlay: authenticated")
		case overlayPong:
			// Jawaban keepalive; tidak ada aksi.
		case overlayPresence:
			// Daftar widget aktif di room yang sama; tidak dipakai watcher.
		case overlayQueued:
			w.recordOverlayQueued(ev.itemID)
			logVerbose("overlay queued: item=%d", ev.itemID)
		case overlayPlay:
			w.handleOverlayPlay(ev.item, ev.forcePlay)
		case overlayError:
			// Token salah: reconnect tidak ada gunanya.
			if ev.errText == "invalid_token" || ev.errText == "missing_token" || ev.errText == "auth_timeout" {
				DebugLogf("OVERLAY auth gagal: %s", ev.errText)
				return fmt.Errorf("overlay auth gagal: %s", ev.errText), true
			}
			logVerbose("overlay error: %s", ev.errText)
		case overlayOther:
			// Tipe lain (pause, queue-changed, progress-sync, dan
			// lain-lain) bukan urusan watcher; diabaikan.
		}
	}
}
