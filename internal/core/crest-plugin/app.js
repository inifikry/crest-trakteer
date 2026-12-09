/* Trakteer Controls - halaman tombol dan riwayat di dalam notch Crest.
   Tidak ada fetch/XHR/WebSocket di sini: semua permintaan jaringan
   lewat crest.fetch ke ws.trakteer.id, sesuai izin di manifest.
   Token kontrol disimpan di crest.storage milik plugin ini saja dan
   dipakai juga sebagai stream_key untuk memuat riwayat hadiah dan
   settingan widget Activity (tipe yang tampil, template, format,
   jumlah item, tampil pesan/jam, urutan). */

const ACTIONS = {
  "alert": [
    ["play", "Putar"], ["pause", "Jeda"], ["hold", "Tahan"],
    ["resume", "Lanjut"], ["prev", "Sebelumnya"], ["next", "Berikutnya"],
    ["clear", "Bersihkan"], ["censor-text", "Sensor Teks"], ["censor-media", "Sensor Media"]
  ],
  "media-share": [
    ["play", "Putar"], ["pause", "Jeda"], ["hold", "Tahan"],
    ["resume", "Lanjut"], ["prev", "Sebelumnya"], ["next", "Berikutnya"],
    ["clear", "Bersihkan"], ["censor-text", "Sensor Teks"], ["censor-media", "Sensor Media"]
  ],
  "music-box": [
    ["play", "Putar"], ["pause", "Jeda"], ["hold", "Tahan"],
    ["resume", "Lanjut"], ["prev", "Sebelumnya"], ["next", "Berikutnya"],
    ["clear", "Bersihkan"]
  ]
};

const BASE = "https://ws.trakteer.id/api/overlay";
const TOKEN_KEY = "control_token";
const GIFT_REFRESH_MS = 15000;
const GIFT_MAX = 20;

// Label tipe feed. Tipe yang belum dikenal ditampilkan apa adanya
// dengan huruf pertama kapital, jadi item baru dari Trakteer tetap
// terbaca walau belum ada di peta ini.
const TYPE_LABELS = {
  "support": "Tip",
  "donation": "Tip",
  "tip": "Tip",
  "music-box": "Music Box",
  "musicbox": "Music Box",
  "music": "Music Box",
  "mediashare": "Mediashare",
  "media-share": "Mediashare",
  "vote": "Vote",
  "polling": "Polling",
  "mabar": "Mabar",
  "leaderboard": "Leaderboard",
  "goal": "Goal",
  "milestone": "Milestone",
  "duration": "Durasi",
  "streaming-gift": "Streaming Gift",
  "gift": "Hadiah",
  "subscription": "Langganan",
  "follow": "Follow",
  "shop": "Shop"
};

// Template teks activity feed Trakteer (dari bundle widget overlay).
// Placeholder diisi dari item.payload: supporter, dukungan, song,
// nama_mabar, ranking, duration, jumlah, opsi, produk.
const FEED_TEMPLATES = {
  "donation": "{supporter} mentrakteer {dukungan}",
  "supportNominal": "{supporter} mentrakteer {dukungan}",
  "leaderboardRank": "{supporter} meraih peringkat {ranking} di leaderboard",
  "duration": "{supporter} menambahkan {duration} ke durasi stream",
  "vote": "{supporter} mengirim {jumlah} vote untuk opsi {opsi} di polling",
  "musicRequest": "{supporter} merequest lagu {song}",
  "mabarRequest": "{supporter} merequest mabar {nama_mabar}",
  "shop": "{supporter} membeli shop {produk}"
};

let widget = "alert";
let token = null;
let giftTimer = null;
// Replay yang sedang berjalan, per id antrean. Tombol di-disable
// saat request jalan, tapi renderGifts membangun ulang daftar tiap
// 15 detik; tanpa set ini tombol baru yang muncul saat render ulang
// masih bisa diklik dan mengirim replay kedua untuk item yang sama.
const replaying = new Set();
// Settingan widget Activity Trakteer (diatur pemilik di dashboard),
// ditarik tiap kali riwayat dimuat. Null berarti belum/tidak berhasil
// ditarik, dan daftar tampil seperti biasa.
let giftSettings = null;

const $ = (id) => document.getElementById(id);

