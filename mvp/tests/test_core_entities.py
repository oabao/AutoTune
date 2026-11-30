"""增量 1：核心实体模型测试（对应文档《核心数据模型》2~5 节）。

TDD：本文件先定义期望行为，运行应失败（红），实现 rsi/domain.py 后转绿。
"""
import unittest

from rsi.domain import (
    Organization, Project, Program, ProgramVersion,
    Workload, CorrectnessContract, OptimizationGoal, OptimizationTask,
)


class TestCoreEntities(unittest.TestCase):
    def test_organization_created_with_id(self):
        org = Organization(name="数据平台部")
        self.assertTrue(org.id.startswith("org_"))
        self.assertEqual(org.name, "数据平台部")
        self.assertEqual(org.status, "ACTIVE")

    def test_project_belongs_to_organization(self):
        org = Organization(name="数据平台部")
        prj = Project(organization_id=org.id, name="Data Infra Optimization")
        self.assertTrue(prj.id.startswith("prj_"))
        self.assertEqual(prj.organization_id, org.id)

    def test_program_belongs_to_project(self):
        prj = Project(organization_id="org_x", name="p")
        prg = Program(organization_id="org_x", project_id=prj.id,
                      name="transactions-agg", program_type="batch",
                      source_type="git")
        self.assertTrue(prg.id.startswith("prg_"))
        self.assertEqual(prg.project_id, prj.id)

    def test_workload_has_dataset_hash_and_reproducible(self):
        """文档 3.6：Workload 必须带 dataset_hash 与 reproducible，保证可复现。"""
        wl = Workload(program_id="prg_x", name="mixed-workload",
                      workload_type="synthetic",
                      dataset_hash="sha256:abc", workload_config={"rows": 3000000},
                      reproducible=True)
        self.assertEqual(wl.dataset_hash, "sha256:abc")
        self.assertTrue(wl.reproducible)

    def test_contract_is_versioned(self):
        """文档 3.7：Correctness Contract 必须版本化。"""
        cc = CorrectnessContract(program_id="prg_x", name="checksum-contract",
                                 contract_version="1.0",
                                 contract_schema={"checks": [{"type": "CHECKSUM_EQUAL"}]},
                                 mandatory=True)
        self.assertEqual(cc.contract_version, "1.0")
        self.assertTrue(cc.mandatory)

    def test_goal_has_objective_constraint_and_budget(self):
        goal = OptimizationGoal(
            program_id="prg_x", goal_name="CPU and Memory",
            objective_schema={"minimize": ["elapsed_ms", "peak_rss_kb"]},
            constraint_schema={"peak_rss_kb": {"operator": "LTE", "value": 204800}},
            optimization_scope={"allowed_changes": ["PARAMETER"]},
            search_budget={"max_experiments": 30, "repetitions": 3})
        self.assertIn("elapsed_ms", goal.objective_schema["minimize"])
        self.assertEqual(goal.search_budget["max_experiments"], 30)

    def test_task_links_all_entities(self):
        """文档 2.1：Task 关联 program/goal/workload/contract/version 全套。"""
        task = OptimizationTask(
            organization_id="org_x", project_id="prj_x", program_id="prg_x",
            program_version_id="pvr_x", goal_id="goal_x", workload_id="wl_x",
            correctness_contract_id="cc_x", task_name="调优 transactions-agg",
            execution_mode="EXPERIMENT",
            search_budget={"max_experiments": 30})
        self.assertTrue(task.id.startswith("task_"))
        self.assertEqual(task.status, "CREATED")
        self.assertEqual(task.goal_id, "goal_x")
        self.assertEqual(task.correctness_contract_id, "cc_x")


if __name__ == "__main__":
    unittest.main()
