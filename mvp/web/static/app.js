// RSI MVP 工作台前端逻辑
let paretoChart = null;
let trendChart = null;
let lastLogCount = 0;

const STATUS_LABEL = {
  CREATED: "已创建", DISCOVERING: "识别程序", BASELINING: "建立基线",
  SEARCHING: "生成候选", EXPERIMENTING: "实验中", COMPLETED: "已完成",
};
const DECISION_LABEL = { ACCEPTED: "Pareto 前沿", DOMINATED: "被支配", INVALID: "正确性失败", INFEASIBLE: "违反约束" };

function pct(r) {
  if (r === undefined || r === null) return "-";
  return (r * 100).toFixed(1) + "%";
}
function fmtCfg(cfg) {
  return Object.keys(cfg).sort().map(k => `${k}=${cfg[k]}`).join(", ");
}

function initCharts() {
  if (typeof echarts === "undefined") {
    document.getElementById("pareto").innerHTML =
      '<div class="warn" style="padding:40px;text-align:center">ECharts 加载失败（需联网），数据仍可通过下方表格查看。</div>';
    document.getElementById("trend").innerHTML = "";
    return;
  }
  paretoChart = echarts.init(document.getElementById("pareto"));
  trendChart = echarts.init(document.getElementById("trend"));
  window.addEventListener("resize", () => {
    paretoChart && paretoChart.resize();
    trendChart && trendChart.resize();
  });
}

function renderStatus(s) {
  const badge = document.getElementById("status-badge");
  const running = s.status !== "COMPLETED" && s.status !== "CREATED";
  badge.textContent = STATUS_LABEL[s.status] || s.status;
  badge.className = "status-badge" + (s.status === "COMPLETED" ? " done" : running ? " running" : "");
  const done = s.progress ? s.progress.done : 0;
  const total = s.progress ? s.progress.total : 0;
  const pctVal = total ? Math.round(done / total * 100) : 0;
  document.getElementById("progress-fill").style.width = pctVal + "%";
}

function renderOverview(s) {
  const el = document.getElementById("overview");
  const base = s.baseline;
  const best = s.best;
  const cards = [];
  cards.push(m("候选总数", s.candidates.length + " / " + (s.budget ? s.budget.max_experiments : "-")));
  const acc = s.candidates.filter(c => c.decision === "ACCEPTED").length;
  cards.push(m("Pareto 前沿", acc));
  const inv = s.candidates.filter(c => c.decision === "INVALID").length;
  cards.push(m("正确性失败", inv));
  const inf = s.candidates.filter(c => c.decision === "INFEASIBLE").length;
  cards.push(m("违反约束", inf));
  cards.push(m("基线耗时", base ? base.elapsed_ms + " ms" : "-"));
  cards.push(m("基线内存", base ? (base.peak_rss_kb / 1024).toFixed(0) + " MB" : "-"));
  cards.push(m("最优耗时改善", best ? ("<span class='pos'>" + pct(best.improvement.elapsed_ms) + "</span>") : "-"));
  el.innerHTML = cards.join("");
}

function m(k, v) {
  return `<div class="metric"><div class="v small">${v}</div><div class="k">${k}</div></div>`;
}

function renderObjectives(s) {
  const el = document.getElementById("objectives");
  const objs = s.objectives.map(o =>
    `<span class="obj-chip">${o.label}（${o.direction === "minimize" ? "最小化" : "最大化"}）</span>`
  ).join("");
  const cons = (s.constraints || []).map(c =>
    `<span class="obj-chip" style="background:#fff5f0;color:#c0392b;border-color:#f3d9c8">约束：${c.label || (c.metric + " " + c.operator + " " + c.value)}</span>`
  ).join("");
  el.innerHTML = objs + cons;
}

