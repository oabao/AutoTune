"""增量 4：引擎集成测试（Task 驱动引擎）。

验证：从 Task 出发，解析程序→Adapter、目标→objectives、约束→constraints，
并绑定 workload/contract，把领域实体组装成引擎可消费的上下文。
"""
import unittest

from rsi.adapter import ADAPTERS
from rsi.repository import InMemoryRepository
from rsi.service import ControlPlaneService
from rsi.task_engine import TaskEngine


class TestTaskEngine(unittest.TestCase):
    def setUp(self):
        self.repo = InMemoryRepository()
        self.svc = ControlPlaneService(self.repo)
        self.engine = TaskEngine(self.repo, ADAPTERS)

    def _build_task(self):
        org = self.svc.create_organization("数据平台部")
        prj = self.svc.create_project(org.id, "Data Infra Optimization")
        prg, _ = self.svc.add_program(
            org.id, prj.id, "transactions-agg", "batch", "git",
            source_config={"repo": "internal/transagg", "hash": "sha256:src"})
        self.svc.add_workload(prg.id, "mixed-workload", "synthetic",
                              {"rows": 3000000}, dataset_hash="sha256:d",
                              reproducible=True)
        self.svc.add_contract(prg.id, "checksum-contract", "1.0",
                              {"checks": [{"type": "CHECKSUM_EQUAL"}]})
        self.svc.add_goal(
            prg.id, "CPU and Memory",
            {"minimize": ["elapsed_ms", "peak_rss_kb"]},
            {"peak_rss_kb": {"operator": "LTE", "value": 204800}},
            {"max_experiments": 30})
        return self.svc.create_task(prg.id, "调优 transactions-agg")

    def test_resolve_adapter_by_program(self):
        task = self._build_task()
        prg = self.repo.get_program(task.program_id)
        adapter = self.engine.resolve_adapter(prg)
        self.assertEqual(adapter.name, "transactions-agg")

    def test_build_objectives_from_goal(self):
        task = self._build_task()
        goal = self.repo.get_goal(task.goal_id)
        objectives = self.engine.build_objectives(goal)
        self.assertEqual([o["name"] for o in objectives],
                         ["elapsed_ms", "peak_rss_kb"])
        self.assertTrue(all(o["direction"] == "minimize" for o in objectives))

    def test_build_constraints_from_goal(self):
        task = self._build_task()
        goal = self.repo.get_goal(task.goal_id)
        constraints = self.engine.build_constraints(goal)
        self.assertEqual(len(constraints), 1)
        self.assertEqual(constraints[0]["metric"], "peak_rss_kb")
        self.assertEqual(constraints[0]["value"], 204800)

    def test_build_context_binds_all_entities(self):
        task = self._build_task()
        ctx = self.engine.build_task_context(task)
        self.assertIsNotNone(ctx["adapter"])
        self.assertIsNotNone(ctx["workload"])
        self.assertIsNotNone(ctx["contract"])
        self.assertIsNotNone(ctx["program"])
        self.assertEqual(ctx["task"].id, task.id)

    def test_unknown_program_raises(self):
        org = self.svc.create_organization("o")
        prj = self.svc.create_project(org.id, "p")
        prg, _ = self.svc.add_program(org.id, prj.id, "unknown-program",
                                      "batch", "git")
        with self.assertRaises(ValueError):
            self.engine.resolve_adapter(prg)


if __name__ == "__main__":
    unittest.main()
