const state = {
  cases: [],
  suggestions: [],
  selectedIds: new Set(),
  activeCaseId: null,
  detail: null,
  modalHandler: null,
};

const $ = (selector, root = document) => root.querySelector(selector);

function escapeHtml(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#039;");
}

function toast(message, isError = false) {
  const node = $("#toast");
  node.textContent = message;
  node.classList.toggle("error", isError);
  node.classList.add("show");
  window.clearTimeout(toast.timer);
  toast.timer = window.setTimeout(() => node.classList.remove("show"), 3200);
}

async function api(path, options = {}) {
  const response = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
    ...options,
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) {
    const detail = data.detail;
    const message = Array.isArray(detail)
      ? detail.map((item) => item.msg).join("；")
      : detail || `请求失败 (${response.status})`;
    throw new Error(message);
  }
  return data;
}

function formatTime(value) {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return new Intl.DateTimeFormat("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  }).format(date);
}

function caseAliasChips(item, limit = 3) {
  const aliases = (item.aliases || []).slice(0, limit);
  const extra = (item.aliases || []).length - aliases.length;
  return [
    ...aliases.map(
      (alias) => `<span class="alias">${escapeHtml(alias.alias)}</span>`,
    ),
    extra > 0 ? `<span class="alias">+${extra}</span>` : "",
  ].join("");
}

function caseCard(item) {
  const checked = state.selectedIds.has(item.id) ? "checked" : "";
  const active = state.activeCaseId === item.id ? "active" : "";
  return `
    <div class="case-item ${active}" data-case-id="${item.id}">
      <div class="case-top">
        <input class="case-check" type="checkbox" data-select-id="${item.id}"
          aria-label="选择 ${escapeHtml(item.title)}" ${checked}>
        <button class="button ghost small case-open" type="button">
          查看
        </button>
      </div>
      <div class="case-title">${escapeHtml(item.title)}</div>
      <div class="case-meta">
        ${item.is_merged ? `<span class="badge orange">${item.member_count} 案合并</span>` : ""}
        <span>${item.source_count} 来源</span>
        <span>${escapeHtml(item.assignee || "未指派")}</span>
        <span>${item.pending_suggestion_count} 条建议</span>
      </div>
      <div class="case-meta">${caseAliasChips(item)}</div>
    </div>`;
}

function suggestionCard(item) {
  return `
    <button class="suggestion-card" type="button" data-suggestion-id="${item.id}">
      <div class="case-top">
        <span class="badge green">别名命中</span>
        <span class="badge">#${item.id}</span>
      </div>
      <div class="matched">
        ${item.matched_aliases
          .map((alias) => `<span class="alias">${escapeHtml(alias)}</span>`)
          .join("")}
      </div>
      <div class="two-cases">
        <span>${escapeHtml(item.left_case.title)}</span>
        <span>↔ ${escapeHtml(item.right_case.title)}</span>
      </div>
    </button>`;
}

function renderLists() {
  $("#case-count").textContent = state.cases.length;
  $("#suggestion-count").textContent = state.suggestions.length;
  $("#case-list").innerHTML = state.cases.length
    ? state.cases.map(caseCard).join("")
    : '<p class="hint">还没有案件，点击右上角登记来源案件。</p>';
  $("#suggestion-list").innerHTML = state.suggestions.length
    ? state.suggestions.map(suggestionCard).join("")
    : '<p class="hint">暂无共享别名，因此没有待确认合并建议。</p>';
  const selected = [...state.selectedIds];
  $("#selection-copy").textContent = selected.length
    ? `已选择 ${selected.length} 个案件`
    : "未选择案件";
  $("#manual-merge-button").disabled = selected.length < 2;
}

async function loadLists() {
  const [cases, suggestions] = await Promise.all([
    api("/api/cases"),
    api("/api/merge-suggestions?status=pending"),
  ]);
  state.cases = cases;
  state.suggestions = suggestions;
  const available = new Set(cases.map((item) => item.id));
  state.selectedIds = new Set(
    [...state.selectedIds].filter((id) => available.has(id)),
  );
  renderLists();
}

async function openCase(caseId) {
  state.detail = await api(`/api/cases/${caseId}`);
  state.activeCaseId = state.detail.id;
  renderLists();
  renderDetail(state.detail);
}

async function refresh() {
  try {
    await loadLists();
    if (state.activeCaseId) {
      await openCase(state.activeCaseId);
    }
  } catch (error) {
    toast(error.message, true);
  }
}

function diffMarkup(item) {
  if (!item) return "";
  if (!item.diff.length) {
    return `<p class="hint">描述与基准来源一致（相似度 ${Math.round(
      item.similarity * 100,
    )}%）。</p>`;
  }
  const lines = item.diff
    .map((line) => {
      const className = line.startsWith("+")
        ? "diff-add"
        : line.startsWith("-")
          ? "diff-remove"
          : "";
      return `<span class="${className}">${escapeHtml(line)}</span>`;
    })
    .join("\n");
  return `
    <p class="hint">相对基准描述，相似度 ${Math.round(item.similarity * 100)}%</p>
    <pre class="diff-box">${lines}</pre>`;
}

function evidenceMarkup(evidence) {
  if (!evidence.length) {
    return '<p class="hint">该来源未登记证据。</p>';
  }
  return evidence
    .map(
      (item) => `
      <div class="evidence-item">
        <strong>${escapeHtml(item.label)}</strong>
        ${safeHref(item.url) ? `<div><a href="${safeHref(item.url)}" target="_blank" rel="noreferrer">${escapeHtml(item.url)}</a></div>` : ""}
        ${item.excerpt ? `<div class="evidence-excerpt">${escapeHtml(item.excerpt)}</div>` : ""}
      </div>`,
    )
    .join("");
}

function safeHref(value) {
  try {
    const url = new URL(value);
    return ["http:", "https:"].includes(url.protocol) ? escapeHtml(value) : "";
  } catch {
    return "";
  }
}

function sourceMarkup(record, diffItem) {
  return `
    <article class="source-card">
      <div class="source-card-head">
        <span class="source-name">${escapeHtml(record.source)}</span>
        <span class="badge ${record.is_description_baseline ? "green" : ""}">
          ${record.is_description_baseline ? "描述基准" : "对比来源"}
        </span>
      </div>
      <div class="source-body">
        <strong>${escapeHtml(record.external_id)}</strong>
        ${record.title ? `<p class="source-description">${escapeHtml(record.title)}</p>` : ""}
        <div class="case-meta">
          ${record.aliases.map((alias) => `<span class="alias">${escapeHtml(alias)}</span>`).join("")}
        </div>
        <p class="source-description">${escapeHtml(record.description || "无描述")}</p>
        ${diffMarkup(diffItem)}
        <div class="evidence-list">
          ${evidenceMarkup(record.evidence)}
        </div>
      </div>
    </article>`;
}

function memberMarkup(member, rootId) {
  const isPrimary = member.id === rootId;
  return `
    <div class="member-card ${isPrimary ? "primary" : ""}">
      <strong>${escapeHtml(member.title)}</strong>
      <small>案件 #${member.id} · ${isPrimary ? "主案件" : "合并来源"}</small>
      <small>负责人：${escapeHtml(member.assignee || "未指派")}</small>
      ${!isPrimary ? `
        <div class="inline-actions" style="margin-top:8px">
          <button class="button ghost small split-one" type="button"
            data-split-case="${member.id}">拆分并恢复</button>
        </div>` : ""}
    </div>`;
}

function commentMarkup(comment) {
  return `
    <div class="timeline-item">
      <div class="timeline-meta">
        <span>${escapeHtml(comment.author)} · 来源案件 #${comment.case_id}</span>
        <span>${formatTime(comment.created_at)}</span>
      </div>
      <div>${escapeHtml(comment.body)}</div>
    </div>`;
}

function assignmentMarkup(assignment) {
  return `
    <div class="assignment-item">
      <div class="timeline-meta">
        <span>
          案件 #${assignment.case_id} ·
          ${escapeHtml(assignment.assignee)}
          ${assignment.is_current ? '<span class="badge green">当前</span>' : '<span class="badge">历史</span>'}
        </span>
        <span>${formatTime(assignment.assigned_at)}</span>
      </div>
      <div>由 ${escapeHtml(assignment.assigned_by)} 指派${
        assignment.unassigned_at
          ? `，${formatTime(assignment.unassigned_at)} 解除`
          : ""
      }</div>
    </div>`;
}

function mergeHistoryMarkup(item) {
  return `
    <div class="timeline-item">
      <div class="timeline-meta">
        <span>#${item.merged_case_id} 并入 #${item.primary_case_id}</span>
        <span>${formatTime(item.created_at)}</span>
      </div>
      <div>${escapeHtml(item.confirmed_by)} 确认 · ${
        item.is_active ? '<span class="badge orange">生效中</span>' : '<span class="badge">已撤销</span>'
      }</div>
      ${item.matched_aliases.length ? `<div class="case-meta">${item.matched_aliases.map((alias) => `<span class="alias">${escapeHtml(alias)}</span>`).join("")}</div>` : ""}
      ${item.note ? `<div class="hint">${escapeHtml(item.note)}</div>` : ""}
    </div>`;
}

function renderDetail(detail) {
  const diffMap = new Map(
    detail.description_comparison.items.map((item) => [item.record_id, item]),
  );
  const canSplit = detail.split_candidate_case_ids.length > 0;
  $("#detail-panel").innerHTML = `
    <div class="detail-head">
      <div>
        <p class="eyebrow">CASE #${detail.id}</p>
        <h2>${escapeHtml(detail.title)}</h2>
        <div class="detail-subline">
          <span class="status-dot">${escapeHtml(detail.status)}</span>
          <span>${detail.source_count} 个来源</span>
          <span>${detail.comment_count} 条评论</span>
          <span>负责人 ${escapeHtml(detail.assignee || "未指派")}</span>
          <span>更新于 ${formatTime(detail.updated_at)}</span>
        </div>
      </div>
      <div class="inline-actions">
        <button class="button ghost small" id="add-source-button" type="button">追加来源</button>
        ${canSplit ? '<button class="button danger small" id="split-all-button" type="button">恢复全部原始案件</button>' : ""}
      </div>
    </div>

    <section class="section">
      <div class="section-heading">
        <h3>案件归属与负责人</h3>
        <span class="meta">拆分后每案恢复自己的负责人</span>
      </div>
      <div class="member-strip">
        ${detail.members.map((member) => memberMarkup(member, detail.id)).join("")}
      </div>
    </section>

    <section class="section">
      <div class="section-heading">
        <h3>来源描述与证据</h3>
        <span class="meta">以第一来源描述为基准进行文本差异对比</span>
      </div>
      <div class="source-grid">
        ${detail.source_records
          .map((record) => sourceMarkup(record, diffMap.get(record.id)))
          .join("")}
      </div>
    </section>

    <section class="section">
      <div class="section-heading">
        <h3>评论历史</h3>
        <span class="meta">每条评论保留原始案件归属</span>
      </div>
      <div class="timeline">
        ${detail.comments.length ? detail.comments.map(commentMarkup).join("") : '<p class="hint">暂无评论。</p>'}
      </div>
      <form id="comment-form" class="two-col" style="margin-top:10px">
        <div class="form-row">
          <label for="comment-author">评论人</label>
          <input id="comment-author" name="author" required maxlength="100" placeholder="例如 林澜">
        </div>
        <div class="form-row">
          <label for="comment-body">评论</label>
          <input id="comment-body" name="body" required maxlength="10000" placeholder="补充研判信息">
        </div>
        <button class="button small" type="submit" style="justify-self:start">添加评论</button>
      </form>
    </section>

    <section class="section">
      <div class="section-heading">
        <h3>负责人历史</h3>
        <span class="meta">历史指派不会在合并时被覆盖</span>
      </div>
      <div class="assignment-list">
        ${detail.assignments.length ? detail.assignments.map(assignmentMarkup).join("") : '<p class="hint">暂无指派记录。</p>'}
      </div>
      <form id="assign-form" class="two-col" style="margin-top:10px">
        <div class="form-row">
          <label for="assignee">新负责人</label>
          <input id="assignee" name="assignee" required maxlength="100" placeholder="例如 陈默">
        </div>
        <div class="form-row">
          <label for="assigned-by">操作人</label>
          <input id="assigned-by" name="assigned_by" required maxlength="100" placeholder="你的名字">
        </div>
        <button class="button small" type="submit" style="justify-self:start">变更负责人</button>
      </form>
    </section>

    <section class="section">
      <div class="section-heading">
        <h3>合并审计</h3>
        <span class="meta">${detail.merge_history.length} 条记录</span>
      </div>
      <div class="timeline">
        ${detail.merge_history.length ? detail.merge_history.map(mergeHistoryMarkup).join("") : '<p class="hint">此案件尚未发生合并。</p>'}
      </div>
    </section>`;
  bindDetailEvents(detail);
}

function openModal({ eyebrow, title, body, submitLabel, onSubmit, danger = false }) {
  $("#modal-eyebrow").textContent = eyebrow;
  $("#modal-title").textContent = title;
  $("#modal-body").innerHTML = body;
  const submit = $("#modal-submit");
  submit.textContent = submitLabel;
  submit.className = `button ${danger ? "danger" : "primary"}`;
  state.modalHandler = onSubmit;
  $("#modal").showModal();
}

function closeModal() {
  $("#modal").close();
  state.modalHandler = null;
}

function confirmFields(prefix = "confirm") {
  return `
    <div class="two-col">
      <div class="form-row">
        <label for="${prefix}-actor">操作人</label>
        <input id="${prefix}-actor" value="triage-user" required maxlength="100">
      </div>
      <div class="form-row">
        <label for="${prefix}-note">操作备注</label>
        <input id="${prefix}-note" maxlength="2000" placeholder="记录人工判断依据">
      </div>
    </div>
    <label class="hint" style="display:flex;gap:8px;align-items:flex-start">
      <input id="${prefix}-check" type="checkbox" style="width:auto;margin-top:3px">
      我已核对来源描述和证据，确认执行此操作。
    </label>`;
}

function readConfirmation(prefix = "confirm") {
  const confirmedBy = $(`#${prefix}-actor`).value.trim();
  const note = $(`#${prefix}-note`).value.trim();
  if (!confirmedBy) throw new Error("请填写操作人");
  if (!$(`#${prefix}-check`).checked) {
    throw new Error("请先勾选人工确认");
  }
  return { confirmed_by: confirmedBy, note, confirm: true };
}

function openManualMerge() {
  const selected = state.cases.filter((item) => state.selectedIds.has(item.id));
  if (selected.length < 2) {
    toast("至少选择两个案件", true);
    return;
  }
  const options = selected
    .map(
      (item, index) =>
        `<option value="${item.id}">${index === 0 ? "主案件 · " : ""}${escapeHtml(item.title)} (#${item.id})</option>`,
    )
    .join("");
  const body = `
    <p class="hint">合并后主案件保留原编号；其余案件成为可拆分来源，评论和负责人历史都不会搬迁。</p>
    <div class="form-row">
      <label for="merge-primary">主案件</label>
      <select id="merge-primary">${options}</select>
    </div>
    <div class="hint">
      ${selected.map((item) => `<span class="alias">#${item.id} ${escapeHtml(item.title)}</span>`).join(" ")}
    </div>
    ${confirmFields("merge")}`;
  openModal({
    eyebrow: "MANUAL MERGE",
    title: `人工合并 ${selected.length} 个案件`,
    body,
    submitLabel: "确认合并",
    onSubmit: async () => {
      const confirmation = readConfirmation("merge");
      const primary = Number($("#merge-primary").value);
      const result = await api("/api/cases/merge", {
        method: "POST",
        body: JSON.stringify({
          primary_case_id: primary,
          merged_case_ids: selected
            .map((item) => item.id)
            .filter((id) => id !== primary),
          ...confirmation,
        }),
      });
      state.selectedIds.clear();
      closeModal();
      await loadLists();
      await openCase(result.id);
      toast("案件已合并，可随时拆分恢复");
    },
  });
}

function previewCaseMarkup(detail, label) {
  const diffMap = new Map(
    detail.description_comparison.items.map((item) => [item.record_id, item]),
  );
  return `
    <div>
      <p class="eyebrow">${label}</p>
      <h3 style="margin:0 0 4px">${escapeHtml(detail.title)}</h3>
      <div class="case-meta">
        <span>#${detail.id}</span>
        <span>${escapeHtml(detail.assignee || "未指派")}</span>
        <span>${detail.source_count} 来源</span>
      </div>
      <div class="source-grid" style="margin-top:10px">
        ${detail.source_records
          .map((record) => sourceMarkup(record, diffMap.get(record.id)))
          .join("")}
      </div>
    </div>`;
}

async function openSuggestion(suggestionId) {
  try {
    const item = await api(`/api/merge-suggestions/${suggestionId}`);
    const body = `
      <div class="section-heading">
        <span class="badge green">共享别名</span>
        <span class="hint" style="margin:0">${escapeHtml(item.rationale)}</span>
      </div>
      <div class="matched" style="display:flex;flex-wrap:wrap;gap:5px;margin-bottom:12px">
        ${item.matched_aliases.map((alias) => `<span class="alias">${escapeHtml(alias)}</span>`).join("")}
      </div>
      <div class="preview-columns">
        ${previewCaseMarkup(item.left_detail, "CASE A")}
        ${previewCaseMarkup(item.right_detail, "CASE B")}
      </div>
      <div class="form-row" style="margin-top:14px">
        <label for="suggestion-primary">选择合并后的主案件</label>
        <select id="suggestion-primary">
          <option value="${item.left_case.id}">${escapeHtml(item.left_case.title)} (#${item.left_case.id})</option>
          <option value="${item.right_case.id}">${escapeHtml(item.right_case.title)} (#${item.right_case.id})</option>
        </select>
      </div>
      ${confirmFields("suggestion")}
      <button class="button ghost small" id="reject-suggestion" type="button" style="margin-top:10px">
        拒绝此建议
      </button>`;
    openModal({
      eyebrow: "ALIAS MATCH REVIEW",
      title: "人工核验别名合并建议",
      body,
      submitLabel: "确认合并",
      onSubmit: async () => {
        const confirmation = readConfirmation("suggestion");
        const result = await api(
          `/api/merge-suggestions/${suggestionId}/confirm`,
          {
            method: "POST",
            body: JSON.stringify({
              ...confirmation,
              primary_case_id: Number($("#suggestion-primary").value),
            }),
          },
        );
        closeModal();
        await loadLists();
        await openCase(result.id);
        toast("建议已人工确认并合并");
      },
    });
    $("#reject-suggestion").addEventListener("click", async () => {
      const actor = $("#suggestion-actor").value.trim();
      if (!actor) {
        toast("请填写操作人", true);
        return;
      }
      try {
        await api(`/api/merge-suggestions/${suggestionId}/reject`, {
          method: "POST",
          body: JSON.stringify({
            decided_by: actor,
            note: $("#suggestion-note").value.trim(),
          }),
        });
        closeModal();
        await loadLists();
        toast("已拒绝该合并建议");
      } catch (error) {
        toast(error.message, true);
      }
    });
  } catch (error) {
    toast(error.message, true);
  }
}

function sourceFields(prefix) {
  return `
    <div class="two-col">
      <div class="form-row">
        <label for="${prefix}-source">来源数据库</label>
        <input id="${prefix}-source" required maxlength="80" placeholder="NVD / GHSA / OSV">
      </div>
      <div class="form-row">
        <label for="${prefix}-external">来源编号</label>
        <input id="${prefix}-external" required maxlength="200" placeholder="CVE-2026-1001">
      </div>
    </div>
    <div class="form-row">
      <label for="${prefix}-source-title">来源标题</label>
      <input id="${prefix}-source-title" maxlength="500">
    </div>
    <div class="form-row">
      <label for="${prefix}-aliases">其他别名（逗号分隔）</label>
      <input id="${prefix}-aliases" placeholder="GHSA-xxxx-xxxx-xxxx, OSV-2026-1">
    </div>
    <div class="form-row">
      <label for="${prefix}-description">来源描述</label>
      <textarea id="${prefix}-description" maxlength="20000"></textarea>
    </div>
    <div class="form-row">
      <label for="${prefix}-url">来源链接</label>
      <input id="${prefix}-url" maxlength="1000" placeholder="https://...">
    </div>
    <div class="two-col">
      <div class="form-row">
        <label for="${prefix}-evidence-label">证据标题</label>
        <input id="${prefix}-evidence-label" maxlength="200" placeholder="补丁提交">
      </div>
      <div class="form-row">
        <label for="${prefix}-evidence-url">证据链接</label>
        <input id="${prefix}-evidence-url" maxlength="1000" placeholder="https://...">
      </div>
    </div>
    <div class="form-row">
      <label for="${prefix}-evidence-excerpt">证据摘要</label>
      <textarea id="${prefix}-evidence-excerpt" maxlength="5000"></textarea>
    </div>`;
}

function readSourceFields(prefix) {
  const label = $(`#${prefix}-evidence-label`).value.trim();
  const url = $(`#${prefix}-evidence-url`).value.trim();
  const excerpt = $(`#${prefix}-evidence-excerpt`).value.trim();
  return {
    source: $(`#${prefix}-source`).value.trim(),
    external_id: $(`#${prefix}-external`).value.trim(),
    title: $(`#${prefix}-source-title`).value.trim(),
    description: $(`#${prefix}-description`).value.trim(),
    url: $(`#${prefix}-url`).value.trim(),
    aliases: $(`#${prefix}-aliases`)
      .value.split(",")
      .map((item) => item.trim())
      .filter(Boolean),
    evidence: label || url || excerpt
      ? [{ kind: "link", label: label || "来源证据", url, excerpt }]
      : [],
  };
}

function openNewCase() {
  const body = `
    <div class="two-col">
      <div class="form-row">
        <label for="new-title">案件标题</label>
        <input id="new-title" required maxlength="500" placeholder="OpenSSL 越界读取">
      </div>
      <div class="form-row">
        <label for="new-assignee">初始负责人</label>
        <input id="new-assignee" maxlength="100" placeholder="可选">
      </div>
    </div>
    <div class="form-row">
      <label for="new-summary">内部摘要</label>
      <textarea id="new-summary" maxlength="10000"></textarea>
    </div>
    ${sourceFields("new")}`;
  openModal({
    eyebrow: "NEW SOURCE CASE",
    title: "登记来源案件",
    body,
    submitLabel: "创建案件",
    onSubmit: async () => {
      const title = $("#new-title").value.trim();
      if (!title) throw new Error("请填写案件标题");
      const result = await api("/api/cases", {
        method: "POST",
        body: JSON.stringify({
          title,
          summary: $("#new-summary").value.trim(),
          assignee: $("#new-assignee").value.trim() || null,
          source_record: readSourceFields("new"),
        }),
      });
      closeModal();
      await loadLists();
      await openCase(result.id);
      toast("案件已创建，共享别名会自动生成合并建议");
    },
  });
}

function openAddSource(detail) {
  const body = `
    <p class="hint">追加来源后将自动参与全局别名传递；仅生成建议，不会自动合并。</p>
    ${sourceFields("add")}`;
  openModal({
    eyebrow: "ADD SOURCE RECORD",
    title: "为案件追加来源",
    body,
    submitLabel: "追加来源",
    onSubmit: async () => {
      const result = await api(`/api/cases/${detail.id}/source-records`, {
        method: "POST",
        body: JSON.stringify(readSourceFields("add")),
      });
      closeModal();
      await loadLists();
      await openCase(result.id);
      toast("来源已追加");
    },
  });
}

async function openSplit(detail, caseIds) {
  const selected = detail.members.filter((item) => caseIds.includes(item.id));
  if (!selected.length) return;
  const body = `
    <p class="hint">
      将解除以下案件与主案件的合并归属。各自历史评论、负责人和来源证据会原样恢复，
      不会复制或删除。
    </p>
    ${selected
      .map(
        (member) => `
        <div class="split-row">
          <span><strong>#${member.id}</strong> ${escapeHtml(member.title)}</span>
          <span class="badge">负责人 ${escapeHtml(member.assignee || "未指派")}</span>
        </div>`,
      )
      .join("")}
    ${confirmFields("split")}`;
  openModal({
    eyebrow: "RESTORE CONSTITUENT CASE",
    title: `拆分 ${selected.length} 个来源案件`,
    body,
    submitLabel: "确认拆分并恢复",
    danger: true,
    onSubmit: async () => {
      const confirmation = readConfirmation("split");
      await api(`/api/cases/${detail.id}/split`, {
        method: "POST",
        body: JSON.stringify({ case_ids: caseIds, ...confirmation }),
      });
      closeModal();
      await loadLists();
      await openCase(detail.id);
      toast("拆分完成，历史评论与负责人已恢复");
    },
  });
}

function bindDetailEvents(detail) {
  document.querySelectorAll("[data-split-case]").forEach((button) => {
    button.addEventListener("click", () => {
      openSplit(detail, [Number(button.dataset.splitCase)]);
    });
  });
  $("#split-all-button")?.addEventListener("click", () => {
    openSplit(detail, detail.split_candidate_case_ids);
  });
  $("#add-source-button")?.addEventListener("click", () => {
    openAddSource(detail);
  });
  $("#comment-form")?.addEventListener("submit", async (event) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    try {
      const result = await api(`/api/cases/${detail.id}/comments`, {
        method: "POST",
        body: JSON.stringify({
          author: form.get("author"),
          body: form.get("body"),
        }),
      });
      renderDetail(result);
      await loadLists();
      toast("评论已添加");
    } catch (error) {
      toast(error.message, true);
    }
  });
  $("#assign-form")?.addEventListener("submit", async (event) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    try {
      const result = await api(`/api/cases/${detail.id}/assignee`, {
        method: "POST",
        body: JSON.stringify({
          assignee: form.get("assignee"),
          assigned_by: form.get("assigned_by"),
        }),
      });
      renderDetail(result);
      await loadLists();
      toast("负责人已变更，历史指派仍保留");
    } catch (error) {
      toast(error.message, true);
    }
  });
}

function bindGlobalEvents() {
  $("#refresh-button").addEventListener("click", refresh);
  $("#new-case-button").addEventListener("click", openNewCase);
  $("#manual-merge-button").addEventListener("click", openManualMerge);

  $("#case-list").addEventListener("click", (event) => {
    if (event.target.classList.contains("case-check")) return;
    const card = event.target.closest("[data-case-id]");
    if (card) {
      openCase(Number(card.dataset.caseId)).catch((error) =>
        toast(error.message, true),
      );
    }
  });
  $("#case-list").addEventListener("change", (event) => {
    const checkbox = event.target.closest("[data-select-id]");
    if (!checkbox) return;
    const caseId = Number(checkbox.dataset.selectId);
    if (checkbox.checked) state.selectedIds.add(caseId);
    else state.selectedIds.delete(caseId);
    renderLists();
  });
  $("#suggestion-list").addEventListener("click", (event) => {
    const card = event.target.closest("[data-suggestion-id]");
    if (card) openSuggestion(Number(card.dataset.suggestionId));
  });
  $("#modal-submit").addEventListener("click", async () => {
    if (!state.modalHandler) return;
    const button = $("#modal-submit");
    button.disabled = true;
    try {
      await state.modalHandler();
    } catch (error) {
      toast(error.message, true);
    } finally {
      button.disabled = false;
    }
  });
  $("#modal").addEventListener("close", () => {
    state.modalHandler = null;
  });
}

async function init() {
  bindGlobalEvents();
  try {
    await loadLists();
  } catch (error) {
    toast(error.message, true);
  }
}

init();
