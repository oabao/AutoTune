#!/usr/bin/env python3
"""目标程序：数据处理程序（CPU + 内存敏感）。

被 RSI 平台调优的真实可执行程序。工作负载：
固定随机种子生成确定大数组 -> 线程池分块排序 -> k 路归并 -> 分批分组聚合 -> 校验和。

参数真实影响行为：
- worker_threads：线程池并行度，线程过多会因上下文切换/GIL 争用增加 CPU 时间；
- batch_size：分批聚合的粒度；
- buffer_size：分配的缓冲区大小，直接抬高峰值内存。

正确性契约：由于种子固定且算法确定，最终 checksum 唯一确定。
"""
from __future__ import annotations

import argparse
import heapq
import json
import random
import resource
import sys
import time
from concurrent.futures import ThreadPoolExecutor

ARRAY_SIZE = 600_000
SEED = 42
MOD = 1_000_000_007


def parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(description="数据处理目标程序")
    p.add_argument("--worker_threads", type=int, default=4, help="线程池并行度 (1~8)")
    p.add_argument("--batch_size", type=int, default=1000, help="处理批次粒度 (100~5000)")
    p.add_argument("--buffer_size", type=int, default=8, help="缓冲区大小 MB (1~16)")
    return p.parse_args()


def peak_rss_kb() -> int:
    """平台兼容的峰值内存：macOS 单位是 bytes，Linux 是 KB。"""
    rss = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss
    if sys.platform == "darwin":
        return int(rss // 1024)
    return int(rss)


def main() -> None:
    args = parse_args()
    start = time.time()

    # 1) 固定种子生成确定大数组
    rng = random.Random(SEED)
    arr = [rng.randint(0, 10_000_000) for _ in range(ARRAY_SIZE)]

    # 2) 分配 buffer_size MB 缓冲区并逐页触摸，确保真实占用内存
    buffer = bytearray(args.buffer_size * 1024 * 1024)
    page = 4096
    for i in range(0, len(buffer), page):
        buffer[i] = (i // page) & 0xFF

    # 3) 线程池分块排序（纯 Python/C 的 sort 受 GIL 约束，线程越多开销越大）
    workers = max(1, min(8, args.worker_threads))
    chunk_size = (ARRAY_SIZE + workers - 1) // workers
    chunks = [arr[i:i + chunk_size] for i in range(0, ARRAY_SIZE, chunk_size)]
    chunks = [c for c in chunks if c]
    sorted_chunks = [None] * len(chunks)

    def sort_chunk(idx: int) -> None:
        sorted_chunks[idx] = sorted(chunks[idx])

    with ThreadPoolExecutor(max_workers=workers) as pool:
        futures = [pool.submit(sort_chunk, i) for i in range(len(chunks))]
        for future in futures:
            future.result()

    # 4) k 路归并得到完整有序数组
    merged = list(heapq.merge(*sorted_chunks))

    # 5) 分批分组聚合 + 校验和（结果与 batch_size/worker_threads 无关，保持确定性）
    checksum = 0
    batch = max(1, args.batch_size)
    for start_idx in range(0, ARRAY_SIZE, batch):
        end_idx = min(start_idx + batch, ARRAY_SIZE)
        for i in range(start_idx, end_idx):
            checksum = (checksum + merged[i] * (i + 1)) % MOD

    elapsed_ms = (time.time() - start) * 1000.0
    ru = resource.getrusage(resource.RUSAGE_SELF)
    result = {
        "checksum": checksum,
        "elapsed_ms": round(elapsed_ms, 2),
        "cpu_time_user": round(ru.ru_utime, 6),
        "cpu_time_sys": round(ru.ru_stime, 6),
        "peak_rss_kb": peak_rss_kb(),
    }
    # 仅输出一行 JSON，供 Adapter 解析
    print(json.dumps(result))


if __name__ == "__main__":
    main()
