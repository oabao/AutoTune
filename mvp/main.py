"""RSI MVP 入口。

两种模式：
  1) CLI 模式（默认）：运行一次完整调优，输出终端结果 + 生成 HTML 报告。
     python3 main.py --max-experiments 30 --repetitions 3
  2) Web 工作台模式：启动 Web 服务，优化在后台实时运行，浏览器实时查看。
     python3 main.py --serve --port 8000
"""
import argparse
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

from rsi.engine import OptimizationEngine  # noqa: E402
from rsi.report import generate_report  # noqa: E402


def main():
    ap = argparse.ArgumentParser(description="RSI 参数自动调优 MVP")
    ap.add_argument("--max-experiments", type=int, default=30,
                    help="最大实验次数（候选数）")
    ap.add_argument("--repetitions", type=int, default=3,
                    help="每个候选的重复实验轮数")
    ap.add_argument("--report", type=str,
                    default=os.path.join("report", "optimization_report.html"),
                    help="HTML 报告输出路径（仅 CLI 模式）")
    ap.add_argument("--serve", action="store_true",
                    help="启动 Web 工作台模式")
    ap.add_argument("--port", type=int, default=8000,
                    help="Web 服务端口")
    ap.add_argument("--program", type=str, default=None,
                    help="目标程序（默认第一个；可用：transactions-agg / http-service）")
    args = ap.parse_args()

    from rsi.adapter import get_adapter, list_adapters
    programs = list_adapters()
    program = args.program or programs[0]

    if args.serve:
        from web.server import serve
        from rsi.repository import JsonFileRepository
        from rsi.service import ControlPlaneService
        from rsi.task_engine import TaskEngine
        from rsi.api import ApiHandler
        from rsi.adapter import ADAPTERS

        os.makedirs("data", exist_ok=True)
        repo = JsonFileRepository(os.path.join("data", "repo.json"))
        service = ControlPlaneService(repo)
        task_engine = TaskEngine(repo, ADAPTERS)
        api = ApiHandler(service, task_engine)

        def factory(p):
            return OptimizationEngine(adapter=get_adapter(p),
                                      max_experiments=args.max_experiments,
                                      repetitions=args.repetitions)
        serve(factory, programs, program, api=api, port=args.port)
        return

    engine = OptimizationEngine(adapter=get_adapter(program),
                                max_experiments=args.max_experiments,
                                repetitions=args.repetitions)

    print("=" * 60)
    print("RSI 通用程序自动调优 · MVP 运行")
    print(f"目标程序: {program}")
    print(f"预算: {args.max_experiments} 候选 × {args.repetitions} 轮重复")
    print("=" * 60)

    result = engine.run()

    # 终端输出摘要
    base = result["baseline"]
    print("\n--- 基线 (Baseline) ---")
    print(f"  耗时 {base['elapsed_ms']} ms | 峰值内存 {base['peak_rss_kb']/1024:.0f} MB "
          f"| 吞吐 {base['throughput']:,.0f} rows/s | 校验和 {base['checksum']}")

    print(f"\n--- 搜索结果 ---")
    s = result["summary"]
    print(f"  候选 {s['total_candidates']} | Pareto 前沿 {s['accepted']} "
          f"| 被支配 {s['dominated']} | 违反约束 {s['infeasible']} "
          f"| 正确性失败 {s['invalid']}")

    best = result["best"]
    if best:
        print(f"\n--- 最优 Pareto 候选: {best['id']} ---")
        print(f"  参数: {best['config']}")
        print(f"  耗时 {best['metrics']['elapsed_ms']} ms "
              f"(改善 {best['improvement']['elapsed_ms']*100:+.1f}%) | "
              f"峰值内存 {best['metrics']['peak_rss_kb']/1024:.0f} MB "
              f"(改善 {best['improvement']['peak_rss_kb']*100:+.1f}%)")
        print("  [改善率：正=指标下降(改善)，负=指标上升(恶化)]")
    else:
        print("\n  未找到有效优化候选")

    # 生成报告
    out = generate_report(result, args.report)
    print(f"\n优化报告已生成: {os.path.abspath(out)}")

    # 导出交付物（参数差异 + Delivery Manifest）
    delivery = result.get("delivery")
    if delivery:
        import json as _json
        delivery_path = os.path.join("report", "delivery_manifest.json")
        with open(delivery_path, "w", encoding="utf-8") as f:
            _json.dump(delivery, f, ensure_ascii=False, indent=2)
        print(f"\n--- 参数差异（交付物）---")
        for d in delivery["parameter_diff"]:
            mark = "  [改]" if d["changed"] else ""
            print(f"  {d['param']}: {d['baseline']} -> {d['optimized']}{mark}")
        print(f"\n交付物已导出: {os.path.abspath(delivery_path)}")
    print("=" * 60)


if __name__ == "__main__":
    main()
