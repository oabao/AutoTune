"""Task 状态机 + 活动日志。"""
from __future__ import annotations

import time

from .models import TaskStatus


class TaskStateMachine:
    """维护任务状态机与合法迁移，非法迁移抛出 ValueError。"""

    TRANSITIONS = {
        TaskStatus.CREATED: {TaskStatus.DISCOVERING},
        TaskStatus.DISCOVERING: {TaskStatus.BASELINING},
        TaskStatus.BASELINING: {TaskStatus.ANALYZING},
        TaskStatus.ANALYZING: {TaskStatus.PLANNING},
        TaskStatus.PLANNING: {TaskStatus.OPTIMIZING},
        TaskStatus.OPTIMIZING: {TaskStatus.EXPERIMENTING},
        TaskStatus.EXPERIMENTING: {TaskStatus.EVALUATING},
        TaskStatus.EVALUATING: {TaskStatus.ITERATING, TaskStatus.COMPLETED},
        TaskStatus.ITERATING: {TaskStatus.OPTIMIZING, TaskStatus.COMPLETED},
        TaskStatus.COMPLETED: set(),
    }

    def __init__(self):
        self.status = TaskStatus.CREATED

    def can_transition(self, to: TaskStatus) -> bool:
        return to in self.TRANSITIONS.get(self.status, set())

    def transition(self, to: TaskStatus) -> TaskStatus:
        if not self.can_transition(to):
            raise ValueError("非法状态迁移：%s -> %s" % (self.status.value, to.value))
        self.status = to
        return self.status


class ActivityLog:
    """按时间顺序记录 Agent 活动日志，供前端实时展示。"""

    def __init__(self, max_entries: int = 500):
        self.entries = []
        self.max_entries = max_entries

    def add(self, agent: str, message: str):
        entry = {
            "time": time.strftime("%H:%M:%S"),
            "agent": agent,
            "message": message,
        }
        self.entries.append(entry)
        if len(self.entries) > self.max_entries:
            self.entries = self.entries[-self.max_entries:]

    def all(self) -> list:
        return list(self.entries)
