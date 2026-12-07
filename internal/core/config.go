package core

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config disimpan lokal di PC pemakai saja. Tidak pernah dikirim ke mana pun
// dan tidak pernah masuk ke repo ini.
type Config struct {
	ChannelID string `json:"channel_id"`
	// ControlToken adalah token dari URL halaman Controls Trakteer
	// (overlay.trakteer.id/control?token=...). Siapa pun yang
	// memilikinya bisa mengontrol stream, jadi perlakukan seperti
	// password: hanya di config lokal, tidak pernah ditulis ke log.
	ControlToken string `json:"control_token,omitempty"`
	// Source adalah nama aplikasi yang tampil di Crest, sesuai aturan
	// per-app di Settings -> Notices -> Apps.
	Source string `json:"source"`
	// Debug menyalakan pencatatan debug.log (frame Pusher mentah dan
	// hasil pemanggilan crest-notify). Bisa di-toggle dari GUI dan
	// berlaku juga untuk CLI, selain flag --debug-log.
	Debug bool `json:"debug,omitempty"`
}

func DefaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "crest-trakteer", "config.json"), nil
}

// DecodeChannelID meniru TrakteerWS.register(): Channel ID dari halaman
// Trakteer adalah string base64, dan nilai hasil decode-lah yang dipakai
// sebagai suffix nama channel Pusher.
func DecodeChannelID(channelID string) (string, error) {
	trimmed := strings.TrimSpace(channelID)
	if trimmed == "" {
		return "", errors.New("channel ID kosong")
	}
	if len(trimmed) > 512 {
		return "", errors.New("channel ID terlalu panjang")
	}
	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		// Coba dengan padding yang diperbaiki, karena ada yang menyalin
		// tanpa "==" di akhir.
		padded := trimmed
		for len(padded)%4 != 0 {
			padded += "="
		}
		decoded, err = base64.StdEncoding.DecodeString(padded)
		if err != nil {
			return "", fmt.Errorf("channel ID bukan base64 yang valid: %w", err)
		}
	}
	result := strings.TrimSpace(string(decoded))
	if result == "" {
		return "", errors.New("channel ID hasil decode kosong")
	}
	if len(result) > 128 {
		return "", errors.New("channel ID hasil decode terlalu panjang")
	}
	// Suffix channel Pusher hanya boleh berisi karakter ini. Menolak
	// karakter lain mencegah channel aneh bila yang ditempel bukan
	// Channel ID Trakteer (misalnya URL atau token lain).
	for _, r := range result {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return "", fmt.Errorf("channel ID hasil decode mengandung karakter tidak valid: %q", r)
		}
	}
	return result, nil
}

func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if cfg.Source == "" {
		cfg.Source = "Trakteer"
	}
	return &cfg, nil
}

// writeFileAtomic menulis lewat file sementara di folder yang sama lalu
// rename, supaya pembaca (misalnya OBS yang membaca latest-tip.json)
// tidak pernah melihat file setengah tertulis bila exe mati di tengah
// penulisan atau PC mati mendadak.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func SaveConfig(path string, cfg *Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	// 0600: Channel ID hanya boleh dibaca pemilik akun di PC ini.
	return writeFileAtomic(path, data, 0o600)
}
