"use strict";

const state = {
  data: null,
  query: "",
  errorType: "",
  build: "",
  sort: "repeats",
  manualOnly: false,
  expanded: new Set(),
  splitClusterId: null,
  selectedReports: new Set(),
  loading: false,
  toastTimer: null,
};

const numberFormat = new Intl.NumberFormat("zh-CN");
const elements = {
  clusterList: document.querySelector("#clusterList"),
  emptyState: document.querySelector("#emptyState"),
  visibleCount: document.querySelector("#visibleCount"),
  totalCount: document.querySelector("#totalCount"),
  statClusters: document.querySelector("#statClusters"),
  statCrashes: document.querySelector("#statCrashes"),
  statReports: document.querySelector("#statReports"),
  statBuilds: document.querySelector("#statBuilds"),
  statBuildHint: document.querySelector("#statBuildHint"),
  searchInput: document.querySelector("#searchInput"),
  errorFilter: document.querySelector("#errorFilter"),
  buildFilter: document.querySelector("#buildFilter"),
  sortOrder: document.querySelector("#sortOrder"),
  manualBanner: document.querySelector("#manualBanner"),
  showManualOnly: document.querySelector("#showManualOnly"),
  refreshButton: document.querySelector("#refreshButton"),
  importButton: document.querySelector("#importButton"),
  lastUpdated: document.querySelector("#lastUpdated"),
  splitDialog: document.querySelector("#splitDialog"),
  splitLede: document.querySelector("#splitLede"),
  splitLabel: document.querySelector("#splitLabel"),
  splitList: document.querySelector("#splitList"),
  selectedCount: document.querySelector("#selectedCount"),
  splitHint: document.querySelector("#splitHint"),
  confirmSplit: document.querySelector("#confirmSplit"),
  selectAllReports: document.querySelector("#selectAllReports"),
  importDialog: document.querySelector("#importDialog"),
  importInput: document.querySelector("#importInput"),
  importHint: document.querySelector("#importHint"),
  confirmImport: document.querySelector("#confirmImport"),
  loadExample: document.querySelector("#loadExample"),
  clearFilters: document.querySelector("#clearFilters"),
  toast: document.querySelector("#toast"),
};

function node(tag, className, text) {
  const element = document.createElement(tag);
  if (className) element.className = className;
  if (text !== undefined && text !== null) element.textContent = String(text);
  return element;
}

function icon(name) {
  const icons = {
    chevron: '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="m4 6 4 4 4-4" fill="none" stroke="currentColor" stroke-width="1.5"/></svg>',
    split: '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2 3h3l6 10h3M2 13h3l2.2-3.3M10 6.6 11 5h3" fill="none" stroke="currentColor" stroke-width="1.4"/></svg>',
    restore: '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3 7a5 5 0 1 1 1.2 4.4M3 3v4h4" fill="none" stroke="currentColor" stroke-width="1.4"/></svg>',
  };
  return icons[name] || "";
}

function setAction(button, iconName, label) {
  button.innerHTML = icon(iconName);
  button.append(document.createTextNode(label));
  return button;
}

function formatNumber(value) {
  return numberFormat.format(Number(value) || 0);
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
    hour12: false,
  }).format(date);
}

function errorTone(errorType) {
  const value = String(errorType || "").toLowerCase();
  if (value.includes("use-after") || value.includes("double-free") || value.includes("invalid-free")) {
    return "tone-red";
  }
  if (value.includes("segv") || value.includes("null-pointer")) return "tone-violet";
  if (value.includes("integer") || value.includes("shift")) return "tone-cyan";
  if (value.includes("container") || value.includes("out-of-bounds")) return "tone-yellow";
  if (value.includes("overflow")) return "tone-orange";
  if (value.includes("leak")) return "tone-lime";
  return "tone-yellow";
}

function showToast(message, isError = false) {
  window.clearTimeout(state.toastTimer);
  elements.toast.textContent = message;
  elements.toast.classList.toggle("error", isError);
  elements.toast.classList.add("visible");
  state.toastTimer = window.setTimeout(() => {
    elements.toast.classList.remove("visible");
  }, isError ? 4800 : 3000);
}

