package core

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Event adalah satu kejadian dari watcher untuk pemanggil (CLI atau
// GUI): baris log, perubahan status koneksi, atau tip yang masuk.
// Pesan log sengaja ramah dan tersensor seperti di CLI: tanpa
// Channel ID, nama supporter, atau nominal.
type Event struct {
	Kind    string // "log", "status", atau "tip"
	Level   string // untuk Kind "log": "info" atau "verbose"
	Message string // pesan log, atau status koneksi untuk Kind "status"
	Status  string // untuk Kind "status": connecting, connected, waiting, reconnecting, stopped
	Tip     *Tip   // untuk Kind "tip"
}

// EventHandler menerima event dari watcher. Dipanggil dari goroutine
// watcher, jadi handler harus aman untuk dipanggil berkali-kali dan
// tidak boleh memblokir lama.
type EventHandler func(Event)

// Watcher menjalankan loop koneksi Pusher dengan reconnect dan
// backoff, dan mengirim setiap tip ke Crest. Satu Watcher dipakai
// untuk satu sesi jalan (CLI) atau satu sesi GUI (Mulai/Berhenti).
// Di samping Pusher, watcher juga membuka WebSocket overlay Trakteer
// (lihat overlay_ws.go) untuk notifikasi replay dari halaman
// Controls, bila token kontrol tersedia.
type Watcher struct {
	decodedID  string
	source     string
	configPath string
	handler    EventHandler
	burst      *burstTracker
	seen       *seenTips

	// controlToken adalah token dari URL halaman Controls (trv2-),
	// dipakai koneksi WebSocket overlay. Diatur lewat
	// SetControlToken sebelum Start; kosong berarti jalur overlay
	// tidak aktif dan watcher jalan dengan Pusher saja.
	overlayToken string
	// queued mengingat id item yang masuk antrean lewat WebSocket
	// overlay di sesi ini (untuk membedakan play asli dari replay).
	queuedMu sync.Mutex
	queued   map[int64]time.Time
	// recentReplays mengingat replay yang sudah diberitahu (sidik
	// jari isi tip), supaya jalur Pusher dan WebSocket overlay tidak
	// memberitahu tip yang sama dua kali.
	replayMu      sync.Mutex
	recentReplays map[string]time.Time

	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	running bool
	status  string
}

// NewWatcher membuat watcher untuk decodedID (hasil DecodeChannelID).
// Handler boleh nil bila pemanggil tidak butuh event.
func NewWatcher(decodedID, source, configPath string, handler EventHandler) *Watcher {
	return &Watcher{
		decodedID:     decodedID,
		source:        source,
		configPath:    configPath,
		handler:       handler,
		burst:         newBurstTracker(20 * time.Second),
		seen:          newSeenTips(10 * time.Minute),
		queued:        make(map[int64]time.Time),
		recentReplays: make(map[string]time.Time),
		status:        "stopped",
	}
}

// SetControlToken mengatur token kontrol untuk koneksi WebSocket
// overlay. Panggil sebelum Start; mengubah token saat watcher jalan
// butuh Berhenti lalu Mulai lagi.
func (w *Watcher) SetControlToken(token string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.overlayToken = strings.TrimSpace(token)
}

func (w *Watcher) controlToken() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.overlayToken
}

func (w *Watcher) emit(ev Event) {
	if w.handler != nil {
		w.handler(ev)
	}
}

func (w *Watcher) emitLog(level, msg string) {
	w.emit(Event{Kind: "log", Level: level, Message: msg})
}

func (w *Watcher) emitStatus(status string) {
	w.mu.Lock()
	w.status = status
	w.mu.Unlock()
	w.emit(Event{Kind: "status", Status: status, Message: status})
}

// Status mengembalikan status koneksi terakhir: connecting, connected,
// waiting, reconnecting, atau stopped.
func (w *Watcher) Status() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}

// Start menjalankan loop watcher di goroutine. Memanggil Start dua
// kali tanpa Stop di antaranya tidak menjalankan loop kedua.
func (w *Watcher) Start() {
	w.mu.Lock()
	if w.running {
		w.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.done = make(chan struct{})
	w.running = true
	w.mu.Unlock()
	go w.run(ctx)
}

// Stop membatalkan loop watcher. Tidak memblokir; pakai Wait untuk
// menunggu loop benar-benar selesai.
func (w *Watcher) Stop() {
	w.mu.Lock()
	if w.cancel != nil {
		w.cancel()
	}
	w.mu.Unlock()
}

// Wait menunggu loop watcher selesai (setelah Stop).
func (w *Watcher) Wait() {
	w.mu.Lock()
	done := w.done
	w.mu.Unlock()
	if done != nil {
		<-done
	}
}

// Running melaporkan apakah loop watcher sedang jalan.
func (w *Watcher) Running() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.running
}

