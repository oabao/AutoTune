"""增量 5：Web API 测试（对应文档《ControlPlane》13 节 API 设计）。

验证：REST 风格路由把业务调用暴露出来，包含完备性校验与错误处理。
"""
import unittest

from rsi.adapter import ADAPTERS
from rsi.api import ApiHandler
from rsi.repository import InMemoryRepository
from rsi.service import ControlPlaneService
from rsi.task_engine import TaskEngine


class TestApi(unittest.TestCase):
    def setUp(self):
        self.repo = InMemoryRepository()
        self.svc = ControlPlaneService(self.repo)
        self.engine = TaskEngine(self.repo, ADAPTERS)
        self.api = ApiHandler(self.svc, self.engine)

    def _prereqs(self):
        _, org = self.api.handle("POST", "/organizations", {"name": "数据平台部"})
        _, prj = self.api.handle("POST", "/projects",
                                 {"organization_id": org["id"], "name": "p"})
        _, prg = self.api.handle("POST", "/programs", {
            "organization_id": org["id"], "project_id": prj["id"],
            "name": "transactions-agg", "program_type": "batch",
            "source_type": "git"})
        return prg

    def test_create_organization(self):
        status, data = self.api.handle("POST", "/organizations", {"name": "数据平台部"})
        self.assertEqual(status, 201)
        self.assertTrue(data["id"].startswith("org_"))

    def test_create_project_and_list(self):
        _, org = self.api.handle("POST", "/organizations", {"name": "o"})
        status, prj = self.api.handle("POST", "/projects",
                                      {"organization_id": org["id"], "name": "p"})
        self.assertEqual(status, 201)
        self.assertTrue(prj["id"].startswith("prj_"))
        status, projects = self.api.handle("GET", "/projects",
                                           {"organization_id": org["id"]})
        self.assertEqual(status, 200)
        self.assertEqual(len(projects), 1)

    def test_create_task_without_goal_returns_400(self):
        prg = self._prereqs()
        self.api.handle("POST", "/workloads",
                        {"program_id": prg["id"], "name": "w",
                         "workload_type": "synthetic", "workload_config": {}})
        self.api.handle("POST", "/contracts",
                        {"program_id": prg["id"], "name": "c",
                         "contract_version": "1.0", "contract_schema": {}})
        status, data = self.api.handle("POST", "/tasks",
                                       {"program_id": prg["id"], "task_name": "t"})
        self.assertEqual(status, 400)
        self.assertIn("优化目标", data["error"])

    def test_full_journey_and_get_task(self):
        prg = self._prereqs()
        self.api.handle("POST", "/workloads",
                        {"program_id": prg["id"], "name": "w",
                         "workload_type": "synthetic", "workload_config": {"rows": 1},
                         "dataset_hash": "sha256:d"})
        self.api.handle("POST", "/contracts",
                        {"program_id": prg["id"], "name": "c",
                         "contract_version": "1.0",
                         "contract_schema": {"checks": []}})
        self.api.handle("POST", "/goals",
                        {"program_id": prg["id"], "goal_name": "g",
                         "objective_schema": {"minimize": ["elapsed_ms"]},
                         "constraint_schema": {}, "search_budget": {}})
        status, task = self.api.handle("POST", "/tasks",
                                       {"program_id": prg["id"], "task_name": "t"})
        self.assertEqual(status, 201)
        self.assertTrue(task["id"].startswith("task_"))
        status, got = self.api.handle("GET", f"/tasks/{task['id']}")
        self.assertEqual(status, 200)
        self.assertEqual(got["id"], task["id"])

    def test_unknown_route_returns_404(self):
        status, data = self.api.handle("GET", "/unknown")
        self.assertEqual(status, 404)

    def test_result_route_not_hijacked_by_task_get(self):
        """回归：/tasks/{id}/result 应命中 result 分支，而非被 /tasks/{id} 拦截。"""
        status, data = self.api.handle("GET", "/tasks/some-id/result")
        self.assertEqual(status, 404)
        self.assertIn("尚未运行", data["error"])


if __name__ == "__main__":
    unittest.main()