async function api(path, options = {}) {
  const response = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
    ...options,
  });
  const text = await response.text();
  let payload = null;
  try {
    payload = text ? JSON.parse(text) : null;
  } catch {
    throw new Error(`服务返回了无效响应 (${response.status})`);
  }
  if (!response.ok) {
    throw new Error(payload?.error || `请求失败 (${response.status})`);
  }
  return payload;
}

async function loadData({ silent = false } = {}) {
  if (state.loading) return;
  state.loading = true;
  elements.refreshButton.disabled = true;
  if (!silent && !state.data) {
    elements.clusterList.innerHTML = '<div class="skeleton"></div><div class="skeleton skeleton-short"></div>';
  }
  try {
    const data = await api("/api/clusters");
    state.data = data;
    renderStats();
    renderFilters();
    render();
    elements.lastUpdated.textContent = `更新于 ${formatTime(data.generatedAt)}`;
  } catch (error) {
    if (!state.data) {
      elements.clusterList.replaceChildren();
      elements.emptyState.hidden = false;
      elements.emptyState.querySelector("h3").textContent = "无法读取崩溃簇";
      elements.emptyState.querySelector("p").textContent = error.message;
    }
    showToast(`刷新失败：${error.message}`, true);
  } finally {
    state.loading = false;
    elements.refreshButton.disabled = false;
  }
}

function renderStats() {
  const stats = state.data?.stats || {};
  elements.statClusters.textContent = formatNumber(stats.clusters);
  elements.statCrashes.textContent = formatNumber(stats.crashes);
  elements.statReports.textContent = formatNumber(stats.reports);
  elements.statBuilds.textContent = formatNumber(stats.builds);
  const builds = state.data?.builds || [];
  elements.statBuildHint.textContent = builds.length
    ? `最新 ${builds[builds.length - 1]}`
    : "跨构建追踪";
}

function fillSelect(select, firstLabel, values) {
  const current = select.value;
  select.replaceChildren(new Option(firstLabel, ""));
  for (const value of values) {
    select.append(new Option(value, value));
  }
  select.value = values.includes(current) ? current : "";
}

function renderFilters() {
  const builds = state.data?.builds || [];
  const errors = state.data?.errorTypes || [];
  fillSelect(elements.errorFilter, "全部错误类型", errors);
  fillSelect(elements.buildFilter, "全部构建", builds);
  elements.errorFilter.value = state.errorType;
  elements.buildFilter.value = state.build;
  const hasManual = (state.data?.clusters || []).some((cluster) => cluster.manual);
  elements.manualBanner.hidden = !hasManual;
  elements.showManualOnly.textContent = state.manualOnly ? "查看全部" : "只看人工簇";
}

function filteredClusters() {
  const query = state.query.trim().toLowerCase();
  let clusters = [...(state.data?.clusters || [])];
  clusters = clusters.filter((cluster) => {
    if (state.manualOnly && !cluster.manual) return false;
    if (state.errorType && cluster.errorType !== state.errorType) return false;
    if (state.build && !cluster.builds.some((entry) => entry.build === state.build)) return false;
    if (!query) return true;
    const haystack = [
      cluster.signature,
      cluster.shortSignature,
      cluster.errorType,
      cluster.topFrame,
      cluster.inputSummary,
      cluster.label,
      ...cluster.builds.map((entry) => entry.build),
      ...cluster.frames.map((frame) => `${frame.display} ${frame.normalized}`),
      ...cluster.reports.map((report) => report.id),
    ].join(" ").toLowerCase();
    return haystack.includes(query);
  });
  clusters.sort((left, right) => {
    if (state.sort === "recent") return String(right.lastSeen).localeCompare(String(left.lastSeen));
    if (state.sort === "frames") return String(left.topFrame).localeCompare(String(right.topFrame));
    return Number(right.occurrences) - Number(left.occurrences);
  });
  return clusters;
}

