const state = { dashboard: null, source: "test" };

const escapeHTML = (value) =>
  String(value ?? "").replace(/[&<>"']/g, (char) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[char]));

const formatDuration = (seconds) => {
  if (seconds === undefined || seconds === null) return "—";
  if (seconds < 60) return `${seconds}s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ${seconds % 60}s`;
  return `${Math.floor(seconds / 3600)}h ${Math.floor((seconds % 3600) / 60)}m`;
};

const formatTime = (value) => {
  if (!value) return "尚未同步";
  return new Intl.DateTimeFormat("zh-CN", {
    year: "numeric", month: "2-digit", day: "2-digit",
    hour: "2-digit", minute: "2-digit", second: "2-digit",
    hour12: false, timeZone: "Asia/Shanghai",
  }).format(new Date(value));
};

async function request(path, options = {}) {
  const response = await fetch(path, {
    ...options,
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
  });
  const body = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw new Error(body.error || `${response.status} ${response.statusText}`);
  }
  return body;
}

function syncBadge(environment) {
  if (environment.paused) return '<span class="badge warn">已暂停</span>';
  if (environment.sync_status === "out_of_sync") {
    return '<span class="badge bad">不同步</span>';
  }
  if (environment.sync_status === "never_synced") {
    return '<span class="badge warn">未同步</span>';
  }
  return '<span class="badge ok">已同步</span>';
}

function environmentCard(environment) {
  const stale = environment.sync_status === "out_of_sync";
  const plan = environment.plan || {};
  const key = environment.key || {};
  const drift = stale ? `
    <div class="drift">
      状态传播中断。自 <b>${formatTime(environment.out_of_sync_since)}</b> 起已失联
      <b>${formatDuration(environment.out_of_sync_for_seconds)}</b>。
      计划落后 ${escapeHTML(environment.plan_version_lag)} 个版本。
    </div>` : "";
  const pauseAction = environment.paused
    ? `<button data-action="resume" data-env="${escapeHTML(environment.id)}">恢复</button>`
    : `<button data-action="pause" data-env="${escapeHTML(environment.id)}">暂停</button>`;
  return `
    <article class="card ${stale ? "stale" : ""}">
      <div class="card-head">
        <h2>${escapeHTML(environment.name)}${environment.paused ? " · 暂停" : ""}</h2>
        ${syncBadge(environment)}
      </div>
      <div class="facts">
        <div class="fact"><span>计划版本</span><strong>v${escapeHTML(plan.version)} · ${escapeHTML(plan.name)}</strong></div>
        <div class="fact"><span>密钥版本</span><strong>v${escapeHTML(key.version || "—")}</strong></div>
        <div class="fact"><span>最近同步</span><strong>${formatTime(environment.last_sync_at)}</strong></div>
        <div class="fact"><span>同步来源</span><strong>${escapeHTML(environment.sync_source || "本环境")}</strong></div>
      </div>
      <div class="fingerprint">密钥指纹 ${escapeHTML(key.fingerprint || "尚无密钥")}</div>
      ${drift}
      <div class="actions">
        ${pauseAction}
        <button data-action="rollback" data-env="${escapeHTML(environment.id)}">回滚</button>
        <button data-action="rotate" data-env="${escapeHTML(environment.id)}">轮换密钥</button>
        <button data-action="copy" data-env="${escapeHTML(environment.id)}">复制计划</button>
      </div>
    </article>`;
}

function render() {
  const dashboard = state.dashboard;
  if (!dashboard) return;
  const environments = dashboard.environments || [];
  const stale = environments.filter((item) => item.sync_status === "out_of_sync");
  document.getElementById("env-count").textContent = environments.length;
  const staleCount = document.getElementById("stale-count");
  staleCount.textContent = stale.length;
  staleCount.className = stale.length ? "bad" : "ok";
  const longest = stale.reduce(
    (max, item) => Math.max(max, item.out_of_sync_for_seconds || 0), 0,
  );
  document.getElementById("longest-stale").textContent = formatDuration(longest);
  document.getElementById("environments").innerHTML = environments.map(environmentCard).join("");

  const source = document.getElementById("source");
  const selected = state.source || environments[0]?.id || "";
  source.innerHTML = environments.map((environment) =>
    `<option value="${escapeHTML(environment.id)}" ${environment.id === selected ? "selected" : ""}>
      ${escapeHTML(environment.name)}
    </option>`).join("");

  document.getElementById("events").innerHTML = (dashboard.recent_events || [])
    .slice().reverse().map((event) => `
      <div class="event">
        <span>${formatTime(event.at)}</span>
        <code>${escapeHTML(event.type)}</code>
        <span>${escapeHTML(event.message)}</span>
      </div>`).join("") || '<div class="subtitle">暂无操作记录</div>';
}

async function refresh() {
  state.dashboard = await request("/api/dashboard");
  render();
}

function notify(message, bad = false) {
  const element = document.getElementById("notice");
  element.textContent = message;
  element.style.color = bad ? "var(--bad)" : "var(--muted)";
}

async function runAction(button) {
  const action = button.dataset.action;
  const environment = button.dataset.env;
  if (action === "copy" && environment === state.source) {
    notify("复制目标和同步源不能相同。", true);
    return;
  }
  const requests = {
    pause: () => request(`/api/environments/${encodeURIComponent(environment)}/pause`, { method: "POST", body: "{}" }),
    resume: () => request(`/api/environments/${encodeURIComponent(environment)}/resume`, { method: "POST", body: "{}" }),
    rollback: () => request(`/api/environments/${encodeURIComponent(environment)}/rollback`, { method: "POST", body: "{}" }),
    rotate: () => request(`/api/environments/${encodeURIComponent(environment)}/rotate-key`, { method: "POST", body: "{}" }),
    copy: () => request("/api/plans/copy", {
      method: "POST",
      body: JSON.stringify({ source_environment: state.source, target_environment: environment }),
    }),
  };
  if (!requests[action]) return;
  button.disabled = true;
  try {
    await requests[action]();
    notify(`已完成：${action} · ${environment}`);
  } catch (error) {
    notify(`${action} 失败：${error.message}`, true);
  } finally {
    button.disabled = false;
    await refresh().catch((error) => notify(`刷新失败：${error.message}`, true));
  }
}

document.addEventListener("click", (event) => {
  const button = event.target.closest("button[data-action]");
  if (button) runAction(button);
});

document.getElementById("source").addEventListener("change", (event) => {
  state.source = event.target.value;
});

document.getElementById("refresh").addEventListener("click", () => {
  refresh().catch((error) => notify(`刷新失败：${error.message}`, true));
});

document.getElementById("sync-all").addEventListener("click", async (event) => {
  const targets = (state.dashboard?.environments || [])
    .map((environment) => environment.id)
    .filter((id) => id !== state.source);
  if (!targets.length) return notify("没有可同步的目标环境。", true);
  event.target.disabled = true;
  try {
    const result = await request("/api/sync", {
      method: "POST",
      body: JSON.stringify({ source_environment: state.source, target_environments: targets }),
    });
    const failures = result.targets.filter((target) => target.error);
    notify(failures.length
      ? `部分环境中断：${failures.map((item) => item.environment).join(", ")}`
      : `已同步 ${result.targets.length} 个环境，密钥未复制。`, failures.length > 0);
  } catch (error) {
    notify(`多环境同步失败：${error.message}`, true);
  } finally {
    event.target.disabled = false;
    await refresh().catch((error) => notify(`刷新失败：${error.message}`, true));
  }
});

refresh().then(() => {
  const first = state.dashboard?.environments?.find((environment) => environment.id === "test");
  state.source = first?.id || state.dashboard?.environments?.[0]?.id || "";
  render();
}).catch((error) => notify(`加载失败：${error.message}`, true));
setInterval(() => refresh().catch(() => {}), 10000);