function renderParams(s) {
  const el = document.getElementById("params");
  el.innerHTML = s.parameters.map(p => {
    let range = "";
    if (p.type === "integer" || p.type === "float") range = `${p.min} ~ ${p.max}`;
    else if (p.type === "enum") range = (p.choices || []).join("/");
    return `<div class="param-chip"><b>${p.name}</b><span>${range}（默认 ${p.default}）${p.description ? " · " + p.description : ""}</span></div>`;
  }).join("");
}

function renderPareto(s) {
  if (!paretoChart) return;
  const data = [];
  if (s.baseline) {
    data.push({
      name: "Baseline", value: [s.baseline.elapsed_ms, s.baseline.peak_rss_kb],
      itemStyle: { color: "#e64545" }, label: "基线",
    });
  }
  const paretoIds = new Set((s.pareto_front || []).map(p => p.id));
  for (const c of s.candidates) {
    let color = "#4a7df0", label = "被支配";
    if (c.decision === "INVALID") { color = "#999999"; label = "正确性失败"; }
    else if (c.decision === "INFEASIBLE") { color = "#8e44ad"; label = "违反约束"; }
    else if (paretoIds.has(c.id)) { color = "#f0a020"; label = "Pareto 前沿"; }
    data.push({
      name: c.id, value: [c.metrics.elapsed_ms, c.metrics.peak_rss_kb],
      itemStyle: { color }, label,
    });
  }
  paretoChart.setOption({
    grid: { left: 70, right: 30, top: 40, bottom: 50 },
    xAxis: { type: "value", name: "耗时 (ms)", nameLocation: "middle", nameGap: 30 },
    yAxis: { type: "value", name: "峰值内存 (KB)", nameLocation: "middle", nameGap: 55 },
    tooltip: {
      formatter: p => p.data.name + "<br/>耗时: " + p.data.value[0] + " ms<br/>内存: " + p.data.value[1] + " KB<br/>" + (p.data.label || ""),
    },
    series: [{ type: "scatter", data, symbolSize: 13 }],
  });
}

function renderTrend(s) {
  if (!trendChart) return;
  const x = s.candidates.map((c, i) => c.id.replace("cnd_", "#"));
  const elapsed = s.candidates.map(c => c.metrics.elapsed_ms);
  const rss = s.candidates.map(c => +(c.metrics.peak_rss_kb / 1024).toFixed(1));
  trendChart.setOption({
    grid: { left: 55, right: 55, top: 40, bottom: 40 },
    legend: { data: ["耗时(ms)", "峰值内存(MB)"], top: 0 },
    xAxis: { type: "category", data: x, name: "候选" },
    yAxis: [
      { type: "value", name: "耗时(ms)" },
      { type: "value", name: "内存(MB)" },
    ],
    series: [
      { name: "耗时(ms)", type: "line", smooth: true, data: elapsed, itemStyle: { color: "#2f6bff" } },
      { name: "峰值内存(MB)", type: "line", smooth: true, yAxisIndex: 1, data: rss, itemStyle: { color: "#f0a020" } },
    ],
  });
}

function renderCandidates(s) {
  document.getElementById("cand-count").textContent = s.candidates.length;
  const tbody = document.getElementById("cand-body");
  tbody.innerHTML = "";
  // 倒序（最新在上）
  const list = [...s.candidates].reverse();
  for (const c of list) {
    const tr = document.createElement("tr");
    const tagCls = c.decision === "ACCEPTED" ? "acc" : (c.decision === "INVALID" ? "inv" : (c.decision === "INFEASIBLE" ? "inf" : "dom"));
    const noImp = c.decision === "INVALID" || c.decision === "INFEASIBLE";
    const impEl = noImp ? "-" :
      `<span class="${c.improvement.elapsed_ms >= 0 ? "pos" : "neg"}">${c.improvement.elapsed_ms >= 0 ? "+" : ""}${pct(c.improvement.elapsed_ms)}</span>`;
    const impR = noImp ? "-" :
      `<span class="${c.improvement.peak_rss_kb >= 0 ? "pos" : "neg"}">${c.improvement.peak_rss_kb >= 0 ? "+" : ""}${pct(c.improvement.peak_rss_kb)}</span>`;
    tr.innerHTML = `<td>${c.id}</td><td>${fmtCfg(c.config)}</td><td>${c.correctness_ok ? "通过" : "失败"}</td>` +
      `<td><span class="tag ${tagCls}">${DECISION_LABEL[c.decision] || c.decision}</span></td>` +
      `<td>${c.metrics.elapsed_ms}</td><td>${(c.metrics.peak_rss_kb / 1024).toFixed(1)}</td>` +
      `<td>${Math.round(c.metrics.throughput).toLocaleString()}</td><td>${impEl}</td><td>${impR}</td>`;
    tbody.appendChild(tr);
  }
}

