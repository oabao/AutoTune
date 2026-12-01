import { Routes, Route, Navigate } from 'react-router-dom';
import RequireAuth from './auth/RequireAuth';
import AppLayout from './layout/AppLayout';
import LoginPage from './pages/LoginPage';
import ForbiddenPage from './pages/ForbiddenPage';
import OverviewPage from './pages/overview/OverviewPage';
import ProjectsPage from './pages/projects/ProjectsPage';
import ProgramPage from './pages/projects/ProgramPage';
import TasksPage from './pages/optimization/TasksPage';
import TaskWorkspace from './pages/optimization/TaskWorkspace';
import CandidatesPage from './pages/optimization/CandidatesPage';
import ExperimentsPage from './pages/optimization/ExperimentsPage';
import ResultsPage from './pages/optimization/ResultsPage';
import ModelProfilesPage from './pages/admin/ModelProfilesPage';
import OrganizationsPage from './pages/admin/OrganizationsPage';
import UsersPage from './pages/admin/UsersPage';
import RolesPage from './pages/admin/RolesPage';
import IntegrationsPage from './pages/admin/IntegrationsPage';
import SettingsPage from './pages/admin/SettingsPage';
import MetaStrategiesPage from './pages/knowledge/MetaStrategiesPage';
import PatternsPage from './pages/knowledge/PatternsPage';
import IssuesPage from './pages/knowledge/IssuesPage';
import HistoryPage from './pages/knowledge/HistoryPage';
import WorkerPoolsPage from './pages/resources/WorkerPoolsPage';
import QuotasPage from './pages/resources/QuotasPage';
import ArtifactStoragePage from './pages/resources/ArtifactStoragePage';
import ApprovalsPage from './pages/governance/ApprovalsPage';
import AuditLogsPage from './pages/governance/AuditLogsPage';
import PluginRegistryPage from './pages/governance/PluginRegistryPage';

export default function App() {
  return (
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
        <Route path="/" element={<OverviewPage />} />
        <Route path="/projects" element={<ProjectsPage />} />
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
  );
}
