"use strict";

const byId = (id) => document.getElementById(id);
let consoleState = null;
let csrfToken = "";
let toastTimer = null;
let activeRequest = null;

const actionLabels = {
  "key.destroy": "销毁生产密钥",
  "rotation.shorten": "缩短轮换窗口",
  "audit.disable": "关闭审计",
  "key.rotate": "轮换密钥",
  "audit.enable": "开启审计"
};

const statusLabels = {
  pending: "待审批",
  approved: "已通过",
  executed: "已执行",
  rejected: "已驳回",
  expired: "已过期",
  cancelled: "已撤回",
  active: "使用中",
  destroyed: "已销毁"
};

function node(tag, props = {}, ...children) {
  const element = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (key === "class") element.className = value;
    else if (key === "text") element.textContent = value;
    else if (key === "dataset") Object.assign(element.dataset, value);
    else if (key.startsWith("on") && typeof value === "function") {
      element.addEventListener(key.slice(2), value);
    } else if (value === false) {
      continue;
    } else if (value === true) {
      element.setAttribute(key, "");
    } else if (value !== undefined && value !== null) {
      element.setAttribute(key, String(value));
    }
  }
  for (const child of children.flat()) {
    if (child === null || child === undefined) continue;
    element.append(child instanceof Node ? child : document.createTextNode(String(child)));
  }
  return element;
}

function badge(label, tone) {
  return node("span", { class: `badge ${tone || ""}`, text: label });
}

function formatTime(value) {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleString("zh-CN", { hour12: false });
}

function showToast(message, isError = false) {
  const toast = byId("toast");
  clearTimeout(toastTimer);
  toast.textContent = message;
  toast.className = `toast${isError ? " error" : ""}`;
  toast.hidden = false;
  toastTimer = setTimeout(() => { toast.hidden = true; }, 4200);
}

async function api(path, options = {}) {
  const method = options.method || "GET";
  const headers = { Accept: "application/json" };
  if (options.body !== undefined) headers["Content-Type"] = "application/json";
  if (method !== "GET" && csrfToken) headers["X-CSRF-Token"] = csrfToken;
  const response = await fetch(path, {
    method,
    credentials: "same-origin",
    headers,
    body: options.body === undefined ? undefined : JSON.stringify(options.body)
  });
  let data = {};
  try { data = await response.json(); } catch (_) { /* no JSON body */ }
  if (!response.ok) {
    if (response.status === 401) showLogin();
    const message = data?.error?.message || "请求失败";
    throw new Error(message);
  }
  return data;
}

function showLogin() {
  consoleState = null;
  csrfToken = "";
  byId("app-view").hidden = true;
  byId("login-view").hidden = false;
}

function showApp() {
  byId("login-view").hidden = true;
  byId("app-view").hidden = false;
}

async function loadState() {
  const state = await api("/api/state");
  consoleState = state;
  csrfToken = state.csrf_token;
  renderState();
  await loadAudit();
}

async function loadAudit() {
  try {
    const audit = await api("/api/audit");
    renderAudit(audit);
  } catch (error) {
    if (error.message !== "请先登录") showToast(error.message, true);
  }
}

async function login(event) {
  event.preventDefault();
  const errorNode = byId("login-error");
  errorNode.textContent = "";
  const button = event.currentTarget.querySelector("button[type=submit]");
  button.disabled = true;
  try {
    const result = await api("/api/login", {
      method: "POST",
      body: {
        username: byId("username").value.trim(),
        password: byId("password").value
      }
    });
    csrfToken = result.csrf_token;
    byId("password").value = "";
    showApp();
    await loadState();
  } catch (error) {
    errorNode.textContent = error.message;
  } finally {
    button.disabled = false;
  }
}

async function logout() {
  try {
    await api("/api/logout", { method: "POST", body: {} });
  } catch (error) {
    showToast(error.message, true);
  }
  showLogin();
}

async function rotateKey(keyId) {
  if (!window.confirm("确认直接轮换此密钥？旧指纹将立即被替换。")) return;
  try {
    const result = await api(`/api/keys/${encodeURIComponent(keyId)}/rotate`, { method: "POST", body: {} });
    showToast(result.message || "密钥轮换完成");
    await loadState();
  } catch (error) {
    showToast(error.message, true);
  }
}

async function enableAudit() {
  if (!window.confirm("确认重新开启审计？这是安全的直接操作，不需要双人审批。")) return;
  try {
    const result = await api("/api/settings/audit/enable", { method: "POST", body: {} });
    showToast(result.message || "审计已开启");
    await loadState();
  } catch (error) {
    showToast(error.message, true);
  }
}

function renderState() {
  if (!consoleState) return;
  byId("current-user").textContent = `管理员 · ${consoleState.user.username}`;
  renderSummary();
  renderKeys();
  renderAuditControl();
  renderApprovals();
}