function renderDelivery(s) {
  const card = document.getElementById("delivery-card");
  const el = document.getElementById("delivery");
  const d = s.delivery;
  if (!d) {
    card.style.display = "none";
    return;
  }
  card.style.display = "";
  const diffRows = d.parameter_diff.map(x =>
    `<tr><td>${x.param}</td><td>${x.baseline}</td><td>${x.optimized}</td>` +
    `<td>${x.changed ? '<span class="tag acc">已修改</span>' : '<span class="tag dom">未变</span>'}</td></tr>`
  ).join("");
  const perf = d.performance || {};
  const imp = perf.improvement || {};
  const impEl = imp.elapsed_ms !== undefined ? `耗时 <b>${(imp.elapsed_ms >= 0 ? "+" : "") + pct(imp.elapsed_ms)}</b> · 内存 <b>${(imp.peak_rss_kb >= 0 ? "+" : "") + pct(imp.peak_rss_kb)}</b>` : "";
  el.innerHTML =
    `<div class="warn">交付物 ID：${d.delivery_id}　|　候选：${d.candidate_id}　|　` +
    `验证：正确性 <span class="pos">${d.validation.correctness}</span> · 约束 <span class="pos">${d.validation.constraints}</span></div>` +
    `<div style="margin:6px 0">${impEl}</div>` +
    `<table><thead><tr><th>参数</th><th>基线值</th><th>优化值</th><th>变更</th></tr></thead><tbody>${diffRows}</tbody></table>`;
}

function renderLog(s) {
  if (s.log.length === lastLogCount) return;
  lastLogCount = s.log.length;
  const el = document.getElementById("log");
  el.innerHTML = "";
  for (const l of s.log) {
    const div = document.createElement("div");
    div.className = "item";
    const t = new Date(l.ts);
    const hh = String(t.getHours()).padStart(2, "0");
    const mm = String(t.getMinutes()).padStart(2, "0");
    const ss = String(t.getSeconds()).padStart(2, "0");
    div.innerHTML = `<span class="t">${hh}:${mm}:${ss}</span>${l.msg}`;
    el.appendChild(div);
  }
  el.scrollTop = el.scrollHeight;
}

function render(s) {
  renderProgramSwitcher(s);
  renderStatus(s);
  renderOverview(s);
  renderObjectives(s);
  renderParams(s);
  renderPareto(s);
  renderTrend(s);
  renderCandidates(s);
  renderDelivery(s);
  renderLog(s);
}

async function poll() {
  try {
    const resp = await fetch("/api/state");
    const state = await resp.json();
    render(state);
  } catch (e) {
    // 服务未就绪，忽略
  }
}

async function restart() {
  lastLogCount = 0;
  try {
    await fetch("/api/run", { method: "POST" });
  } catch (e) {}
}

const PROGRAM_LABEL = { "transactions-agg": "CSV 聚合程序", "http-service": "模拟 HTTP 服务" };

function renderProgramSwitcher(s) {
  const el = document.getElementById("program-switcher");
  const programs = s.programs || [];
  if (!programs.length) return;
  const cur = s.program ? s.program.name : programs[0];
  el.innerHTML = programs.map(p =>
    `<button class="pbtn ${p === cur ? "active" : ""}" onclick="switchProgram('${p}')">${PROGRAM_LABEL[p] || p}</button>`
  ).join("");
}

