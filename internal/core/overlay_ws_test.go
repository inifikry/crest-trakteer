package core

import (
	"strings"
	"testing"
	"time"
)

// Frame contoh di bawah ini meniru bentuk asli pesan WebSocket overlay
// dari log ws-sniffer 7 Des 2026 (dua klik Replay), tapi isinya
// dianonimkan (Budi, Kopi) supaya tidak ada data asli di repo.

const overlayPlayMediaShare = `{"type":"media-share-queue:play","widget_type":"media-share","item":{"id":256753,"creator_id":1021674,"widget_type":"media-share","source_type":"tip","source_id":20871581,"supporter_name":"Budi","is_anonym":true,"quantity":1,"price":2000,"unit_name":"Kopi","support_message":null,"media_type":"media_share","media_payload":{"video":{"id":"92ydUdqWE1g","start":96,"duration":10}},"status":"playing","duration":5,"media_duration":10,"is_supporter_hidden":false,"is_message_hidden":false,"sort_key":"~aO","queued_at":"2026-11-17T10:19:15.000Z","played_at":"2026-11-17T10:22:54.000Z"},"forcePlay":true,"_ts":1796660934732}`

const overlayPlayAlert = `{"type":"alert-queue:play","widget_type":"alert-box","item":{"id":256756,"creator_id":1021674,"widget_type":"alert-box","source_type":"tip","source_id":20871601,"supporter_name":"Budi","is_anonym":false,"quantity":2.5,"price":5000,"unit_name":"Kopi","support_message":"Semangat terus!","media_type":"media_share","media_payload":{"video":{"id":"2b1IexhKPz4","start":0,"duration":25}},"status":"playing","duration":5,"media_duration":25,"is_supporter_hidden":false,"is_message_hidden":false,"sort_key":"~a7","queued_at":"2026-11-17T10:20:45.000Z","played_at":"2026-12-07T15:57:17.000Z"},"forcePlay":true,"_ts":1796661032398}`

func TestParseOverlayMessage(t *testing.T) {
	// Play media-share (replay): item terbaca lengkap, forcePlay true.
	ev, err := parseOverlayMessage([]byte(overlayPlayMediaShare))
	if err != nil {
		t.Fatalf("play media-share gagal dibaca: %v", err)
	}
	if ev.kind != overlayPlay {
		t.Fatalf("kind = %v, want overlayPlay", ev.kind)
	}
	if !ev.forcePlay {
		t.Errorf("forcePlay = false, want true")
	}
	it := ev.item
	if it.ID != 256753 || it.SourceID != 20871581 {
		t.Errorf("item id=%d source_id=%d, want 256753/20871581", it.ID, it.SourceID)
	}
	if it.SupporterName != "Budi" || it.UnitName != "Kopi" || it.Quantity != 1 || it.Price != 2000 {
		t.Errorf("item = %+v, want Budi/1 Kopi/Rp2000", it)
	}
	if it.QueuedAt != "2026-11-17T10:19:15.000Z" {
		t.Errorf("queued_at = %q", it.QueuedAt)
	}
	// Item WS TIDAK membawa is_replay: parser tidak boleh
	// mengarangnya dari mana pun.
	if strings.Contains(string(overlayPlayMediaShare), "is_replay") {
		t.Errorf("frame contoh mengandung is_replay, perbaiki fixture")
	}

	// Play alert-box: quantity desimal dan pesan dukungan terbaca.
	ev, err = parseOverlayMessage([]byte(overlayPlayAlert))
	if err != nil {
		t.Fatalf("play alert gagal dibaca: %v", err)
	}
	if ev.kind != overlayPlay || ev.item.Quantity != 2.5 || ev.item.Price != 5000 {
		t.Errorf("play alert = %+v, want qty 2.5 price 5000", ev.item)
	}
	if ev.item.SupportMessage != "Semangat terus!" {
		t.Errorf("support_message = %q", ev.item.SupportMessage)
	}

	// Pesan queued: hanya item_id yang dipakai.
	ev, err = parseOverlayMessage([]byte(`{"type":"alert-queue:queued","widget_type":"alert-box","item_id":256756,"_ts":1796661032000}`))
	if err != nil || ev.kind != overlayQueued || ev.itemID != 256756 {
		t.Errorf("queued = %+v, err = %v, want overlayQueued/256756", ev, err)
	}

	// Auth, pong, presence: dikenali, tidak membawa item.
	for _, tc := range []struct {
		raw  string
		want overlayEventKind
	}{
		{`{"status":"authenticated","room":"stream:dummy"}`, overlayAuthenticated},
		{`{"type":"pong","_ts":1796660935293}`, overlayPong},
		{`{"type":"room:presence","activeWidgets":["alert-box","alert-control"]}`, overlayPresence},
		{`{"type":"alert-queue:pause"}`, overlayOther},
		{`{"type":"media-share-queue:queue-changed","widget_type":"media-share","action":"item:play_now","itemId":256753}`, overlayOther},
	} {
		ev, err := parseOverlayMessage([]byte(tc.raw))
		if err != nil || ev.kind != tc.want {
			t.Errorf("raw %s: kind = %v, err = %v, want %v", tc.raw, ev.kind, err, tc.want)
		}
	}

	// Error token: dikenali sebagai auth error.
	ev, err = parseOverlayMessage([]byte(`{"error":"invalid_token","message":"Invalid token"}`))
	if err != nil || ev.kind != overlayError || ev.errText != "invalid_token" {
		t.Errorf("error token = %+v, err = %v, want overlayError/invalid_token", ev, err)
	}

	// Play tanpa item dan JSON rusak: error, bukan panic.
	if _, err := parseOverlayMessage([]byte(`{"type":"alert-queue:play"}`)); err == nil {
		t.Errorf("play tanpa item tidak error")
	}
	if _, err := parseOverlayMessage([]byte(`bukan json`)); err == nil {
		t.Errorf("JSON rusak tidak error")
	}
}

