"use strict";

const state = {
  rules: [],
  samples: [],
  selectedRuleId: null,
  lastRun: null,
};

const $ = (id) => document.getElementById(id);

async function api(path, options = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || `请求失败: ${res.status}`);
  }
  return res.status === 204 ? null : res.json();
}

function toast(message) {
  const el = $("toast") || document.body.appendChild(Object.assign(
    document.createElement("div"), { id: "toast", className: "toast" }));
  el.textContent = message;
  el.classList.add("show");
  setTimeout(() => el.classList.remove("show"), 2600);
}

const KIND_LABEL = { positive: "正向", negative: "反向", boundary: "边界" };
const VERDICT_LABEL = { hit: "命中", miss: "未命中", conflict: "冲突" };

function escapeHTML(value) {
  return String(value).replace(/[&<>"']/g, (ch) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[ch]));
}

async function loadRules() {
  state.rules = await api("/api/rules");
  renderRuleList();
  if (!state.selectedRuleId && state.rules.length > 0) {
    selectRule(state.rules[0].ID);
  } else if (state.selectedRuleId) {
    const current = state.rules.find((r) => r.ID === state.selectedRuleId);
    if (current) fillEditor(current);
  }
}

function renderRuleList() {
  $("ruleList").innerHTML = state.rules.map((rule) => `
    <li data-id="${rule.ID}" class="${rule.ID === state.selectedRuleId ? "active" : ""}">
      <div class="rule-name">${escapeHTML(rule.Name)}</div>
      <div class="rule-meta">
        v${rule.Version}
        ${rule.Enabled ? "" : '<span class="disabled-tag">· 已停用</span>'}
      </div>
    </li>`).join("");
  $("ruleList").querySelectorAll("li").forEach((li) => {
    li.addEventListener("click", () => selectRule(li.dataset.id));
  });
}

function fillEditor(rule) {
  $("ruleId").value = rule.ID;
  $("ruleName").value = rule.Name;
  $("rulePattern").value = rule.Pattern;
  $("ruleEnabled").checked = rule.Enabled;
  $("ruleVersion").textContent = `v${rule.Version}`;
  $("ruleUpdated").textContent = `最近保存：${rule.UpdatedAt}`;
}

function selectRule(id) {
  state.selectedRuleId = id;
  const rule = state.rules.find((item) => item.ID === id);
  if (rule) fillEditor(rule);
  renderRuleList();
}

function readEditor() {
  return {
    ID: $("ruleId").value,
    Name: $("ruleName").value.trim(),
    Pattern: $("rulePattern").value.trim(),
    Enabled: $("ruleEnabled").checked,
  };
}

async function saveRule() {
  const draft = readEditor();
  if (!draft.Name || !draft.Pattern) {
    toast("规则名称和正则表达式不能为空");
    return;
  }
  try {
    const saved = await api("/api/rules", {
      method: "POST",
      body: JSON.stringify(draft),
    });
    state.selectedRuleId = saved.ID;
    await loadRules();
    toast(`已保存为 v${saved.Version}`);
  } catch (err) {
    toast(err.message);
  }
}

function newRule() {
  state.selectedRuleId = null;
  $("ruleId").value = "";
  $("ruleName").value = "";
  $("rulePattern").value = "";
  $("ruleEnabled").checked = true;
  $("ruleVersion").textContent = "未保存";
  $("ruleUpdated").textContent = "";
  renderRuleList();
}

async function loadSamples() {
  state.samples = await api("/api/samples");
  renderSampleList();
}

function renderSampleList() {
  $("sampleList").innerHTML = state.samples.map((sample) => `
    <li data-id="${sample.ID}">
      <span class="kind-${sample.Kind}">${KIND_LABEL[sample.Kind] || sample.Kind}</span>
      <span class="sample-input" title="${escapeHTML(sample.Description || "")}">
        ${escapeHTML(sample.Input)}
      </span>
      <button class="btn btn-secondary btn-small" data-del="${sample.ID}">删除</button>
    </li>`).join("");
  $("sampleList").querySelectorAll("[data-del]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      await api(`/api/samples/${btn.dataset.del}`, { method: "DELETE" });
      await loadSamples();
      toast("样本已删除");
    });
  });
}

async function addSample() {
  const payload = {
    Kind: $("sampleKind").value,
    Input: $("sampleInput").value.trim(),
    Description: $("sampleDesc").value.trim(),
  };
  if (!payload.Input) {
    toast("样本输入不能为空");
    return;
  }
  try {
    await api("/api/samples", { method: "POST", body: JSON.stringify(payload) });
    $("sampleInput").value = "";
    $("sampleDesc").value = "";
    await loadSamples();
    toast("样本已添加");
  } catch (err) {
    toast(err.message);
  }
}