function buildURL(w, action) {
  const q = new URLSearchParams();
  q.set("token", token);
  if (w === "music-box") {
    return BASE + "/musicbox-queue/control/" + action + "?" + q.toString();
  }
  let path = "/alert-queue/control/" + action;
  if (w === "media-share") q.set("widget_type", "media-share");
  return BASE + path + "?" + q.toString();
}

function setStatus(text) {
  $("status").textContent = text;
}

function renderTabs() {
  document.querySelectorAll("#tabs .tab").forEach((b) => {
    b.classList.toggle("active", b.dataset.widget === widget);
  });
}

function renderButtons() {
  const box = $("buttons");
  box.innerHTML = "";
  if (widget === "gifts") return;
  for (const [action, label] of ACTIONS[widget]) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "ctl";
    b.textContent = label;
    b.dataset.action = action;
    b.addEventListener("click", () => send(action, label));
    box.appendChild(b);
  }
}

function showPanel() {
  const gifts = widget === "gifts";
  $("buttons").hidden = gifts;
  $("gifts").hidden = !gifts;
  if (gifts) startGiftPolling();
  else stopGiftPolling();
}

// --- Latest Gift ---
// Bentuk item activity-items adalah FEED item, bukan item antrean
// alert mentah: nama, dukungan, dan pesan ada di dalam `payload`,
// waktu ada di `at`, dan teks aksi ditentukan `templateKey`.
// (Field atas seperti supporter_name/quantity/price tidak ada di
// item ini, jadi membacanya selalu menghasilkan "Seseorang" kosong.)

function typeLabel(t) {
  if (!t) return "Hadiah";
  const k = String(t).toLowerCase();
  if (TYPE_LABELS[k]) return TYPE_LABELS[k];
  return k.charAt(0).toUpperCase() + k.slice(1);
}

function feedPayload(it) {
  return (it && typeof it.payload === "object" && it.payload) || {};
}

function feedSupporter(it) {
  const p = feedPayload(it);
  const n = (p.supporter || it.supporter_name || it.display_name || "").trim();
  return n || "Seseorang";
}

function feedTime(it) {
  if (giftSettings && giftSettings.activityShowTime === false) return "";
  const raw = it.at || it.played_at || it.queued_at || it.created_at || it.time || "";
  if (!raw) return "";
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return String(raw);
  const pad = (n) => String(n).padStart(2, "0");
  if (giftSettings && giftSettings.activityTimeFormat === "12h") {
    let h = d.getHours();
    const ap = h >= 12 ? "PM" : "AM";
    h = h % 12 || 12;
    return h + ":" + pad(d.getMinutes()) + " " + ap;
  }
  return pad(d.getHours()) + ":" + pad(d.getMinutes());
}

function feedText(it) {
  const p = feedPayload(it);
  const vals = {
    supporter: feedSupporter(it),
    dukungan: p.dukungan || "",
    song: p.song || "",
    nama_mabar: p.nama_mabar || "",
    ranking: p.ranking || "",
    duration: p.duration || "",
    jumlah: p.jumlah || "",
    opsi: p.opsi || "",
    produk: p.produk || "",
    soundboard: p.soundboard || ""
  };
  const tpl = giftTemplate(it);
  let text;
  if (tpl) {
    text = tpl.replace(/\{(\w+)\}/g, (_, k) => vals[k] || "");
  } else {
    // Fallback untuk templateKey yang belum dikenal: nama + label tipe
    // + nilai payload yang ada (dukungan/lagu/durasi/dll).
    const bits = [vals.dukungan, vals.song, vals.nama_mabar, vals.ranking, vals.duration, vals.produk, vals.soundboard].filter(Boolean);
    text = vals.supporter + " • " + typeLabel(it.type || it.kind);
    if (bits.length) text += " " + bits.join(" ");
  }
  const max = giftMaxLength(it);
  if (max > 0 && text.length > max) text = text.slice(0, max) + "…";
  return text;
}

function feedMessage(it) {
  if (giftSettings && giftSettings.activityShowSupportMessage === false) return "";
  if (it.isCensorMedia) return "";
  const p = feedPayload(it);
  return (p.pesan || it.supporter_message || it.message || "").trim();
}

// --- Settingan widget Activity ---
// Endpoint widget-settings mengembalikan settingan yang sama dengan
// yang diatur pemilik di dashboard (saklar tampil per tipe, template
// tiap tipe, format unit/nominal, jumlah item, tampil pesan/jam,
// format jam, urutan). Semua flag itu bersarang di bawah `standalone`
// (plus `global` kecil); bentuk lama (langsung atau terbungkus
// settings/data) tetap diterima sebagai fallback.

