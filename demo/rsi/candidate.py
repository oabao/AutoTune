"""Candidate Manager：候选生成、去重、演进树与状态更新。"""
from __future__ import annotations

import time

from .models import Candidate, CandidateStatus


class CandidateManager:
    """维护候选集合与演进树（baseline 为根，记录 parent_id）。"""

    def __init__(self):
        self._candidates = {}
        self._seen = set()
        self._counter = 0

    def signature(self, config: dict) -> tuple:
        return tuple(sorted(config.items()))

    def exists(self, config: dict) -> bool:
        return self.signature(config) in self._seen

    def create(
        self,
        config: dict,
        parent_id: str,
        hypothesis: str = "",
        type: str = "PARAMETER",
    ):
        """生成候选；相同 config 去重返回 None。"""
        sig = self.signature(config)
        if sig in self._seen:
            return None
        self._seen.add(sig)
        self._counter += 1
        cid = "cnd_%04d" % self._counter
        cand = Candidate(
            id=cid,
            parent_id=parent_id,
            config=dict(config),
            type=type,
            status=CandidateStatus.GENERATED.value,
            hypothesis=hypothesis,
            created_at=time.strftime("%H:%M:%S"),
        )
        self._candidates[cid] = cand
        return cand

    def get(self, cid: str):
        return self._candidates.get(cid)

    def set_status(self, cid: str, status: str):
        if cid in self._candidates:
            self._candidates[cid].status = status

    def all(self) -> list:
        return list(self._candidates.values())
