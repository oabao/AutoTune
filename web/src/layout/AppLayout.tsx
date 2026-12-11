import { Suspense, useMemo, useState } from 'react';
import { Layout, Menu, Button, Space, Tag, Tooltip, Dropdown } from 'antd';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api } from '../api/client';
import { useAuth } from '../auth/AuthContext';
import { can } from '../auth/permissions';
import PageLoading from '../components/PageLoading';
import {
  DashboardOutlined,
  ProjectOutlined,
  ExperimentOutlined,
  DatabaseOutlined,
  ClusterOutlined,
  SafetyOutlined,
  SettingOutlined,
  PlusOutlined,
  MenuFoldOutlined,
  MenuUnfoldOutlined,
  UserOutlined,
  LogoutOutlined,
} from '@ant-design/icons';
import type { MenuProps } from 'antd';

const { Sider, Header, Content } = Layout;

// 导航分组。「大屏监控」已合并进「总览 Overview」（进化星图区块），不再单独占一个菜单项。
const NAV_GROUPS: MenuProps['items'] = [
  {
    key: '/',
    icon: <DashboardOutlined />,
    label: '总览 Overview',
  },
  {
    key: 'projects',
    icon: <ProjectOutlined />,
    label: '项目 Projects',
    children: [
      { key: '/projects', label: '程序 Program' },
      { key: '/projects?tab=versions', label: '版本 Versions' },
      { key: '/projects?tab=components', label: '组件 Components' },
      { key: '/projects?tab=adapters', label: '适配器 Adapters' },
    ],
  },
  {
    key: 'optimization',
    icon: <ExperimentOutlined />,
    label: '优化 Optimization',
    children: [
      { key: '/optimization/tasks', label: '任务 Tasks' },
      { key: '/optimization/candidates', label: '候选 Candidates' },
      { key: '/optimization/experiments', label: '实验 Experiments' },
      { key: '/optimization/results', label: '结果 Results' },
    ],
  },
  {
    key: 'knowledge',
    icon: <DatabaseOutlined />,
    label: '知识库 Knowledge',
    children: [
      { key: '/knowledge/patterns', label: '优化模式 Patterns' },
      { key: '/knowledge/issues', label: '性能问题 Issues' },
      { key: '/knowledge/history', label: '实验历史 History' },
      { key: '/knowledge/strategies', label: '策略库 Strategy' },
    ],
  },
  {
    key: 'resources',
    icon: <ClusterOutlined />,
    label: '资源中心 Resource',
    children: [
      { key: '/resources/workers', label: 'Worker 池' },
      { key: '/resources/quotas', label: '计算配额' },
      { key: '/resources/artifacts', label: '产物存储' },
    ],
  },
  {
    key: 'governance',
    icon: <SafetyOutlined />,
    label: '治理 Governance',
    children: [
      { key: '/governance/approvals', label: '审批 Approvals' },
      { key: '/governance/policies', label: '策略 Policies' },
      { key: '/governance/audit-logs', label: '审计日志 Audit Logs' },
      { key: '/governance/adapters', label: '插件管理 Plugins' },
      { key: '/governance/core-hygiene', label: 'Core 卫生 Core Hygiene' },
      { key: '/components', label: '前端组件陈列' },
    ],
  },
  {
    key: 'admin',
    icon: <SettingOutlined />,
    label: '管理 Administration',
    children: [
      { key: '/admin/models', label: '模型配置 Models' },
      { key: '/admin/organizations', label: '组织 Organizations' },
      { key: '/admin/users', label: '用户 Users' },
      { key: '/admin/roles', label: '角色 Roles' },
      { key: '/admin/integrations', label: '集成 Integrations' },
      { key: '/admin/settings', label: '平台设置 Settings' },
    ],
  },
];

const ROLE_LABELS: Record<string, string> = {
  organization_admin: '组织管理员',
  project_owner: '项目负责人',
  developer: '开发者',
  performance_engineer: '性能工程师',
  approver: '审批人',
  auditor: '审计员',
  viewer: '访客',
};

// 路由 → 展开的父菜单 key（用于高亮/展开当前分组）。
function parentKeyOf(pathname: string): string {
  if (pathname.startsWith('/projects')) return 'projects';
  if (pathname.startsWith('/optimization')) return 'optimization';
  if (pathname.startsWith('/knowledge')) return 'knowledge';
  if (pathname.startsWith('/resources')) return 'resources';
  if (pathname.startsWith('/governance') || pathname === '/components') return 'governance';
  if (pathname.startsWith('/admin')) return 'admin';
  return '/';
}

// 按角色过滤菜单：管理组仅对可管理模型/插件的角色可见（后端 RequirePermission 仍兜底）。
function filterNavGroups(role: string): MenuProps['items'] {
  if (!role) return NAV_GROUPS;
  return (NAV_GROUPS ?? []).filter((g) => {
    if (!g) return false;
    const key = (g as { key?: string }).key;
    return key !== 'admin' || can(role, 'manage_models');
  });
}