// Peta tipe feed ke saklar tampil di settingan widget.
const TYPE_SHOW_FLAG = {
  "support": "showSupport",
  "leaderboard": "showLeaderboard",
  "soundboard": "showSoundboard",
  "duration": "showDuration",
  "vote": "showVote"
};

function widgetSettings(body) {
  if (!body || typeof body !== "object") return null;
  const s = body.standalone || body.settings || body.data || body;
  const inner = (s && s.settings) || s;
  return (inner && typeof inner === "object") ? inner : null;
}

async function loadGiftSettings() {
  try {
    const q = new URLSearchParams({ stream_key: token, widget_type: "activity" });
    const r = await crest.fetch(BASE + "/widget-settings?" + q.toString(), { method: "GET" });
    if (r.status < 200 || r.status >= 300) return null;
    let body = null;
    try { body = JSON.parse(r.body); } catch (e) { body = null; }
    return widgetSettings(body);
  } catch (e) {
    return null;
  }
}

function templateSetting(key) {
  const t = giftSettings && giftSettings.activityTemplates;
  return (t && t[key]) || null;
}

// Template teks aksi: pakai template dari settingan widget bila ada,
// kalau tidak pakai template bawaan plugin.
function giftTemplate(it) {
  const tpl = templateSetting(it.templateKey);
  if (tpl && typeof tpl.template === "string" && tpl.template.trim() !== "") return tpl.template;
  return FEED_TEMPLATES[it.templateKey] || null;
}

function giftMaxLength(it) {
  const tpl = templateSetting(it.templateKey);
  if (tpl && Number.isFinite(Number(tpl.maxLength)) && Number(tpl.maxLength) > 0) return Number(tpl.maxLength);
  return 0;
}

// Item tampil hanya bila saklar tipenya menyala dan template-nya
// aktif di settingan widget. Tanpa settingan, semua tampil.
function giftVisible(it) {
  if (!giftSettings) return true;
  const flag = TYPE_SHOW_FLAG[it.type];
  if (flag && giftSettings[flag] === false) return false;
  const tpl = templateSetting(it.templateKey);
  if (tpl && tpl.enabled === false) return false;
  return true;
}

// --- Replay dari Latest Gift ---
// Hanya item tip yang bisa di-replay: id-nya membawa id antrean
// (alert-queue-<id>), sedangkan item lain ber-id activity-item-<n>
// dan tidak punya item antrean. Widget asal (Alert atau Media Share)
// tidak tertulis di item feed (item media-share pun ber-id
// alert-queue-<id>), jadi dicari malas saat tombol diklik lewat
// daftar played tiap antrean.

function isReplayable(it) {
  return it && it.type === "support" &&
    (it.templateKey === "donation" || it.templateKey === "supportNominal") &&
    typeof it.id === "string" && it.id.indexOf("alert-queue-") === 0;
}

function queueItemId(it) {
  return String(it.id).slice("alert-queue-".length);
}

async function findQueueWidget(queueId) {
  for (const wt of ["alert-box", "media-share"]) {
    try {
      const q = new URLSearchParams({ stream_key: token, widget_type: wt });
      const r = await crest.fetch(BASE + "/alert-queue?" + q.toString(), { method: "GET" });
      if (r.status < 200 || r.status >= 300) continue;
      let body = null;
      try { body = JSON.parse(r.body); } catch (e) { body = null; }
      if (!body || typeof body !== "object") continue;
      const lists = [body.played, body.queue, body.lobby, body.completed].filter(Array.isArray);
      for (const list of lists) {
        for (const item of list) {
          if (item && String(item.id) === queueId) return wt === "alert-box" ? "alert-queue" : "media-share-queue";
        }
      }
    } catch (e) { /* lanjut ke widget berikutnya */ }
  }
  return null;
}

