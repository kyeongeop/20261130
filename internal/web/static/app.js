"use strict";

const $ = (id) => document.getElementById(id);

const elements = {
  connection: $("connection-status"),
  metricVersion: $("metric-version"),
  metricHealthy: $("metric-healthy"),
  metricStatus: $("metric-status"),
  alertBanner: $("alert-banner"),
  alertTitle: $("alert-title"),
  alertMessage: $("alert-message"),
  alertClose: $("alert-close"),
  rotationPill: $("rotation-pill"),
  refresh: $("refresh-button"),
  stepper: $("stepper"),
  progressLabel: $("progress-label"),
  progressValue: $("progress-value"),
  progressFill: $("progress-fill"),
  progressTrack: document.querySelector(".progress-track"),
  batchGrid: $("batch-grid"),
  startForm: $("start-form"),
  batchSize: $("batch-size"),
  observeSeconds: $("observe-seconds"),
  startButton: $("start-button"),
  resumeButton: $("resume-button"),
  finalizeButton: $("finalize-button"),
  formHint: $("form-hint"),
  versionCount: $("version-count"),
  versionList: $("version-list"),
  consumerGrid: $("consumer-grid"),
  countdown: $("countdown"),
  countdownValue: $("countdown-value"),
  countdownLabel: $("countdown-label"),
  observationMeter: $("observation-meter-fill"),
  observationCopy: $("observation-copy"),
  detailOld: $("detail-old"),
  detailNew: $("detail-new"),
  detailFailure: $("detail-failure"),
  auditList: $("audit-list"),
  serverTime: $("server-time"),
  toast: $("toast"),
};

const statusLabels = {
  switching: "切换中",
  observing: "观察中",
  completed: "已完成",
  failed: "已停止",
  published: "待切换",
  active: "使用中",
  retired: "已停用",
  pending: "等待",
  succeeded: "成功",
  ready: "待命",
};

let appState = null;
let latestRotation = null;
let busy = false;
let loading = false;
let clockOffset = 0;
let toastTimer = null;
let dismissedAlertID = null;