export default function AppLayout() {
  const [collapsed, setCollapsed] = useState(false);
  const navigate = useNavigate();
  const location = useLocation();
  const { user, logout } = useAuth();
  const role = user?.role ?? '';

  const { data: cfg } = useQuery({ queryKey: ['config'], queryFn: api.getConfig });
  const llmActive = cfg?.llm_mode === 'llm';
  const defaultModel = cfg?.roles?.find((r) => r.role === 'default')?.model;

  const navGroups = useMemo(() => filterNavGroups(role), [role]);

  const userMenuItems: MenuProps['items'] = useMemo(
    () => [{ key: 'logout', icon: <LogoutOutlined />, label: '退出登录' }],
    [],
  );

  const selectedKey = useMemo(() => {
    if (location.pathname.startsWith('/optimization/tasks')) return '/optimization/tasks';
    if (location.pathname.startsWith('/optimization/candidates')) return '/optimization/candidates';
    if (location.pathname.startsWith('/optimization/experiments')) return '/optimization/experiments';
    if (location.pathname.startsWith('/optimization/results')) return '/optimization/results';
    if (location.pathname.startsWith('/projects')) return '/projects';
    return location.pathname;
  }, [location.pathname]);

  return (
    <Layout style={{ minHeight: '100vh' }}>
      <Sider
        width={232}
        collapsed={collapsed}
        collapsible
        trigger={null}
        style={{ borderRight: '1px solid #1a2540' }}
      >
        <div
          style={{
            height: 56,
            display: 'flex',
            alignItems: 'center',
            gap: 8,
            padding: '0 16px',
            borderBottom: '1px solid #1a2540',
          }}
        >
          <div
            style={{
              width: 26,
              height: 26,
              borderRadius: 6,
              background: 'linear-gradient(135deg,#3b82f6,#2dd4bf)',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              fontWeight: 700,
              color: '#06121f',
              fontSize: 13,
              flexShrink: 0,
            }}
          >
            R
          </div>
          {!collapsed && (
            <span style={{ fontWeight: 600, fontSize: 15, color: '#e6edf7', whiteSpace: 'nowrap' }}>
              RSI Platform
            </span>
          )}
        </div>
        <Menu
          theme="dark"
          mode="inline"
          items={navGroups}
          selectedKeys={[selectedKey]}
          defaultOpenKeys={[parentKeyOf(location.pathname)]}
          onClick={({ key }) => {
            if (key.startsWith('/')) navigate(key);
          }}
          style={{ borderRight: 'none', paddingTop: 8 }}
        />
      </Sider>

      <Layout>
        <Header
          style={{
            height: 56,
            padding: '0 16px',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            borderBottom: '1px solid #1a2540',
          }}
        >
          <Button
            type="text"
            icon={collapsed ? <MenuUnfoldOutlined /> : <MenuFoldOutlined />}
            onClick={() => setCollapsed((c) => !c)}
          />
          <Space size={12}>
            <Tooltip
              title={
                llmActive
                  ? `LLM 多 Agent 模式（${defaultModel ?? '多角色路由'}）`
                  : '未配置 LLM，使用规则化搜索兜底'
              }
            >
              <Tag color={llmActive ? 'green' : 'default'} style={{ marginInlineEnd: 0 }}>
                {llmActive ? 'LLM Agent' : '规则化搜索'}
              </Tag>
            </Tooltip>
            {user && (
              <Dropdown
                menu={{
                  items: userMenuItems,
                  onClick: ({ key }) => {
                    if (key === 'logout') logout();
                  },
                }}
                placement="bottomRight"
              >
                <span
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 8,
                    cursor: 'pointer',
                  }}
                  title={user.org_id}
                >
                  <UserOutlined style={{ color: '#93a3bd' }} />
                  <span style={{ color: '#e6edf7' }}>{user.name}</span>
                  <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                    {ROLE_LABELS[user.role] ?? user.role}
                  </Tag>
                </span>
              </Dropdown>
            )}
            {can(role, 'create_task') && (
              <Button
                type="primary"
                icon={<PlusOutlined />}
                onClick={() => navigate('/optimization/tasks?new=1')}
              >
                新建优化任务
              </Button>
            )}
          </Space>
        </Header>
        <Content style={{ overflow: 'auto', height: 'calc(100vh - 56px)' }}>
          {/* 路由级懒加载兜底：切换页面时保留 Sider/Header 不闪烁，只有内容区显示加载态 */}
          <Suspense fallback={<PageLoading />}>
            <Outlet />
          </Suspense>
        </Content>
      </Layout>
    </Layout>
  );
}
