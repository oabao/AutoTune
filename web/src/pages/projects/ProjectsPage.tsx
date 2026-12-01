import { useCallback, useState } from 'react';
import { Card, Col, Row, Tag, Space, Button, Tabs, Table, Typography, message, Popconfirm } from 'antd';
import { useQuery, useQueries, useMutation, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { api } from '../../api/client';
import StatusTag from '../../components/StatusTag';
import { PlusOutlined, ExperimentOutlined, EditOutlined, DeleteOutlined, CheckCircleOutlined } from '@ant-design/icons';
import type { Program, ProgramVersionInfo, UpsertProgramRequest } from '../../api/types';
import ProgramFormDrawer, { summarizeEnvironments, summarizeLoadMatrix } from './ProgramFormDrawer';

const { Text } = Typography;

function formatTime(t: string): string {
  const d = new Date(t);
  return isNaN(d.getTime()) ? t : d.toLocaleString();
}

export default function ProjectsPage() {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const tabParam = searchParams.get('tab');
  const activeTab =
    tabParam === 'versions' || tabParam === 'adapters' || tabParam === 'components'
      ? tabParam
      : 'programs';

  // 新增 / 编辑抽屉状态
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editingProgram, setEditingProgram] = useState<Program | null>(null);
  const [detailLoadingId, setDetailLoadingId] = useState<string | null>(null);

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

  // 适配器列表：适配器页签 + 新增/编辑抽屉的「适配器」下拉都要用，故始终加载。
  const adaptersQuery = useQuery({
    queryKey: ['adapters'],
    queryFn: () => api.listAdapters(),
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

  /* ------------------------------ 新增 / 编辑 ------------------------------ */

  const openCreate = useCallback(() => {
    setEditingProgram(null);
    setDrawerOpen(true);
  }, []);

  const openEdit = useCallback(async (program: Program) => {
    // 列表数据可能不含 environments / build_spec，缺失时拉一次详情再回填。
    if (program.environments && program.build_spec) {
      setEditingProgram(program);
      setDrawerOpen(true);
      return;
    }
    setDetailLoadingId(program.id);
    let detail: Program = program;
    try {
      const full = await api.getProgram(program.id);
      detail = { ...program, ...full };
    } catch {
      // 详情接口不可用（如后端未就绪）时回退到列表数据，不阻塞编辑。
    } finally {
      setDetailLoadingId(null);
    }
    setEditingProgram(detail);
    setDrawerOpen(true);
  }, []);

  const closeDrawer = useCallback(() => {
    setDrawerOpen(false);
    setEditingProgram(null);
  }, []);

  const saveMutation = useMutation({
    mutationFn: (vars: { id?: string; body: UpsertProgramRequest }) =>
      vars.id ? api.updateProgram(vars.id, vars.body) : api.createProgram(vars.body),
    onSuccess: (_res, vars) => {
      message.success(vars.id ? '程序已更新' : '程序已创建');
      setDrawerOpen(false);
      setEditingProgram(null);
      qc.invalidateQueries({ queryKey: ['programs'] });
    },
    onError: (e: Error) => message.error(e.message),
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteProgram(id),
    onSuccess: () => {
      message.success('程序已删除');
      qc.invalidateQueries({ queryKey: ['programs'] });
    },
    onError: (e: Error) => message.error(e.message),
  });

  /* --------------------------------- 列定义 -------------------------------- */

  const programColumns = [
    {
      title: '程序',
      dataIndex: 'name',
      render: (name: string, p: Program) => (
        <Space size={6}>
          <Button
            type="link"
            size="small"
            style={{ padding: 0 }}
            onClick={() => navigate(`/projects/demo/programs/${p.id}`)}
          >
            {name}
          </Button>
          {p.builtin && (
            <Tag color="gold" icon={<CheckCircleOutlined />} style={{ marginInlineEnd: 0 }}>
              内置
            </Tag>
          )}
        </Space>
      ),
    },
    {
      title: '程序 ID',
      dataIndex: 'id',
      render: (id: string) => (
        <Text className="mono" type="secondary" style={{ fontSize: 12 }}>
          {id}
        </Text>
      ),
    },
    {
      title: '语言 / 适配器',
      key: 'lang',
      render: (_: unknown, p: Program) => (
        <Space size={4} wrap>
          <Tag style={{ marginInlineEnd: 0 }}>{p.language}</Tag>
          <Tag color="blue" style={{ marginInlineEnd: 0 }}>
            {p.adapter_id ?? p.adapter}
          </Tag>
        </Space>
      ),
    },
    {
      title: '优化目标',
      dataIndex: 'minimize',
      render: (minimize: string[]) => (
        <Space size={4} wrap>
          {(minimize ?? []).map((m) => (
            <Tag key={m} color="purple" style={{ marginInlineEnd: 0 }}>
              {m}
            </Tag>
          ))}
        </Space>
      ),
    },
    {
      title: '执行环境',
      key: 'env',
      render: (_: unknown, p: Program) => {
        const summary = summarizeEnvironments(p.environments);
        if (summary.length === 0) return <Text type="secondary">未配置</Text>;
        return (
          <Space size={4} wrap>
            {summary.map((item) => (
              <Tag key={item} className="mono" style={{ marginInlineEnd: 0, fontSize: 11 }}>
                {item}
              </Tag>
            ))}
          </Space>
        );
      },
    },
    {
      title: '负载矩阵',
      key: 'matrix',
      width: 150,
      render: (_: unknown, p: Program) => {
        const caseCount = p.load_matrix?.cases?.length ?? 0;
        if (caseCount === 0) return <Text type="secondary">—</Text>;
        const worstCase = (p.load_matrix?.evaluation ?? 'weighted_mean') === 'worst_case';
        return (
          <Tag color={worstCase ? 'volcano' : 'cyan'} style={{ marginInlineEnd: 0, fontSize: 11 }}>
            {summarizeLoadMatrix(p.load_matrix)}
          </Tag>
        );
      },
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (s: string) => <StatusTag status={s} />,
    },
    {
      title: '操作',
      key: 'op',
      width: 200,
      render: (_: unknown, p: Program) => (
        <Space size={0}>
          <Button
            size="small"
            icon={<ExperimentOutlined />}
            type="link"
            onClick={() => navigate('/optimization/tasks?new=1')}
          >
            优化
          </Button>
          <Button
            size="small"
            type="link"
            icon={<EditOutlined />}
            loading={detailLoadingId === p.id}
            onClick={() => void openEdit(p)}
          >
            编辑
          </Button>
          {!p.builtin && (
            <Popconfirm
              title="删除该程序？"
              description="删除后其版本与关联任务将不可再用。"
              okText="删除"
              okButtonProps={{ danger: true }}
              cancelText="取消"
              onConfirm={() => deleteMutation.mutate(p.id)}
            >
              <Button size="small" type="link" danger icon={<DeleteOutlined />}>
                删除
              </Button>
            </Popconfirm>
          )}
        </Space>
      ),
    },
  ];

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

  // 程序页签：卡片总览 + 表格明细（含编辑/删除操作与环境摘要）。
  const programsPane = (
    <Space direction="vertical" size={16} style={{ width: '100%' }}>
      <Row gutter={16}>
        {programs.map((p) => (
          <Col span={8} key={p.id}>
            <Card
              hoverable
              title={
                <Space>
                  <StatusTag status={p.status} />
                  <span>{p.name}</span>
                  {p.builtin && <Tag color="gold">内置</Tag>}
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
                  优化目标：{(p.minimize ?? []).join(' + ') || '-'}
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

      <Card size="small" title="程序明细（执行环境 / 优化目标 / 编辑与删除）">
        <Table
          rowKey="id"
          size="small"
          loading={detailLoadingId !== null}
          columns={programColumns}
          dataSource={programs}
          pagination={false}
          locale={{ emptyText: '暂无程序，点击右上角「新增程序」接入你的程序' }}
        />
      </Card>
    </Space>
  );

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">项目 Projects</h2>
          <p className="page-subtitle">接入的被优化程序（ControlPlane §4.2 / §4.3）及版本、适配器注册信息。</p>
        </div>
        <Space>
          <Button
            icon={<ExperimentOutlined />}
            onClick={() => navigate('/optimization/tasks?new=1')}
          >
            发起优化
          </Button>
          <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>
            新增程序
          </Button>
        </Space>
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

      <ProgramFormDrawer
        open={drawerOpen}
        program={editingProgram}
        adapters={adapters}
        adaptersLoading={adaptersQuery.isLoading}
        submitting={saveMutation.isPending}
        onClose={closeDrawer}
        onSubmit={(body) => saveMutation.mutate({ id: editingProgram?.id, body })}
      />
    </div>
  );
}