func newOverlayTestWatcher(t *testing.T) *Watcher {
	t.Helper()
	return NewWatcher("test-dummy-123", "Trakteer", t.TempDir()+"/config.json", nil)
}

func overlayItemOld() overlayQueueItem {
	return overlayQueueItem{
		ID: 256753, SourceID: 20871581, SupporterName: "Budi",
		Quantity: 1, Price: 2000, UnitName: "Kopi",
		QueuedAt: time.Now().Add(-20 * 24 * time.Hour).Format(time.RFC3339),
		PlayedAt: time.Now().Add(-20 * 24 * time.Hour).Format(time.RFC3339),
	}
}

func TestIsOverlayReplay(t *testing.T) {
	// Replay: queued_at sudah lama, tidak ada pesan queued di sesi ini.
	w := newOverlayTestWatcher(t)
	if !w.isOverlayReplay(overlayItemOld()) {
		t.Errorf("item lama tanpa queued = bukan replay, want replay")
	}

	// Tip baru: queued_at baru saja.
	w = newOverlayTestWatcher(t)
	fresh := overlayItemOld()
	fresh.QueuedAt = time.Now().Add(-30 * time.Second).Format(time.RFC3339)
	if w.isOverlayReplay(fresh) {
		t.Errorf("item baru (queued 30 detik lalu) = replay, want bukan replay")
	}

	// Tip lama di antrean tapi sempat terlihat queued: play yang
	// datang 2 menit setelah queued adalah play asli, bukan replay.
	w = newOverlayTestWatcher(t)
	w.recordOverlayQueued(256753)
	if w.isOverlayReplay(overlayItemOld()) {
		t.Errorf("item lama dengan queued 0 menit lalu = replay, want bukan replay")
	}

	// Tip yang masuk sejam lalu lalu di-replay sekarang: queued-nya
	// sudah lewat jendela 10 menit, jadi play ini replay.
	w = newOverlayTestWatcher(t)
	w.queuedMu.Lock()
	w.queued[256753] = time.Now().Add(-60 * time.Minute)
	w.queuedMu.Unlock()
	if !w.isOverlayReplay(overlayItemOld()) {
		t.Errorf("item lama dengan queued 60 menit lalu = bukan replay, want replay")
	}

	// queued_at hilang atau tidak bisa dibaca: jangan beri notifikasi
	// (lebih aman diam daripada salah mengira tip baru sebagai replay).
	w = newOverlayTestWatcher(t)
	noTime := overlayItemOld()
	noTime.QueuedAt = ""
	if w.isOverlayReplay(noTime) {
		t.Errorf("item tanpa queued_at = replay, want bukan replay")
	}
	noTime.QueuedAt = "bukan-tanggal"
	if w.isOverlayReplay(noTime) {
		t.Errorf("item dengan queued_at rusak = replay, want bukan replay")
	}

	// forcePlay tidak mengubah keputusan: deteksi hanya memakai umur
	// queued_at dan riwayat queued. (forcePlay bukan input
	// isOverlayReplay; dicek di sini lewat handleOverlayPlay tidak
	// mengirim apa pun untuk tip baru walau forcePlay true.)
	events := 0
	w2 := NewWatcher("test-dummy-123", "Trakteer", t.TempDir()+"/config.json", func(ev Event) {
		if ev.Kind == "tip" {
			events++
		}
	})
	freshItem := overlayItemOld()
	freshItem.QueuedAt = time.Now().Add(-30 * time.Second).Format(time.RFC3339)
	w2.handleOverlayPlay(freshItem, true)
	if events != 0 {
		t.Errorf("tip baru dengan forcePlay true memicu %d event tip, want 0", events)
	}
}

