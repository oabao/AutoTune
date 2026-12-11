import { lazy, Suspense } from 'react';
import { Routes, Route, Navigate } from 'react-router-dom';
import RequireAuth from './auth/RequireAuth';
import AppLayout from './layout/AppLayout';
import PageLoading from './components/PageLoading';
import LoginPage from './pages/LoginPage';
import ForbiddenPage from './pages/ForbiddenPage';

/**
 * 路由级代码分割。
 *
 * 除登录页（首屏必须同步可渲染）外，所有页面都用 React.lazy 切成独立 chunk：
 * 打开总览只下载「框架 + 总览」，不进任务详情页就永远不会下载 ECharts。
 *
 * 变量名与原路由表保持一致，避免大改。
 */
const OverviewPage = lazy(() => import('./pages/overview/OverviewPage'));
const ProjectsPage = lazy(() => import('./pages/projects/ProjectsPage'));
const ProgramPage = lazy(() => import('./pages/projects/ProgramPage'));
const TasksPage = lazy(() => import('./pages/optimization/TasksPage'));
const TaskWorkspace = lazy(() => import('./pages/optimization/TaskWorkspace'));
const CandidatesPage = lazy(() => import('./pages/optimization/CandidatesPage'));
const ExperimentsPage = lazy(() => import('./pages/optimization/ExperimentsPage'));
const ResultsPage = lazy(() => import('./pages/optimization/ResultsPage'));
const ModelProfilesPage = lazy(() => import('./pages/admin/ModelProfilesPage'));
const OrganizationsPage = lazy(() => import('./pages/admin/OrganizationsPage'));
const UsersPage = lazy(() => import('./pages/admin/UsersPage'));
const RolesPage = lazy(() => import('./pages/admin/RolesPage'));
const IntegrationsPage = lazy(() => import('./pages/admin/IntegrationsPage'));
const SettingsPage = lazy(() => import('./pages/admin/SettingsPage'));
const MetaStrategiesPage = lazy(() => import('./pages/knowledge/MetaStrategiesPage'));
const PatternsPage = lazy(() => import('./pages/knowledge/PatternsPage'));
const IssuesPage = lazy(() => import('./pages/knowledge/IssuesPage'));
const HistoryPage = lazy(() => import('./pages/knowledge/HistoryPage'));
const WorkerPoolsPage = lazy(() => import('./pages/resources/WorkerPoolsPage'));
const QuotasPage = lazy(() => import('./pages/resources/QuotasPage'));
const ArtifactStoragePage = lazy(() => import('./pages/resources/ArtifactStoragePage'));
const ApprovalsPage = lazy(() => import('./pages/governance/ApprovalsPage'));
const AuditLogsPage = lazy(() => import('./pages/governance/AuditLogsPage'));
const PluginRegistryPage = lazy(() => import('./pages/governance/PluginRegistryPage'));
const CoreHygienePage = lazy(() => import('./pages/governance/CoreHygienePage'));
const ComponentsPage = lazy(() => import('./pages/governance/ComponentsPage'));

export default function App() {
  return (
    <Suspense fallback={<PageLoading />}>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/forbidden" element={<ForbiddenPage />} />
        <Route
          element={
            <RequireAuth>
              <AppLayout />
            </RequireAuth>
          }
        >
          {/* 总览页已合并「大屏监控」的进化星图，是唯一入口。
              原 /monitor 路由与 pages/monitor/MonitorPage.tsx 已整体删除，
              旧书签会落到下面的 "*" 兜底规则 → 重定向回 / */}
          <Route path="/" element={<OverviewPage />} />
          <Route path="/projects" element={<ProjectsPage />} />
          <Route path="/programs/:programId" element={<ProgramPage />} />
          <Route path="/projects/:projectId/programs/:programId" element={<ProgramPage />} />
          <Route path="/optimization/tasks" element={<TasksPage />} />
          <Route path="/optimization/tasks/:taskId" element={<TaskWorkspace />} />
          <Route path="/optimization/candidates" element={<CandidatesPage />} />
          <Route path="/optimization/experiments" element={<ExperimentsPage />} />
          <Route path="/optimization/results" element={<ResultsPage />} />
          <Route path="/knowledge/strategies" element={<MetaStrategiesPage />} />
          <Route path="/knowledge/patterns" element={<PatternsPage />} />
          <Route path="/knowledge/issues" element={<IssuesPage />} />
          <Route path="/knowledge/history" element={<HistoryPage />} />
          <Route path="/knowledge" element={<Navigate to="/knowledge/patterns" replace />} />
          <Route path="/resources/workers" element={<WorkerPoolsPage />} />
          <Route path="/resources/quotas" element={<QuotasPage />} />
          <Route path="/resources/artifacts" element={<ArtifactStoragePage />} />
          <Route path="/resources" element={<Navigate to="/resources/workers" replace />} />
          <Route path="/governance/approvals" element={<ApprovalsPage />} />
          <Route path="/governance/policies" element={<MetaStrategiesPage />} />
          <Route path="/governance/audit-logs" element={<AuditLogsPage />} />
          <Route path="/governance/adapters" element={<PluginRegistryPage />} />
          {/* P7a Core 卫生守卫：Core 目录不得出现具体产品名（positioning §10.1/§10.2） */}
          <Route path="/governance/core-hygiene" element={<CoreHygienePage />} />
          <Route path="/components" element={<ComponentsPage />} />
          <Route path="/governance" element={<Navigate to="/governance/approvals" replace />} />
          <Route path="/admin/models" element={<ModelProfilesPage />} />
          <Route path="/admin/organizations" element={<OrganizationsPage />} />
          <Route path="/admin/users" element={<UsersPage />} />
          <Route path="/admin/roles" element={<RolesPage />} />
          <Route path="/admin/integrations" element={<IntegrationsPage />} />
          <Route path="/admin/settings" element={<SettingsPage />} />
          <Route path="/admin" element={<Navigate to="/admin/models" replace />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </Suspense>
  );
}
