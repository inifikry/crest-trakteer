// Command crest-trakteer adalah watcher lokal untuk Windows: membaca tip
// Trakteer lewat WebSocket (Laravel Echo / Pusher, channel publik) lalu
// meneruskannya ke Crest lewat crest-notify.exe.
//
// Semua jalan di lokal. Tidak ada server, tidak ada data yang dikirim
// ke pihak ketiga selain koneksi WebSocket ke socket.trakteer.id dan
// pemanggilan crest-notify di PC ini.
//
// Exe ini juga membawa plugin Crest "Trakteer Controls" (tombol
// pause/resume/skip di dalam notch) dan menulis folder pluginnya
// di samping config.json, siap di-import lewat Settings -> Plugins
// di Crest. Perintah kontrol satu kali (--control) memakai endpoint
// HTTPS yang sama dengan yang dipakai plugin.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const version = "0.1.7"

var verbose bool

func main() {
	var (
		channelFlag      = flag.String("channel", "", "Channel ID Trakteer (base64, dari trakteer.id/manage/webhook/websocket)")
		configFlag       = flag.String("config", "", "Path config.json (default: %APPDATA%\\crest-trakteer\\config.json)")
		testNotify       = flag.Bool("test-notify", false, "Kirim satu notice tes lewat crest-notify lalu keluar")
		controlFlag      = flag.String("control", "", "Kirim satu perintah kontrol overlay lalu keluar (play, pause, hold, resume, prev, next, clear, censor-text, censor-media; soundboard juga: toggle-hide)")
		widgetFlag       = flag.String("widget", "alert", "Widget untuk --control (alert, media-share, soundboard)")
		controlKeyFlag   = flag.String("control-key", "", "Simpan token kontrol Trakteer ke config lalu keluar (token dari URL halaman Controls, diawali trv2-)")
		exportPluginFlag = flag.String("export-plugin", "", "Tulis folder plugin Crest ke direktori ini lalu keluar")
		verboseFlag      = flag.Bool("verbose", false, "Log lebih detail")
		debugFlag        = flag.Bool("debug-log", false, "Tulis semua frame Pusher mentah ke debug.log di folder config (Channel ID disensor)")
		versionFlag      = flag.Bool("version", false, "Tampilkan versi lalu keluar")
	)
	flag.Parse()
	verbose = *verboseFlag
	debugEnabled = *debugFlag

	if *versionFlag {
		fmt.Printf("crest-trakteer %s\n", version)
		return
	}

	log.SetFlags(log.LstdFlags)

	configPath := *configFlag
	if configPath == "" {
		var err error
		configPath, err = defaultConfigPath()
		if err != nil {
			log.Fatalf("tidak bisa menentukan path config: %v", err)
		}
	}
	initDebugLog(configPath)
	defer closeDebugLog()
	if debugEnabled {
		log.Println("Mode debug menyala: semua pesan Trakteer dicatat ke debug.log di folder config.")
	}

	if *testNotify {
		if err := runCrestNotify(context.Background(), "Traktiran baru", "-b", "Budi • 3 Kopi • Rp30.000", "-s", "Trakteer"); err != nil {
			log.Fatalf("tes crest-notify gagal: %v", err)
		}
		log.Println("tes crest-notify terkirim. Cek notch Crest (dan pastikan Live notices menyala dan Windows Do Not Disturb mati).")
		return
	}

	cfg, err := loadConfig(configPath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Fatalf("tidak bisa membaca config: %v", err)
		}
		cfg = &Config{Source: "Trakteer"}
	}

	// Folder plugin Crest selalu ditulis ulang dari file yang
	// ter-embed di exe, supaya folder yang di-import di Crest tidak
	// ketinggalan versi. Crest menyalin folder ini saat install,
	// jadi file di sini aman ditimpa.
	pluginDir := defaultPluginDir(configPath)
	if err := exportPlugin(pluginDir); err != nil {
		log.Printf("peringatan: folder plugin gagal ditulis: %v", err)
	} else if verbose {
		log.Printf("folder plugin diperbarui: %s", pluginDir)
	}
	if *exportPluginFlag != "" {
		if err := exportPlugin(*exportPluginFlag); err != nil {
			log.Fatalf("gagal menulis folder plugin: %v", err)
		}
		log.Printf("Folder plugin ditulis ke %s. Import lewat Settings -> Plugins -> Folder di Crest.", *exportPluginFlag)
		return
	}

	// Mode satu perintah kontrol: kirim ke Trakteer lalu keluar, tanpa
	// menjalankan watcher. Token kontrol tidak pernah ditulis ke log.
	if *controlKeyFlag != "" {
		cfg.ControlToken = strings.TrimSpace(*controlKeyFlag)
		if err := saveConfig(configPath, cfg); err != nil {
			log.Fatalf("tidak bisa menyimpan config: %v", err)
		}
		log.Println("Token kontrol tersimpan di config. Jangan dibagikan ke siapa pun.")
		if *controlFlag == "" {
			return
		}
	}
	if *controlFlag != "" {
		if strings.TrimSpace(cfg.ControlToken) == "" {
			cfg.ControlToken = promptControlToken()
			if strings.TrimSpace(cfg.ControlToken) == "" {
				log.Fatal("Token kontrol kosong. Lihat cara mendapatkannya di README bagian Kontrol overlay.")
			}
			if err := saveConfig(configPath, cfg); err != nil {
				log.Fatalf("tidak bisa menyimpan config: %v", err)
			}
			log.Println("Token kontrol tersimpan.")
		}
		msg, err := sendControl(context.Background(), *widgetFlag, strings.ToLower(strings.TrimSpace(*controlFlag)), cfg.ControlToken)
		if err != nil {
			log.Fatalf("perintah kontrol gagal: %v", err)
		}
		if msg != "" {
			log.Printf("Perintah %s (%s) terkirim: %s", *controlFlag, *widgetFlag, msg)
		} else {
			log.Printf("Perintah %s (%s) terkirim.", *controlFlag, *widgetFlag)
		}
		return
	}

	if *channelFlag != "" {
		cfg.ChannelID = strings.TrimSpace(*channelFlag)
	}
	if strings.TrimSpace(cfg.ChannelID) == "" {
		cfg.ChannelID = promptChannelID()
		if strings.TrimSpace(cfg.ChannelID) == "" {
			log.Fatal("Channel ID kosong. Isi dari trakteer.id/manage/webhook/websocket, lalu jalankan lagi.")
		}
		if err := saveConfig(configPath, cfg); err != nil {
			log.Fatalf("tidak bisa menyimpan config: %v", err)
		}
		log.Println("Channel ID tersimpan.")
	}

	decodedID, err := decodeChannelID(cfg.ChannelID)
	if err != nil {
		log.Fatalf("Channel ID tidak valid: %v", err)
	}
	maskedID = decodedID
	debugLogf("Channel ID ter-decode, panjang %d karakter (disensor di log).", len(decodedID))

	if _, err := findCrestNotify(); err != nil {
		log.Println("Peringatan: crest-notify tidak ditemukan. Notice tidak akan muncul sampai Crest terinstall.")
		log.Println("Pastikan Crest terinstall dan Live notices menyala di Settings -> Notices.")
	} else {
		logVerbose("crest-notify ditemukan.")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	burst := newBurstTracker(20 * time.Second)
	seen := newSeenTips(10 * time.Minute)
	onTip := func(tip Tip) {
		// Dedup: server kadang mengirim tip yang sama dua kali
		// (misalnya setelah reconnect). Satu tip_id yang sama dalam
		// 10 menit hanya diberitahu sekali.
		if seen.isDuplicate(tip) {
			logVerbose("tip duplikat dilewati: %s", tip.TipID)
			return
		}
		// Log default sengaja tidak menampilkan nama supporter, unit,
		// atau nominal, supaya aman bila cmd terlihat di layar.
		// Detail itu sudah tampil di kartu Crest-nya sendiri.
		log.Println("Tip baru diterima, mengirim ke Crest...")
		logVerbose("tip masuk: %s • %s %s • Rp%s", tip.SupporterName, formatQuantity(tip.Quantity), tip.Unit, formatIDR(tip.Price))
		writeLatestTip(configPath, tip)
		if burst.handle(tip) {
			count, total := burst.burstStats()
			if err := notifyBurst(ctx, cfg.Source, count, total); err != nil {
				log.Println("Gagal mengirim ke Crest, cek Live notices di Crest.")
				logVerbose("gagal kirim notice agregat: %v", err)
			}
			updatePart(ctx, count, total)
			return
		}
		if err := notifyTip(ctx, cfg.Source, tip); err != nil {
			log.Println("Gagal mengirim ke Crest, cek Live notices di Crest.")
			logVerbose("gagal kirim notice: %v", err)
			return
		}
		updatePart(ctx, 1, tip.Price)
	}

	log.Printf("crest-trakteer %s jalan. (Ctrl+C untuk berhenti)", version)
	backoff := 2 * time.Second
	consecutiveShortFailures := 0
	for {
		if ctx.Err() != nil {
			log.Println("Berhenti.")
			return
		}
		err, duration := func() (error, time.Duration) {
			start := time.Now()
			err := connectAndListen(decodedID, onTip)
			return err, time.Since(start)
		}()
		if ctx.Err() != nil {
			log.Println("Berhenti.")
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
				log.Println("Koneksi putus 5 kali berturut-turut. Cek koneksi internet dan apakah socket.trakteer.id bisa dijangkau.")
			}
		}
		// Jitter kecil supaya reconnect tidak selalu jatuh di detik
		// yang sama bila banyak klien putus bersamaan.
		delay := backoff + time.Duration(rand.Intn(1000))*time.Millisecond
		log.Printf("Koneksi terputus, mencoba lagi dalam %d detik...", int(delay.Seconds()))
		logVerbose("koneksi terputus: %v", err)
		select {
		case <-ctx.Done():
			log.Println("Berhenti.")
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

func promptChannelID() string {
	fmt.Println("crest-trakteer belum punya Channel ID.")
	fmt.Println("Buka trakteer.id/manage/webhook/websocket, salin Channel ID, lalu tempel di bawah ini.")
	fmt.Print("Channel ID: ")
	reader := bufio.NewReader(os.Stdin)
	line, _ := reader.ReadString('\n')
	return strings.TrimSpace(line)
}

// promptControlToken meminta token kontrol Trakteer sekali, lalu
// pemanggil menyimpannya ke config. Nilai yang ditempel tidak pernah
// ditampilkan kembali.
func promptControlToken() string {
	fmt.Println("crest-trakteer belum punya token kontrol.")
	fmt.Println("Buka halaman Controls Trakteer (overlay.trakteer.id/control),")
	fmt.Println("salin token dari URL halaman itu (?token=...), lalu tempel di bawah ini.")
	fmt.Println("Token ini bisa mengontrol stream kamu, jangan dibagikan ke siapa pun.")
	fmt.Print("Token kontrol: ")
	reader := bufio.NewReader(os.Stdin)
	line, _ := reader.ReadString('\n')
	return strings.TrimSpace(line)
}

// writeLatestTip menyimpan tip terakhir sebagai JSON di sebelah config,
// supaya OBS atau tool lain bisa membacanya tanpa server. Kegagalan
// menulis file ini tidak menggagalkan notifikasi.
func writeLatestTip(configPath string, tip Tip) {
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