async function replayGift(it, btn) {
  if (!token) {
    setStatus("Isi token kontrol dulu.");
    return;
  }
  const queueId = queueItemId(it);
  if (replaying.has(queueId)) return;
  replaying.add(queueId);
  btn.disabled = true;
  setStatus("Mencari antrean item...");
  try {
    let wt = await findQueueWidget(queueId);
    if (!wt) wt = "alert-queue"; // Fallback: kebanyakan tip dari Alert Box.
    setStatus("Mengirim Replay...");
    const r = await crest.fetch(BASE + "/alert-queue/items/" + encodeURIComponent(queueId) + "/action", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ stream_key: token, widget_type: wt, action: "replay" })
    });
    let msg = "";
    try {
      const parsed = JSON.parse(r.body);
      if (parsed && parsed.message) msg = parsed.message;
      else if (parsed && parsed.error) msg = "ditolak: " + parsed.error;
    } catch (e) { /* body bukan JSON, abaikan */ }
    if (r.status >= 200 && r.status < 300) {
      setStatus("Replay terkirim." + (msg ? " " + msg : ""));
    } else {
      setStatus("Replay gagal (HTTP " + r.status + ")." + (msg ? " " + msg : ""));
    }
  } catch (e) {
    setStatus("Replay gagal: " + (e && e.message ? e.message : "tidak diketahui"));
  } finally {
    replaying.delete(queueId);
    btn.disabled = false;
  }
}

function renderGifts(items, max) {
  const list = $("gift-list");
  list.innerHTML = "";
  if (!items.length) {
    const p = document.createElement("p");
    p.className = "hint";
    p.textContent = "Belum ada hadiah.";
    list.appendChild(p);
    return;
  }
  for (const it of items.slice(0, max || GIFT_MAX)) {
    const box = document.createElement("div");
    box.className = "gift";
    const head = document.createElement("div");
    head.className = "g-head";
    const main = document.createElement("span");
    main.textContent = feedText(it);
    const time = document.createElement("span");
    time.className = "g-time";
    time.textContent = feedTime(it);
    head.appendChild(main);
    head.appendChild(time);
    box.appendChild(head);
    const msg = feedMessage(it);
    if (msg) {
      const m = document.createElement("div");
      m.className = "g-msg";
      m.textContent = '"' + msg + '"';
      box.appendChild(m);
    }
    if (isReplayable(it)) {
      const rb = document.createElement("button");
      rb.type = "button";
      rb.className = "linklike gift-replay";
      rb.textContent = "Replay";
      rb.disabled = replaying.has(queueItemId(it));
      rb.addEventListener("click", () => replayGift(it, rb));
      box.appendChild(rb);
    }
    list.appendChild(box);
  }
}

// Bentuk respons activity-items tidak didokumentasikan: terima array
// langsung, atau objek dengan kunci items/data/activity/history.
function giftItems(body) {
  if (Array.isArray(body)) return body;
  if (body && typeof body === "object") {
    const arr = body.items || body.data || body.activity || body.history;
    if (Array.isArray(arr)) return arr;
  }
  return [];
}

function clockNow() {
  const d = new Date();
  const pad = (n) => String(n).padStart(2, "0");
  return pad(d.getHours()) + ":" + pad(d.getMinutes()) + ":" + pad(d.getSeconds());
}

async function fetchGifts() {
  if (!token) {
    setStatus("Isi token kontrol dulu.");
    return;
  }
  setStatus("Memuat riwayat hadiah...");
  try {
    giftSettings = await loadGiftSettings();
    const fmt = (giftSettings && (giftSettings.displayFormat === "nominal" || giftSettings.displayFormat === "unit"))
      ? giftSettings.displayFormat : "unit";
    const q = new URLSearchParams({ stream_key: token, widget_id: "activity", display_format: fmt });
    const r = await crest.fetch(BASE + "/activity-items?" + q.toString(), { method: "GET" });
    if (r.status < 200 || r.status >= 300) {
      let msg = "HTTP " + r.status;
      try {
        const parsed = JSON.parse(r.body);
        if (parsed && parsed.error) msg = parsed.error;
      } catch (e) { /* body bukan JSON, abaikan */ }
      setStatus("Gagal memuat riwayat: " + msg + ".");
      return;
    }
    let body = null;
    try { body = JSON.parse(r.body); } catch (e) { body = null; }
    let items = giftItems(body).filter(giftVisible);
    const max = (giftSettings && Number.isFinite(Number(giftSettings.visibleItemCount)) && Number(giftSettings.visibleItemCount) > 0)
      ? Number(giftSettings.visibleItemCount) : GIFT_MAX;
    // Respons activity-items urut kronologis (terlama dulu, terbaru
    // terakhir), seperti yang dipakai widget: ambil N item terbaru
    // (slice dari belakang), lalu balik supaya item terbaru di atas,
    // kecuali settingan newestPlacement-nya "bottom".
    if (items.length > max) items = items.slice(-max);
    if (!giftSettings || giftSettings.newestPlacement !== "bottom") items = items.slice().reverse();
    renderGifts(items, max);
    // Jam ini hanya diperbarui saat tarik data berhasil, supaya jam
    // yang tampil selalu jam data terakhir yang benar-benar baru.
    $("gift-updated").textContent = "Terakhir diperbarui " + clockNow() + ".";
    const base = items.length ? "Riwayat diperbarui." : "Belum ada hadiah.";
    setStatus(giftSettings ? base + " Settingan widget dipakai." : base + " Settingan widget gagal ditarik, tampil semua.");
  } catch (e) {
    setStatus("Gagal memuat riwayat: " + (e && e.message ? e.message : "tidak diketahui"));
  }
}