function frameText(frame) {
  if (!frame) return "unknown frame";
  if (frame.function && frame.file) return `${frame.function}  ${frame.file}:${frame.line}`;
  if (frame.function) return frame.function;
  return frame.normalized || frame.display || "unknown frame";
}

function render() {
  const clusters = filteredClusters();
  elements.visibleCount.textContent = String(clusters.length);
  elements.totalCount.textContent = String(state.data?.clusters?.length || 0);
  elements.emptyState.hidden = clusters.length > 0;
  elements.clusterList.hidden = clusters.length === 0;
  elements.emptyState.querySelector("h3").textContent = "没有匹配的崩溃簇";
  elements.emptyState.querySelector("p").textContent =
    "调整搜索词或筛选条件，也可以导入一份新的 ASan 报告。";

  const fragment = document.createDocumentFragment();
  for (const cluster of clusters) fragment.append(renderCluster(cluster));
  elements.clusterList.replaceChildren(fragment);
}

function renderCluster(cluster) {
  const tone = errorTone(cluster.errorType);
  const card = node("article", `cluster-card ${tone}${cluster.manual ? " manual" : ""}`);
  card.dataset.clusterId = cluster.id;
  card.append(node("span", "cluster-accent"));

  const head = node("header", "cluster-head");
  const ident = node("div", "cluster-ident");
  ident.append(node("span", `error-badge ${tone}`, cluster.errorType));
  if (cluster.manual) {
    const manualTag = node("span", "manual-tag", `人工 · ${cluster.label}`);
    manualTag.title = cluster.label;
    ident.append(manualTag);
  }
  const signature = node("code", "signature", `sig ${cluster.shortSignature}`);
  signature.title = `完整签名 ${cluster.signature}`;
  ident.append(signature);
  head.append(ident);

  const repeats = node("div", "repeat-stat");
  repeats.append(node("strong", null, formatNumber(cluster.occurrences)));
  repeats.append(node("small", null, "次重复"));
  head.append(repeats);
  card.append(head);

  const body = node("div", "cluster-body");
  const core = node("div", "cluster-core");
  const title = node("h2", "frame-title");
  title.append(node("span", "frame-in", "in"));
  title.append(document.createTextNode(cluster.topFrame || "unknown frame"));
  title.title = cluster.topFrame || "";
  core.append(title);
  core.append(node("p", "input-summary", cluster.inputSummary));

  const stack = node("div", "stack-lines");
  cluster.frames.slice(0, 3).forEach((frame, index) => {
    const line = node("div", "stack-line");
    line.append(node("span", "frame-index", `#${index}`));
    const code = node("code", null, frameText(frame));
    code.title = frame.display || frameText(frame);
    line.append(code);
    stack.append(line);
  });
  core.append(stack);
  if (cluster.frames.length > 3) {
    core.append(node("p", "stack-more", `+ ${cluster.frames.length - 3} 个栈帧`));
  }

  const buildRow = node("div", "build-row");
  buildRow.append(node("span", "build-row-label", "受影响构建"));
  cluster.builds.slice(0, 3).forEach((entry) => {
    const chip = node("span", "build-chip", entry.build);
    chip.append(node("b", null, ` ×${formatNumber(entry.occurrences)}`));
    chip.title = `${entry.reports} 条报告 · ${entry.occurrences} 次重复`;
    buildRow.append(chip);
  });
  if (cluster.builds.length > 3) {
    const more = node("span", "build-chip more", `+${cluster.builds.length - 3} 构建`);
    more.title = cluster.builds.slice(3).map((entry) => entry.build).join("\n");
    buildRow.append(more);
  }
  core.append(buildRow);
  body.append(core);

  const representative = cluster.reports.find(
    (report) => report.id === cluster.representativeReportId,
  ) || cluster.reports[0];
  const inputCard = node("aside", "input-card");
  const inputHead = node("div", "input-card-head");
  inputHead.append(node("span", null, "代表性输入"));
  inputHead.append(node("span", null, `${formatNumber(representative?.inputSize)} B`));
  inputCard.append(inputHead);
  const pre = node("pre", null, cluster.representativeInput || "(input not archived)");
  inputCard.append(pre);
  const inputFoot = node("div", "input-card-foot");
  inputFoot.append(node("code", null, representative?.id || cluster.representativeReportId));
  inputFoot.append(node("span", null, cluster.representativeBuild || ""));
  inputCard.append(inputFoot);
  body.append(inputCard);
  card.append(body);

  const expanded = state.expanded.has(cluster.id);
  const actions = node("footer", "card-actions");
  const meta = node("span", "card-meta");
  meta.append(node("span", null, `${formatNumber(cluster.reportCount)} 条报告`));
  meta.append(node("span", null, `首次 ${formatTime(cluster.firstSeen)}`));
  meta.append(node("span", null, `最近 ${formatTime(cluster.lastSeen)}`));
  actions.append(meta);

  const toggle = node("button", "action-button");
  toggle.type = "button";
  toggle.dataset.action = "toggle";
  setAction(toggle, "chevron", expanded ? "收起报告" : "查看报告");
  toggle.setAttribute("aria-expanded", String(expanded));
  actions.append(toggle);

  if (cluster.manual) {
    const restore = node("button", "action-button restore");
    restore.type = "button";
    restore.dataset.action = "restore";
    restore.textContent = "恢复自动聚类";
    actions.append(restore);
  }

  const split = node("button", "action-button split");
  split.type = "button";
  split.dataset.action = "split";
  split.disabled = cluster.reports.length < 2;
  if (split.disabled) split.title = "至少需要两条报告";
  setAction(split, "split", "人工拆分");
  actions.append(split);
  card.append(actions);

  if (expanded) {
    const reports = node("section", "cluster-reports");
    for (const report of [...cluster.reports].sort((left, right) =>
      String(right.timestamp).localeCompare(String(left.timestamp)))) {
      const row = node("div", "report-row");
      const id = node("code", null, report.id);
      id.title = report.signature;
      row.append(id);
      row.append(node("span", "report-build", report.build));
      row.append(node("span", null, `×${formatNumber(report.occurrences)} · ${formatTime(report.timestamp)}`));
      row.append(node("span", "report-preview", report.inputPreview || report.inputSummary));
      reports.append(row);
    }
    card.append(reports);
  }
  return card;
}