func (w *Watcher) run(ctx context.Context) {
	defer func() {
		w.mu.Lock()
		w.running = false
		w.mu.Unlock()
		close(w.done)
	}()
	w.emitStatus("connecting")
	// WebSocket overlay kedua (notifikasi replay dari halaman
	// Controls) jalan di samping Pusher, dengan reconnect sendiri.
	// Tanpa token kontrol, watcher tetap jalan dengan Pusher saja.
	if token := w.controlToken(); token != "" {
		go w.runOverlayWS(ctx)
	} else {
		w.emitLog("verbose", "token kontrol kosong, notifikasi replay dari Controls tidak aktif")
	}
	backoff := 2 * time.Second
	consecutiveShortFailures := 0
	for {
		if ctx.Err() != nil {
			w.emitLog("info", "Berhenti.")
			w.emitStatus("stopped")
			return
		}
		err, duration := func() (error, time.Duration) {
			start := time.Now()
			err := w.connectOnce(ctx)
			return err, time.Since(start)
		}()
		if ctx.Err() != nil {
			w.emitLog("info", "Berhenti.")
			w.emitStatus("stopped")
			return
		}
		// Kalau koneksi sempat bertahan lama, reset backoff supaya
		// reconnect berikutnya tidak menunggu lama tanpa alasan.
		if duration > 60*time.Second {
			backoff = 2 * time.Second
			consecutiveShortFailures = 0
		} else {
			consecutiveShortFailures++
			// Lima kali putus cepat berturut-turut biasanya bukan
			// gangguan sesaat, tapi internet atau server Trakteer.
			// Beri petunjuk sekali, jangan spam tiap reconnect.
			if consecutiveShortFailures == 5 {
				w.emitLog("info", "Koneksi putus 5 kali berturut-turut. Cek koneksi internet dan apakah socket.trakteer.id bisa dijangkau.")
			}
		}
		// Jitter kecil supaya reconnect tidak selalu jatuh di detik
		// yang sama bila banyak klien putus bersamaan.
		delay := backoff + time.Duration(rand.Intn(1000))*time.Millisecond
		w.emitLog("info", fmt.Sprintf("Koneksi terputus, mencoba lagi dalam %d detik...", int(delay.Seconds())))
		w.emitLog("verbose", fmt.Sprintf("koneksi terputus: %v", err))
		w.emitStatus("reconnecting")
		select {
		case <-ctx.Done():
			w.emitLog("info", "Berhenti.")
			w.emitStatus("stopped")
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

// connectOnce membuka satu koneksi Pusher, subscribe ke channel tip
// asli dan channel tes, lalu memanggil handleTip untuk setiap tip.
// Kembali hanya bila koneksi putus atau context dibatalkan.
//
// Keepalive: server Pusher menutup koneksi yang diam setelah
// activity_timeout (di Trakteer terlihat 60 detik). Karena itu klien
// harus (1) menjawab pusher:ping dari server dengan pusher:pong, dan
// (2) mengirim ping sendiri secara berkala. Pong dikirim dengan data
// objek kosong, dan ping dikirim tiap 15 detik, setengah dari
// activity_timeout 30 yang dikirim server di
// pusher:connection_established.
func (w *Watcher) connectOnce(ctx context.Context) error {
	dialer := websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
	}
	conn, _, err := dialer.Dial(pusherURL, nil)
	if err != nil {
		return fmt.Errorf("gagal connect: %w", err)
	}
	defer conn.Close()
	// Batas ukuran pesan: frame raksasa dari server (atau perantara
	// yang rusak) tidak boleh membuat watcher menghabiskan memori
	// tanpa batas; frame tip asli hanya beberapa KB.
	conn.SetReadLimit(1 << 20)
	// done ditutup saat connectOnce kembali (koneksi putus atau
	// context dibatalkan); dipakai goroutine penutup dan ping.
	done := make(chan struct{})
	defer close(done)
	// Tutup koneksi segera bila context dibatalkan (misalnya tombol
	// Berhenti di GUI), supaya ReadMessage tidak menunggu sampai
	// server menutup sendiri. Goroutine ini ikut berhenti saat done
	// ditutup, supaya tidak menumpuk tiap reconnect.
	go func() {
		select {
		case <-ctx.Done():
		case <-done:
		}
		conn.Close()
	}()
	w.emitLog("info", "Terhubung ke Trakteer.")
	w.emitLog("verbose", fmt.Sprintf("terhubung ke %s", pusherHost))
	w.emitStatus("connected")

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

	realChannel := "creator-stream." + w.decodedID
	testChannel := "creator-stream-test." + w.decodedID
	for _, channel := range []string{realChannel, testChannel} {
		if err := subscribe(conn, channel); err != nil {
			return fmt.Errorf("gagal subscribe: %w", err)
		}
		logVerbose("subscribe: %s", maskChannel(channel))
	}
	w.emitLog("info", "Menunggu tip...")
	w.emitStatus("waiting")

	// Kirim ping sendiri tiap 15 detik. Server Trakteer mengirim
	// activity_timeout 30 di pusher:connection_established, jadi ping
	// harus lebih cepat dari itu supaya koneksi tidak dianggap diam.
	// Berhenti saat koneksi ditutup (done sudah dibuat di atas).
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
			w.emitLog("info", fmt.Sprintf("Peringatan: pesan '%s' dari Trakteer tidak bisa dibaca, dilewati.", frameEventName(raw)))
			DebugLogf("PARSE GAGAL: %v", err)
			logVerbose("peringatan: %v", err)
			continue
		}
		if tip != nil {
			DebugLogf("TIP TERBACA: supporter=%s unit=%s qty=%s price=%d test=%v", tip.SupporterName, tip.Unit, FormatQuantity(tip.Quantity), tip.Price, tip.IsTest)
			w.handleTip(*tip)
		}
	}
}