function startGiftPolling() {
  stopGiftPolling();
  fetchGifts();
  giftTimer = setInterval(fetchGifts, GIFT_REFRESH_MS);
}

function stopGiftPolling() {
  if (giftTimer) { clearInterval(giftTimer); giftTimer = null; }
}

function showTokenForm(show) {
  $("token-box").hidden = !show;
  $("controls").hidden = show;
  if (show) $("token-input").focus();
}

async function send(action, label) {
  setStatus("Mengirim " + label + "...");
  try {
    const r = await crest.fetch(buildURL(widget, action), { method: "GET" });
    let msg = "";
    try {
      const parsed = JSON.parse(r.body);
      if (parsed && parsed.message) msg = parsed.message;
      else if (parsed && parsed.error) msg = "ditolak: " + parsed.error;
    } catch (e) { /* body bukan JSON, abaikan */ }
    if (r.status >= 200 && r.status < 300) {
      setStatus(label + " terkirim." + (msg ? " " + msg : ""));
    } else {
      setStatus(label + " gagal (HTTP " + r.status + ")." + (msg ? " " + msg : ""));
    }
  } catch (e) {
    setStatus(label + " gagal: " + (e && e.message ? e.message : "tidak diketahui"));
  }
}

async function applyTheme() {
  try {
    const t = await crest.theme();
    const root = document.documentElement.style;
    root.setProperty("--c-label", t.label);
    root.setProperty("--c-label-2", t["label-2"]);
    root.setProperty("--c-accent", t.accent);
    root.setProperty("--c-fill-1", t["fill-1"]);
    root.setProperty("--c-fill-2", t["fill-2"]);
    root.setProperty("--c-separator", t.separator);
    root.setProperty("--c-notch", t.notch);
  } catch (e) { /* tema default di CSS yang dipakai */ }
}

async function init() {
  await applyTheme();
  try {
    await crest.hello();
  } catch (e) { /* tetap lanjut, storage mungkin masih jalan */ }
  try {
    token = await crest.storage.get(TOKEN_KEY);
  } catch (e) {
    token = null;
  }
  document.querySelectorAll("#tabs .tab").forEach((b) => {
    b.addEventListener("click", () => {
      widget = b.dataset.widget;
      renderTabs();
      renderButtons();
      showPanel();
      if (widget !== "gifts") setStatus("Widget: " + b.textContent + ".");
    });
  });
  $("gift-refresh").addEventListener("click", fetchGifts);
  $("token-save").addEventListener("click", async () => {
    const v = $("token-input").value.trim();
    if (!v) {
      setStatus("Token kosong, belum disimpan.");
      return;
    }
    try {
      await crest.storage.set(TOKEN_KEY, v);
      token = v;
      $("token-input").value = "";
      showTokenForm(false);
      showPanel();
      setStatus("Token tersimpan. Pilih tab di atas.");
    } catch (e) {
      setStatus("Gagal menyimpan token: " + (e && e.message ? e.message : "tidak diketahui"));
    }
  });
  $("token-change").addEventListener("click", () => showTokenForm(true));
  renderTabs();
  renderButtons();
  showPanel();
  if (token) {
    showTokenForm(false);
    if (widget !== "gifts") setStatus("Siap. Pilih widget lalu tekan tombol kontrol.");
  } else {
    showTokenForm(true);
    setStatus("Isi token kontrol dulu.");
  }
}

init();
