package core

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed crest-plugin
var pluginFiles embed.FS

// DefaultPluginDir adalah folder plugin di samping config.json.
// Folder ini yang di-import sekali lewat Settings -> Plugins ->
// Folder di Crest. Crest menyalin isinya ke folder datanya sendiri,
// jadi update cukup dengan install ulang dari folder yang sama (data
// plugin, termasuk token kontrol, tetap tersimpan).
func DefaultPluginDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "plugin")
}

// ExportPlugin menulis semua file plugin yang ter-embed ke dir.
// File yang isinya sudah sama tidak ditulis ulang. Dipakai CLI dan
// GUI, supaya folder plugin selalu mengikuti versi exe yang
// terakhir dijalankan, mana pun yang dibuka.
func ExportPlugin(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries, err := fs.ReadDir(pluginFiles, "crest-plugin")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			return fmt.Errorf("subfolder di crest-plugin tidak didukung: %s", e.Name())
		}
		data, err := fs.ReadFile(pluginFiles, "crest-plugin/"+e.Name())
		if err != nil {
			return err
		}
		target := filepath.Join(dir, e.Name())
		if old, err := os.ReadFile(target); err == nil && bytes.Equal(old, data) {
			continue
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// pluginManifest adalah bentuk crest-plugin.json, dipakai untuk
// validasi di tes. Batas-batasnya mengikuti dokumentasi Crest.
type pluginManifest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Entry       string `json:"entry"`
	Permissions struct {
		Network []string `json:"network"`
		Storage bool     `json:"storage"`
	} `json:"permissions"`
	Size struct {
		W int `json:"w"`
		H int `json:"h"`
	} `json:"size"`
}

var pluginIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}[a-z0-9]$`)
var pluginVersionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// CheckPluginUIVersion memastikan baris versi di dalam UI plugin
// (index.html) menampilkan versi exe yang diberikan, mis.
// "0.2.0-rc.13" terkandung dalam "Trakteer Controls v0.2.0-rc.13".
// Manifest tetap memakai versi X.Y.Z polos karena Crest menolak
// suffix rc; versi lengkap hanya ditampilkan di dalam UI plugin.
func CheckPluginUIVersion(version string) error {
	data, err := fs.ReadFile(pluginFiles, "crest-plugin/index.html")
	if err != nil {
		return err
	}
	if !strings.Contains(string(data), version) {
		return fmt.Errorf("index.html tidak menampilkan versi exe %q", version)
	}
	return nil
}

func loadPluginManifest() (*pluginManifest, error) {
	data, err := fs.ReadFile(pluginFiles, "crest-plugin/crest-plugin.json")
	if err != nil {
		return nil, err
	}
	var m pluginManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if !pluginIDPattern.MatchString(m.ID) {
		return nil, fmt.Errorf("id plugin tidak valid: %q", m.ID)
	}
	if !pluginVersionPattern.MatchString(m.Version) {
		return nil, fmt.Errorf("versi plugin tidak valid: %q", m.Version)
	}
	if m.Size.W < 320 || m.Size.W > 740 || m.Size.H < 160 || m.Size.H > 540 {
		return nil, fmt.Errorf("ukuran plugin di luar batas: %dx%d", m.Size.W, m.Size.H)
	}
	if len(m.Permissions.Network) > 8 {
		return nil, fmt.Errorf("host network lebih dari 8")
	}
	return &m, nil
}