function escapeHTML(value) {
  return String(value ?? "").replace(
    /[&<>"']/g,
    (character) =>
      ({
        "&": "&amp;",
        "<": "&lt;",
        ">": "&gt;",
        '"': "&quot;",
        "'": "&#39;",
      })[character],
  );
}

function formatClock(value) {
  if (!value) return "—";
  return new Date(value).toLocaleTimeString("zh-CN", {
    hour12: false,
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

function formatDateTime(value) {
  if (!value) return "—";
  return new Date(value).toLocaleString("zh-CN", {
    hour12: false,
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function versionLabel(version) {
  return version ? `v${version}` : "—";
}

function consumerNameMap() {
  const names = new Map();
  for (const consumer of appState?.consumers ?? []) {
    names.set(consumer.id, consumer.name);
  }
  return names;
}

function showToast(message, isError = false) {
  clearTimeout(toastTimer);
  elements.toast.textContent = message;
  elements.toast.classList.toggle("is-error", isError);
  elements.toast.hidden = false;
  toastTimer = setTimeout(() => {
    elements.toast.hidden = true;
  }, 4200);
}

function setConnection(text, mode) {
  elements.connection.textContent = text;
  elements.connection.classList.toggle("is-live", mode === "live");
  elements.connection.classList.toggle("is-error", mode === "error");
}

async function requestJSON(path, options = {}) {
  const response = await fetch(path, {
    ...options,
    headers: {
      "Content-Type": "application/json",
      ...(options.headers ?? {}),
    },
  });
  let payload = null;
  try {
    payload = await response.json();
  } catch {
    payload = null;
  }
  if (!response.ok) {
    throw new Error(payload?.error ?? `请求失败（HTTP ${response.status}）`);
  }
  return payload;
}

async function loadState({ quiet = false } = {}) {
  if (loading) return;
  loading = true;
  try {
    const nextState = await requestJSON("/api/state", { cache: "no-store" });
    applyState(nextState);
    setConnection("实时连接", "live");
  } catch (error) {
    setConnection("连接异常", "error");
    if (!quiet) showToast(error.message, true);
  } finally {
    loading = false;
  }
}

function applyState(nextState) {
  appState = nextState;
  latestRotation = nextState.rotations?.[0] ?? null;
  clockOffset = new Date(nextState.serverTime).getTime() - Date.now();
  render();
}

function render() {
  if (!appState) return;
  renderMetrics();
  renderStepper();
  renderRotation();
  renderVersions();
  renderConsumers();
  renderCountdown();
  renderAudit();
  elements.serverTime.textContent = `服务器 ${formatClock(appState.serverTime)}`;
}

function renderMetrics() {
  const consumers = appState.consumers ?? [];
  const writeVersions = [
    ...new Set(consumers.map((consumer) => consumer.writeVersion)),
  ].sort();
  elements.metricVersion.textContent = writeVersions.length
    ? writeVersions.map(versionLabel).join(" / ")
    : "—";
  const healthy = consumers.filter((consumer) => consumer.healthy).length;
  elements.metricHealthy.textContent = `${healthy} / ${consumers.length}`;

  const status = latestRotation?.status ?? "ready";
  elements.metricStatus.textContent = statusLabels[status] ?? status;
  elements.rotationPill.textContent = statusLabels[status] ?? status;
  elements.rotationPill.className = "status-pill";
  if (status === "switching" || status === "observing") {
    elements.rotationPill.classList.add("active");
  } else if (status === "completed") {
    elements.rotationPill.classList.add("success");
  } else if (status === "failed") {
    elements.rotationPill.classList.add("danger");
  }
}

function renderStepper() {
  const steps = {
    publish: elements.stepper.querySelector('[data-step="publish"]'),
    switch: elements.stepper.querySelector('[data-step="switch"]'),
    observe: elements.stepper.querySelector('[data-step="observe"]'),
    retire: elements.stepper.querySelector('[data-step="retire"]'),
  };
  for (const element of Object.values(steps)) {
    element.classList.remove("is-done", "is-active", "is-failed");
  }
  if (!latestRotation) return;

  const status = latestRotation.status;
  if (status === "completed") {
    Object.values(steps).forEach((element) => element.classList.add("is-done"));
    return;
  }
  steps.publish.classList.add("is-done");
  if (status === "switching") {
    steps.switch.classList.add("is-active");
  } else if (status === "observing") {
    steps.switch.classList.add("is-done");
    steps.observe.classList.add("is-active");
  } else if (status === "failed") {
    steps.switch.classList.add("is-failed");
  }
}

function renderRotation() {
  const rotation = latestRotation;
  if (!rotation) {
    elements.progressLabel.textContent = "尚无轮换任务";
    elements.progressValue.textContent = "0 / 0 批";
    elements.progressFill.style.width = "0%";
    elements.progressFill.classList.remove("is-failed");
    elements.progressTrack.setAttribute("aria-valuenow", "0");
    elements.batchGrid.innerHTML =
      '<div class="empty-inline">启动轮换后，这里会显示每一批的写入端切换结果。</div>';
    renderControls();
    renderAlert();
    return;
  }

  const completed = rotation.completedBatches ?? 0;
  const total = rotation.totalBatches ?? 0;
  const percent = total > 0 ? Math.round((completed / total) * 100) : 0;
  elements.progressLabel.textContent = `v${rotation.oldVersion} → v${rotation.newVersion} · ${statusLabels[rotation.status] ?? rotation.status}`;
  elements.progressValue.textContent = `${completed} / ${total} 批`;
  elements.progressFill.style.width = `${percent}%`;
  elements.progressFill.classList.toggle(
    "is-failed",
    rotation.status === "failed",
  );
  elements.progressTrack.setAttribute("aria-valuenow", String(percent));

  const names = consumerNameMap();
  elements.batchGrid.innerHTML =
    (rotation.batches ?? [])
      .map((batch) => {
        let className = "";
        if (batch.status === "succeeded") className = "succeeded";
        if (batch.status === "failed") className = "failed";
        if (
          rotation.status === "switching" &&
          batch.batchNo === completed + 1
        ) {
          className = "active";
        }
        const labels = batch.consumerIds
          .map((id) => names.get(id) ?? id)
          .join("、");
        const stateLabel = statusLabels[batch.status] ?? batch.status;
        return `
      <div class="batch-chip ${className}" title="${escapeHTML(batch.error || labels)}">
        <div class="batch-chip-top">
          <strong>第 ${batch.batchNo} 批</strong>
          <span class="batch-dot"></span>
        </div>
        <small>${escapeHTML(stateLabel)} · ${escapeHTML(labels)}</small>
      </div>`;
      })
      .join("") || '<div class="empty-inline">本批次列表为空。</div>';

  renderControls();
  renderAlert();
}

function currentTime() {
  return Date.now() + clockOffset;
}

function observationDue(rotation = latestRotation) {
  if (!rotation?.observeUntil) return false;
  return currentTime() >= new Date(rotation.observeUntil).getTime();
}

function failedBatchRecovered(rotation) {
  if (!rotation || rotation.failedBatch == null || !appState) return false;
  const batch = (rotation.batches ?? []).find(
    (item) => item.batchNo === rotation.failedBatch,
  );
  if (!batch) return false;
  const consumers = new Map(
    (appState.consumers ?? []).map((consumer) => [consumer.id, consumer]),
  );
  return batch.consumerIds.every((id) => consumers.get(id)?.healthy);
}

function renderControls() {
  const rotation = latestRotation;
  const status = rotation?.status ?? "ready";
  const locked = ["switching", "observing", "failed"].includes(status);
  elements.batchSize.disabled = busy || locked;
  elements.observeSeconds.disabled = busy || locked;
  elements.startButton.disabled = busy || locked;
  elements.startButton.hidden = status === "failed";

  elements.resumeButton.hidden = status !== "failed";
  elements.resumeButton.disabled = busy || !failedBatchRecovered(rotation);
  elements.finalizeButton.hidden = status !== "observing";
  elements.finalizeButton.disabled = busy || !observationDue(rotation);

  if (status === "failed" && !failedBatchRecovered(rotation)) {
    elements.formHint.textContent =
      "失败批次仍有故障消费者。修复健康状态后才能显式恢复；后续批次不会被自动推进。";
  } else if (status === "failed") {
    elements.formHint.textContent =
      "失败批次已全部恢复健康。显式恢复后将从失败批次继续，已完成批次保持不变。";
  } else if (status === "observing") {
    elements.formHint.textContent =
      "观察窗口内新旧版本均保留读取权限。窗口结束后系统自动停用旧版本，也可在倒计时结束后手动完成。";
  } else if (status === "switching") {
    elements.formHint.textContent =
      "正在按批次切换写入端。任何一批失败都会立即停止，不会继续后续批次。";
  } else {
    elements.formHint.textContent =
      "批次大小按消费者排序切分。开始前可将某个消费者标记为故障，验证失败即停。";
  }
}

function renderAlert() {
  const rotation = latestRotation;
  if (!rotation || rotation.status !== "failed") {
    elements.alertBanner.hidden = true;
    return;
  }
  if (dismissedAlertID === rotation.id) {
    elements.alertBanner.hidden = true;
    return;
  }
  elements.alertTitle.textContent = `第 ${rotation.failedBatch ?? "?"} 批切换失败，轮换已停止`;
  elements.alertMessage.textContent = `${rotation.error ?? "批次执行失败"}。后续批次保持等待，当前写入端和密钥读取权限均已保留。`;
  elements.alertBanner.hidden = false;
}

function renderVersions() {
  const versions = appState.versions ?? [];
  elements.versionCount.textContent = `${versions.length} 个版本`;
  if (!versions.length) {
    elements.versionList.innerHTML =
      '<div class="empty-state">暂无密钥版本</div>';
    return;
  }
  elements.versionList.innerHTML = versions
    .map((version) => {
      const status = statusLabels[version.status] ?? version.status;
      const time = version.retiredAt
        ? `停用 ${formatDateTime(version.retiredAt)}`
        : `创建 ${formatDateTime(version.createdAt)}`;
      return `
      <div class="version-row is-${escapeHTML(version.status)}">
        <span class="version-badge">${escapeHTML(versionLabel(version.version))}</span>
        <div class="version-key">
          <strong>${escapeHTML(version.maskedKey)}</strong>
          <small>${escapeHTML(version.keyId)}</small>
        </div>
        <span class="version-tag ${escapeHTML(version.status)}">${escapeHTML(status)}</span>
        <span class="version-time">${escapeHTML(time)}</span>
      </div>`;
    })
    .join("");
}

function renderConsumers() {
  const consumers = appState.consumers ?? [];
  if (!consumers.length) {
    elements.consumerGrid.innerHTML =
      '<div class="empty-state">暂无消费者</div>';
    return;
  }
  elements.consumerGrid.innerHTML = consumers
    .map((consumer) => {
      const readTags = (consumer.readVersions ?? [])
        .map((version) => {
          const isWrite = version === consumer.writeVersion;
          return `<span class="key-tag ${isWrite ? "write" : ""}">${escapeHTML(versionLabel(version))}</span>`;
        })
        .join("");
      return `
      <article class="consumer-card ${consumer.healthy ? "" : "is-unhealthy"}">
        <div class="consumer-head">
          <div class="consumer-name">
            <span class="health-dot ${consumer.healthy ? "" : "unhealthy"}"></span>
            <strong>${escapeHTML(consumer.name)}</strong>
          </div>
          <button
            class="health-toggle"
            type="button"
            data-consumer-id="${escapeHTML(consumer.id)}"
            data-healthy="${consumer.healthy ? "false" : "true"}"
            title="${consumer.healthy ? "模拟此消费者写入故障" : "恢复此消费者"}"
          >${consumer.healthy ? "模拟故障" : "恢复健康"}</button>
        </div>
        <div class="consumer-meta">
          <div class="key-tags">${readTags || '<span class="key-tag">无可读版本</span>'}</div>
          <span class="consumer-write">写入 <b>${escapeHTML(versionLabel(consumer.writeVersion))}</b></span>
        </div>
        <div class="consumer-id">${escapeHTML(consumer.id)}</div>
      </article>`;
    })
    .join("");
}

function renderCountdown() {
  const rotation = latestRotation;
  elements.countdown.className = "countdown";
  if (!rotation) {
    elements.countdownValue.textContent = "—";
    elements.countdownLabel.textContent = "等待轮换";
    elements.observationMeter.style.width = "0%";
    elements.detailOld.textContent = "—";
    elements.detailNew.textContent = "—";
    elements.detailFailure.textContent = "未发生";
    return;
  }

  elements.detailOld.textContent = versionLabel(rotation.oldVersion);
  elements.detailNew.textContent = versionLabel(rotation.newVersion);
  elements.detailFailure.textContent = rotation.failedBatch
    ? `第 ${rotation.failedBatch} 批`
    : "未发生";

  if (rotation.status === "observing") {
    const remaining = Math.max(
      0,
      new Date(rotation.observeUntil).getTime() - currentTime(),
    );
    const seconds = Math.ceil(remaining / 1000);
    const total = Math.max(1, rotation.observeSeconds ?? 1);
    const elapsedPercent = Math.min(
      100,
      Math.max(0, ((total * 1000 - remaining) / (total * 1000)) * 100),
    );
    elements.countdownValue.textContent = `${seconds}s`;
    elements.observationMeter.style.width = `${elapsedPercent}%`;
    if (remaining <= 0) {
      elements.countdown.classList.add("is-done");
      elements.countdownLabel.textContent = "窗口结束，准备停用";
      elements.observationCopy.textContent =
        "观察窗口已结束。系统正在撤销旧版本读取权限，完成后将显示最终状态。";
      elements.finalizeButton.disabled = busy;
    } else {
      elements.countdown.classList.add("is-running");
      elements.countdownLabel.textContent = "剩余观察时间";
      elements.observationCopy.textContent =
        "新旧版本均保持可读。窗口结束前不会停用旧版本；若有异常，可停止服务并保留当前双版本状态。";
      elements.finalizeButton.disabled = true;
    }
  } else if (rotation.status === "completed") {
    elements.countdown.classList.add("is-done");
    elements.countdownValue.textContent = "完成";
    elements.countdownLabel.textContent = "旧版本已停用";
    elements.observationMeter.style.width = "100%";
    elements.observationCopy.textContent =
      "所有消费者已使用新版本写入，旧版本读取权限已撤销。轮换闭环完成。";
  } else if (rotation.status === "failed") {
    elements.countdown.classList.add("is-failed");
    elements.countdownValue.textContent = "停止";
    elements.countdownLabel.textContent = "未进入观察窗口";
    elements.observationMeter.style.width = "0%";
    elements.observationCopy.textContent =
      "批次失败后没有继续推进，也没有停用旧版本。修复故障消费者后可显式恢复失败批次。";
  } else {
    elements.countdownValue.textContent = "—";
    elements.countdownLabel.textContent = "等待全部批次完成";
    elements.observationMeter.style.width = "0%";
    elements.observationCopy.textContent =
      "写入端仍在分批迁移。全部批次成功后才开始观察倒计时。";
  }
}

function auditClass(type) {
  if (type.endsWith(".failed") || type === "consumer.unhealthy")
    return "failure";
  if (type === "rotation.resumed" || type === "consumer.healthy")
    return "warning";
  return "success";
}

function renderAudit() {
  const events = appState.audit ?? [];
  if (!events.length) {
    elements.auditList.innerHTML =
      '<div class="empty-state">暂无操作记录</div>';
    return;
  }
  elements.auditList.innerHTML = events
    .map(
      (event) => `
    <div class="audit-item ${auditClass(event.type)}">
      <span class="audit-node"></span>
      <div>
        <p class="audit-message">${escapeHTML(event.message)}</p>
        <time class="audit-time">${escapeHTML(formatDateTime(event.at))}</time>
      </div>
    </div>`,
    )
    .join("");
}

function setBusy(value) {
  busy = value;
  renderControls();
}

async function startRotation(event) {
  event.preventDefault();
  if (busy || !appState) return;
  setBusy(true);
  try {
    const payload = await requestJSON("/api/rotations", {
      method: "POST",
      body: JSON.stringify({
        batchSize: Number(elements.batchSize.value),
        observeSeconds: Number(elements.observeSeconds.value),
      }),
    });
    applyState(payload.state);
    if (payload.rotation.status === "failed") {
      showToast(
        `第 ${payload.rotation.failedBatch} 批失败，后续推进已停止`,
        true,
      );
    } else {
      showToast(
        `滚动轮换已开始：v${payload.rotation.oldVersion} → v${payload.rotation.newVersion}`,
      );
    }
  } catch (error) {
    showToast(error.message, true);
  } finally {
    setBusy(false);
    await loadState({ quiet: true });
  }
}

async function finalizeRotation() {
  if (busy || !latestRotation) return;
  setBusy(true);
  try {
    const payload = await requestJSON(
      `/api/rotations/${encodeURIComponent(latestRotation.id)}/finalize`,
      { method: "POST", body: "{}" },
    );
    applyState(payload.state);
    showToast("观察窗口已结束，旧版本已停用");
  } catch (error) {
    showToast(error.message, true);
  } finally {
    setBusy(false);
    await loadState({ quiet: true });
  }
}

async function resumeRotation() {
  if (busy || !latestRotation) return;
  setBusy(true);
  try {
    const payload = await requestJSON(
      `/api/rotations/${encodeURIComponent(latestRotation.id)}/resume`,
      { method: "POST", body: "{}" },
    );
    applyState(payload.state);
    if (payload.rotation.status === "failed") {
      showToast(`恢复后第 ${payload.rotation.failedBatch} 批再次失败`, true);
    } else {
      showToast("已从失败批次恢复滚动轮换");
    }
  } catch (error) {
    showToast(error.message, true);
  } finally {
    setBusy(false);
    await loadState({ quiet: true });
  }
}

async function toggleConsumerHealth(event) {
  const button = event.target.closest("[data-consumer-id]");
  if (!button || busy) return;
  setBusy(true);
  try {
    const nextState = await requestJSON(
      `/api/consumers/${encodeURIComponent(button.dataset.consumerId)}/health`,
      {
        method: "PATCH",
        body: JSON.stringify({ healthy: button.dataset.healthy === "true" }),
      },
    );
    applyState(nextState);
    showToast(
      nextState.consumers.find(
        (consumer) => consumer.id === button.dataset.consumerId,
      )?.healthy
        ? "消费者已恢复健康"
        : "消费者已标记为故障，可用于验证批次失败即停",
    );
  } catch (error) {
    showToast(error.message, true);
  } finally {
    setBusy(false);
    await loadState({ quiet: true });
  }
}

function init() {
  elements.startForm.addEventListener("submit", startRotation);
  elements.finalizeButton.addEventListener("click", finalizeRotation);
  elements.resumeButton.addEventListener("click", resumeRotation);
  elements.refresh.addEventListener("click", () => loadState());
  elements.consumerGrid.addEventListener("click", toggleConsumerHealth);
  elements.alertClose.addEventListener("click", () => {
    if (latestRotation) dismissedAlertID = latestRotation.id;
    elements.alertBanner.hidden = true;
  });

  loadState();
  setInterval(() => {
    if (!busy) loadState({ quiet: true });
  }, 2500);
  setInterval(() => {
    if (appState) {
      renderCountdown();
      renderControls();
      elements.serverTime.textContent = `服务器 ${formatClock(new Date(currentTime()).toISOString())}`;
    }
  }, 250);
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") loadState({ quiet: true });
  });
}

init();
