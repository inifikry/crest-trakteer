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

document.addEventListener("DOMContentLoaded", refresh);
