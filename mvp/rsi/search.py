"""Search Engine：候选采样 + 参数约束校验 + 去重。

实现文档中的初始采样策略（默认配置 + 边界点 + 随机探索）与迭代策略
（围绕当前 Pareto 点做局部扰动 + 随机探索）。采样范围严格来自参数 schema。
"""
import math
import random

from .models import Parameter


def _sample_value(p: Parameter, rng: random.Random):
    """按参数元数据采样一个值；跨度大时用对数尺度。"""
    if p.type == "enum":
        return rng.choice(p.choices)
    lo, hi = p.min, p.max
    if hi - lo + 1 <= 1:
        return lo
    # 跨度大于 20 倍的整数参数用对数均匀（覆盖数量级）
    if hi / lo > 20:
        v = math.exp(rng.uniform(math.log(lo), math.log(hi)))
        return max(lo, min(hi, int(round(v))))
    return rng.randint(lo, hi)


def validate_config(schema: list, config: dict) -> bool:
    """校验参数组合是否在 schema 范围内。"""
    for p in schema:
        v = config.get(p.name)
        if v is None:
            return False
        if p.type == "enum":
            if v not in p.choices:
                return False
        else:
            if v < p.min or v > p.max:
                return False
    return True


def _config_key(config: dict) -> str:
    return ",".join(f"{k}={config[k]}" for k in sorted(config))


class SearchEngine:
    def __init__(self, schema: list, seed: int = 42):
        self.schema = schema
        self.rng = random.Random(seed)
        self.seen = set()
        self._default = {p.name: p.default for p in schema}

    def _mark(self, config: dict) -> bool:
        """标记 config 已见，返回是否重复。"""
        key = _config_key(config)
        if key in self.seen:
            return True
        self.seen.add(key)
        return False

    def initial_batch(self, n: int) -> list:
        """初始样本：默认配置 + 边界角点 + 随机。"""
        batch = []
        # 1) 默认配置
        batch.append(dict(self._default))
        # 2) 随机 + 边界混合
        while len(batch) < n:
            config = {}
            for p in self.schema:
                if len(batch) == 1 and self.rng.random() < 0.5:
                    # 第二轮倾向边界
                    config[p.name] = p.min if self.rng.random() < 0.5 else p.max
                else:
                    config[p.name] = _sample_value(p, self.rng)
            if not self._mark(config):
                batch.append(config)
        return batch

    def next_batch(self, pareto_configs: list, n: int) -> list:
        """迭代：围绕 Pareto 点局部扰动 + 随机探索。"""
        batch = []
        tries = 0
        while len(batch) < n and tries < n * 50:
            tries += 1
            if pareto_configs and self.rng.random() < 0.6:
                base = dict(self.rng.choice(pareto_configs))
                # 随机扰动 1~2 个参数
                for p in self.schema:
                    if self.rng.random() < 0.5:
                        v = _sample_value(p, self.rng)
                        # 向 base 附近收缩
                        if p.type != "enum":
                            v = int(round((base[p.name] + v) / 2))
                            v = max(p.min, min(p.max, v))
                        base[p.name] = v
                config = base
            else:
                config = {p.name: _sample_value(p, self.rng) for p in self.schema}

            if validate_config(self.schema, config) and not self._mark(config):
                batch.append(config)
        return batch
