package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/inifikry/crest-trakteer/internal/core"
)

func newTestApp(t *testing.T) (*App, string) {
	t.Helper()
	app := NewApp()
	path := filepath.Join(t.TempDir(), "config.json")
	app.configPath = path
	app.cfg = &core.Config{Source: "Trakteer"}
	return app, path
}

func TestGetVersion(t *testing.T) {
	app, _ := newTestApp(t)
	if got := app.GetVersion(); got != "0.2.0-rc.13" {
		t.Errorf("GetVersion = %q, want 0.2.0-rc.13", got)
	}
}

// TestPluginUIVersion memastikan baris versi di dalam UI plugin
// menampilkan versi lengkap exe ini (mis. 0.2.0-rc.13).
func TestPluginUIVersion(t *testing.T) {
	app, _ := newTestApp(t)
	if err := core.CheckPluginUIVersion(app.GetVersion()); err != nil {
		t.Error(err)
	}
}

func TestSetDebug(t *testing.T) {
	app, _ := newTestApp(t)
	if err := app.SetDebug(true); err != nil {
		t.Fatal(err)
	}
	if !app.GetStatus().Debug {
		t.Error("SetDebug(true) seharusnya menyalakan debug")
	}
	cfg, err := core.LoadConfig(app.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Debug {
		t.Error("debug tidak tersimpan di config")
	}
	if err := app.SetDebug(false); err != nil {
		t.Fatal(err)
	}
	if app.GetStatus().Debug {
		t.Error("SetDebug(false) seharusnya mematikan debug")
	}
}

func TestGetStatusFieldStates(t *testing.T) {
	app, _ := newTestApp(t)
	st := app.GetStatus()
	if st.ChannelState != "empty" || st.TokenState != "empty" {
		t.Errorf("state awal = %q/%q, want empty/empty", st.ChannelState, st.TokenState)
	}
	// Channel ID valid (base64) dan token diawali trv2-.
	encoded := base64.StdEncoding.EncodeToString([]byte("test-dummy-123"))
	app.cfg.ChannelID = encoded
	app.cfg.ControlToken = "trv2-contoh-token-panjang"
	st = app.GetStatus()
	if st.ChannelState != "valid" || st.TokenState != "valid" {
		t.Errorf("state valid = %q/%q, want valid/valid", st.ChannelState, st.TokenState)
	}
	// Channel ID bukan base64 dan token asal tempel.
	app.cfg.ChannelID = "!!!bukan-base64!!!"
	app.cfg.ControlToken = "asal-tempel"
	st = app.GetStatus()
	if st.ChannelState != "invalid" || st.TokenState != "invalid" {
		t.Errorf("state invalid = %q/%q, want invalid/invalid", st.ChannelState, st.TokenState)
	}
}

func TestSaveConfigValidation(t *testing.T) {
	app, _ := newTestApp(t)
	// Channel ID bukan base64: ditolak, tidak ada yang tersimpan.
	if err := app.SaveConfig("!!!bukan-base64!!!", ""); err == nil {
		t.Error("Channel ID tidak valid seharusnya ditolak")
	}
	if st := app.GetStatus(); st.ChannelConfigured {
		t.Error("Channel ID tidak valid tidak boleh tersimpan")
	}
	// Channel ID valid (dummy) + token dummy: tersimpan.
	encoded := base64.StdEncoding.EncodeToString([]byte("test-dummy-123"))
	if err := app.SaveConfig(encoded, "trv2-test-dummy-token"); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	// Nilai kosong berarti biarkan yang tersimpan.
	if err := app.SaveConfig("", ""); err != nil {
		t.Fatalf("SaveConfig kosong: %v", err)
	}
	if st := app.GetStatus(); !st.ChannelConfigured || !st.TokenConfigured {
		t.Errorf("status = %+v, want channel+token configured", st)
	}
}

func TestSaveConfigPersists0600(t *testing.T) {
	app, path := newTestApp(t)
	encoded := base64.StdEncoding.EncodeToString([]byte("test-dummy-123"))
	if err := app.SaveConfig(encoded, "trv2-test-dummy-token"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows tidak mengenal bit permission Unix: os.WriteFile
	// dengan 0600 tetap menghasilkan 0666. Di sana file
	// dilindungi oleh ACL folder %APPDATA% milik pemakai sendiri,
	// jadi cek 0600 hanya berlaku di Unix.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("config perm = %o, want 0600", info.Mode().Perm())
	}
	cfg, err := core.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ChannelID != encoded || cfg.ControlToken != "trv2-test-dummy-token" {
		t.Errorf("config tersimpan = %+v", cfg)
	}
}

func TestStartWatcherNeedsChannelID(t *testing.T) {
	app, _ := newTestApp(t)
	if err := app.StartWatcher(); err == nil {
		t.Error("StartWatcher tanpa Channel ID seharusnya gagal")
	} else if !strings.Contains(err.Error(), "Channel ID belum diisi") {
		t.Errorf("error = %q", err)
	}
	// Berhenti saat tidak jalan tidak boleh panik.
	app.StopWatcher()
}

func TestGetLogs(t *testing.T) {
	app, _ := newTestApp(t)
	encoded := base64.StdEncoding.EncodeToString([]byte("test-dummy-123"))
	if err := app.SaveConfig(encoded, ""); err != nil {
		t.Fatal(err)
	}
	logs := app.GetLogs()
	found := false
	for _, line := range logs {
		if strings.Contains(line, "Pengaturan tersimpan.") {
			found = true
		}
		// Log tidak boleh berisi nilai rahasia.
		if strings.Contains(line, encoded) || strings.Contains(line, "test-dummy-123") {
			t.Errorf("log membocorkan Channel ID: %q", line)
		}
	}
	if !found {
		t.Errorf("log tidak berisi konfirmasi simpan: %v", logs)
	}
}
