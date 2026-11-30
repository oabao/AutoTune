import { Card, Col, Row, Tag, Space, Button, Tabs, Table, Typography, message } from 'antd';
import { useQuery, useQueries } from '@tanstack/react-query';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { api } from '../../api/client';
import StatusTag from '../../components/StatusTag';
import { PlusOutlined, ExperimentOutlined } from '@ant-design/icons';
import type { ProgramVersionInfo } from '../../api/types';

const { Text } = Typography;

function formatTime(t: string): string {
  const d = new Date(t);
  return isNaN(d.getTime()) ? t : d.toLocaleString();
}

export default function ProjectsPage() {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const tabParam = searchParams.get('tab');
  const activeTab =
    tabParam === 'versions' || tabParam === 'adapters' || tabParam === 'components'
      ? tabParam
      : 'programs';

  const { data } = useQuery({ queryKey: ['programs'], queryFn: api.listPrograms });
  const programs = data?.programs ?? [];

  // 版本页签：为每个程序拉取其版本列表。
  const versionQueries = useQueries({
    queries: programs.map((p) => ({
      queryKey: ['program-versions', p.id],
      queryFn: () => api.listVersions(p.id),
      enabled: activeTab === 'versions',
    })),
  });

  // 组件页签：为每个程序拉取自动发现报告（模块/能力/限制）。
  const discoveryQueries = useQueries({
    queries: programs.map((p) => ({
      queryKey: ['discovery', p.id],
      queryFn: () => api.getDiscovery(p.id),
      enabled: activeTab === 'components',
    })),
  });

  const adaptersQuery = useQuery({
    queryKey: ['adapters'],
    queryFn: () => api.listAdapters(),
    enabled: activeTab === 'adapters',
  });

  const versions: (ProgramVersionInfo & { program_name: string })[] = programs.flatMap((p, i) =>
    (versionQueries[i]?.data?.versions ?? []).map((v) => ({ ...v, program_name: p.name })),
  );
  const adapters = adaptersQuery.data?.adapters ?? [];

  const components = programs.map((p, i) => ({
    program_id: p.id,
    program_name: p.name,
    module: discoveryQueries[i]?.data?.module ?? '-',
    capabilities: discoveryQueries[i]?.data?.capabilities ?? [],
    limitations: discoveryQueries[i]?.data?.limitations ?? [],
  }));

  const componentColumns = [
    { title: '程序', dataIndex: 'program_name', render: (n: string) => <Text strong>{n}</Text> },
    {
      title: '模块',
      dataIndex: 'module',
      render: (m: string) => <Text className="mono" type="secondary">{m || '-'}</Text>,
    },
    {
      title: '能力组件',
      dataIndex: 'capabilities',
      render: (caps: string[]) => (
        <Space wrap size={4}>
          {caps.map((c) => (
            <Tag key={c} color="blue">{c}</Tag>
          ))}
        </Space>
      ),
    },
    {
      title: '限制',
      dataIndex: 'limitations',
      render: (lims: string[]) =>
        lims.length === 0 ? (
          <Text type="secondary">-</Text>
        ) : (
          <Space wrap size={4}>
            {lims.map((l) => (
              <Tag key={l} color="orange">{l}</Tag>
            ))}
          </Space>
        ),
    },
  ];

  const versionColumns = [
    { title: '程序', dataIndex: 'program_name', render: (n: string) => <Text strong>{n}</Text> },
    {
      title: '程序 ID',
      dataIndex: 'program_id',
      render: (id: string) => <Text className="mono" type="secondary">{id}</Text>,
    },
    {
      title: '版本名',
      dataIndex: 'version_name',
      render: (v: string) => <Text className="mono">{v || '-'}</Text>,
    },
    {
      title: '源码版本',
      dataIndex: 'source_revision',
      render: (v: string) => <Text className="mono" type="secondary">{v || '-'}</Text>,
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      width: 200,
      render: (t: string) => (
        <Text className="mono" style={{ fontSize: 12 }}>
          {formatTime(t)}
        </Text>
      ),
    },
  ];

  const adapterColumns = [
    {
      title: '适配器 ID',
      dataIndex: 'adapter_id',
      render: (n: string) => (
        <Text className="mono" strong>
          {n}
        </Text>
      ),
    },
    { title: '类型', dataIndex: 'type', render: (t: string) => <Tag>{t}</Tag> },
    {
      title: '版本',
      dataIndex: 'version',
      render: (v: string) => <Text className="mono">{v}</Text>,
    },
    {
      title: 'SDK 版本',
      dataIndex: 'sdk_version',
      render: (v: string) => <Text className="mono">{v}</Text>,
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 120,
      render: (s: string) => (
        <Tag color={s === 'enabled' ? 'green' : s === 'disabled' ? 'default' : 'red'}>{s}</Tag>
      ),
    },
  ];

  const programsPane = (
    <Row gutter={16}>
      {programs.map((p) => (
        <Col span={8} key={p.id}>
          <Card
            hoverable
            title={
              <Space>
                <StatusTag status={p.status} />
                <span>{p.name}</span>
              </Space>
            }
            onClick={() => navigate(`/projects/demo/programs/${p.id}`)}
          >
            <Space direction="vertical" size={8} style={{ width: '100%' }}>
              <div>
                <Tag>{p.language}</Tag>
                <Tag>{p.adapter}</Tag>
              </div>
              <div style={{ color: '#93a3bd', fontSize: 12 }}>
                优化目标：{p.minimize.join(' + ')}
              </div>
              <Button
                size="small"
                icon={<ExperimentOutlined />}
                onClick={(e) => {
                  e.stopPropagation();
                  navigate(`/optimization/tasks?new=1`);
                }}
              >
                发起优化
              </Button>
            </Space>
          </Card>
        </Col>
      ))}
    </Row>
  );

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">项目 Projects</h2>
          <p className="page-subtitle">接入的被优化程序（ControlPlane §4.2 / §4.3）及版本、适配器注册信息。</p>
        </div>
        <Button
          type="primary"
          icon={<PlusOutlined />}
          onClick={() => message.info('接入程序功能将在后续阶段开放（Phase 2）')}
        >
          接入程序
        </Button>
      </div>

      <Tabs
        activeKey={activeTab}
        onChange={(key) => setSearchParams(key === 'programs' ? {} : { tab: key })}
        items={[
          { key: 'programs', label: '程序 Programs', children: programsPane },
          {
            key: 'versions',
            label: '版本 Versions',
            children: (
              <Card>
                <Table
                  rowKey="id"
                  loading={activeTab === 'versions' && versionQueries.some((q) => q.isLoading)}
                  columns={versionColumns}
                  dataSource={versions}
                  pagination={false}
                  locale={{ emptyText: '暂无版本（程序接入后自动创建版本）' }}
                />
              </Card>
            ),
          },
          {
            key: 'adapters',
            label: '适配器 Adapters',
            children: (
              <Card>
                <Table
                  rowKey="adapter_id"
                  loading={adaptersQuery.isLoading}
                  columns={adapterColumns}
                  dataSource={adapters}
                  pagination={false}
                />
              </Card>
            ),
          },
          {
            key: 'components',
            label: '组件 Components',
            children: (
              <Card>
                <Table
                  rowKey="program_id"
                  loading={activeTab === 'components' && discoveryQueries.some((q) => q.isLoading)}
                  columns={componentColumns}
                  dataSource={components}
                  pagination={false}
                />
              </Card>
            ),
          },
        ]}
      />
    </div>
  );
}