async function switchProgram(program) {
  lastLogCount = 0;
  try {
    await fetch("/api/run", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ program }),
    });
  } catch (e) {}
}

initCharts();
poll();
setInterval(poll, 500);

// ===== 用户旅程向导（新建调优任务）=====
const WIZARD_STEPS = ["项目信息", "选择程序", "配置测试集", "定义目标", "确认启动"];
let wizardStep = 0;
let wizardRunning = false;
const wizardData = {
  projectName: "我的调优项目",
  program: "transactions-agg",
  workload: { rows: 3000000 },
  objectives: ["elapsed_ms", "peak_rss_kb"],
  constraints: { peak_rss_kb: { operator: "LTE", value: 204800 } },
};

const PROGRAM_META = {
  "transactions-agg": { label: "CSV 分组聚合", type: "batch", source: "git" },
  "http-service": { label: "模拟 HTTP 服务", type: "service", source: "git" },
};

async function post(url, body) {
  const resp = await fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const data = await resp.json();
  if (!resp.ok) throw new Error(data.error || ("HTTP " + resp.status));
  return data;
}

function toggleWizard() {
  document.getElementById("wizard-body").style.display =
    document.getElementById("wizard-body").style.display === "none" ? "" : "none";
  document.getElementById("wizard-steps").style.display =
    document.getElementById("wizard-steps").style.display === "none" ? "" : "none";
  document.getElementById("wizard-nav").style.display =
    document.getElementById("wizard-nav").style.display === "none" ? "" : "none";
}

function renderWizardSteps() {
  const el = document.getElementById("wizard-steps");
  el.innerHTML = WIZARD_STEPS.map((t, i) =>
    `<span class="wstep ${i === wizardStep ? "active" : (i < wizardStep ? "done" : "")}">${i + 1}. ${t}</span>`
  ).join("");
}

