/* RSI Platform Demo 工作台前端逻辑。 */
(function () {
  "use strict";

  var STAGES = [
    "CREATED", "DISCOVERING", "BASELINING", "ANALYZING", "PLANNING",
    "OPTIMIZING", "EXPERIMENTING", "EVALUATING", "ITERATING", "COMPLETED"
  ];

  var POLL_INTERVAL = 500;
  var paretoChart = null;
  var trendChart = null;
  var hasECharts = typeof echarts !== "undefined";

  var state = null;

  function el(id) {
    return document.getElementById(id);
  }

  function esc(s) {
    return String(s == null ? "" : s)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function fmtNum(v, digits) {
    if (v == null || isNaN(v)) return "-";
    return Number(v).toFixed(digits == null ? 2 : digits);
  }

  function fmtPct(v) {
    if (v == null || isNaN(v)) return "-";
    var p = Number(v) * 100;
    return (p >= 0 ? "+" : "") + p.toFixed(1) + "%";
  }

  function fmtConfig(cfg) {
    if (!cfg) return "-";
    return Object.keys(cfg).map(function (k) {
      return k + "=" + cfg[k];
    }).join(", ");
  }

  /* ---------------- 状态轮询 ---------------- */
  function fetchState() {
    fetch("/api/state", { cache: "no-store" })
      .then(function (r) { return r.json(); })
      .then(function (data) {
        if (data && data.ok) {
          state = data.state;
          render(state);
        }
      })
      .catch(function () {
        /* 服务未就绪时忽略，继续轮询 */
      });
  }

  /* ---------------- 渲染入口 ---------------- */
  function render(s) {
    renderStatus(s);
    renderProgress(s);
    renderLeft(s);
    renderCharts(s);
    renderTable(s);
    renderLog(s);
    renderResult(s);
    renderButtons(s);
  }

  function renderStatus(s) {
    var badge = el("status-badge");
    badge.textContent = s.status || "IDLE";
    badge.className = "badge";
    if (s.status === "COMPLETED") badge.classList.add("completed");
    else if (s.status === "ERROR") badge.classList.add("error");
    else if (s.status !== "IDLE") badge.classList.add("running");
    var label = el("program-label");
    label.textContent = s.task ? s.task.name : (s.program || "-");
  }

  function renderButtons(s) {
    var btns = document.querySelectorAll(".prog-btn");
    for (var i = 0; i < btns.length; i++) {
      if (btns[i].getAttribute("data-program") === s.program) {
        btns[i].classList.add("active");
      } else {
        btns[i].classList.remove("active");
      }
    }
  }

  function renderProgress(s) {
    var idx = STAGES.indexOf(s.status);
    var steps = el("progress-steps");
    var html = "";
    for (var i = 0; i < STAGES.length; i++) {
      var cls = "progress-step";
      if (idx >= 0 && i < idx) cls += " done";
      else if (i === idx) cls += " current";
      html += '<span class="' + cls + '">' + STAGES[i] + "</span>";
    }
    steps.innerHTML = html;
    var fill = el("progress-fill");
    if (idx >= 0) {
      fill.style.width = (idx / (STAGES.length - 1) * 100) + "%";
    } else if (s.status === "ERROR") {
      fill.style.width = "100%";
      fill.style.background = "#dc2626";
    } else {
      fill.style.width = "0%";
    }
  }

  function renderLeft(s) {
    el("objectives-list").innerHTML = (s.objectives || []).map(function (o) {
      return '<div class="kv-row"><span class="k">' + esc(o.label) + "</span>" +
        '<span class="v">minimize</span></div>';
    }).join("") || '<div class="empty-hint">-</div>';

    el("constraints-list").innerHTML = (s.constraints || []).map(function (c) {
      return '<div class="kv-row"><span class="k">' + esc(c.label) + "</span>" +
        '<span class="v">' + esc(c.op + " " + c.value) + "</span></div>";
    }).join("") || '<div class="empty-hint">无硬约束</div>';

    var budget = s.budget || {};
    el("budget-list").innerHTML =
      '<div class="kv-row"><span class="k">最大实验数</span><span class="v">' + esc(budget.max_experiments) + "</span></div>" +
      '<div class="kv-row"><span class="k">每候选重复轮数</span><span class="v">' + esc(budget.repetitions) + "</span></div>";

    el("searchspace-list").innerHTML = (s.parameters || []).map(function (p) {
      var range = "-";
      if (p.type === "integer" || p.type === "float") {
        range = "[" + p.min + ", " + p.max + "]";
      } else if (p.type === "enum") {
        range = (p.choices || []).join(" / ");
      } else if (p.type === "boolean") {
        range = "true / false";
      }
      return '<div class="param-item">' +
        '<div><span class="p-name">' + esc(p.name) + '</span>' +
        '<span class="p-type">' + esc(p.type) + "</span></div>" +
        '<div class="p-desc">' + esc(p.description) + "</div>" +
        '<div class="p-range">范围 ' + esc(range) + " · 默认 " + esc(p.default) +
        " · 风险 " + esc(p.risk) + "</div></div>";
    }).join("") || '<div class="empty-hint">-</div>';
  }

  /* ---------------- 图表 ---------------- */
  function ensureCharts() {
    if (!hasECharts) {
      var hint = "ECharts 未加载（需联网从 CDN 引入），图表不可用。";
      el("pareto-hint").textContent = hint;
      el("pareto-chart").innerHTML = "";
      el("trend-chart").innerHTML = "";
      return false;
    }
    if (!paretoChart) {
      paretoChart = echarts.init(el("pareto-chart"));
      trendChart = echarts.init(el("trend-chart"));
    }
    return true;
  }

  function buildExpMap(s) {
    var m = {};
    (s.experiments || []).forEach(function (e) {
      m[e.candidate_id] = e;
    });
    return m;
  }

  function buildEvalMap(s) {
    var m = {};
    (s.evaluations || []).forEach(function (ev) {
      m[ev.candidate_id] = ev;
    });
    return m;
  }

  function renderCharts(s) {
    if (!ensureCharts()) return;
    renderPareto(s);
    renderTrend(s);
  }

  function renderPareto(s) {
    var expMap = buildExpMap(s);
    var evalMap = buildEvalMap(s);
    var front = s.pareto_front || [];

    var objNames = (s.objectives || []).map(function (o) { return o.name; });
    var xName = objNames[0] || "cpu_time_ms";
    var yName = objNames[1] || "peak_rss_kb";

    var baseline = s.baseline ? s.baseline.metrics : null;

    var candidatePoints = [];
    var invalidPoints = [];

    (s.candidates || []).forEach(function (c) {
      var exp = expMap[c.id];
      if (!exp || !exp.metrics) return;
      var ev = evalMap[c.id];
      var m = exp.metrics;
      var point = {
        name: c.id,
        value: [m[xName], m[yName]],
        config: c.config,
        decision: ev ? ev.decision : "-"
      };
      if (ev && (ev.decision === "INVALID" || ev.decision === "INFEASIBLE")) {
        invalidPoints.push(point);
      } else {
        candidatePoints.push(point);
      }
    });

    var baselinePoint = null;
    if (baseline) {
      baselinePoint = {
        name: "baseline(默认)",
        value: [baseline[xName], baseline[yName]],
        config: s.baseline ? s.baseline.config : null
      };
    }

    var frontPoints = [];
    front.forEach(function (f) {
      if (f.candidate_id === "baseline") return;
      frontPoints.push({
        name: f.label,
        value: [f.metrics[xName], f.metrics[yName]],
        config: f.config
      });
    });

    var series = [];
    if (baselinePoint) {
      series.push({
        name: "Baseline",
        type: "scatter",
        data: [baselinePoint],
        itemStyle: { color: "#dc2626", borderColor: "#7f1d1d", borderWidth: 2 },
        symbolSize: 18,
        z: 4
      });
    }
    if (frontPoints.length) {
      series.push({
        name: "Pareto 前沿",
        type: "line",
        step: "end",
        data: frontPoints,
        lineStyle: { color: "#16a34a", width: 2 },
        itemStyle: { color: "#16a34a", borderColor: "#14532d", borderWidth: 1 },
        symbol: "circle",
        symbolSize: 12,
        z: 3,
        emphasis: { focus: "series" }
      });
    }

    if (candidatePoints.length) {
      series.push({
        name: "普通候选",
        type: "scatter",
        data: candidatePoints,
        itemStyle: { color: "#3b82f6", opacity: 0.75 },
        symbolSize: 9,
        z: 2
      });
    }
    if (invalidPoints.length) {
      series.push({
        name: "被淘汰(正确性/约束)",
        type: "scatter",
        data: invalidPoints,
        itemStyle: { color: "#9ca3af", opacity: 0.6 },
        symbolSize: 9,
        z: 1
      });
    }

    paretoChart.setOption({
      tooltip: {
        trigger: "item",
        formatter: function (params) {
          var d = params.data;
          var cfg = d && d.config ? fmtConfig(d.config) : "-";
          return "<b>" + esc(d.name) + "</b><br/>" +
            esc(xName) + ": " + fmtNum(d.value[0], 1) + "<br/>" +
            esc(yName) + ": " + fmtNum(d.value[1], 0) + "<br/>" +
            "配置: " + esc(cfg);
        }
      },
      legend: {
        top: 0,
        data: ["Baseline", "Pareto 前沿", "普通候选", "被淘汰(正确性/约束)"]
      },
      grid: { left: 70, right: 30, top: 40, bottom: 50 },
      xAxis: {
        type: "value",
        name: xName,
        nameLocation: "middle",
        nameGap: 28,
        scale: true
      },
      yAxis: {
        type: "value",
        name: yName,
        scale: true
      },
      series: series
    }, true);
  }

  function renderTrend(s) {
    var exps = s.experiments || [];
    var objNames = (s.objectives || []).map(function (o) { return o.name; });
    var xName = objNames[0] || "cpu_time_ms";
    var yName = objNames[1] || "peak_rss_kb";

    var cpuData = [];
    var rssData = [];
    var labels = [];
    exps.forEach(function (e, i) {
      var m = e.metrics || {};
      labels.push(e.candidate_id === "baseline" ? "baseline" : e.candidate_id);
      cpuData.push({ value: m[xName], name: labels[i] });
      rssData.push({ value: m[yName], name: labels[i] });
    });

    trendChart.setOption({
      tooltip: {
        trigger: "axis",
        formatter: function (params) {
          var idx = params[0].dataIndex;
          var rows = params.map(function (p) {
            return p.marker + esc(p.seriesName) + ": " + fmtNum(p.value, 1);
          });
          return "<b>实验 #" + (idx + 1) + " (" + esc(labels[idx]) + ")</b><br/>" + rows.join("<br/>");
        }
      },
      legend: { top: 0, data: [xName, yName] },
      grid: { left: 70, right: 70, top: 40, bottom: 50 },
      xAxis: {
        type: "category",
        data: exps.map(function (_, i) { return i + 1; }),
        name: "实验序号"
      },
      yAxis: [
        { type: "value", name: xName, scale: true },
        { type: "value", name: yName, scale: true }
      ],
      series: [
        {
          name: xName,
          type: "line",
          data: cpuData,
          smooth: false,
          symbol: "circle",
          symbolSize: 6,
          lineStyle: { color: "#2563eb" },
          itemStyle: { color: "#2563eb" }
        },
        {
          name: yName,
          type: "line",
          yAxisIndex: 1,
          data: rssData,
          smooth: false,
          symbol: "circle",
          symbolSize: 6,
          lineStyle: { color: "#d97706" },
          itemStyle: { color: "#d97706" }
        }
      ]
    }, true);
  }

  /* ---------------- 候选表 ---------------- */
  function renderTable(s) {
    var evalMap = buildEvalMap(s);
    var expMap = buildExpMap(s);
    var objNames = (s.objectives || []).map(function (o) { return o.name; });
    var xName = objNames[0] || "cpu_time_ms";
    var yName = objNames[1] || "peak_rss_kb";

    var rows = "";

    if (s.baseline) {
      var bm = s.baseline.metrics || {};
      rows += '<tr class="front"><td>baseline</td><td>' + esc(fmtConfig(s.baseline.config)) +
        "</td><td><span class='tag ok'>通过</span></td>" +
        "<td><span class='tag pass'>通过</span></td>" +
        "<td>" + fmtNum(bm[xName], 1) + "</td><td>" + fmtNum(bm[yName], 0) +
        "</td><td>-</td><td><span class='tag ok'>基线</span></td></tr>";
    }

    (s.candidates || []).forEach(function (c) {
      var exp = expMap[c.id];
      var ev = evalMap[c.id];
      var m = exp ? exp.metrics : null;
      var cls = "";
      if (ev && ev.decision === "INVALID") cls = "invalid";
      else if (ev && ev.decision === "INFEASIBLE") cls = "infeasible";
      else if (ev && ev.pareto_status === "ON_FRONT") cls = "front";

      var correctness = "<span class='tag gray'>-</span>";
      var constraint = "<span class='tag gray'>-</span>";
      var improve = "-";
      var decision = "<span class='tag gray'>实验进行中</span>";

      if (ev) {
        correctness = ev.correctness_ok
          ? "<span class='tag ok'>通过</span>"
          : "<span class='tag fail'>失败</span>";
        constraint = ev.constraint_ok
          ? "<span class='tag pass'>通过</span>"
          : "<span class='tag fail'>失败</span>";
        if (ev.decision === "INVALID" || ev.decision === "INFEASIBLE") {
          improve = "-";
        } else if (ev.performance) {
          improve = fmtPct(ev.performance._avg_improvement);
        }
        decision = "<span class='tag " + decisionTagClass(ev) + "'>" + esc(ev.decision) +
          (ev.pareto_status === "ON_FRONT" ? " · 前沿" : "") + "</span>";
      }

      rows += '<tr class="' + cls + '"><td>' + esc(c.id) + "</td><td>" + esc(fmtConfig(c.config)) +
        "</td><td>" + correctness + "</td><td>" + constraint + "</td>" +
        "<td>" + (m ? fmtNum(m[xName], 1) : "-") + "</td>" +
        "<td>" + (m ? fmtNum(m[yName], 0) : "-") + "</td>" +
        "<td>" + improve + "</td><td>" + decision + "</td></tr>";
    });

    el("candidate-tbody").innerHTML = rows ||
      '<tr><td colspan="8" class="empty-hint">暂无候选</td></tr>';
  }

  function decisionTagClass(ev) {
    if (ev.decision === "ACCEPTED") return "ok";
    if (ev.decision === "DOMINATED") return "gray";
    if (ev.decision === "INVALID") return "fail";
    if (ev.decision === "INFEASIBLE") return "warn";
    return "gray";
  }

  /* ---------------- 活动日志 ---------------- */
  function renderLog(s) {
    var stream = el("log-stream");
    var logs = s.activity_log || [];
    var html = logs.map(function (l) {
      return '<div class="log-entry"><span class="log-time">' + esc(l.time) + "</span>" +
        '<span class="log-agent">' + esc(l.agent) + "</span>" +
        "<span>" + esc(l.message) + "</span></div>";
    }).join("");
    if (!html) html = '<div class="empty-hint">等待任务启动...</div>';
    stream.innerHTML = html;
    stream.scrollTop = stream.scrollHeight;
  }

  /* ---------------- 结果对比 ---------------- */
  function renderResult(s) {
    var box = el("result-content");
    if (!s.summary) {
      if (s.status === "ERROR") {
        box.innerHTML = '<div class="conclusion empty">任务出错：' + esc(s.error || "-") + "</div>";
      } else {
        box.innerHTML = '<div class="empty-hint">优化运行中，完成后显示前后对比...</div>';
      }
      return;
    }
    var sum = s.summary;
    var html = "";
    if (sum.comparison && sum.comparison.length) {
      html += '<table class="compare-table"><thead><tr>' +
        "<th>指标</th><th>基线</th><th>最优候选</th><th>改善率</th></tr></thead><tbody>";
      sum.comparison.forEach(function (c) {
        var cls = c.improvement > 0 ? "ok" : (c.improvement < 0 ? "fail" : "gray");
        html += "<tr><td>" + esc(c.metric) + "</td><td>" + fmtNum(c.baseline, 2) +
          "</td><td>" + fmtNum(c.candidate, 2) + "</td><td><span class='tag " + cls + "'>" +
          fmtPct(c.improvement) + "</span></td></tr>";
      });
      html += "</tbody></table>";
    }
    html += '<div class="conclusion">' + esc(sum.conclusion) + "</div>";
    if (sum.best_candidate_id) {
      html += '<div class="empty-hint" style="margin-top:8px;">最优候选 ' + esc(sum.best_candidate_id) +
        " · 配置 " + esc(fmtConfig(sum.best_config)) + " · Pareto 前沿共 " +
        esc(sum.front_size) + " 个非支配点</div>";
    }
    box.innerHTML = html;
  }

  /* ---------------- 事件 ---------------- */
  function runProgram(name) {
    fetch("/api/run", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ program: name })
    }).then(function (r) { return r.json(); })
      .then(function (data) {
        if (data && data.ok) {
          fetchState();
        }
      })
      .catch(function () {});
  }

  function bindEvents() {
    var btns = document.querySelectorAll(".prog-btn");
    for (var i = 0; i < btns.length; i++) {
      (function (btn) {
        btn.addEventListener("click", function () {
          runProgram(btn.getAttribute("data-program"));
        });
      })(btns[i]);
    }
    window.addEventListener("resize", function () {
      if (paretoChart) paretoChart.resize();
      if (trendChart) trendChart.resize();
    });
  }

  function init() {
    bindEvents();
    fetchState();
    setInterval(fetchState, POLL_INTERVAL);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
