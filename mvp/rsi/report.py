"""优化报告生成器：把引擎结果渲染成自包含 HTML（ECharts CDN）。"""
import html
import json


def _escape(s) -> str:
    return html.escape(str(s))


def generate_report(result: dict, output_path: str):
    baseline = result["baseline"]
    candidates = result["candidates"]
    pareto = result["pareto_front"]
    best = result["best"]

    # 组装 Pareto 散点数据
    scatter = []
    baseline_point = {
        "name": "Baseline",
        "value": [baseline["elapsed_ms"], baseline["peak_rss_kb"]],
        "itemStyle": {"color": "#e64545"},
    }
    scatter.append(baseline_point)
    pareto_ids = {p["id"] for p in pareto}
    for c in candidates:
        m = c["metrics"]
        if c["decision"] == "INVALID":
            color = "#999999"
            label = "正确性失败"
        elif c["decision"] == "INFEASIBLE":
            color = "#8e44ad"
            label = "违反约束"
        elif c["id"] in pareto_ids:
            color = "#f0a020"
            label = "Pareto 前沿"
        else:
            color = "#4a7df0"
            label = "被支配"
        scatter.append({
            "name": c["id"],
            "value": [m["elapsed_ms"], m["peak_rss_kb"]],
            "itemStyle": {"color": color},
            "label": label,
        })

    # 候选表格行
    rows = []
    for c in candidates:
        m = c["metrics"]
        imp = c["improvement"]
        rows.append({
            "id": c["id"],
            "config": _fmt_cfg(c["config"]),
            "correct": "通过" if c["correctness_ok"] else "失败",
            "decision": _decision_label(c["decision"]),
            "elapsed": m["elapsed_ms"],
            "rss_mb": round(m["peak_rss_kb"] / 1024, 1),
            "imp_elapsed": _pct(imp.get("elapsed_ms")),
            "imp_rss": _pct(imp.get("peak_rss_kb")),
        })

    data = {
        "baseline": baseline,
        "baseline_config": result["baseline_config"],
        "objectives": result["objectives"],
        "constraints": result.get("constraints", []),
        "parameters": result["parameters"],
        "budget": result["budget"],
        "summary": result["summary"],
        "best": best,
        "pareto": pareto,
        "scatter": scatter,
        "rows": rows,
        "log": result["log"],
    }

    html_doc = _render(data)
    with open(output_path, "w", encoding="utf-8") as f:
        f.write(html_doc)
    return output_path


def _fmt_cfg(cfg) -> str:
    return ", ".join(f"{k}={v}" for k, v in sorted(cfg.items()))


def _pct(ratio) -> str:
    if ratio is None:
        return "-"
    return f"{ratio * 100:+.1f}%"


def _decision_label(d) -> str:
    return {"ACCEPTED": "Pareto 前沿",
            "DOMINATED": "被支配",
            "INVALID": "正确性失败",
            "INFEASIBLE": "违反约束"}.get(d, d)