function findCluster(id) {
  return (state.data?.clusters || []).find((cluster) => cluster.id === id) || null;
}

function openSplit(cluster) {
  if (!cluster || cluster.reports.length < 2) {
    showToast("至少需要两条报告才能拆分", true);
    return;
  }
  state.splitClusterId = cluster.id;
  state.selectedReports.clear();
  elements.splitLede.textContent =
    `签名 ${cluster.shortSignature} 下共有 ${cluster.reports.length} 条报告、` +
    `${formatNumber(cluster.occurrences)} 次重复。选中的报告将移入新的人工簇，` +
    "自动签名不会被修改。";
  elements.splitLabel.value = "";
  elements.splitHint.textContent = "至少选择 1 条，且不要选择全部报告。";
  elements.splitHint.classList.remove("error");
  renderSplitReports(cluster);
  elements.splitDialog.showModal();
  window.setTimeout(() => elements.splitLabel.focus(), 40);
}

function renderSplitReports(cluster) {
  const fragment = document.createDocumentFragment();
  for (const report of [...cluster.reports].sort((left, right) =>
    String(right.timestamp).localeCompare(String(left.timestamp)))) {
    const label = node("label", "split-report");
    const checkbox = node("input");
    checkbox.type = "checkbox";
    checkbox.value = report.id;
    checkbox.checked = state.selectedReports.has(report.id);
    checkbox.addEventListener("change", () => {
      if (checkbox.checked) state.selectedReports.add(report.id);
      else state.selectedReports.delete(report.id);
      updateSplitState(cluster);
    });
    label.append(checkbox);

    const main = node("div", "split-report-main");
    const title = node("div", "split-report-title");
    title.append(node("code", null, report.id));
    const badge = node("span", `error-badge ${errorTone(report.errorType)}`, report.build);
    title.append(badge);
    main.append(title);
    main.append(node(
      "div",
      "split-report-preview",
      report.inputPreview || report.inputSummary || "(input not archived)",
    ));
    label.append(main);

    const side = node("div", "split-report-side");
    side.append(node("strong", null, `×${formatNumber(report.occurrences)}`));
    side.append(document.createTextNode(formatTime(report.timestamp)));
    label.append(side);
    fragment.append(label);
  }
  elements.splitList.replaceChildren(fragment);
  updateSplitState(cluster);
}

