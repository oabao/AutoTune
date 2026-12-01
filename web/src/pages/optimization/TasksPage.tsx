import { useEffect, useMemo, useState } from 'react';
import {
  Card,
  Table,
  Button,
  Space,
  Drawer,
  Select,
  InputNumber,
  Checkbox,
  Radio,
  message,
  Typography,
} from 'antd';
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { api } from '../../api/client';
import type { CreateTaskRequest, OptimizationTask, Program } from '../../api/types';
import StatusTag from '../../components/StatusTag';

const { Text } = Typography;

function formatTime(iso?: string) {
  if (!iso) return '-';
  return new Date(iso).toLocaleString('zh-CN', { hour12: false });
}

export default function TasksPage() {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [params, setParams] = useSearchParams();
  const [drawerOpen, setDrawerOpen] = useState(false);

  // 响应 ?new=1 打开创建抽屉（支持在任务页内再次点击「新建」）。
  useEffect(() => {
    if (params.get('new') === '1') setDrawerOpen(true);
  }, [params]);

  const { data: tasks, isLoading, refetch } = useQuery({
    queryKey: ['tasks'],
    queryFn: api.listTasks,
  });
  const { data: programs } = useQuery({ queryKey: ['programs'], queryFn: api.listPrograms });

  // 响应 ?status= 过滤（总览卡片点击跳转时带入）。
  // 口径：RUNNING = 非终态；FAILED 含 CANCELLED（与总览卡「失败/取消」一致）；其余按状态精确匹配。
  const statusFilter = params.get('status');
  const filteredTasks = useMemo(() => {
    const all = tasks?.tasks ?? [];
    if (!statusFilter) return all;
    const TERMINAL = ['COMPLETED', 'FAILED', 'CANCELLED'];
    if (statusFilter === 'RUNNING') return all.filter((t) => !TERMINAL.includes(t.status));
    if (statusFilter === 'FAILED') return all.filter((t) => t.status === 'FAILED' || t.status === 'CANCELLED');
    return all.filter((t) => t.status === statusFilter);
  }, [tasks, statusFilter]);

  const createMut = useMutation({
    mutationFn: api.createTask,
    onSuccess: (res) => {
      message.success('任务已创建');
      setDrawerOpen(false);
      setParams({}, { replace: true });
      qc.invalidateQueries({ queryKey: ['tasks'] });
      navigate(`/optimization/tasks/${res.task_id}`);
    },
    onError: (e: Error) => message.error(e.message),
  });

  const columns = [
    { title: '任务 ID', dataIndex: 'task_id', render: (v: string) => <Text className="mono">{v}</Text> },
    { title: '程序', dataIndex: 'program_name' },
    { title: '优化目标', dataIndex: 'goal', render: (g: OptimizationTask['goal']) => (g?.minimize ?? []).join(' + ') },
    {
      title: '状态',
      dataIndex: 'status',
      render: (s: string) => <StatusTag status={s} />,
    },
    { title: '开始时间', dataIndex: 'started_at', render: formatTime },
    {
      title: '操作',
      key: 'op',
      render: (_: unknown, r: OptimizationTask) => (
        <Button size="small" type="link" onClick={() => navigate(`/optimization/tasks/${r.task_id}`)}>
          打开工作台
        </Button>
      ),
    },
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">优化任务 Optimization Tasks</h2>
          <p className="page-subtitle">创建并跟踪一次完整的自动调优闭环（ControlPlane §6）。</p>
        </div>
        <Space>
          <Button icon={<ReloadOutlined />} onClick={() => refetch()}>
            刷新
          </Button>
          <Button type="primary" icon={<PlusOutlined />} onClick={() => setDrawerOpen(true)}>
            新建优化任务
          </Button>
        </Space>
      </div>

      <Card>
        <Table
          rowKey="task_id"
          loading={isLoading}
          columns={columns}
          dataSource={filteredTasks}
          pagination={{ pageSize: 20 }}
        />
      </Card>

      <CreateTaskDrawer
        open={drawerOpen}
        programs={programs?.programs ?? []}
        loading={createMut.isPending}
        onClose={() => {
          setDrawerOpen(false);
          setParams({}, { replace: true });
        }}
        onSubmit={(body) => createMut.mutate(body)}
      />
    </div>
  );
}

function CreateTaskDrawer({
  open,
  programs,
  loading,
  onClose,
  onSubmit,
}: {
  open: boolean;
  programs: Program[];
  loading: boolean;
  onClose: () => void;
  onSubmit: (body: CreateTaskRequest) => void;
}) {
  const [programId, setProgramId] = useState<string>();
  const [minimize, setMinimize] = useState<string[]>([]);
  const [throughputFloor, setThroughputFloor] = useState<number>(0);
  const [budget, setBudget] = useState<number>(8);
  const [strategy, setStrategy] = useState<'grid' | 'random'>('grid');
  const [rounds, setRounds] = useState<number>(3);

  const program = programs.find((p) => p.id === programId);

  const onSelectProgram = (id: string) => {
    setProgramId(id);
    const p = programs.find((x) => x.id === id);
    setMinimize(p?.minimize ?? []);
  };

  const submit = () => {
    if (!program) {
      message.warning('请先选择程序');
      return;
    }
    if (minimize.length === 0) {
      message.warning('请至少选择一个优化目标');
      return;
    }
    onSubmit({
      program_id: program.id,
      goal: {
        minimize,
        constraints: [
          { metric: 'throughput', operator: '>=', value: throughputFloor },
        ],
        max_experiments: budget,
      },
      search_strategy: strategy,
      rounds,
    });
  };

  return (
    <Drawer
      title="新建优化任务"
      width={520}
      open={open}
      onClose={onClose}
      extra={
        <Space>
          <Button onClick={onClose}>取消</Button>
          <Button type="primary" loading={loading} onClick={submit}>
            创建
          </Button>
        </Space>
      }
    >
      <Space direction="vertical" size={20} style={{ width: '100%' }}>
        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>目标程序</div>
          <Select
            style={{ width: '100%' }}
            placeholder="选择要优化的程序"
            value={programId}
            onChange={onSelectProgram}
            options={programs.map((p) => ({ value: p.id, label: p.name }))}
          />
        </div>

        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>优化目标（minimize）</div>
          <Checkbox.Group
            value={minimize}
            onChange={(v) => setMinimize(v as string[])}
            options={(program?.minimize ?? []).map((m) => ({ label: m, value: m }))}
          />
          {!program && <Text type="secondary">选择程序后自动带出其可优化指标。</Text>}
        </div>

        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>硬约束</div>
          <Space>
            <span>throughput ≥</span>
            <InputNumber value={throughputFloor} onChange={(v) => setThroughputFloor(v ?? 0)} />
          </Space>
        </div>

        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>实验预算</div>
          <InputNumber min={1} max={64} value={budget} onChange={(v) => setBudget(v ?? 8)} addonAfter="个候选" />
        </div>

        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>搜索策略</div>
          <Radio.Group value={strategy} onChange={(e) => setStrategy(e.target.value)}>
            <Radio.Button value="grid">Grid</Radio.Button>
            <Radio.Button value="random">Random</Radio.Button>
          </Radio.Group>
        </div>

        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>Benchmark 轮次</div>
          <InputNumber min={1} max={10} value={rounds} onChange={(v) => setRounds(v ?? 3)} addonAfter="轮" />
        </div>
      </Space>
    </Drawer>
  );
}
