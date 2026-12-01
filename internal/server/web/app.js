"use strict";

const state = {
  draft: [],
  activeVersion: 0,
  report: null,
  editingIndex: null,
  editExceptions: [],
};

const $ = (sel) => document.querySelector(sel);
const $$ = (sel) => Array.from(document.querySelectorAll(sel));

async function api(path, options = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new Error(body.message || `HTTP ${res.status}`);
    err.body = body;
    throw err;
  }
  return body;
}

function toast(message, kind = "") {
  const el = document.createElement("div");
  el.className = `toast ${kind}`;
  el.textContent = message;
  document.body.appendChild(el);
  requestAnimationFrame(() => el.classList.add("show"));
  setTimeout(() => {
    el.classList.remove("show");
    setTimeout(() => el.remove(), 300);
  }, 3200);
}

function escapeHTML(value) {
  return String(value ?? "").replace(/[&<>"']/g, (ch) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[ch]));
}

async function loadState() {
  const data = await api("/api/state");
  state.draft = data.store.draft || [];
  state.activeVersion = data.store.activeVersion;
  state.report = data.report;
  renderAll();
}

function renderAll() {
  renderBadges();
  renderTable();
  renderReport();
}

function renderBadges() {
  $("#activeBadge").textContent = `生效版本 v${state.activeVersion}`;
  const errors = state.report ? state.report.errors : 0;
  const warnings = state.report ? state.report.warnings : 0;
  const status = $("#draftStatus");
  if (errors > 0) {
    status.textContent = `草稿有 ${errors} 个错误 / ${warnings} 个警告，禁止发布`;
    status.className = "badge err";
  } else {
    status.textContent = `草稿可发布（${warnings} 个警告）`;
    status.className = "badge ok";
  }
  $("#btnPublish").disabled = errors > 0;
}

function errorRuleIds() {
  if (!state.report) return new Set();
  const ids = new Set();
  for (const issue of state.report.issues) {
    if (issue.severity === "error" && issue.ruleId) ids.add(issue.ruleId);
  }
  return ids;
}

function renderTable() {
  const tbody = $("#ruleTable tbody");
  const errIds = errorRuleIds();
  tbody.innerHTML = state.draft.map((rule, idx) => {
    const exceptions = (rule.exceptions || [])
      .map((ex) => `<span class="tag">${escapeHTML(ex.contextPath)} ∈ ${escapeHTML((ex.values || []).join(","))}</span>`)
      .join("") || '<span class="hint">无</span>';
    return `
      <tr class="${errIds.has(rule.id) ? "row-err" : ""}">
        <td>${rule.priority}</td>
        <td><code>${escapeHTML(rule.id)}</code></td>
        <td>${escapeHTML(rule.name)}</td>
        <td class="path">${escapeHTML(rule.fieldPath)}</td>
        <td>${escapeHTML(rule.valueType)}</td>
        <td>${escapeHTML(rule.action)}</td>
        <td><div class="ex-tags">${exceptions}</div></td>
        <td><span class="pill ${rule.enabled ? "on" : "off"}">${rule.enabled ? "启用" : "停用"}</span></td>
        <td>
          <button class="btn small" data-edit="${idx}">编辑</button>
          <button class="btn small danger" data-del="${idx}">删除</button>
        </td>
      </tr>`;
  }).join("");

  $$("#ruleTable [data-edit]").forEach((btn) =>
    btn.addEventListener("click", () => openEditor(Number(btn.dataset.edit))));
  $$("#ruleTable [data-del]").forEach((btn) =>
    btn.addEventListener("click", () => deleteRule(Number(btn.dataset.del))));
}

function deleteRule(idx) {
  const rule = state.draft[idx];
  if (!confirm(`确认删除规则 ${rule.name} (${rule.id})？`)) return;
  state.draft.splice(idx, 1);
  validateLocalDraft();
}

$$(".tab").forEach((tab) => {
  tab.addEventListener("click", () => {
    $$(".tab").forEach((t) => t.classList.remove("active"));
    $$(".panel").forEach((p) => p.classList.remove("active"));
    tab.classList.add("active");
    $(`#tab-${tab.dataset.tab}`).classList.add("active");
    if (tab.dataset.tab === "versions") loadVersions();
  });
});

function openEditor(idx) {
  state.editingIndex = idx;
  const rule = idx === null || idx === undefined
    ? { id: "", name: "", fieldPath: "", valueType: "string", action: "mask",
        params: { maskChar: "*", keepPrefix: 0, keepSuffix: 0 },
        exceptions: [], priority: nextPriority(), enabled: true }
    : structuredClone(state.draft[idx]);
  state.editExceptions = rule.exceptions ? structuredClone(rule.exceptions) : [];
  $("#modalTitle").textContent = idx === null || idx === undefined ? "新建规则" : `编辑规则 ${rule.id}`;
  const form = $("#ruleForm");
  form.id.value = rule.id;
  form.name.value = rule.name;
  form.fieldPath.value = rule.fieldPath;
  form.valueType.value = rule.valueType;
  form.action.value = rule.action;
  form.priority.value = rule.priority;
  form.maskChar.value = rule.params?.maskChar || "*";
  form.keepPrefix.value = rule.params?.keepPrefix || 0;
  form.keepSuffix.value = rule.params?.keepSuffix || 0;
  form.enabled.checked = !!rule.enabled;
  renderExceptionRows();
  $("#editorModal").classList.remove("hidden");
}

function nextPriority() {
  return state.draft.reduce((max, r) => Math.max(max, r.priority || 0), 0) + 10;
}

function renderExceptionRows() {
  $("#exceptionRows").innerHTML = state.editExceptions.map((ex, idx) => `
    <div class="exception-row">
      <input data-ex-path="${idx}" placeholder="上下文字段路径，如 env" value="${escapeHTML(ex.contextPath)}">
      <input data-ex-values="${idx}" placeholder="触发值，逗号分隔，如 dev,test" value="${escapeHTML((ex.values || []).join(","))}">
      <button type="button" class="btn small danger" data-ex-del="${idx}">删除</button>
    </div>`).join("");
  $$("[data-ex-path]").forEach((input) =>
    input.addEventListener("input", () => {
      state.editExceptions[Number(input.dataset.exPath)].contextPath = input.value;
    }));
  $$("[data-ex-values]").forEach((input) =>
    input.addEventListener("input", () => {
      state.editExceptions[Number(input.dataset.exValues)].values =
        input.value.split(",").map((v) => v.trim()).filter(Boolean);
    }));
  $$("[data-ex-del]").forEach((btn) =>
    btn.addEventListener("click", () => {
      state.editExceptions.splice(Number(btn.dataset.exDel), 1);
      renderExceptionRows();
    }));
}

$("#btnAddException").addEventListener("click", () => {
  state.editExceptions.push({ contextPath: "", values: [] });
  renderExceptionRows();
});

$("#btnAdd").addEventListener("click", () => openEditor(null));
$("#btnCancelEdit").addEventListener("click", () => $("#editorModal").classList.add("hidden"));

$("#ruleForm").addEventListener("submit", (event) => {
  event.preventDefault();
  const form = event.target;
  const rule = {
    id: form.id.value.trim(),
    name: form.name.value.trim(),
    fieldPath: form.fieldPath.value.trim(),
    valueType: form.valueType.value,
    action: form.action.value,
    params: {
      maskChar: form.maskChar.value,
      keepPrefix: Number(form.keepPrefix.value) || 0,
      keepSuffix: Number(form.keepSuffix.value) || 0,
    },
    exceptions: structuredClone(state.editExceptions).filter((ex) => ex.contextPath.trim()),
    priority: Number(form.priority.value) || 0,
    enabled: form.enabled.checked,
  };
  if (state.editingIndex === null || state.editingIndex === undefined) {
    state.draft.push(rule);
  } else {
    state.draft[state.editingIndex] = rule;
  }
  $("#editorModal").classList.add("hidden");
  validateLocalDraft();
});

async function validateLocalDraft() {
  try {
    state.report = await api("/api/rules/validate", {
      method: "POST",
      body: JSON.stringify({ rules: state.draft }),
    });
  } catch (err) {
    toast(`校验请求失败: ${err.message}`, "error");
    return;
  }
  renderAll();
}

$("#btnValidate").addEventListener("click", async () => {
  await validateLocalDraft();
  toast("校验完成", state.report.errors ? "error" : "success");
});
$("#btnRevalidate").addEventListener("click", validateLocalDraft);

function renderReport() {
  const report = state.report;
  if (!report) return;
  $("#issueSummary").innerHTML = `
    <div class="card error"><div class="num">${report.errors}</div><div>错误（阻止发布）</div></div>
    <div class="card warn"><div class="num">${report.warnings}</div><div>警告</div></div>
    <div class="card ${report.publishable ? "ok" : "error"}">
      <div class="num">${report.publishable ? "可发布" : "不可发布"}</div><div>当前草稿状态</div>
    </div>`;

  $("#issueList").innerHTML = report.issues.length
    ? report.issues.map((issue) => `
      <li class="issue ${issue.severity}">
        <strong>${issue.severity === "error" ? "错误" : "警告"} · ${escapeHTML(issue.code)}</strong>
        ${issue.ruleId ? `规则 <code>${escapeHTML(issue.ruleId)}</code>` : ""}
        ${issue.fieldPath ? `字段 <code>${escapeHTML(issue.fieldPath)}</code>` : ""}
        <div>${escapeHTML(issue.message)}</div>
      </li>`).join("")
    : '<li class="hint">没有校验问题。</li>';

  $("#conflictList").innerHTML = report.conflicts.length
    ? report.conflicts.map((c) => `
      <li class="conflict ${c.resolved ? "resolved" : "unresolved"}">
        <strong>${c.resolved ? "已消解冲突" : "未消解冲突"}</strong>
        字段 <code>${escapeHTML(c.fieldPath)}</code>
        涉及规则 ${c.ruleIds.map((id) => `<code>${escapeHTML(id)}</code>`).join(" ")}
        <div>${escapeHTML(c.detail)}</div>
      </li>`).join("")
    : '<li class="hint">没有冲突规则。</li>';
}

$("#btnSave").addEventListener("click", async () => {
  try {
    const data = await api("/api/rules/draft", {
      method: "PUT",
      body: JSON.stringify({ rules: state.draft }),
    });
    state.report = data.report;
    renderAll();
    toast(data.report.errors
      ? `草稿已保存，但有 ${data.report.errors} 个错误，不能发布`
      : "草稿已保存", data.report.errors ? "error" : "success");
  } catch (err) {
    toast(`保存失败: ${err.message}`, "error");
  }
});

$("#btnPublish").addEventListener("click", async () => {
  const note = prompt("发布说明（可选）", "") || "";
  try {
    const data = await api("/api/rules/publish", {
      method: "POST",
      body: JSON.stringify({ note }),
    });
    state.activeVersion = data.activeVersion;
    toast(`已发布为生效版本 v${data.activeVersion}`, "success");
    await loadState();
  } catch (err) {
    if (err.body?.report) {
      state.report = err.body.report;
      renderAll();
    }
    toast("发布被拒绝：存在错误规则，生效版本未变更", "error");
  }
});

async function loadVersions() {
  const data = await api("/api/versions");
  const list = $("#versionList");
  list.innerHTML = (data.snapshots || []).slice().reverse().map((snap) => `
    <li class="version-item ${snap.version === data.activeVersion ? "current" : ""}">
      <div>
        <strong>v${snap.version}</strong>
        ${snap.version === data.activeVersion ? '<span class="pill on">当前生效</span>' : ""}
        <div class="hint">${escapeHTML(snap.note || "无说明")} ·
          ${new Date(snap.published).toLocaleString()} · ${snap.rules.length} 条规则</div>
      </div>
      ${snap.version === data.activeVersion ? "" :
        `<button class="btn small" data-rollback="${snap.version}">回滚到此版本</button>`}
    </li>`).join("");
  $$("[data-rollback]").forEach((btn) =>
    btn.addEventListener("click", () => rollback(Number(btn.dataset.rollback))));
}

$("#btnRefreshVersions").addEventListener("click", loadVersions);

async function rollback(version) {
  if (!confirm(`确认将草稿与生效版本回滚到 v${version}？`)) return;
  try {
    await api(`/api/versions/${version}/rollback`, { method: "POST", body: "{}" });
    toast(`已回滚到 v${version}`, "success");
    await loadState();
  } catch (err) {
    toast(`回滚失败: ${err.message}`, "error");
  }
}

$("#maskInput").value = JSON.stringify({
  env: "prod",
  user: { phone: "13812345678", idCard: "110101199003077654", password: "secret" },
  headers: { authorization: "Bearer abc.def.ghi" },
  items: [{ id: 1 }, { id: 2 }],
}, null, 2);

$("#btnMask").addEventListener("click", async () => {
  let entry;
  try {
    entry = JSON.parse($("#maskInput").value);
  } catch (err) {
    toast(`输入不是合法 JSON: ${err.message}`, "error");
    return;
  }
  try {
    const data = await api("/api/mask", {
      method: "POST",
      body: JSON.stringify({ entry }),
    });
    $("#maskOutput").textContent = JSON.stringify(data.result, null, 2);
  } catch (err) {
    toast(`脱敏失败: ${err.message}`, "error");
  }
});

loadState().catch((err) => toast(`初始化失败: ${err.message}`, "error"));