function updateSplitState(cluster) {
  const total = cluster.reports.length;
  const selected = state.selectedReports.size;
  elements.selectedCount.textContent = String(selected);
  elements.confirmSplit.disabled = selected === 0 || selected >= total;
  elements.selectAllReports.textContent = selected >= total ? "清空选择" : "全选";
  if (selected >= total && total > 0) {
    elements.splitHint.textContent = "不能移出全部报告；请至少保留一条在自动簇中。";
    elements.splitHint.classList.add("error");
  } else {
    elements.splitHint.textContent = "至少选择 1 条，且不要选择全部报告。";
    elements.splitHint.classList.remove("error");
  }
}

async function confirmSplit() {
  const cluster = findCluster(state.splitClusterId);
  if (!cluster) return;
  elements.confirmSplit.disabled = true;
  elements.confirmSplit.textContent = "正在拆分…";
  try {
    const result = await api(
      `/api/clusters/${encodeURIComponent(cluster.id)}/split`,
      {
        method: "POST",
        body: JSON.stringify({
          reportIds: [...state.selectedReports],
          label: elements.splitLabel.value.trim(),
        }),
      },
    );
    elements.splitDialog.close();
    showToast(`已创建人工簇，移出 ${result.moved} 条报告`);
    await loadData({ silent: true });
  } catch (error) {
    elements.splitHint.textContent = error.message;
    elements.splitHint.classList.add("error");
    showToast(`拆分失败：${error.message}`, true);
  } finally {
    elements.confirmSplit.textContent = "创建人工簇";
    updateSplitState(cluster);
  }
}

async function restoreCluster(cluster) {
  if (!window.confirm(`将“${cluster.label}”恢复为自动签名聚类？`)) return;
  try {
    const result = await api(
      `/api/clusters/${encodeURIComponent(cluster.id)}/restore`,
      { method: "POST", body: "{}" },
    );
    showToast(`已恢复 ${result.restored} 条报告到自动聚类`);
    await loadData({ silent: true });
  } catch (error) {
    showToast(`恢复失败：${error.message}`, true);
  }
}

const exampleReport = {
  build: "asan-linux-1855",
  errorType: "heap-buffer-overflow",
  stackFrames: [
    "#0 0x55d34a99aa in http::parse_header(char const*, unsigned long) /work/asan-linux-1855/src/http/parser.cpp:84:17",
    "#1 0x55d34a9f31 in http::handle_request(http::Request const&) /work/asan-linux-1855/src/http/server.cpp:211:5",
    "#2 0x55d34ab012 in LLVMFuzzerTestOneInput /work/asan-linux-1855/fuzz/http_fuzzer.cpp:63:3",
  ],
  inputSummary: "POST /api/items · X-Trace header · body json",
  input: "POST /api/items HTTP/1.1\nHost: lab.local\nX-Trace: 71fe0c\n\n{\"name\":\"widget\"}",
  occurrences: 2,
};

async function confirmImport() {
  let payload;
  try {
    payload = JSON.parse(elements.importInput.value);
  } catch (error) {
    elements.importHint.textContent = `JSON 解析失败：${error.message}`;
    elements.importHint.classList.add("error");
    return;
  }
  if (!payload || (typeof payload !== "object")) {
    elements.importHint.textContent = "报告必须是 JSON 对象或数组。";
    elements.importHint.classList.add("error");
    return;
  }
  elements.confirmImport.disabled = true;
  elements.confirmImport.textContent = "正在导入…";
  elements.importHint.textContent = "正在规范化栈帧并计算签名…";
  elements.importHint.classList.remove("error");
  try {
    const result = await api("/api/reports", {
      method: "POST",
      body: JSON.stringify(payload),
    });
    elements.importDialog.close();
    elements.importInput.value = "";
    showToast(`已导入 ${result.imported} 条报告并更新崩溃簇`);
    await loadData({ silent: true });
  } catch (error) {
    elements.importHint.textContent = error.message;
    elements.importHint.classList.add("error");
    showToast(`导入失败：${error.message}`, true);
  } finally {
    elements.confirmImport.disabled = false;
    elements.confirmImport.textContent = "导入并聚类";
  }
}

