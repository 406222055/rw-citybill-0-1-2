const api = {
  overview: "/api/overview",
  orders: "/api/orders",
  settlements: "/api/settlements",
  auditLogs: "/api/audit-logs",
  batchPreview: "/api/orders/batch/preview",
  batchImport: "/api/orders/batch/import",
};

const batchState = {
  selectedFile: null,
  previewData: null,
  fileName: "",
};

const stateText = {
  draft: "待结算",
  settled: "待收款",
  paid: "已收款",
  cancelled: "已取消",
};

const vehicleText = {
  bike: "电动车",
  van: "面包车",
  truck: "厢货",
};

const money = (cent) => `¥${(cent / 100).toFixed(2)}`;

function fmtTime(value) {
  if (!value) return "-";
  return new Date(value).toLocaleString("zh-CN", { hour12: false });
}

async function request(url, options = {}) {
  const res = await fetch(url, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  const data = await res.json();
  if (!res.ok) {
    throw new Error(data.error || "请求失败");
  }
  return data;
}

async function loadAll() {
  const [overview, orders, settlements, logs] = await Promise.all([
    request(api.overview),
    request(api.orders),
    request(api.settlements),
    request(api.auditLogs),
  ]);
  renderStats(overview);
  renderOrders(orders);
  renderSettlements(settlements);
  renderAuditLogs(logs);
}

function renderStats(data) {
  const items = [
    ["订单总数", data.totalOrders],
    ["待结应收", money(data.receivableFee)],
    ["已收金额", money(data.paidFee)],
    ["待收订单", data.settledOrders],
  ];
  document.querySelector("#stats").innerHTML = items
    .map(([label, value]) => `<div class="stat"><span>${label}</span><strong>${value}</strong></div>`)
    .join("");
}

function renderOrders(orders) {
  document.querySelector("#orderCount").textContent = `${orders.length} 单`;
  document.querySelector("#orderRows").innerHTML = orders
    .map((order) => {
      const canSettle = order.status === "draft";
      const canPay = order.status === "settled";
      const canCancel = order.status === "draft" || order.status === "settled";
      return `
        <tr>
          <td>
            <strong>${order.orderNo}</strong>
            <div class="route">${fmtTime(order.createdAt)}</div>
          </td>
          <td>
            ${escapeHtml(order.customerName)}
            <div class="route">${vehicleText[order.vehicleType] || order.vehicleType}${order.urgent ? " / 加急" : ""}</div>
          </td>
          <td>
            ${escapeHtml(order.origin)}
            <div class="route">到 ${escapeHtml(order.destination)}，${order.distanceKm} km，${order.weightKg} kg</div>
          </td>
          <td>
            <div class="fee">${money(order.totalFee)}</div>
            <div class="route">基础 ${money(order.baseFee)} / 里程 ${money(order.distanceFee)} / 重量 ${money(order.weightFee)}</div>
          </td>
          <td><span class="tag ${order.status}">${stateText[order.status]}</span></td>
          <td>
            <div class="actions">
              ${canSettle ? `<button onclick="settleOrder('${order.id}')">生成结算单</button>` : ""}
              ${canPay ? `<button class="secondary" onclick="payOrder('${order.id}')">确认收款</button>` : ""}
              ${canCancel ? `<button class="warn" onclick="cancelOrder('${order.id}')">取消</button>` : ""}
            </div>
          </td>
        </tr>
      `;
    })
    .join("");
}

function renderSettlements(items) {
  document.querySelector("#settlementList").innerHTML =
    items.length === 0
      ? `<p class="message">暂无结算单</p>`
      : items
          .map(
            (item) => `
            <div class="item">
              <div class="item-head">
                <span>${item.settlementNo}</span>
                <span>${money(item.receivableFee)}</span>
              </div>
              <p>${escapeHtml(item.customerName)} / ${item.orderNo}</p>
              <p>${item.status === "paid" ? "已收款" : "待收款"}，${fmtTime(item.createdAt)}</p>
            </div>
          `,
          )
          .join("");
}

function renderAuditLogs(items) {
  document.querySelector("#auditList").innerHTML =
    items.length === 0
      ? `<p class="message">暂无记录</p>`
      : items
          .slice(0, 20)
          .map(
            (item) => `
            <div class="item">
              <div class="item-head">
                <span>${escapeHtml(item.action)}</span>
                <span>${fmtTime(item.createdAt)}</span>
              </div>
              <p>${escapeHtml(item.message)}</p>
            </div>
          `,
          )
          .join("");
}

async function settleOrder(id) {
  await runAction(() =>
    request(`/api/orders/${id}/settle`, {
      method: "POST",
      body: JSON.stringify({ remark: "前端确认生成结算单" }),
    }),
  );
}

async function payOrder(id) {
  const paymentMethod = window.prompt("请输入收款方式", "bank");
  if (!paymentMethod) return;
  await runAction(() =>
    request(`/api/orders/${id}/pay`, {
      method: "POST",
      body: JSON.stringify({ paymentMethod }),
    }),
  );
}

async function cancelOrder(id) {
  if (!window.confirm("确认取消该订单？")) return;
  await runAction(() => request(`/api/orders/${id}/cancel`, { method: "POST" }));
}

async function runAction(action) {
  try {
    await action();
    await loadAll();
  } catch (err) {
    alert(err.message);
  }
}

function escapeHtml(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#039;");
}

document.querySelector("#refreshBtn").addEventListener("click", loadAll);

document.querySelector("#orderForm").addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = event.currentTarget;
  const formData = new FormData(form);
  const payload = {
    customerName: formData.get("customerName"),
    origin: formData.get("origin"),
    destination: formData.get("destination"),
    vehicleType: formData.get("vehicleType"),
    distanceKm: Number(formData.get("distanceKm")),
    weightKg: Number(formData.get("weightKg")),
    urgent: formData.get("urgent") === "on",
    remark: formData.get("remark"),
  };
  const msg = document.querySelector("#formMsg");
  try {
    await request(api.orders, { method: "POST", body: JSON.stringify(payload) });
    form.reset();
    form.vehicleType.value = "van";
    form.distanceKm.value = "12";
    form.weightKg.value = "180";
    msg.textContent = "订单已创建，费用已计算。";
    await loadAll();
  } catch (err) {
    msg.textContent = err.message;
  }
});