// handleTip memproses satu tip yang sudah terbaca: dedup, tulis
// latest-tip.json, kirim ke Crest (satu kartu, atau kartu agregat
// bila burst), lalu kabari pemanggil lewat event "tip".
func (w *Watcher) handleTip(tip Tip) {
	// Dedup: server kadang mengirim tip yang sama dua kali
	// (misalnya setelah reconnect). Satu tip_id yang sama dalam
	// 10 menit hanya diberitahu sekali. Replay dikecualikan:
	// replay memang memakai tip_id yang sama dengan tip aslinya,
	// dan dobelnya sudah dicegah sidik jari lintas jalur (60 detik)
	// di bawah, bukan dedup ini.
	if !tip.IsReplay && w.seen.isDuplicate(tip) {
		w.emitLog("verbose", fmt.Sprintf("tip duplikat dilewati: %s", tip.TipID))
		return
	}
	// Cegah dobel lintas jalur untuk replay: bila WebSocket overlay
	// sudah memberitahu replay ini dalam 60 detik terakhir, jalur
	// Pusher diam. Tip baru tidak masuk sini (bukan replay).
	fp := ""
	if tip.IsReplay {
		fp = replayFingerprint(tip)
		if w.replayNotifiedRecently(fp) {
			w.emitLog("verbose", "replay sudah diberitahu lewat WebSocket overlay, dilewati")
			return
		}
	}
	// Log default sengaja tidak menampilkan nama supporter, unit,
	// atau nominal, supaya aman bila cmd terlihat di layar.
	// Detail itu sudah tampil di kartu Crest-nya sendiri.
	w.emitLog("info", "Tip baru diterima, mengirim ke Crest...")
	w.emitLog("verbose", fmt.Sprintf("tip masuk: %s • %s %s • Rp%s", tip.SupporterName, FormatQuantity(tip.Quantity), tip.Unit, FormatIDR(tip.Price)))
	WriteLatestTip(w.configPath, tip)
	w.emit(Event{Kind: "tip", Tip: &tip})
	if w.burst.Handle(tip) {
		count, total := w.burst.BurstStats()
		if err := NotifyBurst(context.Background(), w.source, count, total); err != nil {
			w.emitLog("info", "Gagal mengirim ke Crest, cek Live notices di Crest.")
			w.emitLog("verbose", fmt.Sprintf("gagal kirim notice agregat: %v", err))
		} else if tip.IsReplay {
			w.recordReplay(fp)
		}
		UpdatePart(context.Background(), count, total)
		return
	}
	if err := NotifyTip(context.Background(), w.source, tip); err != nil {
		w.emitLog("info", "Gagal mengirim ke Crest, cek Live notices di Crest.")
		w.emitLog("verbose", fmt.Sprintf("gagal kirim notice: %v", err))
		return
	}
	if tip.IsReplay {
		w.recordReplay(fp)
	}
	UpdatePart(context.Background(), 1, tip.Price)
}

// WriteLatestTip menyimpan tip terakhir sebagai JSON di sebelah config,
// supaya OBS atau tool lain bisa membacanya tanpa server. Kegagalan
// menulis file ini tidak menggagalkan notifikasi.
func WriteLatestTip(configPath string, tip Tip) {
	dir := filepath.Dir(configPath)
	data, err := json.MarshalIndent(tip, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(filepath.Join(dir, "latest-tip.json"), data, 0o600)
}

// seenTips mengingat tip_id yang sudah diberitahu, supaya tip yang sama
// tidak dikirim dua kali ke Crest bila server mengirimnya ulang.
type seenTips struct {
	mu        sync.Mutex
	seen      map[string]time.Time
	retention time.Duration
}

func newSeenTips(retention time.Duration) *seenTips {
	return &seenTips{seen: make(map[string]time.Time), retention: retention}
}

func (s *seenTips) isDuplicate(tip Tip) bool {
	if tip.TipID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if t, ok := s.seen[tip.TipID]; ok && now.Sub(t) < s.retention {
		return true
	}
	for id, t := range s.seen {
		if now.Sub(t) >= s.retention {
			delete(s.seen, id)
		}
	}
	s.seen[tip.TipID] = now
	return false
}
