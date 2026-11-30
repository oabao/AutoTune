"""Search Engine：算法选择 + 采样 + 约束校验 + 去重。

候选采样范围必须来自 Adapter 的 ParameterSchema，不硬编码猜测。
"""
from __future__ import annotations

import itertools
import random
from typing import Any


class AlgorithmSelector:
    """根据参数数量/类型选择搜索算法（demo 中做简化）。"""

    def __init__(self, parameters: list):
        self.parameters = list(parameters)

    def select(self) -> str:
        """离散小空间用 Grid，连续/较大空间用 Random + 边界 + 默认值采样。"""
        space = 1
        for p in self.parameters:
            if p.type == "integer" and p.min is not None and p.max is not None:
                space *= max(1, int(p.max) - int(p.min) + 1)
            elif p.type == "boolean":
                space *= 2
            elif p.type == "enum":
                space *= len(p.choices or [])
            else:
                return "random"
            if space > 200:
                return "random"
        return "grid" if space <= 200 else "random"


class SearchEngine:
    """采样 + 约束校验 + 候选去重。"""

    def __init__(self, parameters: list, seed: int = 7, rng: random.Random = None):
        self.parameters = list(parameters)
        self.rng = rng if rng is not None else random.Random(seed)
        self.algorithm = AlgorithmSelector(self.parameters).select()
        self.seen = set()

    def sample_initial(self, count: int = 12) -> list:
        """初始样本 = 默认配置 + 边界点 + Latin-Hypercube 风格随机。"""
        configs = []
        default = {p.name: p.default for p in self.parameters}
        configs.append(default)
        configs.extend(self._boundary_points())
        remaining = count - len(configs)
        for _ in range(max(0, remaining)):
            cfg = self._latin_sample()
            if self.validate_config(cfg)[0]:
                configs.append(cfg)
        return self.dedupe(configs)

    def _boundary_points(self) -> list:
        """对前 3 个离散维度做 min/max 角点组合。"""
        points = []
        discrete = [
            p for p in self.parameters
            if p.type in ("integer", "boolean", "enum")
        ]
        if not discrete:
            return points
        dims = discrete[:3]
        combos = list(itertools.product(*[self._extremes(p) for p in dims]))
        for combo in combos:
            cfg = {p.name: p.default for p in self.parameters}
            for p, val in zip(dims, combo):
                cfg[p.name] = val
            points.append(cfg)
        return points

    def _extremes(self, p) -> list:
        if p.type == "integer":
            return [int(p.min), int(p.max)]
        if p.type == "boolean":
            return [False, True]
        if p.type == "enum":
            return list(p.choices or [])
        return [p.default]

    def _latin_sample(self) -> dict:
        """简化 Latin-Hypercube 风格：每维度分层取点，避免完全随机堆叠。"""
        cfg = {}
        strata = 4
        for p in self.parameters:
            if p.type == "integer":
                lo = int(p.min)
                hi = int(p.max)
                if hi <= lo:
                    cfg[p.name] = lo
                    continue
                span = hi - lo + 1
                bin_w = max(1, span // strata)
                idx = self.rng.randrange(strata)
                b_lo = lo + idx * bin_w
                b_hi = min(hi, lo + (idx + 1) * bin_w - 1)
                cfg[p.name] = self.rng.randint(b_lo, b_hi)
            elif p.type == "float":
                lo = float(p.min if p.min is not None else 0.0)
                hi = float(p.max if p.max is not None else 1.0)
                idx = self.rng.randrange(strata)
                cfg[p.name] = lo + (hi - lo) * (idx + self.rng.random()) / strata
            else:
                cfg[p.name] = self._sample_param(p)
        return cfg

    def suggest_next(self, history: list, count: int = 4) -> list:
        """基于当前 Pareto 点局部扰动 + 随机探索混合生成下一批。"""
        configs = []
        pareto_cfgs = [h["config"] for h in history if h.get("pareto_status") == "ON_FRONT"]
        for _ in range(max(0, count - 1)):
            if pareto_cfgs:
                base = self.rng.choice(pareto_cfgs)
                cfg = self._perturb(base)
            else:
                cfg = self._latin_sample()
            if self.validate_config(cfg)[0]:
                configs.append(cfg)
        while len(configs) < count:
            cfg = self._latin_sample()
            if self.validate_config(cfg)[0]:
                configs.append(cfg)
        return self.dedupe(configs)

    def _perturb(self, base: dict) -> dict:
        cfg = dict(base)
        for p in self.parameters:
            if self.rng.random() < 0.5:
                continue
            if p.type == "integer":
                lo = int(p.min)
                hi = int(p.max)
                step = self.rng.choice([-1, 1]) * self.rng.randint(1, max(1, (hi - lo) // 4))
                cfg[p.name] = max(lo, min(hi, int(cfg.get(p.name, p.default)) + step))
            elif p.type == "float":
                lo = float(p.min if p.min is not None else 0.0)
                hi = float(p.max if p.max is not None else 1.0)
                delta = self.rng.uniform(-0.1, 0.1) * (hi - lo)
                cfg[p.name] = round(float(cfg.get(p.name, p.default)) + delta, 4)
            elif p.type == "boolean":
                cfg[p.name] = not bool(cfg.get(p.name, p.default))
            elif p.type == "enum":
                choices = p.choices or []
                cfg[p.name] = self.rng.choice(choices) if choices else p.default
        return cfg

    def _sample_param(self, p) -> Any:
        if p.type == "integer":
            lo = int(p.min) if p.min is not None else 1
            hi = int(p.max) if p.max is not None else lo
            return self.rng.randint(lo, hi)
        if p.type == "float":
            lo = float(p.min) if p.min is not None else 0.0
            hi = float(p.max) if p.max is not None else 1.0
            return self.rng.uniform(lo, hi)
        if p.type == "boolean":
            return self.rng.random() < 0.5
        if p.type == "enum":
            choices = p.choices or []
            return self.rng.choice(choices) if choices else None
        return p.default

    def validate_config(self, config: dict) -> tuple:
        """候选生成前校验参数范围与类型，过滤非法组合。"""
        for p in self.parameters:
            if p.name not in config:
                return False, "缺少参数 %s" % p.name
            v = config[p.name]
            if p.type == "integer":
                if not isinstance(v, int) or (p.min is not None and v < p.min) or (p.max is not None and v > p.max):
                    return False, "整数参数 %s 越界：%s" % (p.name, v)
            elif p.type == "float":
                if (p.min is not None and v < p.min) or (p.max is not None and v > p.max):
                    return False, "浮点参数 %s 越界：%s" % (p.name, v)
            elif p.type == "enum":
                if p.choices and v not in p.choices:
                    return False, "枚举参数 %s 非法：%s" % (p.name, v)
            elif p.type == "boolean":
                if not isinstance(v, bool):
                    return False, "布尔参数 %s 非法：%s" % (p.name, v)
        return True, ""

    def dedupe(self, configs: list) -> list:
        """相同 config 不重复生成。"""
        out = []
        for cfg in configs:
            sig = self.signature(cfg)
            if sig in self.seen:
                continue
            self.seen.add(sig)
            out.append(cfg)
        return out

    def signature(self, config: dict) -> tuple:
        return tuple(sorted(config.items()))
