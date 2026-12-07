// Command crest-trakteer adalah watcher lokal untuk Windows: membaca tip
// Trakteer lewat WebSocket (Laravel Echo / Pusher, channel publik) lalu
// meneruskannya ke Crest lewat crest-notify.exe.
//
// Semua jalan di lokal. Tidak ada server, tidak ada data yang dikirim
// ke pihak ketiga selain koneksi WebSocket ke socket.trakteer.id dan
// pemanggilan crest-notify di PC ini.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const version = "0.1.1"

var verbose bool

func main() {
	var (
		channelFlag = flag.String("channel", "", "Channel ID Trakteer (base64, dari trakteer.id/manage/webhook/websocket)")
		configFlag  = flag.String("config", "", "Path config.json (default: %APPDATA%\\crest-trakteer\\config.json)")
		testNotify  = flag.Bool("test-notify", false, "Kirim satu notice tes lewat crest-notify lalu keluar")
		verboseFlag = flag.Bool("verbose", false, "Log lebih detail")
		versionFlag = flag.Bool("version", false, "Tampilkan versi lalu keluar")
	)
	flag.Parse()
	verbose = *verboseFlag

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
			log.Fatalf("tidak bisa membaca config %s: %v", configPath, err)
		}
		cfg = &Config{Source: "Trakteer"}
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
			log.Fatalf("tidak bisa menyimpan config %s: %v", configPath, err)
		}
		log.Printf("Channel ID tersimpan di %s", configPath)
	}

	decodedID, err := decodeChannelID(cfg.ChannelID)
	if err != nil {
		log.Fatalf("Channel ID tidak valid: %v", err)
	}

	if _, err := findCrestNotify(); err != nil {
		log.Printf("peringatan: %v. Notice tidak akan muncul sampai crest-notify ditemukan.", err)
		log.Println("Pastikan Crest terinstall dan Live notices menyala di Settings -> Notices.")
	} else {
		log.Println("crest-notify ditemukan.")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	burst := newBurstTracker(20 * time.Second)
	onTip := func(tip Tip) {
		log.Printf("tip masuk: %s • %d %s • Rp%s", tip.SupporterName, tip.Quantity, tip.Unit, formatIDR(tip.Price))
		writeLatestTip(configPath, tip)
		if burst.handle(tip) {
			count, total := burst.burstStats()
			if err := notifyBurst(ctx, cfg.Source, count, total); err != nil {
				log.Printf("gagal kirim notice agregat: %v", err)
			}
			updatePart(ctx, count, total)
			return
		}
		if err := notifyTip(ctx, cfg.Source, tip); err != nil {
			log.Printf("gagal kirim notice: %v", err)
			return
		}
		updatePart(ctx, 1, tip.Price)
	}

	log.Printf("crest-trakteer %s jalan. Menunggu tip Trakteer... (Ctrl+C untuk berhenti)", version)
	backoff := 2 * time.Second
	for {
		if ctx.Err() != nil {
			log.Println("berhenti.")
			return
		}
		err := connectAndListen(decodedID, onTip)
		if ctx.Err() != nil {
			log.Println("berhenti.")
			return
		}
		log.Printf("koneksi terputus: %v. Mencoba lagi dalam %s...", err, backoff)
		select {
		case <-ctx.Done():
			log.Println("berhenti.")
			return
		case <-time.After(backoff):
		}
		if backoff < 60*time.Second {
			backoff *= 2
			if backoff > 60*time.Second {
				backoff = 60 * time.Second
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

// writeLatestTip menyimpan tip terakhir sebagai JSON di sebelah config,
// supaya OBS atau tool lain bisa membacanya tanpa server. Kegagalan
// menulis file ini tidak menggagalkan notifikasi.
func writeLatestTip(configPath string, tip Tip) {
	dir := filepath.Dir(configPath)
	data, err := json.MarshalIndent(tip, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "latest-tip.json"), data, 0o600)
}
