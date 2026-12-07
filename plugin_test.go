package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginManifest(t *testing.T) {
	m, err := loadPluginManifest()
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "trakteer-controls" {
		t.Errorf("id = %q", m.ID)
	}
	if m.Version != version {
		t.Errorf("versi plugin %q tidak sama dengan versi exe %q", m.Version, version)
	}
	if m.Entry != "index.html" {
		t.Errorf("entry = %q", m.Entry)
	}
	found := false
	for _, h := range m.Permissions.Network {
		if h == "ws.trakteer.id" {
			found = true
		}
		if strings.Contains(h, "localhost") || strings.Contains(h, "127.") {
			t.Errorf("host tidak boleh localhost: %q", h)
		}
	}
	if !found {
		t.Errorf("ws.trakteer.id tidak ada di permissions.network: %v", m.Permissions.Network)
	}
	if !m.Permissions.Storage {
		t.Errorf("storage harus true (untuk token kontrol)")
	}
	// Semua file yang dirujuk halaman harus ada di folder embed.
	for _, name := range []string{"index.html", "app.js", "style.css"} {
		if _, err := fs.ReadFile(pluginFiles, "crest-plugin/"+name); err != nil {
			t.Errorf("file plugin hilang: %s", name)
		}
	}
	html, _ := fs.ReadFile(pluginFiles, "crest-plugin/index.html")
	if !strings.Contains(string(html), "app.js") || !strings.Contains(string(html), "style.css") {
		t.Errorf("index.html tidak merujuk app.js/style.css")
	}
	if strings.Contains(string(html), "onclick") || strings.Contains(string(html), "<script>") {
		t.Errorf("index.html memakai inline script/handler yang dilarang Crest")
	}
	if !strings.Contains(string(html), "Latest Gift") || !strings.Contains(string(html), "gift-list") {
		t.Errorf("index.html tidak punya tab Latest Gift")
	}
	if strings.Contains(string(html), `data-widget="soundboard"`) {
		t.Errorf("index.html masih berisi tab Soundboard yang sudah diganti Latest Gift")
	}
	if !strings.Contains(string(html), "gift-updated") {
		t.Errorf("index.html tidak punya penanda jam terakhir diperbarui")
	}
	js, _ := fs.ReadFile(pluginFiles, "crest-plugin/app.js")
	if !strings.Contains(string(js), "activity-items") || !strings.Contains(string(js), "stream_key") {
		t.Errorf("app.js tidak memuat riwayat dari activity-items")
	}
	// Entri aksi "soundboard" (tombol tab Soundboard) harus sudah
	// hilang; kata soundboard sendiri masih boleh muncul di peta
	// saklar tampil settingan widget (showSoundboard).
	if strings.Contains(string(js), `"soundboard": [`) {
		t.Errorf("app.js masih berisi tombol Soundboard yang sudah diganti tab Latest Gift")
	}
	// Item activity-items adalah feed item: datanya di payload/at,
	// bukan di field atas item antrean mentah.
	if !strings.Contains(string(js), "templateKey") || !strings.Contains(string(js), "payload") {
		t.Errorf("app.js tidak membaca bentuk feed item activity-items (templateKey/payload)")
	}
	if !strings.Contains(string(js), "Terakhir diperbarui") || !strings.Contains(string(js), "gift-updated") {
		t.Errorf("app.js tidak menampilkan jam terakhir diperbarui")
	}
	// Latest Gift mengikuti settingan widget Activity Trakteer.
	if !strings.Contains(string(js), "widget-settings") || !strings.Contains(string(js), "activityTemplates") {
		t.Errorf("app.js tidak mengikuti settingan widget Activity")
	}
	if !strings.Contains(string(js), "showSupport") || !strings.Contains(string(js), "displayFormat") || !strings.Contains(string(js), "visibleItemCount") {
		t.Errorf("app.js tidak menerapkan saklar tampil/format/jumlah dari settingan widget")
	}
}

func TestExportPlugin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := exportPlugin(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "app.js", "style.css"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("file hasil export hilang: %s", name)
		}
		want, _ := fs.ReadFile(pluginFiles, "crest-plugin/"+name)
		if string(got) != string(want) {
			t.Errorf("isi %s tidak sama dengan embed", name)
		}
	}
	// crest-plugin.json yang di-export memakai versi lengkap exe
	// (mis. 0.2.0-rc.11), bukan versi dasar di embed.
	got, err := os.ReadFile(filepath.Join(dir, "crest-plugin.json"))
	if err != nil {
		t.Fatalf("crest-plugin.json hasil export hilang: %v", err)
	}
	var m pluginManifest
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatalf("crest-plugin.json hasil export tidak valid: %v", err)
	}
	if m.Version != fullVersion() {
		t.Errorf("versi plugin hasil export %q, want %q", m.Version, fullVersion())
	}
	// Export kedua harus idempotent dan memperbaiki file yang diubah.
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("rusak"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := exportPlugin(dir); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(filepath.Join(dir, "app.js"))
	want, _ := fs.ReadFile(pluginFiles, "crest-plugin/app.js")
	if string(got) != string(want) {
		t.Errorf("export kedua tidak memperbaiki app.js")
	}
}
