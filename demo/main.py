#!/usr/bin/env python3
"""RSI Platform Demo 入口：启动优化引擎 + Web 工作台。

用法：python3 demo/main.py [--port 8000] [--program data_processor]
一条命令同时后台跑优化任务 + 启动 Web 服务，浏览器访问 http://127.0.0.1:8000
"""
from __future__ import annotations

import argparse
import os

from rsi.engine import Engine
from web.server import create_server

PROJECT_ROOT = os.path.dirname(os.path.abspath(__file__))


def parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(description="RSI Platform 通用程序自动调优 Demo")
    p.add_argument("--port", type=int, default=8000, help="Web 服务端口")
    p.add_argument("--program", choices=["data_processor", "http_service"], default="data_processor",
                   help="首次启动的目标程序")
    p.add_argument("--max-experiments", type=int, default=20, help="优化预算（候选实验数）")
    p.add_argument("--repetitions", type=int, default=3, help="每候选重复轮数")
    return p.parse_args()


def main() -> None:
    args = parse_args()
    engine = Engine(
        PROJECT_ROOT,
        max_experiments=args.max_experiments,
        repetitions=args.repetitions,
    )
    server = create_server(engine, port=args.port)

    # 后台线程跑优化任务，主线程服务 Web
    engine.start(args.program)

    print("=" * 62)
    print("RSI Platform · 通用程序自动调优 Demo")
    print("工作台地址：http://127.0.0.1:%d" % args.port)
    print("首次目标程序：%s" % args.program)
    print("按 Ctrl+C 停止服务")
    print("=" * 62)

    try:
        server.serve_forever()
    except KeyboardInterrupt:
        print("\n正在停止...")
    finally:
        engine.stop()
        server.server_close()


if __name__ == "__main__":
    main()