elements.clusterList.addEventListener("click", (event) => {
  const button = event.target.closest("button[data-action]");
  if (!button) return;
  const card = button.closest(".cluster-card");
  const cluster = findCluster(card?.dataset.clusterId);
  if (!cluster) return;
  if (button.dataset.action === "toggle") {
    if (state.expanded.has(cluster.id)) state.expanded.delete(cluster.id);
    else state.expanded.add(cluster.id);
    render();
  } else if (button.dataset.action === "split") {
    openSplit(cluster);
  } else if (button.dataset.action === "restore") {
    restoreCluster(cluster);
  }
});

elements.searchInput.addEventListener("input", () => {
  state.query = elements.searchInput.value;
  render();
});

elements.errorFilter.addEventListener("change", () => {
  state.errorType = elements.errorFilter.value;
  render();
});

elements.buildFilter.addEventListener("change", () => {
  state.build = elements.buildFilter.value;
  render();
});

elements.sortOrder.addEventListener("change", () => {
  state.sort = elements.sortOrder.value;
  render();
});

elements.showManualOnly.addEventListener("click", () => {
  state.manualOnly = !state.manualOnly;
  elements.showManualOnly.textContent = state.manualOnly ? "查看全部" : "只看人工簇";
  render();
});

elements.clearFilters.addEventListener("click", () => {
  state.query = "";
  state.errorType = "";
  state.build = "";
  state.manualOnly = false;
  elements.searchInput.value = "";
  elements.errorFilter.value = "";
  elements.buildFilter.value = "";
  renderFilters();
  render();
});

elements.refreshButton.addEventListener("click", () => loadData());

elements.importButton.addEventListener("click", () => {
  elements.importHint.textContent = "也可以粘贴报告数组。相同签名会归入现有簇。";
  elements.importHint.classList.remove("error");
  elements.importDialog.showModal();
  window.setTimeout(() => elements.importInput.focus(), 40);
});

elements.loadExample.addEventListener("click", () => {
  elements.importInput.value = JSON.stringify(exampleReport, null, 2);
  elements.importHint.textContent = "示例已填入，可直接导入。";
  elements.importHint.classList.remove("error");
});

elements.confirmImport.addEventListener("click", confirmImport);
elements.confirmSplit.addEventListener("click", confirmSplit);

elements.selectAllReports.addEventListener("click", () => {
  const cluster = findCluster(state.splitClusterId);
  if (!cluster) return;
  if (state.selectedReports.size >= cluster.reports.length) {
    state.selectedReports.clear();
  } else {
    for (const report of cluster.reports) state.selectedReports.add(report.id);
  }
  renderSplitReports(cluster);
});

for (const button of document.querySelectorAll("[data-close]")) {
  button.addEventListener("click", () => {
    document.querySelector(`#${button.dataset.close}`)?.close();
  });
}

for (const dialog of document.querySelectorAll("dialog")) {
  dialog.addEventListener("click", (event) => {
    if (event.target === dialog) dialog.close();
  });
}

document.addEventListener("keydown", (event) => {
  const target = event.target;
  const typing = target instanceof HTMLInputElement ||
    target instanceof HTMLTextAreaElement ||
    target instanceof HTMLSelectElement;
  if (event.key === "/" && !typing) {
    event.preventDefault();
    elements.searchInput.focus();
  }
});

window.setInterval(() => {
  const dialogOpen = elements.splitDialog.open || elements.importDialog.open;
  if (document.visibilityState === "visible" && !dialogOpen && !state.loading) {
    loadData({ silent: true });
  }
}, 30000);

loadData();
