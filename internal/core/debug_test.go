package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetDebugLogToggle(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	// Mati: tidak ada file dibuat.
	SetDebugLog(false, cfgPath, "test")
	if _, err := os.Stat(filepath.Join(dir, "debug.log")); !os.IsNotExist(err) {
		t.Error("debug.log tidak boleh dibuat saat debug mati")
	}
	// Nyala: file dibuat dan baris tercatat.
	SetDebugLog(true, cfgPath, "test")
	DebugLogf("baris tes %d", 1)
	// Panggil ulang dengan nilai sama: tidak boleh membuka file kedua.
	SetDebugLog(true, cfgPath, "test")
	DebugLogf("baris tes %d", 2)
	SetDebugLog(false, cfgPath, "test")
	// Mati lagi: baris tidak tercatat.
	DebugLogf("baris tes %d", 3)
	data, err := os.ReadFile(filepath.Join(dir, "debug.log"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, "baris tes 1") || !strings.Contains(s, "baris tes 2") {
		t.Errorf("debug.log kehilangan baris: %q", s)
	}
	if strings.Contains(s, "baris tes 3") {
		t.Errorf("baris setelah debug mati ikut tercatat: %q", s)
	}
}
