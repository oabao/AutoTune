"""增量 3：Service 业务层测试（对应文档《ControlPlane》4 节用户旅程）。

验证：创建项目→接入程序→配置测试集→定义契约→定义目标→创建任务的完整业务编排，
以及创建任务前的完备性校验（缺 goal/workload/contract 必须报错）。
"""
import unittest

from rsi.repository import InMemoryRepository
from rsi.service import ControlPlaneService


class TestControlPlaneService(unittest.TestCase):
    def setUp(self):
        self.svc = ControlPlaneService(InMemoryRepository())

    def _build_program(self):
        org = self.svc.create_organization("数据平台部")
        prj = self.svc.create_project(org.id, "Data Infra Optimization")
        prg, ver = self.svc.add_program(
            org.id, prj.id, "transactions-agg", "batch", "git",
            source_config={"repo": "internal/transagg", "hash": "sha256:src"})
        return org, prj, prg, ver

    def test_add_program_creates_version(self):
        """文档 3.5：程序接入后应有版本，任务必须绑定版本。"""
        _, _, prg, ver = self._build_program()
        self.assertEqual(ver.program_id, prg.id)

    def test_create_task_requires_goal(self):
        _, _, prg, _ = self._build_program()
        self.svc.add_workload(prg.id, "w", "synthetic", {"rows": 3000000},
                              dataset_hash="sha256:d")
        self.svc.add_contract(prg.id, "c", "1.0", {"checks": []})
        with self.assertRaises(ValueError):
            self.svc.create_task(prg.id, "t")

    def test_create_task_requires_workload(self):
        _, _, prg, _ = self._build_program()
        self.svc.add_goal(prg.id, "g", {"minimize": ["elapsed_ms"]}, {}, {})
        self.svc.add_contract(prg.id, "c", "1.0", {"checks": []})
        with self.assertRaises(ValueError):
            self.svc.create_task(prg.id, "t")

    def test_create_task_requires_contract(self):
        _, _, prg, _ = self._build_program()
        self.svc.add_goal(prg.id, "g", {"minimize": ["elapsed_ms"]}, {}, {})
        self.svc.add_workload(prg.id, "w", "synthetic", {}, dataset_hash="d")
        with self.assertRaises(ValueError):
            self.svc.create_task(prg.id, "t")

    def test_full_journey_creates_task(self):
        """完整用户旅程：org→project→program→workload→contract→goal→task。"""
        _, _, prg, _ = self._build_program()
        self.svc.add_workload(prg.id, "mixed-workload", "synthetic",
                              {"rows": 3000000}, dataset_hash="sha256:d",
                              reproducible=True)
        self.svc.add_contract(prg.id, "checksum-contract", "1.0",
                              {"checks": [{"type": "CHECKSUM_EQUAL"}]})
        self.svc.add_goal(prg.id, "CPU and Memory",
                          {"minimize": ["elapsed_ms", "peak_rss_kb"]},
                          {"peak_rss_kb": {"operator": "LTE", "value": 204800}},
                          {"max_experiments": 30})
        task = self.svc.create_task(prg.id, "调优 transactions-agg")
        self.assertEqual(task.status, "CREATED")
        self.assertTrue(task.id.startswith("task_"))


if __name__ == "__main__":
    unittest.main()