function renderWizardBody() {
  const el = document.getElementById("wizard-body");
  if (wizardStep === 0) {
    if (currentProject) {
      el.innerHTML = `<div class="warn" style="margin-bottom:8px">将接入到已有项目：<b>${currentProject.name}</b></div>
        <button class="btn" style="background:#fff;color:#2f6bff;border-color:#c9d8ff" onclick="newProject()">改为新建项目</button>`;
    } else {
      el.innerHTML = `<label class="wlabel">项目名称</label>
        <input class="winput" id="w-project" value="${wizardData.projectName}"
          oninput="wizardData.projectName=this.value">`;
    }
  } else if (wizardStep === 1) {
    el.innerHTML = Object.keys(PROGRAM_META).map(p =>
      `<label class="wradio ${wizardData.program === p ? "checked" : ""}">
        <input type="radio" name="program" value="${p}" ${wizardData.program === p ? "checked" : ""}
          onchange="onProgramChange(this.value)">
        <b>${PROGRAM_META[p].label}</b><span>（${p}）</span>
      </label>`).join("");
  } else if (wizardStep === 2) {
    if (wizardData.program === "transactions-agg") {
      el.innerHTML = `<label class="wlabel">测试数据行数（固定种子生成，保证可复现）</label>
        <input class="winput" type="number" id="w-rows" value="${wizardData.workload.rows || 3000000}"
          oninput="wizardData.workload.rows=parseInt(this.value||0)">
        <div class="warn">生成 CSV 交易数据文件作为测试集，数据集 hash 将固化。</div>`;
    } else {
      el.innerHTML = `<label class="wlabel">合成请求数</label>
        <input class="winput" type="number" id="w-reqs" value="${wizardData.workload.requests || 20000}"
          oninput="wizardData.workload.requests=parseInt(this.value||0)">
        <div class="warn">模拟 HTTP 服务的合成请求负载。</div>`;
    }
  } else if (wizardStep === 3) {
    const isAgg = wizardData.program === "transactions-agg";
    const memVal = (wizardData.constraints.peak_rss_kb ?
      wizardData.constraints.peak_rss_kb.value / 1024 : 200);
    const tpVal = (wizardData.constraints.throughput ? wizardData.constraints.throughput.value : 50000);
    const p99Val = (wizardData.constraints.p99_ms ? wizardData.constraints.p99_ms.value : 10);
    el.innerHTML =
      `<div class="warn" style="margin-bottom:8px">优化目标（最小化）：</div>
      <label class="wcheck"><input type="checkbox" ${wizardData.objectives.includes("elapsed_ms") ? "checked" : ""}
        onchange="toggleObjective('elapsed_ms', this.checked)"> 耗时 elapsed_ms</label>
      <label class="wcheck"><input type="checkbox" ${wizardData.objectives.includes("peak_rss_kb") ? "checked" : ""}
        onchange="toggleObjective('peak_rss_kb', this.checked)"> 峰值内存 peak_rss_kb</label>
      <div class="warn" style="margin:10px 0 8px">硬约束：</div>
      ${isAgg ? `<label class="wlabel">峰值内存上限（MB）</label>
        <input class="winput" type="number" value="${memVal}"
          oninput="wizardData.constraints.peak_rss_kb={operator:'LTE',value:parseInt(this.value||0)*1024}">`
        : `<label class="wlabel">吞吐下限（req/s）</label>
        <input class="winput" type="number" value="${tpVal}"
          oninput="wizardData.constraints.throughput={operator:'GTE',value:parseInt(this.value||0)}">
        <label class="wlabel">P99 上限（ms）</label>
        <input class="winput" type="number" value="${p99Val}"
          oninput="wizardData.constraints.p99_ms={operator:'LTE',value:parseFloat(this.value||0)}">`}`;
  } else {
    const m = PROGRAM_META[wizardData.program];
    el.innerHTML = `<div class="warn">确认信息：</div>
      <table>
        <tr><th>项目</th><td>${wizardData.projectName}</td></tr>
        <tr><th>程序</th><td>${m.label}（${wizardData.program}）</td></tr>
        <tr><th>测试集</th><td>${JSON.stringify(wizardData.workload)}</td></tr>
        <tr><th>目标</th><td>minimize ${wizardData.objectives.join(", ")}</td></tr>
        <tr><th>约束</th><td>${JSON.stringify(wizardData.constraints)}</td></tr>
      </table>`;
  }
}

function renderWizardNav() {
  const el = document.getElementById("wizard-nav");
  const btns = [];
  if (wizardStep > 0 && !wizardRunning) {
    btns.push(`<button class="btn" style="background:#fff;color:#2f6bff;border-color:#c9d8ff" onclick="prevStep()">上一步</button>`);
  }
  if (wizardStep < WIZARD_STEPS.length - 1) {
    btns.push(`<button class="btn" onclick="nextStep()">下一步</button>`);
  } else {
    btns.push(`<button class="btn" id="w-run" ${wizardRunning ? "disabled" : ""} onclick="runJourney()">
      ${wizardRunning ? "运行中…" : "启动调优任务"}</button>`);
  }
  el.innerHTML = btns.join("");
}

function renderWizard() {
  renderWizardSteps();
  renderWizardBody();
  renderWizardNav();
}

// ===== 项目选择（选自己的项目）=====
let currentProject = null;  // {id, organization_id, name}

async function loadProjects() {
  try {
    const resp = await fetch("/api/v1/projects");
    const list = await resp.json();
    const sel = document.getElementById("project-select");
    if (!sel) return;
    sel.innerHTML = '<option value="">（未选择，将新建项目）</option>' +
      list.map(p => `<option value="${p.id}">${p.name}</option>`).join("");
    if (currentProject && list.find(p => p.id === currentProject.id)) {
      sel.value = currentProject.id;
    }
  } catch (e) {}
}

