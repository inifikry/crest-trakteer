package core

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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
	// Versi manifest harus sama dengan versi dasar exe (0.2.1).
	// Versi lengkap rc hanya ditampilkan di dalam UI plugin, bukan
	// di manifest, karena Crest hanya menerima versi X.Y.Z polos.
	if m.Version != "0.2.1" {
		t.Errorf("versi plugin %q, want 0.2.1 (versi dasar exe)", m.Version)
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
	if !strings.Contains(string(html), `data-widget="music-box"`) {
		t.Errorf("index.html tidak punya tab Music Box")
	}
	// Baris versi di dalam UI plugin ("Trakteer Controls vX.Y.Z")
	// harus ada dan dikenali CheckPluginUIVersion. Penjaga bahwa
	// versi itu sama dengan versi lengkap exe ada di tes CLI dan
	// GUI (core tidak tahu versi exe).
	if m := regexp.MustCompile(`v(\d+\.\d+\.\d+(?:-rc\.\d+)?)`).FindStringSubmatch(string(html)); m == nil {
		t.Errorf("index.html tidak punya baris versi (Trakteer Controls vX.Y.Z)")
	} else if err := CheckPluginUIVersion(m[1]); err != nil {
		t.Error(err)
	}
	if err := CheckPluginUIVersion("9.9.9"); err == nil {
		t.Errorf("CheckPluginUIVersion menerima versi yang tidak ada di index.html")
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
	// Settingan widget bersarang di bawah `standalone` di respons
	// widget-settings; tanpa membacanya, semua flag bernilai
	// undefined dan tidak ada settingan yang diterapkan.
	if !strings.Contains(string(js), "standalone") {
		t.Errorf("app.js tidak membaca settingan widget dari standalone")
	}
	// Tab Music Box memakai endpoint kontrol musicbox-queue.
	if !strings.Contains(string(js), "musicbox-queue/control") {
		t.Errorf("app.js tidak memanggil kontrol Music Box")
	}
	// Tombol Replay di Latest Gift: hanya item tip (id alert-queue),
	// POST ke endpoint action item.
	if !strings.Contains(string(js), "alert-queue/items") || !strings.Contains(string(js), "isReplayable") {
		t.Errorf("app.js tidak punya tombol Replay di Latest Gift")
	}
}

func TestExportPlugin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := ExportPlugin(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"crest-plugin.json", "index.html", "app.js", "style.css"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("file hasil export hilang: %s", name)
		}
		want, _ := fs.ReadFile(pluginFiles, "crest-plugin/"+name)
		if string(got) != string(want) {
			t.Errorf("isi %s tidak sama dengan embed", name)
		}
	}
	// Export kedua harus idempotent dan memperbaiki file yang diubah.
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("rusak"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ExportPlugin(dir); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "app.js"))
	want, _ := fs.ReadFile(pluginFiles, "crest-plugin/app.js")
	if string(got) != string(want) {
		t.Errorf("export kedua tidak memperbaiki app.js")
	}
}
