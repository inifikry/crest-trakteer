/* Trakteer Controls - halaman tombol dan riwayat di dalam notch Crest.
   Tidak ada fetch/XHR/WebSocket di sini: semua permintaan jaringan
   lewat crest.fetch ke ws.trakteer.id, sesuai izin di manifest.
   Token kontrol disimpan di crest.storage milik plugin ini saja dan
   dipakai juga sebagai stream_key untuk memuat riwayat hadiah. */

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
  ]
};

const BASE = "https://ws.trakteer.id/api/overlay";
const TOKEN_KEY = "control_token";
const GIFT_REFRESH_MS = 15000;
const GIFT_MAX = 20;

// Label tipe hadiah. Tipe yang belum dikenal ditampilkan apa adanya
// dengan huruf pertama kapital, jadi item baru dari Trakteer tetap
// terbaca walau belum ada di peta ini.
const TYPE_LABELS = {
  "donation": "Tip",
  "tip": "Tip",
  "music-box": "Music Box",
  "musicbox": "Music Box",
  "mediashare": "Mediashare",
  "media-share": "Mediashare",
  "vote": "Vote",
  "polling": "Polling",
  "mabar": "Mabar",
  "leaderboard": "Leaderboard",
  "goal": "Goal",
  "milestone": "Milestone",
  "streaming-gift": "Streaming Gift",
  "gift": "Hadiah",
  "subscription": "Langganan",
  "follow": "Follow"
};

let widget = "alert";
let token = null;
let giftTimer = null;

const $ = (id) => document.getElementById(id);

function buildURL(w, action) {
  const q = new URLSearchParams();
  q.set("token", token);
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

function typeLabel(t) {
  if (!t) return "Hadiah";
  const k = String(t).toLowerCase();
  if (TYPE_LABELS[k]) return TYPE_LABELS[k];
  return k.charAt(0).toUpperCase() + k.slice(1);
}

function supporterName(it) {
  if (it.is_supporter_hidden || it.is_anonym) return "Seseorang";
  const n = (it.supporter_name || it.display_name || "").trim();
  return n || "Seseorang";
}

function fmtQty(q) {
  const n = Number(q);
  if (!Number.isFinite(n)) return "";
  return Number.isInteger(n) ? String(n) : String(n);
}

function fmtPrice(p) {
  if (p == null || p === "") return "";
  if (typeof p === "number") return "Rp" + p.toLocaleString("id-ID");
  const s = String(p).trim();
  return s.startsWith("Rp") ? s : "Rp" + s;
}

function fmtTime(it) {
  const raw = it.played_at || it.queued_at || it.created_at || it.time || "";
  if (!raw) return "";
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return String(raw);
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return hh + ":" + mm;
}

function giftSummary(it) {
  const parts = [];
  const q = fmtQty(it.quantity);
  const unit = it.unit_name || it.unit || "";
  if (q || unit) parts.push([q, unit].filter(Boolean).join(" "));
  const price = fmtPrice(it.price != null ? it.price : it.amount);
  if (price) parts.push(price);
  return parts.join(" • ");
}

function giftMessage(it) {
  return (it.supporter_message || it.message || "").trim();
}

function renderGifts(items) {
  const list = $("gift-list");
  list.innerHTML = "";
  if (!items.length) {
    const p = document.createElement("p");
    p.className = "hint";
    p.textContent = "Belum ada hadiah.";
    list.appendChild(p);
    return;
  }
  for (const it of items.slice(0, GIFT_MAX)) {
    const box = document.createElement("div");
    box.className = "gift";
    const head = document.createElement("div");
    head.className = "g-head";
    const name = document.createElement("span");
    name.textContent = supporterName(it) + " • " + typeLabel(it.type || it.kind);
    const time = document.createElement("span");
    time.className = "g-time";
    time.textContent = fmtTime(it);
    head.appendChild(name);
    head.appendChild(time);
    box.appendChild(head);
    const sum = giftSummary(it);
    if (sum) {
      const s = document.createElement("div");
      s.className = "g-sum";
      s.textContent = sum;
      box.appendChild(s);
    }
    const msg = giftMessage(it);
    if (msg) {
      const m = document.createElement("div");
      m.className = "g-msg";
      m.textContent = '"' + msg + '"';
      box.appendChild(m);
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

async function fetchGifts() {
  if (!token) {
    setStatus("Isi token kontrol dulu.");
    return;
  }
  setStatus("Memuat riwayat hadiah...");
  try {
    const q = new URLSearchParams({ stream_key: token, widget_id: "activity", display_format: "unit" });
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
    const items = giftItems(body);
    renderGifts(items);
    setStatus(items.length ? "Riwayat diperbarui." : "Belum ada hadiah.");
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
