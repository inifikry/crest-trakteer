package main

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
	// Source adalah nama aplikasi yang tampil di Crest, sesuai aturan
	// per-app di Settings -> Notices -> Apps.
	Source string `json:"source"`
}

func defaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "crest-trakteer", "config.json"), nil
}

// decodeChannelID meniru TrakteerWS.register(): Channel ID dari halaman
// Trakteer adalah string base64, dan nilai hasil decode-lah yang dipakai
// sebagai suffix nama channel Pusher.
func decodeChannelID(channelID string) (string, error) {
	trimmed := strings.TrimSpace(channelID)
	if trimmed == "" {
		return "", errors.New("channel ID kosong")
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
	return result, nil
}

func loadConfig(path string) (*Config, error) {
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

func saveConfig(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	// 0600: Channel ID hanya boleh dibaca pemilik akun di PC ini.
	return os.WriteFile(path, data, 0o600)
}