function renderSummary() {
  const activeKeys = consoleState.keys.filter((key) => key.status === "active").length;
  const pending = consoleState.approvals.filter((item) => item.status === "pending").length;
  const approved = consoleState.approvals.filter((item) => item.status === "approved").length;
  const metrics = [
    ["生产密钥", `${activeKeys} / ${consoleState.keys.length}`, "使用中 / 总数"],
    ["待审批", String(pending), "需要另一位管理员处理"],
    ["待执行", String(approved), "仅原申请人可执行"],
    ["审计状态", consoleState.audit_enabled ? "开启" : "关闭", consoleState.audit_enabled ? "常规事件记录中" : "仅安全审批事件留痕"]
  ];
  const container = byId("summary");
  container.replaceChildren(...metrics.map(([label, value, hint]) =>
    node("article", { class: "metric" },
      node("span", { text: label }),
      node("strong", { text: value }),
      node("span", { text: hint })
    )
  ));
}

function renderKeys() {
  const grid = byId("key-grid");
  if (!consoleState.keys.length) {
    grid.replaceChildren(node("div", { class: "empty", text: "暂无生产密钥" }));
    return;
  }
  grid.replaceChildren(...consoleState.keys.map((key) => {
    const active = key.status === "active";
    const actions = [
      node("button", { class: "ghost small", text: "轮换", disabled: !active, onclick: () => rotateKey(key.id) })
    ];
    if (active) {
      actions.push(
        node("button", {
          class: "ghost small", text: "缩短窗口",
          onclick: () => openRequest("rotation.shorten", key.id, key.name,
            `当前窗口为 ${key.rotation_window_days} 天。新窗口必须更短，且需另一位管理员审批。`)
        }),
        node("button", {
          class: "danger small", text: "销毁密钥",
          onclick: () => openRequest("key.destroy", key.id, key.name,
            "销毁后密钥不可恢复。该动作必须由另一位管理员审批，并由你在审批有效期内执行。")
        })
      );
    }
    return node("article", { class: `key-card ${key.status}` },
      node("div", { class: "key-top" },
        node("div", {},
          node("h3", { text: key.name }),
          node("span", { class: "muted", text: `${key.environment} / ${key.id}` })
        ),
        badge(statusLabels[key.status] || key.status, key.status)
      ),
      node("code", { class: "fingerprint", text: key.fingerprint }),
      node("div", { class: "key-meta" },
        node("span", { text: `轮换窗口 ${key.rotation_window_days} 天` }),
        node("span", { text: `上次轮换 ${formatTime(key.rotated_at)}` }),
        key.destroyed_at ? node("span", { text: `销毁于 ${formatTime(key.destroyed_at)}` }) : null
      ),
      node("div", { class: "key-actions" }, actions)
    );
  }));
}

function renderAuditControl() {
  const container = byId("audit-control");
  if (consoleState.audit_enabled) {
    container.replaceChildren(
      node("div", {},
        node("strong", { text: "审计记录已开启" }),
        node("p", { text: "关闭审计属于高风险动作，必须经过另一位管理员审批。" })
      ),
      node("button", {
        class: "danger", text: "申请关闭审计",
        onclick: () => openRequest("audit.disable", "", "全局审计",
          "关闭后，常规业务事件将停止写入审计日志；审批与开关审计等安全事件仍会强制留痕。")
      })
    );
  } else {
    container.replaceChildren(
      node("div", {},
        node("strong", { text: "审计记录已关闭" }),
        node("p", { text: "开启审计是安全的恢复动作，可由任一管理员直接执行。" })
      ),
      node("button", { class: "primary", text: "重新开启审计", onclick: enableAudit })
    );
  }
}

function renderApprovals() {
  const list = byId("approval-list");
  if (!consoleState.approvals.length) {
    list.replaceChildren(node("div", { class: "empty", text: "暂无审批记录" }));
    return;
  }
  list.replaceChildren(...consoleState.approvals.map(renderApproval));
}

function renderApproval(item) {
  const isRequester = item.requested_by.id === consoleState.user.id;
  const title = actionLabels[item.action] || item.action;
  const target = item.target_id ? ` · ${item.target_id}` : "";
  const actions = [];
  if (item.can_approve) {
    actions.push(
      node("button", { class: "primary small", text: "批准", onclick: () => decideApproval(item.id, "approve") }),
      node("button", { class: "danger small", text: "驳回", onclick: () => decideApproval(item.id, "reject") })
    );
  }
  if (item.status === "pending" && isRequester) {
    actions.push(node("button", { class: "ghost small", text: "撤回申请", onclick: () => cancelApproval(item.id) }));
  }
  if (item.can_execute) {
    actions.push(node("button", { class: "danger small", text: "确认执行", onclick: () => executeApproval(item.id) }));
  }
  if (item.status === "approved" && !isRequester) {
    actions.push(node("span", { class: "muted", text: "等待原申请人执行" }));
  }

  const details = [
    `申请人 ${item.requested_by.username}`,
    item.approved_by ? `审批人 ${item.approved_by.username}` : null,
    `截止 ${formatTime(item.effective_expires_at)}`
  ].filter(Boolean).join(" · ");

  return node("article", { class: `approval ${item.status}` },
    node("div", { class: "approval-head" },
      node("div", {},
        node("h3", { text: `${title}${target}` }),
        node("span", { class: "approval-meta", text: details })
      ),
      badge(statusLabels[item.status] || item.status, item.status)
    ),
    node("p", { class: "approval-reason", text: item.reason }),
    item.payload && item.payload.window_days
      ? node("p", { class: "approval-meta", text: `申请新窗口：${item.payload.window_days} 天` })
      : null,
    item.decision_note ? node("p", { class: "approval-meta", text: `审批备注：${item.decision_note}` }) : null,
    actions.length ? node("div", { class: "approval-actions" }, actions) : null
  );
}

