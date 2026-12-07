package core

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// FindCrestNotify mencari crest-notify.exe. Urutannya sengaja jalur
// yang sudah dikenal dulu, baru PATH: exe dari PATH yang tidak dikenal
// tidak boleh mengalahkan lokasi resmi Crest.
// 1. %LOCALAPPDATA%\Microsoft\WindowsApps\crest-notify.exe (versi Store),
// 2. %LOCALAPPDATA%\Crest\crest-notify.exe (versi installer),
// 3. yang ada di PATH.
func FindCrestNotify() (string, error) {
	if runtime.GOOS == "windows" {
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData != "" {
			candidates := []string{
				filepath.Join(localAppData, "Microsoft", "WindowsApps", "crest-notify.exe"),
				filepath.Join(localAppData, "Crest", "crest-notify.exe"),
			}
			for _, candidate := range candidates {
				if _, err := os.Stat(candidate); err == nil {
					return candidate, nil
				}
			}
		}
	}
	if path, err := exec.LookPath("crest-notify"); err == nil {
		return path, nil
	}
	if runtime.GOOS != "windows" {
		return "", fmt.Errorf("crest-notify hanya ada di Windows")
	}
	return "", fmt.Errorf("crest-notify tidak ditemukan di lokasi Crest maupun di PATH")
}

func RunCrestNotify(ctx context.Context, args ...string) error {
	path, err := FindCrestNotify()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	// Sembunyikan jendela console anak di Windows (di GUI, tanpa
	// ini jendela cmd berkedip tiap kali crest-notify dipanggil).
	hideChildWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		// Hasil pengiriman dicatat di debug.log (bila mode debug
		// menyala), supaya kegagalan seperti exit 3 bisa dilacak
		// tanpa menebak. Isi body sudah ada di debug.log lewat
		// TIP TERBACA, jadi mencatat args di sini konsisten.
		DebugLogf("NOTIFY GAGAL: args=%v err=%v output=%s", args, err, strings.TrimSpace(string(out)))
		return fmt.Errorf("crest-notify gagal: %w (output: %s)", err, strings.TrimSpace(string(out)))
	}
	DebugLogf("NOTIFY terkirim: args=%v", args)
	if Verbose {
		log.Printf("crest-notify: %v -> %s", args, strings.TrimSpace(string(out)))
	}
	return nil
}

// NotifyTip mengirim satu kartu notice untuk satu tip.
func NotifyTip(ctx context.Context, source string, tip Tip) error {
	title := "Traktiran baru"
	if tip.IsTest {
		title = "Tes Traktiran"
	}
	body := FormatTipBody(tip)
	return RunCrestNotify(ctx, title, "-b", body, "-s", source)
}

// NotifyReplay mengirim satu kartu notice untuk satu replay dari
// halaman Controls (jalur WebSocket overlay). Judulnya menandai
// replay dengan jelas; bodinya memakai format tip yang sama.
// Replay tidak digabung ke burst dan tidak memperbarui part,
// supaya tiap replay tampil sebagai kartunya sendiri.
func NotifyReplay(ctx context.Context, source string, tip Tip) error {
	body := FormatTipBody(tip)
	return RunCrestNotify(ctx, "Replay traktiran", "-b", body, "-s", source)
}

// NotifyBurst mengirim satu kartu agregat yang menimpa kartu sebelumnya
// (pakai -r trakteer), supaya burst tip tidak menumpuk jadi banyak kartu.
func NotifyBurst(ctx context.Context, source string, count int, total int64) error {
	body := fmt.Sprintf("%d tip baru • Rp%s", count, FormatIDR(total))
	return RunCrestNotify(ctx, "Traktiran baru", "-b", body, "-s", source, "-r", "trakteer")
}

// UpdatePart memperbarui bagian kecil di baris notch yang tertutup.
// Ini butuh "Script parts (crest-notify)" menyala di Settings -> Display.
// Kegagalan di sini sengaja diabaikan: ini bonus, bukan jalur utama.
func UpdatePart(ctx context.Context, count int, total int64) {
	text := fmt.Sprintf("%d baru • Rp%s", count, FormatIDR(total))
	_ = RunCrestNotify(ctx, "part", "trakteer", text, "-i", "coffee", "-o", "notices")
}

// burstTracker memutuskan apakah tip ini dikirim satu-satu atau digabung.
// Aturan: 3 tip pertama dalam 20 detik dikirim satu-satu. Tip ke-4 dan
// seterusnya dalam jendela yang sama digabung jadi satu kartu agregat.
type burstTracker struct {
	mu         sync.Mutex
	window     time.Duration
	recent     []time.Time
	burstCount int
	burstTotal int64
}

func newBurstTracker(window time.Duration) *burstTracker {
	return &burstTracker{window: window}
}

// handle mengembalikan true bila tip sudah ditangani sebagai burst,
// false bila tip harus dikirim satu-satu seperti biasa.
func (b *burstTracker) Handle(tip Tip) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-b.window)
	kept := b.recent[:0]
	for _, t := range b.recent {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	b.recent = kept
	b.recent = append(b.recent, now)
	if len(b.recent) <= 3 {
		b.burstCount = 0
		b.burstTotal = 0
		return false
	}
	b.burstCount++
	b.burstTotal += tip.Price
	return true
}

func (b *burstTracker) BurstStats() (int, int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.burstCount, b.burstTotal
}

func (b *burstTracker) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recent = nil
	b.burstCount = 0
	b.burstTotal = 0
}
