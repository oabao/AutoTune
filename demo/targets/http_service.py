#!/usr/bin/env python3
"""目标程序：模拟 HTTP 服务（吞吐/延迟/错误率约束）。

被 RSI 平台调优的真实可执行程序。工作负载：
固定种子生成一批合成请求，通过「有界队列 + 线程池」并发处理。

关键设计：
- worker_threads：并发工作线程数，影响吞吐与延迟；
- queue_size：请求队列容量。请求按「突发批次」注入，队列过小会排队溢出，
  被拒绝的请求计入 error_rate（用于触发正确性/硬约束淘汰）；
- cache_size：分配的缓存大小，直接抬高峰值内存。

正确性契约：error_rate 必须为 0。
"""
from __future__ import annotations

import argparse
import hashlib
import json
import math
import queue
import random
import resource
import sys
import threading
import time

REQUEST_COUNT = 20_000
BURST_SIZE = 300
SEED = 2024
HASH_KB = 256  # 大块哈希大小(KB)，哈希运算会释放 GIL 使多线程可并行
LOOP_ITERS = 2000  # 每请求的 GIL 绑定小循环次数
LOOKUP_SIZE = 2048


def parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(description="模拟 HTTP 服务目标程序")
    p.add_argument("--worker_threads", type=int, default=4, help="并发工作线程数 (1~8)")
    p.add_argument("--queue_size", type=int, default=500, help="请求队列容量 (10~1000)")
    p.add_argument("--cache_size", type=int, default=16, help="缓存大小 MB (1~32)")
    return p.parse_args()


def peak_rss_kb() -> int:
    """平台兼容的峰值内存：macOS 单位是 bytes，Linux 是 KB。"""
    rss = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss
    if sys.platform == "darwin":
        return int(rss // 1024)
    return int(rss)


def percentile(values: list, pct: float) -> float:
    """线性插值分位数。"""
    if not values:
        return 0.0
    s = sorted(values)
    k = (len(s) - 1) * pct / 100.0
    f = int(math.floor(k))
    c = int(math.ceil(k))
    if f == c:
        return s[f]
    return s[f] + (s[c] - s[f]) * (k - f)


def main() -> None:
    args = parse_args()
    start = time.time()

    # 1) 固定种子生成合成请求
    rng = random.Random(SEED)
    requests = []
    for i in range(REQUEST_COUNT):
        req = {
            "id": i,
            "user": "user_%d" % (i % 997),
            "payload": "x" * 32,
            "q": i % 1000,
        }
        requests.append(json.dumps(req))

    # 2) 分配 cache_size MB 缓存并逐页触摸
    cache = bytearray(args.cache_size * 1024 * 1024)
    page = 4096
    for i in range(0, len(cache), page):
        cache[i] = (i // page) & 0xFF

    # 3) 小数组查询表 + 大块哈希负载（哈希释放 GIL，线程可并行）
    lookup = [rng.randint(0, 100_000) for _ in range(LOOKUP_SIZE)]
    big_blob = bytes(HASH_KB * 1024)

    workers = max(1, min(8, args.worker_threads))
    work_q = queue.Queue(maxsize=max(1, args.queue_size))
    rejected = 0
    latencies = []
    lat_lock = threading.Lock()

    def process(raw: str) -> None:
        """处理单个请求：JSON 解析 + 大块哈希 + 小数组查询 + 小循环。"""
        obj = json.loads(raw)
        h = hashlib.sha256()
        h.update(big_blob)
        h.update(raw.encode("utf-8"))
        digest = h.digest()
        q = int(obj.get("q", 0)) % LOOKUP_SIZE
        v = lookup[q]
        acc = q ^ digest[0]
        for _ in range(LOOP_ITERS):
            acc = (acc * 31 + 7) & 0xFFFFFFFF
        # 计算结果（确定性，但正确性以 error_rate==0 为准）
        _result = acc ^ v

    def worker() -> None:
        while True:
            item = work_q.get()
            if item is None:
                work_q.task_done()
                return
            raw, enq_ts = item
            process(raw)
            lat_ms = (time.perf_counter() - enq_ts) * 1000.0
            with lat_lock:
                latencies.append(lat_ms)
            work_q.task_done()

    threads = [threading.Thread(target=worker, daemon=True) for _ in range(workers)]
    for t in threads:
        t.start()

    # 4) 突发式注入请求：每批最多 BURST_SIZE 个，队列溢出即拒绝
    total = len(requests)
    for start_idx in range(0, total, BURST_SIZE):
        end_idx = min(start_idx + BURST_SIZE, total)
        for j in range(start_idx, end_idx):
            item = (requests[j], time.perf_counter())
            try:
                work_q.put_nowait(item)
            except queue.Full:
                rejected += 1
        # 等待本批已入队请求全部处理完，再注入下一批（保证确定性）
        work_q.join()

    # 5) 优雅收尾
    for _ in range(workers):
        work_q.put(None)
    for t in threads:
        t.join()

    accepted = total - rejected
    error_rate = rejected / total if total else 0.0
    elapsed = time.time() - start
    throughput = accepted / elapsed if elapsed > 0 else 0.0
    p99 = percentile(latencies, 99.0)
    ru = resource.getrusage(resource.RUSAGE_SELF)

    result = {
        "error_rate": round(error_rate, 6),
        "throughput": round(throughput, 2),
        "p99_latency_ms": round(p99, 2),
        "cpu_time": round(ru.ru_utime + ru.ru_stime, 6),
        "peak_rss_kb": peak_rss_kb(),
    }
    print(json.dumps(result))


if __name__ == "__main__":
    main()
