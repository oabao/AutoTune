"""Web API 层（对应文档《ControlPlane》13 节 API 设计）。

把 Service/Repository/TaskEngine 暴露为 REST 风格路由，含完备性校验与错误处理。
纯路由逻辑（不依赖 HTTP 细节），便于单元测试；真实 HTTP 由 web/server.py 适配。
"""
import dataclasses
import threading

from .service import ControlPlaneService


def _ser(entity) -> dict:
    """把领域实体序列化为 JSON 可用的 dict。"""
    return dataclasses.asdict(entity) if entity else None


class ApiHandler:
    def __init__(self, service: ControlPlaneService, task_engine):
        self.svc = service
        self.engine = task_engine
        self._results = {}  # task_id -> 运行结果

    def handle(self, method: str, path: str, body: dict = None):
        body = body or {}
        try:
            return self._dispatch(method, path, body)
        except ValueError as e:
            return 400, {"error": str(e)}
        except KeyError as e:
            return 400, {"error": f"缺少字段 {e}"}

    def _dispatch(self, method, path, body):
        # ---- 组织 / 项目 ----
        if method == "POST" and path == "/organizations":
            return 201, _ser(self.svc.create_organization(body["name"],
                                                          body.get("description", "")))
        if method == "POST" and path == "/projects":
            return 201, _ser(self.svc.create_project(body["organization_id"],
                                                     body["name"],
                                                     body.get("description", "")))
        if method == "GET" and path == "/projects":
            return 200, [_ser(p) for p in
                         self.svc.repo.list_projects(body.get("organization_id"))]

        # ---- 程序 / 测试集 / 契约 / 目标 ----
        if method == "POST" and path == "/programs":
            prg, _ = self.svc.add_program(
                body["organization_id"], body["project_id"], body["name"],
                body["program_type"], body["source_type"],
                body.get("source_config"))
            return 201, _ser(prg)
        if method == "GET" and path == "/programs":
            return 200, [_ser(p) for p in
                         self.svc.repo.list_programs(body.get("project_id"))]
        if method == "POST" and path == "/workloads":
            wl = self.svc.add_workload(
                body["program_id"], body["name"], body["workload_type"],
                body["workload_config"], body.get("dataset_hash"),
                body.get("reproducible", False))
            return 201, _ser(wl)
        if method == "POST" and path == "/contracts":
            cc = self.svc.add_contract(
                body["program_id"], body["name"], body["contract_version"],
                body["contract_schema"], body.get("mandatory", True))
            return 201, _ser(cc)
        if method == "POST" and path == "/goals":
            goal = self.svc.add_goal(
                body["program_id"], body["goal_name"], body["objective_schema"],
                body["constraint_schema"], body.get("search_budget", {}))
            return 201, _ser(goal)

        # ---- 任务 ----
        if method == "POST" and path == "/tasks":
            task = self.svc.create_task(body["program_id"], body["task_name"],
                                        body.get("execution_mode", "EXPERIMENT"),
                                        body.get("search_budget"))
            return 201, _ser(task)
        if method == "GET" and path == "/tasks":
            return 200, [_ser(t) for t in
                         self.svc.repo.list_tasks_by_program(body.get("program_id"))]

        # ---- 运行任务（后台异步，先于精确匹配） ----
        if method == "POST" and path.startswith("/tasks/") and path.endswith("/run"):
            task_id = path.split("/")[2]
            task = self.svc.repo.get_task(task_id)
            if not task:
                return 404, {"error": "任务不存在"}
            threading.Thread(target=self._run, args=(task,), daemon=True).start()
            return 202, {"ok": True, "task_id": task_id}

        # ---- 运行结果（先于精确匹配） ----
        if method == "GET" and path.startswith("/tasks/") and path.endswith("/result"):
            task_id = path.split("/")[2]
            result = self._results.get(task_id)
            if result is None:
                return 404, {"error": "任务尚未运行或结果未就绪"}
            return 200, result

        # ---- 精确 GET /tasks/{id}（恰好两段） ----
        if method == "GET" and path.startswith("/tasks/") and path.count("/") == 2:
            task = self.svc.repo.get_task(path.rsplit("/", 1)[-1])
            if not task:
                return 404, {"error": "任务不存在"}
            return 200, _ser(task)

        return 404, {"error": "not found"}

    def _run(self, task):
        try:
            self._results[task.id] = self.engine.run_task(task)
        except Exception as e:  # noqa: BLE001 — 后台线程异常需落盘，供 result 接口返回
            self._results[task.id] = {"error": str(e), "status": "FAILED"}
