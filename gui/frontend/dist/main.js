// Crest-Trakteer GUI: vanilla JS, tanpa framework dan tanpa build step.
// Memakai binding Go yang disediakan runtime Wails (window.go) dan
// event runtime (window.runtime). Tidak ada token atau Channel ID yang
// pernah ditampilkan di sini: field selalu mulai kosong.

const $ = (id) => document.getElementById(id);

const statusLabels = {
  stopped: "Berhenti",
  connecting: "Menghubungkan...",
  connected: "Terhubung",
  waiting: "Menunggu tip...",
  reconnecting: "Menghubungkan ulang...",
};

let running = false;
let storedChannelState = "empty";
let storedTokenState = "empty";

// Indikator abu-merah-hijau di samping label Channel ID dan Token
// Kontrol. Field kosong berarti biarkan nilai tersimpan, jadi
// indikator menampilkan state nilai tersimpan, bukan "belum diisi".
const stateText = {
  channel: { empty: "Belum diisi", invalid: "Tidak valid", valid: "Valid" },
  token: { empty: "Belum diisi", invalid: "Format tidak dikenal", valid: "Valid" },
};

// Peta state validasi ke class warna CSS (dot/tag hanya mengenal
// grey/red/green; state dari Go dan preview bernama empty/invalid/valid).
const stateClass = { empty: "grey", invalid: "red", valid: "green" };

function setFieldState(kind, state) {
  const dot = $(kind + "-dot");
  const tag = $(kind + "-tag");
  const cls = stateClass[state] || "grey";
  dot.className = "dot " + cls;
  tag.className = "tag " + cls;
  tag.textContent = stateText[kind][state] || state;
}

// Cek format Channel ID seperti di Go (DecodeChannelID): base64
// (padding boleh hilang), hasil decode 1-128 karakter dan hanya
// berisi huruf, angka, -, _ dan .
function previewChannel(value) {
  const v = value.trim();
  if (v === "" || v.length > 512) return v === "" ? "empty" : "invalid";
  let padded = v;
  while (padded.length % 4 !== 0) padded += "=";
  let decoded;
  try {
    decoded = atob(padded).trim();
  } catch (e) {
    return "invalid";
  }
  if (decoded === "" || decoded.length > 128) return "invalid";
  return /^[A-Za-z0-9._-]+$/.test(decoded) ? "valid" : "invalid";
}

function previewToken(value) {
  const v = value.trim();
  if (v === "") return "empty";
  return v.startsWith("trv2-") && v.length >= 12 ? "valid" : "invalid";
}

function refreshChannelDot() {
  const v = $("channel-id").value;
  setFieldState("channel", v === "" ? storedChannelState : previewChannel(v));
}

function refreshTokenDot() {
  const v = $("control-token").value;
  setFieldState("token", v === "" ? storedTokenState : previewToken(v));
}

function setStatus(status) {
  const badge = $("status-badge");
  badge.textContent = statusLabels[status] || status;
  badge.className = "badge " + status;
  $("watcher-state").textContent =
    status === "stopped"
      ? "Watcher berhenti."
      : "Watcher jalan: " + (statusLabels[status] || status) + ".";
  $("toggle-btn").textContent = running ? "Berhenti" : "Mulai";
}

function addLog(line) {
  const log = $("log");
  const div = document.createElement("div");
  div.textContent = line;
  log.appendChild(div);
  while (log.children.length > 200) {
    log.removeChild(log.firstChild);
  }
  log.scrollTop = log.scrollHeight;
}

async function refresh() {
  try {
    const st = await window.go.main.App.GetStatus();
    $("version").textContent = "v" + st.version;
    running = st.running;
    $("tip-count").textContent = st.tipCount;
    $("channel-state").textContent = st.channelConfigured
      ? "Channel ID sudah tersimpan. Kosongkan bila tidak diubah."
      : "Channel ID belum diisi.";
    $("token-state").textContent = st.tokenConfigured
      ? "Token kontrol sudah tersimpan. Kosongkan bila tidak diubah."
      : "Token kontrol belum diisi (perlu untuk tombol kontrol).";
    storedChannelState = st.channelState || "empty";
    storedTokenState = st.tokenState || "empty";
    $("debug-toggle").checked = !!st.debug;
    refreshChannelDot();
    refreshTokenDot();
    $("config-path").textContent = "Config: " + st.configPath;
    setStatus(st.status);
    const logs = await window.go.main.App.GetLogs();
    const log = $("log");
    log.innerHTML = "";
    logs.forEach(addLog);
  } catch (e) {
    console.error(e);
  }
}

window.runtime.EventsOn("log", (line) => addLog(line));
window.runtime.EventsOn("status", () => refresh());
window.runtime.EventsOn("tip", (tip) => {
  $("tip-count").textContent = tip.count;
});