function renderAudit(result) {
  const body = byId("audit-events");
  const events = result.events || [];
  byId("audit-integrity").textContent = result.integrity === "ok"
    ? `哈希链完整 · ${events.length} 条`
    : "哈希链校验失败";
  byId("audit-integrity").className = result.integrity === "ok" ? "integrity" : "integrity error";
  if (!events.length) {
    body.replaceChildren(node("tr", {}, node("td", { colspan: "5", class: "muted", text: "暂无审计事件" })));
    return;
  }
  body.replaceChildren(...events.map((event) => node("tr", {},
    node("td", { text: formatTime(event.occurred_at) }),
    node("td", { text: event.actor.username || "系统" }),
    node("td", { text: actionLabels[event.action] || event.action }),
    node("td", { text: event.object_id || event.object_type }),
    node("td", {}, badge(event.outcome, event.outcome === "success" || event.outcome === "executed" ? "executed" : "pending"))
  )));
}

function openRequest(action, targetId, targetName, description) {
  activeRequest = { action, targetId };
  byId("dialog-title").textContent = `申请：${actionLabels[action] || action}`;
  byId("dialog-description").textContent = `${targetName}。${description}`;
  byId("dialog-action").value = action;
  byId("dialog-target").value = targetId;
  byId("dialog-reason").value = "";
  const windowField = byId("window-field");
  const windowInput = byId("dialog-window");
  const showWindow = action === "rotation.shorten";
  windowField.hidden = !showWindow;
  windowInput.required = showWindow;
  windowInput.value = "";
  if (showWindow) {
    const key = consoleState.keys.find((item) => item.id === targetId);
    if (key) windowInput.max = String(key.rotation_window_days - 1);
  }
  byId("action-dialog").showModal();
}

async function submitRequest(event) {
  event.preventDefault();
  if (!activeRequest) return;
  const submit = event.currentTarget.querySelector("button[type=submit]");
  const payload = {};
  if (activeRequest.action === "rotation.shorten") {
    payload.window_days = Number(byId("dialog-window").value);
  }
  submit.disabled = true;
  try {
    const result = await api("/api/approvals", {
      method: "POST",
      body: {
        action: activeRequest.action,
        target_id: activeRequest.targetId,
        payload,
        reason: byId("dialog-reason").value.trim()
      }
    });
    byId("action-dialog").close();
    activeRequest = null;
    showToast(result.message || "审批申请已创建");
    await loadState();
  } catch (error) {
    showToast(error.message, true);
  } finally {
    submit.disabled = false;
  }
}

async function decideApproval(id, decision) {
  const prompt = decision === "approve"
    ? "确认批准该高风险动作？批准后仅原申请人可在有效期内执行。"
    : "确认驳回该申请？";
  if (!window.confirm(prompt)) return;
  try {
    const result = await api(`/api/approvals/${encodeURIComponent(id)}/${decision}`, {
      method: "POST",
      body: { note: "" }
    });
    showToast(result.message || "审批状态已更新");
    await loadState();
  } catch (error) {
    showToast(error.message, true);
  }
}

async function cancelApproval(id) {
  if (!window.confirm("确认撤回这条待审批申请？")) return;
  try {
    const result = await api(`/api/approvals/${encodeURIComponent(id)}/cancel`, {
      method: "POST",
      body: {}
    });
    showToast(result.message || "申请已撤回");
    await loadState();
  } catch (error) {
    showToast(error.message, true);
  }
}

async function executeApproval(id) {
  if (!window.confirm("确认立即执行该高风险动作？此操作不可撤销。")) return;
  try {
    const result = await api(`/api/approvals/${encodeURIComponent(id)}/execute`, {
      method: "POST",
      body: {}
    });
    showToast(result.message || "高风险动作已执行");
    await loadState();
  } catch (error) {
    showToast(error.message, true);
  }
}

async function refresh() {
  const button = byId("refresh-button");
  button.disabled = true;
  try {
    await loadState();
    showToast("状态已刷新");
  } catch (error) {
    showToast(error.message, true);
  } finally {
    button.disabled = false;
  }
}

async function initialize() {
  byId("login-form").addEventListener("submit", login);
  byId("logout-button").addEventListener("click", logout);
  byId("refresh-button").addEventListener("click", refresh);
  byId("action-form").addEventListener("submit", submitRequest);
  byId("dialog-cancel").addEventListener("click", () => byId("action-dialog").close());
  try {
    const me = await api("/api/me");
    csrfToken = me.csrf_token;
    showApp();
    await loadState();
  } catch (error) {
    showLogin();
    if (error.message !== "请先登录") byId("login-error").textContent = error.message;
  }
}

document.addEventListener("DOMContentLoaded", initialize);