def _render(d: dict) -> str:
    baseline = d["baseline"]
    best = d["best"]
    summary = d["summary"]
    data_json = json.dumps(d, ensure_ascii=False)

    constraints_html = ""
    if d.get("constraints"):
        labels = "、".join(c.get("label", f"{c['metric']} {c['operator']} {c['value']}")
                           for c in d["constraints"])
        constraints_html = f'<div class="sub" style="color:#c0392b;font-weight:600">硬约束：{labels}</div>'

    best_html = ""
    if best:
        best_html = f"""
        <div class="best-card">
          <div class="best-title">最优 Pareto 候选：{best['id']}</div>
          <div class="best-cfg">参数：{_fmt_cfg(best['config'])}</div>
          <div class="best-imp">耗时 <b>{_pct(best['improvement'].get('elapsed_ms'))}</b> · 峰值内存 <b>{_pct(best['improvement'].get('peak_rss_kb'))}</b></div>
        </div>"""

    return f"""<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>RSI 优化报告 · transactions-agg</title>
<script src="https://cdn.jsdelivr.net/npm/echarts@5/dist/echarts.min.js"></script>
<style>
  :root {{ --bg:#f7f8fa; --card:#ffffff; --ink:#1f2430; --muted:#6b7280; --line:#e5e7eb; --red:#e64545; --amber:#f0a020; --blue:#4a7df0; }}
  * {{ box-sizing:border-box; }}
  body {{ margin:0; font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif; background:var(--bg); color:var(--ink); line-height:1.6; }}
  .wrap {{ max-width:1080px; margin:0 auto; padding:24px; }}
  h1 {{ font-size:22px; margin:0 0 4px; }}
  .sub {{ color:var(--muted); font-size:13px; margin-bottom:20px; }}
  .card {{ background:var(--card); border:1px solid var(--line); border-radius:10px; padding:18px; margin-bottom:18px; }}
  .card h2 {{ font-size:15px; margin:0 0 12px; }}
  .grid {{ display:grid; grid-template-columns:repeat(2,1fr); gap:18px; }}
  .grid3 {{ display:grid; grid-template-columns:repeat(3,1fr); gap:14px; }}
  .metric {{ background:#fafbfc; border:1px solid var(--line); border-radius:8px; padding:12px; text-align:center; }}
  .metric .v {{ font-size:22px; font-weight:600; }}
  .metric .k {{ font-size:12px; color:var(--muted); }}
  .pos {{ color:#0a9c6a; font-weight:600; }}
  .neg {{ color:var(--red); font-weight:600; }}
  table {{ width:100%; border-collapse:collapse; font-size:13px; }}
  th,td {{ padding:8px 10px; border-bottom:1px solid var(--line); text-align:left; }}
  th {{ background:#fafbfc; color:var(--muted); font-weight:600; }}
  .tag {{ display:inline-block; padding:2px 8px; border-radius:999px; font-size:12px; }}
  .tag.acc {{ background:#e8f7ef; color:#0a9c6a; }}
  .tag.dom {{ background:#eef1f6; color:#6b7280; }}
  .tag.inv {{ background:#fdeaea; color:#c0392b; }}
  #pareto {{ width:100%; height:420px; }}
  #log {{ max-height:260px; overflow:auto; font-size:12px; }}
  #log div {{ padding:3px 0; border-bottom:1px dashed var(--line); color:#4b5563; }}
  .best-card {{ background:#fff8ec; border:1px solid #f3d9a4; border-radius:8px; padding:14px; margin-bottom:14px; }}
  .best-title {{ font-weight:600; font-size:15px; }}
  .best-cfg {{ color:var(--muted); font-size:13px; margin:4px 0; }}
  .best-imp {{ font-size:14px; }}
  .warn {{ color:var(--muted); font-size:12px; margin-top:6px; }}
</style>
</head>
<body>
<div class="wrap">
  <h1>RSI 通用程序自动调优 · 优化报告</h1>
  <div class="sub">目标程序：transactions-agg（Go · CSV 分组聚合）　|　测试集：300 万行交易数据　|　优化目标：minimize 耗时 &amp; 峰值内存</div>
  {constraints_html}

  {best_html}

  <div class="card">
    <h2>优化概览</h2>
    <div class="grid3">
      <div class="metric"><div class="v">{summary['total_candidates']}</div><div class="k">候选总数</div></div>
      <div class="metric"><div class="v">{summary['accepted']}</div><div class="k">Pareto 前沿</div></div>
      <div class="metric"><div class="v">{summary['infeasible']}</div><div class="k">违反硬约束</div></div>
      <div class="metric"><div class="v">{summary['invalid']}</div><div class="k">正确性失败</div></div>
    </div>
  </div>

  <div class="card">
    <h2>基线 vs 最优候选</h2>
    <table>
      <tr><th>指标</th><th>Baseline（默认参数）</th><th>{('最优 ' + best['id']) if best else '最优候选'}</th><th>改善</th></tr>
      <tr><td>耗时 (ms)</td><td>{baseline['elapsed_ms']}</td><td>{best['metrics']['elapsed_ms'] if best else '-'}</td><td class="pos">{_pct(best['improvement'].get('elapsed_ms')) if best else '-'}</td></tr>
      <tr><td>峰值内存 (MB)</td><td>{round(baseline['peak_rss_kb']/1024,1)}</td><td>{round(best['metrics']['peak_rss_kb']/1024,1) if best else '-'}</td><td class="pos">{_pct(best['improvement'].get('peak_rss_kb')) if best else '-'}</td></tr>
      <tr><td>吞吐 (rows/s)</td><td>{round(baseline['throughput'])}</td><td>{round(best['metrics']['throughput']) if best else '-'}</td><td>-</td></tr>
      <tr><td>CPU 时间 (s)</td><td>{baseline['cpu_time']}</td><td>{best['metrics']['cpu_time'] if best else '-'}</td><td>-</td></tr>
    </table>
  </div>

  <div class="card">
    <h2>Pareto 前沿（耗时 vs 峰值内存）</h2>
    <div id="pareto"></div>
    <div class="warn">红色 = 基线，黄色 = Pareto 前沿，蓝色 = 被支配，紫色 = 违反约束，灰色 = 正确性失败。左下角为更优方向。</div>
  </div>

  <div class="card">
    <h2>候选列表</h2>
    <table id="cand-table">
      <tr><th>ID</th><th>参数</th><th>正确性</th><th>判定</th><th>耗时(ms)</th><th>内存(MB)</th><th>耗时改善</th><th>内存改善</th></tr>
    </table>
  </div>

  <div class="card">
    <h2>Agent 活动日志</h2>
    <div id="log"></div>
  </div>
</div>
<script>
  const D = {data_json};
  // Pareto 图
  const chart = echarts.init(document.getElementById('pareto'));
  chart.setOption({{
    grid: {{ left:70, right:30, top:40, bottom:50 }},
    xAxis: {{ type:'value', name:'耗时 (ms)', nameLocation:'middle', nameGap:30 }},
    yAxis: {{ type:'value', name:'峰值内存 (KB)', nameLocation:'middle', nameGap:50 }},
    tooltip: {{ formatter: p => p.data.name + '<br/>耗时: ' + p.data.value[0] + ' ms<br/>内存: ' + p.data.value[1] + ' KB<br/>' + (p.data.label||'') }},
    series: [{{
      type:'scatter', data: D.scatter, symbolSize: 14,
      label: {{ show:false }},
    }}],
  }});

  // 候选表格
  const tb = document.getElementById('cand-table');
  for (const r of D.rows) {{
    const tr = document.createElement('tr');
    const tag = r.decision === 'ACCEPTED' ? 'acc' : (r.decision === 'INVALID' ? 'inv' : 'dom');
    const impEl = r.correct === '失败' ? '-' : (r.imp_elapsed.startsWith('+') ? `<span class="pos">${{r.imp_elapsed}}</span>` : `<span class="neg">${{r.imp_elapsed}}</span>`);
    const impR = r.correct === '失败' ? '-' : (r.imp_rss.startsWith('+') ? `<span class="pos">${{r.imp_rss}}</span>` : `<span class="neg">${{r.imp_rss}}</span>`);
    tr.innerHTML = `<td>${{r.id}}</td><td>${{r.config}}</td><td>${{r.correct}}</td><td><span class="tag ${{tag}}">${{r.decision}}</span></td><td>${{r.elapsed}}</td><td>${{r.rss_mb}}</td><td>${{impEl}}</td><td>${{impR}}</td>`;
    tb.appendChild(tr);
  }}

  // 日志
  const lg = document.getElementById('log');
  for (const l of D.log) {{
    const div = document.createElement('div');
    div.textContent = l.msg;
    lg.appendChild(div);
  }}
</script>
</body>
</html>"""


def _fmt_cfg(cfg) -> str:
    return ", ".join(f"{k}={v}" for k, v in sorted(cfg.items()))
