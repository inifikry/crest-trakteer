/* Trakteer Controls - halaman tombol di dalam notch Crest.
   Tidak ada fetch/XHR/WebSocket di sini: semua permintaan jaringan
   lewat crest.fetch ke ws.trakteer.id, sesuai izin di manifest.
   Token kontrol disimpan di crest.storage milik plugin ini saja. */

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
  "soundboard": [
    ["play", "Putar"], ["pause", "Jeda"], ["clear", "Bersihkan"],
    ["toggle-hide", "Sembunyikan"]
  ]
};

const BASE = "https://ws.trakteer.id/api/overlay";
const TOKEN_KEY = "control_token";

let widget = "alert";
let token = null;

const $ = (id) => document.getElementById(id);

function buildURL(w, action) {
  let path;
  const q = new URLSearchParams();
  q.set("token", token);
  if (w === "soundboard" && action === "toggle-hide") {
    path = "/soundboard/control/toggle_hide";
  } else if (w === "soundboard") {
    path = "/soundboard-queue/control/" + action;
  } else {
    path = "/alert-queue/control/" + action;
    if (w === "media-share") q.set("widget_type", "media-share");
  }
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
      setStatus("Widget: " + b.textContent + ".");
    });
  });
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
      setStatus("Token tersimpan. Pilih tombol kontrol di atas.");
    } catch (e) {
      setStatus("Gagal menyimpan token: " + (e && e.message ? e.message : "tidak diketahui"));
    }
  });
  $("token-change").addEventListener("click", () => showTokenForm(true));
  renderTabs();
  renderButtons();
  if (token) {
    showTokenForm(false);
    setStatus("Siap. Pilih widget lalu tekan tombol kontrol.");
  } else {
    showTokenForm(true);
    setStatus("Isi token kontrol dulu.");
  }
}

init();
