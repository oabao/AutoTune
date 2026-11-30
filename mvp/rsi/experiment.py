"""Experiment Worker：对候选执行多轮真实实验，取中位数。"""
import statistics

from .models import Observation


class ExperimentRunner:
    def __init__(self, adapter, repetitions: int = 3):
        self.adapter = adapter
        self.repetitions = repetitions

    def run_candidate(self, config: dict) -> list:
        """对同一候选重复运行多次，返回观测列表（原始样本）。"""
        obs_list = []
        for _ in range(self.repetitions):
            obs_list.append(self.adapter.run(config))
        return obs_list

    @staticmethod
    def median_of(obs_list: list) -> Observation:
        """对多轮观测取中位数（对噪声稳健）。"""
        def med(attr):
            return statistics.median([getattr(o, attr) for o in obs_list])

        return Observation(
            elapsed_ms=med("elapsed_ms"),
            peak_rss_kb=int(med("peak_rss_kb")),
            cpu_time=med("cpu_time"),
            throughput=med("throughput"),
            checksum=obs_list[0].checksum,
            error_rate=med("error_rate"),
            p99_ms=med("p99_ms"),
        )