async function runTests(useDraft) {
  const editor = readEditor();
  if (!editor.ID) {
    toast("请先选择一条已有规则，或先保存新规则");
    return;
  }
  const body = useDraft
    ? { draft: { ...editor, ID: editor.ID } }
    : { ruleId: editor.ID };
  try {
    const run = await api("/api/test-runs", {
      method: "POST",
      body: JSON.stringify(body),
    });
    state.lastRun = run;
    renderResults(run);
    await loadHistory();
    toast(`测试完成：通过 ${run.Passed}/${run.Total}`);
  } catch (err) {
    toast(err.message);
  }
}

function renderResults(run) {
  $("runSummary").textContent =
    `规则 v${run.RuleVersion}${run.Draft ? "（草稿）" : ""} · ` +
    `命中 ${run.Hit} · 未命中 ${run.Miss} · 冲突 ${run.Conflict} · ` +
    `通过 ${run.Passed}/${run.Total}`;
  $("resultBody").innerHTML = run.Results.map((row) => `
    <tr>
      <td class="kind-${row.Kind}">${KIND_LABEL[row.Kind] || row.Kind}</td>
      <td>${escapeHTML(row.Input)}</td>
      <td><span class="badge badge-${row.Verdict}">${VERDICT_LABEL[row.Verdict] || row.Verdict}</span></td>
      <td class="matched-tags">${row.MatchedRule.length ? row.MatchedRule.map(escapeHTML).join(", ") : "—"}</td>
      <td>${escapeHTML(row.Reason)}</td>
    </tr>`).join("");
}

async function loadHistory() {
  const runs = await api("/api/test-runs");
  $("historyList").innerHTML = runs.length ? runs.map((run) => `
    <li data-id="${run.ID}">
      <div class="hist-top">
        <span class="hist-version">${escapeHTML(run.RuleID)} · v${run.RuleVersion}</span>
        ${run.Draft ? '<span class="draft-flag">草稿运行</span>' : ""}
      </div>
      <div>通过 ${run.Passed}/${run.Total} · 命中 ${run.Hit} · 未命中 ${run.Miss} · 冲突 ${run.Conflict}</div>
      <div class="muted">${run.RanAt}</div>
    </li>`).join("")
    : '<li class="muted">暂无测试历史</li>';
  $("historyList").querySelectorAll("li[data-id]").forEach((li) => {
    li.addEventListener("click", () => showHistoryDetail(li.dataset.id));
  });
}

async function showHistoryDetail(id) {
  const run = await api(`/api/test-runs/${id}`);
  const detail = $("historyDetail");
  detail.classList.remove("hidden");
  detail.innerHTML = `
    <h3>历史详情 · ${escapeHTML(run.RuleID)} v${run.RuleVersion}${run.Draft ? "（草稿）" : ""}</h3>
    <p class="muted">运行时间：${run.RanAt} ｜ 正则：<code>${escapeHTML(run.RuleSnapshot.Pattern)}</code></p>
    <table class="result-table">
      <thead><tr><th>类型</th><th>样本输入</th><th>判定</th><th>命中规则</th><th>说明</th></tr></thead>
      <tbody>
        ${run.Results.map((row) => `
          <tr>
            <td class="kind-${row.Kind}">${KIND_LABEL[row.Kind] || row.Kind}</td>
            <td>${escapeHTML(row.Input)}</td>
            <td><span class="badge badge-${row.Verdict}">${VERDICT_LABEL[row.Verdict] || row.Verdict}</span></td>
            <td class="matched-tags">${row.MatchedRule.length ? row.MatchedRule.map(escapeHTML).join(", ") : "—"}</td>
            <td>${escapeHTML(row.Reason)}</td>
          </tr>`).join("")}
      </tbody>
    </table>`;
}

function bindEvents() {
  $("newRuleBtn").addEventListener("click", newRule);
  $("saveRuleBtn").addEventListener("click", saveRule);
  $("addSampleBtn").addEventListener("click", addSample);
  $("runDraftBtn").addEventListener("click", () => runTests(true));
  $("runSavedBtn").addEventListener("click", () => runTests(false));
}

async function init() {
  bindEvents();
  try {
    await Promise.all([loadRules(), loadSamples(), loadHistory()]);
  } catch (err) {
    toast(`初始化失败: ${err.message}`);
  }
}

init();
