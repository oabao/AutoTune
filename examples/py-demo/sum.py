#!/usr/bin/env python3
"""py-demo：RSI 平台的 Python 示例程序（可 profile、可 benchmark、可优化的热点负载）。

用于验证「多语言源码优化」：与 go-demo 对应的 Python 版本。
- 可调参数：workers（分块求和，影响循环结构与内存分配）。
- 核心热点：parallel_sum 的 O(size) 循环，可用等差数列闭式解优化为 O(1)。
- 输出结构化 JSON（对齐 go-demo 的 Result 结构），供 Adapter 解析。
"""
import argparse
import hashlib
import json
import resource
import time


def parallel_sum(size, workers):
    """对 [0, size) 分块求和（O(size) 热点，可用闭式解 size*(size-1)//2 优化）。"""
    chunk = max(1, size // workers)
    total = 0
    for start in range(0, size, chunk):
        end = min(start + chunk, size)
        for i in range(start, end):
            total += i
    return total


def run(size, workers):
    """执行一次负载，返回 (result, elapsed_s, cpu_s, mem_bytes)。"""
    t0 = time.time()
    result = parallel_sum(size, workers)
    elapsed = time.time() - t0
    ru = resource.getrusage(resource.RUSAGE_SELF)
    cpu_s = ru.ru_utime + ru.ru_stime
    mem = ru.ru_maxrss  # 峰值 RSS（macOS 上已是 bytes）
    return result, elapsed, cpu_s, mem


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--mode", default="once", help="once / bench")
    p.add_argument("--workers", type=int, default=4)
    p.add_argument("--size", type=int, default=1000000)
    args = p.parse_args()

    expected = args.size * (args.size - 1) // 2

    if args.mode == "bench":
        # benchmark：跑多轮，取吞吐与平均延迟。
        rounds = 5
        start = time.time()
        last = None
        for _ in range(rounds):
            last = run(args.size, args.workers)
        total_elapsed = time.time() - start
        _, _, cpu_s, mem = last
        emit({
            "status": "ok",
            "throughput": rounds / total_elapsed,
            "latency_ms": total_elapsed / rounds * 1000,
            "cpu_seconds": cpu_s,
            "memory_bytes": mem,
            "checksum": hashlib.sha256(str(last[0]).encode()).hexdigest()[:16],
            "correctness": last[0] == expected,
            "workers": args.workers,
            "size": args.size,
        })
    else:
        result, elapsed, cpu_s, mem = run(args.size, args.workers)
        emit({
            "status": "ok",
            "throughput": 1.0 / elapsed if elapsed > 0 else 0,
            "latency_ms": elapsed * 1000,
            "cpu_seconds": cpu_s,
            "memory_bytes": mem,
            "checksum": hashlib.sha256(str(result).encode()).hexdigest()[:16],
            "correctness": result == expected,
            "workers": args.workers,
            "size": args.size,
        })


def emit(obj):
    print(json.dumps(obj))


if __name__ == "__main__":
    main()