loadAll().catch((err) => {
  document.querySelector("#formMsg").textContent = err.message;
});

document.querySelector("#batchImportBtn").addEventListener("click", () => {
  document.querySelector("#batchImportModal").style.display = "flex";
  showBatchStep(1);
});

document.querySelector("#closeBatchModal").addEventListener("click", closeBatchModal);
document.querySelector("#batchImportModal").addEventListener("click", (e) => {
  if (e.target.id === "batchImportModal") closeBatchModal();
});

function closeBatchModal() {
  document.querySelector("#batchImportModal").style.display = "none";
  batchState.selectedFile = null;
  batchState.previewData = null;
  batchState.fileName = "";
  document.querySelector("#excelFile").value = "";
  document.querySelector("#selectedFile").style.display = "none";
  document.querySelector("#previewBtn").disabled = true;
}

function showBatchStep(step) {
  document.querySelector("#batchStep1").style.display = step === 1 ? "block" : "none";
  document.querySelector("#batchStep2").style.display = step === 2 ? "block" : "none";
  document.querySelector("#batchStep3").style.display = step === 3 ? "block" : "none";
}

const uploadArea = document.querySelector("#uploadArea");
const excelFileInput = document.querySelector("#excelFile");

uploadArea.addEventListener("click", () => excelFileInput.click());

uploadArea.addEventListener("dragover", (e) => {
  e.preventDefault();
  uploadArea.style.borderColor = "var(--blue)";
});

uploadArea.addEventListener("dragleave", () => {
  uploadArea.style.borderColor = "var(--line)";
});

uploadArea.addEventListener("drop", (e) => {
  e.preventDefault();
  uploadArea.style.borderColor = "var(--line)";
  const files = e.dataTransfer.files;
  if (files.length > 0) handleFileSelect(files[0]);
});

excelFileInput.addEventListener("change", (e) => {
  if (e.target.files.length > 0) handleFileSelect(e.target.files[0]);
});

