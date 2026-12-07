package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/inifikry/crest-trakteer/internal/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const version = "0.2.0"

// App adalah jembatan antara jendela Wails dan core watcher. Semua
// method yang diekspor di sini bisa dipanggil dari frontend.
// Nilai rahasia (Channel ID, token kontrol) TIDAK PERNAH dikirim ke
// frontend: field di form selalu mulai kosong, dan nilai kosong saat
// Simpan berarti "biarkan yang tersimpan".
type App struct {
	ctx        context.Context
	configPath string
	cfg        *core.Config
	watcher    *core.Watcher

	mu       sync.Mutex
	logs     []string
	status   string
	tipCount int
	crestOK  bool
}

// NewApp creates a new App application struct
func NewApp() *App {
	return &App{status: "stopped"}
}

// startup is called when the app starts. The context is saved
// so we can call the runtime methods
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	path, err := core.DefaultConfigPath()
	if err == nil {
		a.configPath = path
		core.InitDebugLog(path, version, false)
		if cfg, err := core.LoadConfig(path); err == nil {
			a.cfg = cfg
		}
	}
	if a.cfg == nil {
		a.cfg = &core.Config{Source: "Trakteer"}
	}
	if _, err := core.FindCrestNotify(); err == nil {
		a.crestOK = true
	}
	a.appendLog("Aplikasi siap.")
	if strings.TrimSpace(a.cfg.ChannelID) == "" {
		a.appendLog("Channel ID belum diisi. Isi di Pengaturan lalu tekan Simpan.")
	}
	if !a.crestOK {
		a.appendLog("Peringatan: crest-notify tidak ditemukan. Notice tidak akan muncul sampai Crest terinstall.")
	}
}

// Status adalah ringkasan state untuk frontend. Tidak berisi nilai
// rahasia, hanya penanda sudah-diisi atau belum.
type Status struct {
	Version           string `json:"version"`
	Running           bool   `json:"running"`
	Status            string `json:"status"`
	ChannelConfigured bool   `json:"channelConfigured"`
	TokenConfigured   bool   `json:"tokenConfigured"`
	CrestNotifyFound  bool   `json:"crestNotifyFound"`
	ConfigPath        string `json:"configPath"`
	TipCount          int    `json:"tipCount"`
}

// GetVersion mengembalikan versi aplikasi.
func (a *App) GetVersion() string {
	return version
}

// GetStatus mengembalikan status aplikasi saat ini.
func (a *App) GetStatus() Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	running := a.watcher != nil && a.watcher.Running()
	return Status{
		Version:           version,
		Running:           running,
		Status:            a.status,
		ChannelConfigured: strings.TrimSpace(a.cfg.ChannelID) != "",
		TokenConfigured:   strings.TrimSpace(a.cfg.ControlToken) != "",
		CrestNotifyFound:  a.crestOK,
		ConfigPath:        a.configPath,
		TipCount:          a.tipCount,
	}
}

// GetLogs mengembalikan baris log yang tersimpan (maks 200 terakhir).
func (a *App) GetLogs() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, len(a.logs))
	copy(out, a.logs)
	return out
}

// SaveConfig menyimpan Channel ID dan/atau token kontrol baru ke
// config.json yang sama dengan CLI (0600). Nilai kosong berarti
// biarkan yang sudah tersimpan. Channel ID baru divalidasi dulu.
func (a *App) SaveConfig(channelID, controlToken string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if strings.TrimSpace(channelID) != "" {
		if _, err := core.DecodeChannelID(channelID); err != nil {
			return fmt.Errorf("Channel ID tidak valid: %v", err)
		}
		a.cfg.ChannelID = strings.TrimSpace(channelID)
	}
	if strings.TrimSpace(controlToken) != "" {
		a.cfg.ControlToken = strings.TrimSpace(controlToken)
	}
	if err := core.SaveConfig(a.configPath, a.cfg); err != nil {
		return err
	}
	a.appendLogLocked("Pengaturan tersimpan.")
	if a.watcher != nil && a.watcher.Running() {
		a.appendLogLocked("Watcher masih memakai Channel ID lama. Berhenti lalu Mulai lagi bila Channel ID diubah.")
	}
	return nil
}

