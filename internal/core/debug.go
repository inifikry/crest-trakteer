package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Mode debug: semua frame Pusher mentah dicatat ke debug.log di folder
// config, supaya payload asli Trakteer bisa diperiksa tanpa menebak.
// Channel ID disensor dulu (diganti "***") sebelum ditulis, jadi file
// log ini aman dibagikan.

var (
	debugFile *os.File
	debugMu   sync.Mutex
	maskedID  string // decoded Channel ID, untuk disensor dari log
)

// SetMaskedID mengatur nilai yang disensor dari debug.log (decoded
// Channel ID). Dipanggil setelah Channel ID berhasil di-decode.
func SetMaskedID(id string) {
	maskedID = id
}

// InitDebugLog membuka debug.log di folder config bila enabled.
// Bila file sudah lebih dari 5 MB, dipindah ke debug.log.old.
func InitDebugLog(configPath, version string, enabled bool) {
	if !enabled {
		return
	}
	dir := filepath.Dir(configPath)
	path := filepath.Join(dir, "debug.log")
	// Rotasi sederhana: bila log sudah lebih dari 5 MB, pindahkan ke
	// debug.log.old supaya file tidak tumbuh tanpa batas.
	if info, err := os.Stat(path); err == nil && info.Size() > 5<<20 {
		_ = os.Remove(filepath.Join(dir, "debug.log.old"))
		_ = os.Rename(path, filepath.Join(dir, "debug.log.old"))
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	debugFile = f
	DebugLogf("=== debug mulai %s, crest-trakteer %s ===", time.Now().Format(time.RFC3339), version)
}

func CloseDebugLog() {
	if debugFile != nil {
		DebugLogf("=== debug selesai ===")
		debugFile.Close()
	}
}

func DebugLogf(format string, args ...interface{}) {
	if debugFile == nil {
		return
	}
	msg := fmt.Sprintf(format, args...)
	if maskedID != "" {
		msg = strings.ReplaceAll(msg, maskedID, "***")
	}
	debugMu.Lock()
	defer debugMu.Unlock()
	fmt.Fprintf(debugFile, "%s %s\n", time.Now().Format("15:04:05"), msg)
}

// debugLogFrame mencatat satu frame Pusher mentah apa adanya (setelah
// disensor), beserta nama event-nya supaya gampang dibaca.
func debugLogFrame(raw []byte) {
	if debugFile == nil {
		return
	}
	event := frameEventName(raw)
	DebugLogf("FRAME event=%s raw=%s", event, strings.TrimSpace(string(raw)))
}

func frameEventName(raw []byte) string {
	var msg struct {
		Event string `json:"event"`
	}
	// Sengaja abaikan error: bila frame bukan JSON, event-nya "bukan-json".
	if err := json.Unmarshal(raw, &msg); err != nil || msg.Event == "" {
		return "bukan-json"
	}
	return msg.Event
}