$("channel-id").addEventListener("input", refreshChannelDot);
$("control-token").addEventListener("input", refreshTokenDot);

$("debug-toggle").addEventListener("change", async (e) => {
  try {
    await window.go.main.App.SetDebug(e.target.checked);
  } catch (err) {
    $("watcher-state").textContent = "Gagal mengubah mode debug: " + err;
    e.target.checked = !e.target.checked;
  }
});

$("save-btn").addEventListener("click", async () => {
  $("save-state").textContent = "Menyimpan...";
  try {
    await window.go.main.App.SaveConfig(
      $("channel-id").value.trim(),
      $("control-token").value.trim(),
    );
    $("channel-id").value = "";
    $("control-token").value = "";
    $("save-state").textContent = "Pengaturan tersimpan.";
    refresh();
  } catch (e) {
    $("save-state").textContent = "Gagal menyimpan: " + e;
  }
});

$("toggle-btn").addEventListener("click", async () => {
  try {
    if (running) {
      await window.go.main.App.StopWatcher();
    } else {
      await window.go.main.App.StartWatcher();
    }
    refresh();
  } catch (e) {
    $("watcher-state").textContent = "Gagal: " + e;
  }
});

$("test-btn").addEventListener("click", async () => {
  try {
    await window.go.main.App.TestNotify();
    $("watcher-state").textContent =
      "Notifikasi tes terkirim. Cek notch Crest.";
  } catch (e) {
    $("watcher-state").textContent = "Tes gagal: " + e;
  }
});

document.querySelectorAll(".ctl").forEach((b) => {
  b.addEventListener("click", async () => {
    const widget = $("widget-select").value;
    const action = b.dataset.action;
    $("control-state").textContent = "Mengirim " + action + "...";
    try {
      const msg = await window.go.main.App.SendControl(widget, action);
      $("control-state").textContent = "Terkirim." + (msg ? " " + msg : "");
    } catch (e) {
      $("control-state").textContent = "Gagal: " + e;
    }
  });
});

// Roll text di footer (diadaptasi dari Animata, MIT): "inifikry"
// dipecah satu unit per karakter; tiap unit berisi sizer (pengatur
// lebar) dan stack dua baris teks yang sama. Saat hover/fokus, stack
// bergeser -50% dengan stagger per karakter. State: closed ->
// animating -> open; hover ulang saat open mengulang dari awal.
function initRollText(el, text) {
  const staggerMs = 32;
  const durationMs = 250;
  const sr = document.createElement("span");
  sr.className = "sr-only";
  sr.textContent = text;
  el.appendChild(sr);
  const track = document.createElement("span");
  track.className = "roll-text__track";
  track.setAttribute("aria-hidden", "true");
  const stacks = [];
  [...text].forEach((ch, i) => {
    const unit = document.createElement("span");
    unit.className = "roll-unit";
    unit.style.setProperty("--roll-delay", i * staggerMs + "ms");
    unit.style.setProperty("--roll-unit-duration", durationMs + "ms");
    const sizer = document.createElement("span");
    sizer.className = "roll-unit__sizer";
    sizer.textContent = ch;
    const stack = document.createElement("span");
    stack.className = "roll-unit__stack";
    const l1 = document.createElement("span");
    l1.className = "roll-unit__line";
    l1.textContent = ch;
    const l2 = document.createElement("span");
    l2.className = "roll-unit__line";
    l2.textContent = ch;
    stack.appendChild(l1);
    stack.appendChild(l2);
    unit.appendChild(sizer);
    unit.appendChild(stack);
    track.appendChild(unit);
    stacks.push(stack);
  });
  el.appendChild(track);
  let phase = "closed";
  let remaining = 0;
  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  function playOpen() {
    if (phase === "animating") return;
    if (reduced) {
      el.classList.add("roll-text--open");
      phase = "open";
      return;
    }
    remaining = stacks.length;
    if (phase === "open") {
      el.classList.remove("roll-text--open");
      phase = "closed";
      requestAnimationFrame(() => requestAnimationFrame(() => {
        el.classList.add("roll-text--animating");
        phase = "animating";
      }));
      return;
    }
    el.classList.add("roll-text--animating");
    phase = "animating";
  }
  stacks.forEach((stack) => {
    stack.addEventListener("animationend", () => {
      if (phase !== "animating") return;
      remaining -= 1;
      if (remaining <= 0) {
        el.classList.remove("roll-text--animating");
        el.classList.add("roll-text--open");
        phase = "open";
      }
    });
  });
  el.addEventListener("mouseenter", playOpen);
  el.addEventListener("focus", playOpen);
}

initRollText($("credit-name"), "inifikry");

$("x-btn").addEventListener("click", () => {
  if (window.runtime && window.runtime.BrowserOpenURL) {
    window.runtime.BrowserOpenURL("https://x.com/inifikry");
  }
});

document.addEventListener("DOMContentLoaded", refresh);