async function onProjectSelect(id) {
  if (!id) {
    currentProject = null;
    renderWizard();
    return;
  }
  try {
    const resp = await fetch("/api/v1/projects");
    const list = await resp.json();
    currentProject = list.find(p => p.id === id) || null;
    renderWizard();
  } catch (e) {}
}

function newProject() {
  currentProject = null;
  const sel = document.getElementById("project-select");
  if (sel) sel.value = "";
  wizardStep = 0;
  renderWizard();
}

function nextStep() { if (wizardStep < WIZARD_STEPS.length - 1) { wizardStep++; renderWizard(); } }
function prevStep() { if (wizardStep > 0) { wizardStep--; renderWizard(); } }

function onProgramChange(p) {
  wizardData.program = p;
  // 切换程序时重置 workload/constraints 默认值
  if (p === "transactions-agg") {
    wizardData.workload = { rows: 3000000 };
    wizardData.constraints = { peak_rss_kb: { operator: "LTE", value: 204800 } };
  } else {
    wizardData.workload = { requests: 20000 };
    wizardData.constraints = { throughput: { operator: "GTE", value: 50000 }, p99_ms: { operator: "LTE", value: 10 } };
  }
  renderWizard();
}

function toggleObjective(name, on) {
  const i = wizardData.objectives.indexOf(name);
  if (on && i < 0) wizardData.objectives.push(name);
  if (!on && i >= 0) wizardData.objectives.splice(i, 1);
}

async function runJourney() {
  wizardRunning = true;
  renderWizardNav();
  lastLogCount = 0;
  const d = wizardData;
  const meta = PROGRAM_META[d.program];
  try {
    // 1) 选已有项目 或 新建项目 → 程序 → 测试集 → 契约 → 目标 → 任务 → 运行
    let orgId, prjId;
    if (currentProject) {
      orgId = currentProject.organization_id;
      prjId = currentProject.id;
    } else {
      const org = await post("/api/v1/organizations", { name: "默认组织" });
      const prj = await post("/api/v1/projects", { organization_id: org.id, name: d.projectName });
      orgId = org.id;
      prjId = prj.id;
    }
    const prg = await post("/api/v1/programs", {
      organization_id: orgId, project_id: prjId, name: d.program,
      program_type: meta.type, source_type: meta.source,
    });
    const workloadKey = d.program === "transactions-agg" ? "rows" : "requests";
    await post("/api/v1/workloads", {
      program_id: prg.id, name: "workload", workload_type: "synthetic",
      workload_config: d.workload, dataset_hash: "sha256:manual-" + Date.now(),
      reproducible: true,
    });
    await post("/api/v1/contracts", {
      program_id: prg.id, name: "contract", contract_version: "1.0",
      contract_schema: { checks: [d.program === "transactions-agg"
        ? { type: "CHECKSUM_EQUAL" } : { type: "ERROR_RATE_ZERO" }] },
    });
    await post("/api/v1/goals", {
      program_id: prg.id, goal_name: "优化目标",
      objective_schema: { minimize: d.objectives },
      constraint_schema: d.constraints,
      search_budget: { max_experiments: 20 },
    });
    const task = await post("/api/v1/tasks", { program_id: prg.id, task_name: d.projectName + " 调优" });
    await post("/api/v1/tasks/" + task.id + "/run", {});
    loadProjects();
    pollResult(task.id);
  } catch (e) {
    alert("启动失败：" + e.message);
    wizardRunning = false;
    renderWizardNav();
  }
}

async function pollResult(taskId) {
  for (let i = 0; i < 300; i++) {
    await new Promise(r => setTimeout(r, 1000));
    const resp = await fetch("/api/v1/tasks/" + taskId + "/result");
    if (resp.ok) {
      const result = await resp.json();
      render(result);
      wizardRunning = false;
      renderWizardNav();
      return;
    }
  }
  alert("任务运行超时");
  wizardRunning = false;
  renderWizardNav();
}

renderWizard();
loadProjects();