function handleFileSelect(file) {
  if (!file.name.match(/\.(xlsx|xls)$/i)) {
    alert("请上传 .xlsx 或 .xls 格式的 Excel 文件");
    return;
  }
  batchState.selectedFile = file;
  batchState.fileName = file.name;
  document.querySelector("#fileName").textContent = file.name;
  document.querySelector("#selectedFile").style.display = "inline-block";
  document.querySelector("#previewBtn").disabled = false;
}

document.querySelector("#removeFileBtn").addEventListener("click", () => {
  batchState.selectedFile = null;
  batchState.fileName = "";
  document.querySelector("#excelFile").value = "";
  document.querySelector("#selectedFile").style.display = "none";
  document.querySelector("#previewBtn").disabled = true;
});

document.querySelector("#previewBtn").addEventListener("click", async () => {
  if (!batchState.selectedFile) return;

  const btn = document.querySelector("#previewBtn");
  btn.disabled = true;
  btn.textContent = "解析中...";

  try {
    const formData = new FormData();
    formData.append("file", batchState.selectedFile);

    const res = await fetch(api.batchPreview, {
      method: "POST",
      body: formData,
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "解析失败");

    batchState.previewData = data;
    renderBatchPreview(data);
    showBatchStep(2);
  } catch (err) {
    alert(err.message);
  } finally {
    btn.disabled = false;
    btn.textContent = "解析并预览";
  }
});

function renderBatchPreview(data) {
  document.querySelector("#totalRowsCount").textContent = data.totalRows;
  document.querySelector("#toConfirmCount").textContent = data.toConfirm.length;
  document.querySelector("#hasErrorsCount").textContent = data.hasErrors.length;
  document.querySelector("#duplicatesCount").textContent = data.duplicates.length;

  document.querySelector("#toConfirmRows").innerHTML = data.toConfirm.map((row) => renderBatchRow(row, "toConfirm")).join("");
  document.querySelector("#hasErrorsRows").innerHTML = data.hasErrors.map((row) => renderBatchRow(row, "hasErrors")).join("");
  document.querySelector("#duplicatesRows").innerHTML = data.duplicates.map((row) => renderBatchRow(row, "duplicates")).join("");

  bindRowCheckboxEvents();
  updateSelectedCount();
}

function renderBatchRow(row, type) {
  const order = row.order || {};
  const checked = row.selected && type !== "hasErrors" ? "checked" : "";
  const disabled = type === "hasErrors" ? "disabled" : "";
  const duplicateLabel = row.duplicateType === "orderNo" ? "订单号重复" : "起终点重复";
  const duplicateWith = row.duplicateWithRows ? `（与第 ${row.duplicateWithRows.join("、")} 行重复）` : "";

  let statusHtml = "";
  if (type === "hasErrors") {
    statusHtml = `<div class="row-errors">${row.errors.map((e) => `<span class="error-tag">${e}</span>`).join("")}</div>`;
  } else if (type === "duplicates") {
    statusHtml = `<div class="row-warnings"><span class="warn-tag">${duplicateLabel}${duplicateWith}</span></div>`;
  }

  const warningsHtml = row.warnings && row.warnings.length > 0
    ? `<div class="row-warnings">${row.warnings.map((w) => `<span class="warn-tag">${w}</span>`).join("")}</div>`
    : "";

  const feeHtml = order.totalFee !== undefined
    ? `<div class="row-fee">
        <span class="fee-total">${money(order.totalFee)}</span>
        <span class="fee-detail">基础 ${money(order.baseFee)} / 里程 ${money(order.distanceFee)} / 重量 ${money(order.weightFee)}${order.urgentFee ? ` / 加急 ${money(order.urgentFee)}` : ""}</span>
      </div>`
    : "";

  return `
    <div class="batch-row" data-row-index="${row.rowIndex}" data-type="${type}">
      <div class="row-check">
        <input type="checkbox" class="row-checkbox" ${checked} ${disabled} data-row-index="${row.rowIndex}" />
      </div>
      <div class="row-content">
        <div class="row-head">
          <span class="row-no">第 ${row.rowIndex} 行</span>
          ${order.orderNo ? `<span class="row-order-no">${order.orderNo}</span>` : ""}
          ${order.urgent ? '<span class="tag cancelled">加急</span>' : ""}
        </div>
        <div class="row-main">
          <strong>${escapeHtml(row.rawData.customerName || "-")}</strong>
          <span class="row-route">${escapeHtml(row.rawData.origin || "-")} → ${escapeHtml(row.rawData.destination || "-")}</span>
          <span class="row-meta">${vehicleText[order.vehicleType] || order.vehicleType || "-"} · ${row.rawData.distanceKm || "-"} km · ${row.rawData.weightKg || "-"} kg</span>
        </div>
        ${feeHtml}
        ${statusHtml}
        ${warningsHtml}
        ${row.rawData.remark ? `<div class="row-remark">备注：${escapeHtml(row.rawData.remark)}</div>` : ""}
      </div>
    </div>
  `;
}

function bindRowCheckboxEvents() {
  document.querySelectorAll(".row-checkbox").forEach((cb) => {
    cb.addEventListener("change", updateSelectedCount);
  });

  document.querySelector("#selectAllConfirm").addEventListener("change", (e) => {
    document.querySelectorAll("#toConfirmRows .row-checkbox").forEach((cb) => {
      cb.checked = e.target.checked;
    });
    updateSelectedCount();
  });

  document.querySelector("#selectAllDuplicates").addEventListener("change", (e) => {
    document.querySelectorAll("#duplicatesRows .row-checkbox").forEach((cb) => {
      cb.checked = e.target.checked;
    });
    updateSelectedCount();
  });
}

function updateSelectedCount() {
  let count = 0;
  document.querySelectorAll(".row-checkbox:checked").forEach(() => count++);
  document.querySelector("#selectedCount").textContent = count;
}

document.querySelectorAll(".tab-btn").forEach((btn) => {
  btn.addEventListener("click", () => {
    const tab = btn.dataset.tab;
    document.querySelectorAll(".tab-btn").forEach((b) => b.classList.remove("active"));
    document.querySelectorAll(".tab-content").forEach((c) => c.classList.remove("active"));
    btn.classList.add("active");
    document.querySelector(`#${tab}Tab`).classList.add("active");
  });
});

document.querySelector("#backToUploadBtn").addEventListener("click", () => {
  showBatchStep(1);
});

document.querySelector("#importSelectedBtn").addEventListener("click", async () => {
  const selectedRows = [];
  document.querySelectorAll(".row-checkbox:checked").forEach((cb) => {
    selectedRows.push(parseInt(cb.dataset.rowIndex));
  });

  if (selectedRows.length === 0) {
    alert("请至少选择一行要导入的数据");
    return;
  }

  if (!confirm(`确认导入选中的 ${selectedRows.length} 条数据？`)) return;

  const btn = document.querySelector("#importSelectedBtn");
  btn.disabled = true;
  btn.textContent = "导入中...";

  try {
    const res = await request(api.batchImport, {
      method: "POST",
      body: JSON.stringify({
        fileName: batchState.fileName,
        selectedRows: selectedRows,
        previewData: JSON.stringify(batchState.previewData),
      }),
    });

    renderImportResult(res);
    showBatchStep(3);
    await loadAll();
  } catch (err) {
    alert(err.message);
  } finally {
    btn.disabled = false;
    btn.textContent = `导入选中的 ${document.querySelector("#selectedCount").textContent} 条`;
  }
});

function renderImportResult(result) {
  document.querySelector("#successCount").textContent = result.successCount;

  if (result.failCount > 0) {
    document.querySelector("#failSection").style.display = "flex";
    document.querySelector("#failCount").textContent = result.failCount;
    document.querySelector("#failDetails").style.display = "block";

    const failDetails = result.results
      .filter((r) => !r.success)
      .map((r) => `
        <div class="fail-item">
          <span class="fail-row">第 ${r.rowIndex} 行</span>
          ${r.orderNo ? `<span class="fail-order">${r.orderNo}</span>` : ""}
          <span class="fail-msg">${r.errorMessage}</span>
        </div>
      `)
      .join("");

    document.querySelector("#failDetails").innerHTML = `<h4>失败详情：</h4>${failDetails}`;
  } else {
    document.querySelector("#failSection").style.display = "none";
    document.querySelector("#failDetails").style.display = "none";
  }
}

document.querySelector("#finishImportBtn").addEventListener("click", () => {
  closeBatchModal();
});
