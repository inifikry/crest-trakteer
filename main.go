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
//
// Logika inti (config, watcher, notify, kontrol) tinggal di
// internal/core, supaya dipakai bersama oleh CLI ini dan aplikasi
// GUI di gui/.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/inifikry/crest-trakteer/internal/core"
)

const version = "0.2.1"

// preRelease diisi saat kandidat uji, mis. "rc.4", supaya --version
// dan GUI menampilkan versi lengkap (0.2.1-rc.1). Kosongkan ("")
// untuk rilis final. const version di atas tetap versi dasar, karena
// pengecekan CI membandingkannya dengan tag tanpa suffix -rc.
const preRelease = "rc.2"

func fullVersion() string {
	if preRelease == "" {
		return version
	}
	return version + "-" + preRelease
}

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
	core.Verbose = *verboseFlag

	if *versionFlag {
		fmt.Printf("crest-trakteer %s\n", fullVersion())
		return
	}

	log.SetFlags(log.LstdFlags)

	configPath := *configFlag
	if configPath == "" {
		var err error
		configPath, err = core.DefaultConfigPath()
		if err != nil {
			log.Fatalf("tidak bisa menentukan path config: %v", err)
		}
	}
	core.InitDebugLog(configPath, fullVersion(), *debugFlag)
	defer core.CloseDebugLog()
	if *debugFlag {
		log.Println("Mode debug menyala: semua pesan Trakteer dicatat ke debug.log di folder config.")
	}

	if *testNotify {
		// Kartu tes memakai format yang sama dengan tip asli,
		// termasuk contoh pesan dukungan di baris kedua.
		tip := core.Tip{SupporterName: "Budi", Unit: "Kopi", Quantity: 3, Price: 30000, SupporterMessage: "Semangat terus, bang!", IsTest: true}
		if err := core.NotifyTip(context.Background(), "Trakteer", tip); err != nil {
			log.Fatalf("tes crest-notify gagal: %v", err)
		}
		log.Println("tes crest-notify terkirim. Cek notch Crest (dan pastikan Live notices menyala dan Windows Do Not Disturb mati).")
		return
	}

	cfg, err := core.LoadConfig(configPath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Fatalf("tidak bisa membaca config: %v", err)
		}
		cfg = &core.Config{Source: "Trakteer"}
	}

	// Mode debug dari config ikut berlaku, selain flag --debug-log.
	if cfg.Debug {
		core.SetDebugLog(true, configPath, fullVersion())
	}

	// Folder plugin Crest selalu ditulis ulang dari file yang
	// ter-embed di exe, supaya folder yang di-import di Crest tidak
	// ketinggalan versi. Crest menyalin folder ini saat install,
	// jadi file di sini aman ditimpa.
	pluginDir := core.DefaultPluginDir(configPath)
	if err := core.ExportPlugin(pluginDir); err != nil {
		log.Printf("peringatan: folder plugin gagal ditulis: %v", err)
	} else if verbose {
		log.Printf("folder plugin diperbarui: %s", pluginDir)
	}
	if *exportPluginFlag != "" {
		if err := core.ExportPlugin(*exportPluginFlag); err != nil {
			log.Fatalf("gagal menulis folder plugin: %v", err)
		}
		log.Printf("Folder plugin ditulis ke %s. Import lewat Settings -> Plugins -> Folder di Crest.", *exportPluginFlag)
		return
	}

	// Mode satu perintah kontrol: kirim ke Trakteer lalu keluar, tanpa
	// menjalankan watcher. Token kontrol tidak pernah ditulis ke log.
	if *controlKeyFlag != "" {
		cfg.ControlToken = strings.TrimSpace(*controlKeyFlag)
		if err := core.SaveConfig(configPath, cfg); err != nil {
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
			if err := core.SaveConfig(configPath, cfg); err != nil {
				log.Fatalf("tidak bisa menyimpan config: %v", err)
			}
			log.Println("Token kontrol tersimpan.")
		}
		msg, err := core.SendControl(context.Background(), *widgetFlag, strings.ToLower(strings.TrimSpace(*controlFlag)), cfg.ControlToken)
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
		if err := core.SaveConfig(configPath, cfg); err != nil {
			log.Fatalf("tidak bisa menyimpan config: %v", err)
		}
		log.Println("Channel ID tersimpan.")
	}

	decodedID, err := core.DecodeChannelID(cfg.ChannelID)
	if err != nil {
		log.Fatalf("Channel ID tidak valid: %v", err)
	}
	core.SetMaskedID(decodedID)
	core.DebugLogf("Channel ID ter-decode, panjang %d karakter (disensor di log).", len(decodedID))

	if _, err := core.FindCrestNotify(); err != nil {
		log.Println("Peringatan: crest-notify tidak ditemukan. Notice tidak akan muncul sampai Crest terinstall.")
		log.Println("Pastikan Crest terinstall dan Live notices menyala di Settings -> Notices.")
	} else if verbose {
		log.Printf("crest-notify ditemukan.")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	handler := func(ev core.Event) {
		if ev.Kind != "log" {
			return
		}
		if ev.Level == "verbose" {
			if verbose {
				log.Println(ev.Message)
			}
			return
		}
		log.Println(ev.Message)
	}
	watcher := core.NewWatcher(decodedID, cfg.Source, configPath, handler)
	watcher.SetControlToken(cfg.ControlToken)

	log.Printf("crest-trakteer %s jalan. (Ctrl+C untuk berhenti)", fullVersion())
	watcher.Start()
	<-ctx.Done()
	watcher.Stop()
	watcher.Wait()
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