func TestReplayFingerprintCrossPath(t *testing.T) {
	w := newOverlayTestWatcher(t)
	tip := Tip{SupporterName: "Budi", Unit: "Kopi", Quantity: 2, Price: 5000}
	fp := replayFingerprint(tip)
	if w.replayNotifiedRecently(fp) {
		t.Fatalf("sidik jari baru sudah dianggap diberitahu")
	}
	w.recordReplay(fp)
	if !w.replayNotifiedRecently(fp) {
		t.Errorf("sidik jari yang baru dicatat tidak dikenali")
	}
	// Tip lain (nominal beda) sidik jarinya beda.
	other := Tip{SupporterName: "Budi", Unit: "Kopi", Quantity: 2, Price: 2000}
	if w.replayNotifiedRecently(replayFingerprint(other)) {
		t.Errorf("tip lain dianggap replay yang sama")
	}
	// Quantity 1 dan 1.0 sidik jarinya sama (format dinormalisasi).
	if replayFingerprint(Tip{SupporterName: "Budi", Unit: "Kopi", Quantity: 1, Price: 2000}) !=
		replayFingerprint(Tip{SupporterName: "Budi", Unit: "Kopi", Quantity: 1.0, Price: 2000}) {
		t.Errorf("quantity 1 dan 1.0 sidik jarinya beda")
	}
	// Setelah jendela 60 detik lewat, replay yang sama boleh
	// diberitahu lagi (misalnya diklik Replay dua kali berjauhan).
	w.replayMu.Lock()
	w.recentReplays[fp] = time.Now().Add(-61 * time.Second)
	w.replayMu.Unlock()
	if w.replayNotifiedRecently(fp) {
		t.Errorf("sidik jari kedaluwarsa (61 detik) masih dianggap baru diberitahu")
	}
}

func TestPusherReplayFlag(t *testing.T) {
	replayFrame := `{"event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","data":"{\"type\":\"new-tip-replay\",\"data\":{\"supporter_name\":\"Budi\",\"unit\":\"Kopi\",\"quantity\":\"2\",\"price\":\"Rp 5.000\",\"tip_id\":\"tip-123\"}}","channel":"creator-stream.test"}`
	tip, err := parsePusherMessage([]byte(replayFrame))
	if err != nil {
		t.Fatalf("frame replay gagal dibaca: %v", err)
	}
	if tip == nil || !tip.IsReplay {
		t.Fatalf("tip replay IsReplay = false, want true")
	}
	if tip.TipID != "tip-123" || tip.Quantity != 2 || tip.Price != 5000 {
		t.Errorf("tip replay = %+v, want tip-123/2/Rp5000", tip)
	}

	successFrame := `{"event":"Illuminate\\Notifications\\Events\\BroadcastNotificationCreated","data":"{\"type\":\"new-tip-success\",\"data\":{\"supporter_name\":\"Budi\",\"unit\":\"Kopi\",\"quantity\":\"1\",\"price\":\"Rp 2.000\",\"tip_id\":\"tip-124\"}}","channel":"creator-stream.test"}`
	tip, err = parsePusherMessage([]byte(successFrame))
	if err != nil {
		t.Fatalf("frame success gagal dibaca: %v", err)
	}
	if tip == nil || tip.IsReplay {
		t.Fatalf("tip success IsReplay = true, want false")
	}
}

func TestPusherReplayBypassesSeenDedup(t *testing.T) {
	events := 0
	w := NewWatcher("test-dummy-123", "Trakteer", t.TempDir()+"/config.json", func(ev Event) {
		if ev.Kind == "tip" {
			events++
		}
	})
	tip := Tip{SupporterName: "Budi", Unit: "Kopi", Quantity: 1, Price: 2000, TipID: "tip-123"}
	w.handleTip(tip)
	if events != 1 {
		t.Fatalf("tip pertama memicu %d event, want 1", events)
	}
	// Replay tip yang sama kurang dari 10 menit kemudian (misalnya
	// dari halaman tip): harus tetap diberitahu. Dedup tip_id 10
	// menit tidak boleh membuang replay, karena replay memang memakai
	// tip_id yang sama dengan tip aslinya.
	replay := tip
	replay.IsReplay = true
	w.handleTip(replay)
	if events != 2 {
		t.Fatalf("replay tip yang sama memicu %d event total, want 2", events)
	}
	// Tip baru lain dengan tip_id berbeda tetap jalan normal.
	other := Tip{SupporterName: "Ani", Unit: "Kopi", Quantity: 1, Price: 2000, TipID: "tip-124"}
	w.handleTip(other)
	if events != 3 {
		t.Fatalf("tip baru memicu %d event total, want 3", events)
	}
	// Duplikat tip baru (bukan replay) tetap dibuang dedup.
	w.handleTip(tip)
	if events != 3 {
		t.Fatalf("duplikat tip baru memicu %d event total, want 3", events)
	}
}