// StartWatcher memulai watcher. Gagal bila Channel ID belum diisi
// atau watcher sudah jalan.
func (a *App) StartWatcher() error {
	a.mu.Lock()
	if a.watcher != nil && a.watcher.Running() {
		a.mu.Unlock()
		return errors.New("watcher sudah jalan")
	}
	channelID := strings.TrimSpace(a.cfg.ChannelID)
	if channelID == "" {
		a.mu.Unlock()
		return errors.New("Channel ID belum diisi. Isi dulu di Pengaturan.")
	}
	decoded, err := core.DecodeChannelID(channelID)
	if err != nil {
		a.mu.Unlock()
		return fmt.Errorf("Channel ID tidak valid: %v", err)
	}
	core.SetMaskedID(decoded)
	if _, err := core.FindCrestNotify(); err != nil {
		a.appendLogLocked("Peringatan: crest-notify tidak ditemukan. Notice tidak akan muncul sampai Crest terinstall.")
	}
	handler := func(ev core.Event) { a.handleEvent(ev) }
	w := core.NewWatcher(decoded, a.cfg.Source, a.configPath, handler)
	a.watcher = w
	a.mu.Unlock()
	w.Start()
	return nil
}

// StopWatcher menghentikan watcher bila sedang jalan.
func (a *App) StopWatcher() {
	a.mu.Lock()
	w := a.watcher
	a.mu.Unlock()
	if w != nil {
		w.Stop()
	}
}

// TestNotify mengirim satu notice tes lewat crest-notify.
func (a *App) TestNotify() error {
	if err := core.RunCrestNotify(context.Background(), "Traktiran baru", "-b", "Budi • 3 Kopi • Rp30.000", "-s", "Trakteer"); err != nil {
		return err
	}
	a.appendLog("Notifikasi tes terkirim.")
	return nil
}

// SendControl mengirim satu perintah kontrol overlay ke Trakteer
// memakai token yang tersimpan. Mengembalikan pesan server bila ada.
func (a *App) SendControl(widget, action string) (string, error) {
	a.mu.Lock()
	token := a.cfg.ControlToken
	a.mu.Unlock()
	if strings.TrimSpace(token) == "" {
		return "", errors.New("Token kontrol belum diisi. Isi dulu di Pengaturan.")
	}
	msg, err := core.SendControl(context.Background(), widget, action, token)
	if err != nil {
		return "", err
	}
	a.appendLog(fmt.Sprintf("Perintah %s (%s) terkirim.", action, widget))
	return msg, nil
}

// handleEvent meneruskan event watcher ke log dan ke frontend.
// Log verbose diabaikan supaya log GUI tetap ramah seperti CLI.
// Event tip hanya menaikkan penghitung: nama supporter dan nominal
// tidak ditampilkan, sama seperti aturan log CLI.
func (a *App) handleEvent(ev core.Event) {
	switch ev.Kind {
	case "log":
		if ev.Level == "verbose" {
			return
		}
		a.appendLog(ev.Message)
	case "status":
		a.mu.Lock()
		a.status = ev.Status
		a.mu.Unlock()
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "status", ev.Status)
		}
	case "tip":
		a.mu.Lock()
		a.tipCount++
		count := a.tipCount
		isTest := ev.Tip != nil && ev.Tip.IsTest
		a.mu.Unlock()
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "tip", map[string]interface{}{
				"count":  count,
				"isTest": isTest,
			})
		}
	}
}

func (a *App) appendLog(msg string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.appendLogLocked(msg)
}

func (a *App) appendLogLocked(msg string) {
	line := time.Now().Format("15:04:05") + " " + msg
	a.logs = append(a.logs, line)
	if len(a.logs) > 200 {
		a.logs = append([]string{}, a.logs[len(a.logs)-200:]...)
	}
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "log", line)
	}
}
