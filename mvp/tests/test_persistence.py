"""数据持久化测试（对应文档《核心数据模型》7 节 PostgreSQL 持久化的内存版落地）。

验证：实体保存后，重启（新建 Repository 实例）仍能加载回来，项目不丢失。
"""
import os
import tempfile
import unittest

from rsi.domain import Organization, Project, Program
from rsi.repository import JsonFileRepository


class TestJsonFileRepository(unittest.TestCase):
    def test_save_and_load_roundtrip(self):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "repo.json")
            repo = JsonFileRepository(path)
            org = Organization(name="数据平台部")
            repo.add_organization(org)
            prj = Project(organization_id=org.id, name="我的项目")
            repo.add_project(prj)
            prg = Program(organization_id=org.id, project_id=prj.id,
                          name="transactions-agg", program_type="batch",
                          source_type="git")
            repo.add_program(prg)

            # 模拟重启：新实例从同一文件加载
            repo2 = JsonFileRepository(path)
            self.assertEqual(repo2.get_organization(org.id).name, "数据平台部")
            self.assertEqual(len(repo2.list_projects(org.id)), 1)
            self.assertEqual(repo2.list_projects(org.id)[0].name, "我的项目")
            self.assertEqual(len(repo2.list_programs(prj.id)), 1)

    def test_load_when_file_missing(self):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "nonexist.json")
            repo = JsonFileRepository(path)
            self.assertEqual(len(repo.organizations), 0)
            self.assertEqual(len(repo.projects), 0)

    def test_add_after_load_also_persists(self):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "repo.json")
            repo = JsonFileRepository(path)
            org = Organization(name="org")
            repo.add_organization(org)

            repo2 = JsonFileRepository(path)
            prj = Project(organization_id=org.id, name="新增项目")
            repo2.add_project(prj)

            repo3 = JsonFileRepository(path)
            self.assertEqual(len(repo3.list_projects(org.id)), 1)


if __name__ == "__main__":
    unittest.main()
