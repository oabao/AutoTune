"""Adapter 层：以「任意可执行程序」的方式接入目标程序（进程级 Generic Adapter）。

体现 RSI 平台核心抽象：平台不关心目标程序用什么语言实现，只通过进程级协议
（命令行参数 + stdout JSON）交互；参数元数据、优化目标、硬约束、正确性契约
均由 Adapter 声明。不同程序通过注册表接入，实现「一套平台支持任意程序」。
"""
import json
import os
import resource
import subprocess

from .models import Observation, Parameter

_BASE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
_BIN_DIR = os.path.join(_BASE, "target", "bin")


class BaseAdapter:
    """进程级 Generic Adapter 基类。子类声明程序元数据与契约。"""
    name = ""
    program_type = "batch"
    language = ""
    binary = ""
    PARAMETERS = []
    OBJECTIVES = []
    CONSTRAINTS = []

    def parameter_schema(self):
        return list(self.PARAMETERS)

    def default_config(self) -> dict:
        return {p.name: p.default for p in self.PARAMETERS}

    def build_command(self, config: dict) -> list:
        raise NotImplementedError

    def run(self, config: dict, timeout_seconds: int = 120) -> Observation:
        """真实 spawn 目标进程一次，采集 CPU 时间与程序自报指标。"""
        before = resource.getrusage(resource.RUSAGE_CHILDREN)
        cmd = self.build_command(config)
        proc = subprocess.run(cmd, capture_output=True, text=True,
                              timeout=timeout_seconds)
        after = resource.getrusage(resource.RUSAGE_CHILDREN)
        cpu_time = ((after.ru_utime - before.ru_utime) +
                    (after.ru_stime - before.ru_stime))
        if proc.returncode != 0:
            raise RuntimeError(f"目标程序退出码 {proc.returncode}: {proc.stderr[:200]}")
        try:
            data = json.loads(proc.stdout.strip().splitlines()[-1])
        except (ValueError, IndexError) as e:
            raise RuntimeError(f"解析目标程序输出失败: {e}") from e
        return self.to_observation(data, cpu_time)

    def to_observation(self, data: dict, cpu_time: float) -> Observation:
        return Observation(
            elapsed_ms=float(data["elapsed_ms"]),
            peak_rss_kb=int(data["peak_rss_kb"]),
            cpu_time=cpu_time,
            throughput=float(data.get("throughput", 0.0)),
            checksum=int(data.get("checksum", 0)),
            error_rate=float(data.get("error_rate", 0.0)),
            p99_ms=float(data.get("p99_ms", 0.0)),
        )

    def is_correct(self, obs: Observation, reference) -> bool:
        """正确性契约（子类实现）。"""
        raise NotImplementedError


class GoAggregationAdapter(BaseAdapter):
    """CSV 分组聚合 Go 程序（transactions-agg）。"""
    name = "transactions-agg"
    program_type = "batch"
    language = "go"
    binary = os.path.join(_BIN_DIR, "transagg")
    dataset = os.path.join(_BASE, "dataset", "transactions.csv")

    PARAMETERS = [
        Parameter("workers", "integer", default=1, min=1, max=16,
                  description="goroutine 并发度"),
        Parameter("buffer", "integer", default=16, min=4, max=512,
                  description="bufio 缓冲区大小(KB)"),
        Parameter("batch", "integer", default=10000, min=1000, max=100000,
                  description="每批处理行数"),
    ]
    OBJECTIVES = [
        {"name": "elapsed_ms", "direction": "minimize", "label": "耗时(ms)"},
        {"name": "peak_rss_kb", "direction": "minimize", "label": "峰值内存(KB)"},
    ]
    # 硬约束：部署环境内存有限，峰值内存不得超过 200MB
    CONSTRAINTS = [
        {"metric": "peak_rss_kb", "operator": "LTE", "value": 204800,
         "hard": True, "label": "峰值内存 ≤ 200MB"},
    ]

    def build_command(self, config):
        return [self.binary, "-file", self.dataset,
                "-workers", str(config["workers"]),
                "-buffer", str(config["buffer"]),
                "-batch", str(config["batch"])]

    def is_correct(self, obs: Observation, reference) -> bool:
        return obs.checksum == reference


class GoHTTPServiceAdapter(BaseAdapter):
    """模拟 HTTP 服务 Go 程序（http-service）。"""
    name = "http-service"
    program_type = "service"
    language = "go"
    binary = os.path.join(_BIN_DIR, "httpsrv")

    PARAMETERS = [
        Parameter("workers", "integer", default=4, min=1, max=16,
                  description="goroutine 并发度"),
        Parameter("queue", "integer", default=500, min=10, max=1000,
                  description="请求队列容量"),
        Parameter("cache", "integer", default=16, min=1, max=32,
                  description="缓存大小(MB)"),
    ]
    OBJECTIVES = [
        {"name": "elapsed_ms", "direction": "minimize", "label": "耗时(ms)"},
        {"name": "peak_rss_kb", "direction": "minimize", "label": "峰值内存(KB)"},
    ]
    # 硬约束：吞吐下限（淘汰并发过低）+ 延迟上限（淘汰过度并发）
    CONSTRAINTS = [
        {"metric": "throughput", "operator": "GTE", "value": 50000,
         "hard": True, "label": "吞吐 ≥ 50000 req/s"},
        {"metric": "p99_ms", "operator": "LTE", "value": 10,
         "hard": True, "label": "P99 ≤ 10ms"},
    ]

    def build_command(self, config):
        return [self.binary,
                "-workers", str(config["workers"]),
                "-queue", str(config["queue"]),
                "-cache", str(config["cache"])]

    def is_correct(self, obs: Observation, reference) -> bool:
        # 正确性契约：无请求丢失（error_rate 必须为 0）
        return obs.error_rate == 0.0


# Adapter 注册表：一套平台支持任意程序（文档《总体架构》13 节）
ADAPTERS = {
    GoAggregationAdapter.name: GoAggregationAdapter,
    GoHTTPServiceAdapter.name: GoHTTPServiceAdapter,
}


def get_adapter(name: str) -> BaseAdapter:
    if name not in ADAPTERS:
        raise ValueError(f"未知程序: {name}，可用: {list(ADAPTERS.keys())}")
    return ADAPTERS[name]()


def list_adapters() -> list:
    return list(ADAPTERS.keys())


if __name__ == "__main__":
    for nm in list_adapters():
        a = get_adapter(nm)
        obs = a.run(a.default_config())
        print(nm, "->", {"elapsed_ms": obs.elapsed_ms,
                         "peak_rss_kb": obs.peak_rss_kb,
                         "error_rate": obs.error_rate,
                         "throughput": round(obs.throughput, 1),
                         "p99_ms": obs.p99_ms})
