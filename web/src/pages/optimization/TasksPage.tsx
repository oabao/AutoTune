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
  Collapse,
  message,
  Typography,
} from 'antd';
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { api } from '../../api/client';
import type {
  CreateTaskRequest,
  GenerationLimits,
  OptimizationTask,
  Program,
  SearchStrategy,
} from '../../api/types';
import { programTarget, taskObjectLabel } from './taskObject';
import StatusTag from '../../components/StatusTag';

const { Text } = Typography;

function formatTime(iso?: string) {
  if (!iso) return '-';
  return new Date(iso).toLocaleString('zh-CN', { hour12: false });
}

/**
 * 搜索策略说明文案 —— 每一句都对应 internal/optimizer/search.go 的真实实现，不是教科书定义。
 *
 * - Grid 是**对角采样**，不是全组合网格：第 i 个候选的每个参数都取同一个归一化位置
 *   i/(n−1)（n 为候选数），因此 n 个候选永远只生成 n 个点（不随参数个数爆炸），
 *   首尾两点正好覆盖区间上下界；代价是只覆盖「所有参数同比例变化」这条对角线，
 *   参数之间的不同组合测不到。
 * - Random 是每个参数**独立**均匀采样：整数在 [Min, Max] 内均匀取整、float 均匀、
 *   boolean 掷硬币、enum 等概率挑一个；候选之间无关联、不利用历史结果。
 * - auto 表示用户没有偏好，算法由「策略进化」（Meta-Optimizer 的 ACTIVE 策略）决定，
 *   没有 ACTIVE 策略时用 grid。
 *
 * 改 search.go 的采样逻辑时必须同步改这里的文案，否则界面又开始骗人
 * （optimizer 包的 TestGridSearchIsDiagonalNotCartesian 钉住了上述行为）。
 */
const STRATEGY_HINTS: Record<SearchStrategy, string> = {
  auto: '跟随「策略进化」当前选出的算法（还没有就先用 Grid）。你没有特别判断时选这个。',
  grid: '对角采样：第 i 个候选的所有参数都取同一个位置 i/(n−1)（整数/浮点参数的候选首尾正好是上下界），只走「参数同比例变化」这一条线，测不到参数组合。适合参数少、想先看整体趋势。',
  random:
    '每个候选的每个参数在范围内独立随机取（整数均匀取整、布尔掷硬币、枚举等概率挑一个），候选之间没有关联。适合参数多、范围大、或怀疑参数互相影响时撒网。',
};

/**
 * 产出量配置的默认值 —— 必须与后端 internal/optimizer.DefaultGenerationLimits() 一致。
 *
 * 界面把默认值**显示出来**（而不是留空）是刻意的：这两个下限就是「防模型偷懒」的开关，
 * 用户需要知道当前生效的是 2~8 个候选 / 2~4 条假设，否则「模型只给了我 1 个候选」
 * 这件事依然无从判断。
 */
const DEFAULT_GENERATION_LIMITS: Required<GenerationLimits> = {
  candidates_per_round_min: 2,
  candidates_per_round_max: 8,
  hypotheses_min: 2,
  hypotheses_max: 4,
};

/**
 * 搜索策略在折叠态下的唯一一句说明（客户明确要求的文案口径）。
 *
 * 为什么这句话必须放在折叠区**外面**：搜索策略已降级为高级选项，用户默认看到的是
 * 「模型在生成候选」这件事；若连这句话也藏起来，界面上就只剩一个「高级选项」，
 * 用户会以为要自己选一个算法才能开始 —— 而实际上不选（auto）才是推荐做法。
 */
const ADVANCED_SUMMARY = '候选由模型根据历史实验结果生成；规则采样仅在模型不可用时兜底。';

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
    { title: '程序', dataIndex: 'program_name', render: (_: string, task: OptimizationTask) => taskObjectLabel(task) },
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

/** 区间型配置项的通用校验：返回错误文案，合法时返回 null。 */
function validateRange(label: string, min: number, max: number, ceiling: number): string | null {
  if (min < 1) return `${label}的下限至少为 1`;
  if (min > max) return `${label}的下限 ${min} 不能大于上限 ${max}（下限必须 ≤ 上限）`;
  if (max > ceiling) return `${label}的上限不能超过 ${ceiling}`;
  return null;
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
  const [strategy, setStrategy] = useState<SearchStrategy>('auto');
  const [rounds, setRounds] = useState<number>(3);
  // 产出量上下限：单独一组 state，默认值即后端默认值（见 DEFAULT_GENERATION_LIMITS）。
  const [limits, setLimits] = useState<Required<GenerationLimits>>(DEFAULT_GENERATION_LIMITS);

  const program = programs.find((p) => p.id === programId);

  const patchLimits = (patch: Partial<GenerationLimits>) => {
    setLimits((prev) => ({ ...prev, ...patch }));
  };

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
    // 前端先拦一次：后端也会拒绝（400），但等到请求回来才报错，用户已经填完整个表单了。
    const rangeError =
      validateRange(
        '每轮候选数',
        limits.candidates_per_round_min,
        limits.candidates_per_round_max,
        64,
      ) ??
      validateRange('假设数量', limits.hypotheses_min, limits.hypotheses_max, 16);
    if (rangeError) {
      message.warning(rangeError);
      return;
    }
    onSubmit({
      ...programTarget(program.id),
      goal: {
        minimize,
        constraints: [
          { metric: 'throughput', operator: '>=', value: throughputFloor },
        ],
        max_experiments: budget,
      },
      search_strategy: strategy,
      rounds,
      generation_limits: limits,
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
          <div>
            <Text type="secondary" style={{ display: 'block', marginTop: 6, fontSize: 12, lineHeight: '18px' }}>
              整个任务最多跑多少次实验（总预算），会按轮数分配；每轮具体测几个见下方「高级选项」。
            </Text>
          </div>
        </div>

        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>Benchmark 轮次</div>
          <InputNumber min={1} max={10} value={rounds} onChange={(v) => setRounds(v ?? 3)} addonAfter="轮" />
        </div>

        {/*
          搜索策略与产出量上下限都降级为「高级选项」（客户要求）：
          - 默认 auto，不选也能跑，默认行为由策略进化决定；
          - 折叠态**只**显示一句说明（ADVANCED_SUMMARY），不摆任何控件；
          - 展开后才出现 Radio + 算法说明 + 数量区间。
          ⚠️ 不许把选择器删掉：客户明确说的是「降级为高级选项」，不是移除。
        */}
        <div>
          <Text type="secondary" style={{ display: 'block', fontSize: 12, lineHeight: '18px' }}>
            {ADVANCED_SUMMARY}
          </Text>
          <Collapse
            size="small"
            style={{ marginTop: 8 }}
            items={[
              {
                key: 'advanced',
                // 折叠时也把「这里能配什么」写进标题：标签是控件的名字，不是说明文案，
                // 这样既守住了「折叠态只显示一句话」，配置项也不会变成藏起来的开关。
                label: '高级选项：搜索策略 / 每轮候选数 / 假设数量',
                children: (
                  <Space direction="vertical" size={16} style={{ width: '100%' }}>
                    <div>
                      <div style={{ marginBottom: 8, fontWeight: 500 }}>搜索策略（仅影响规则兜底采样）</div>
                      <Radio.Group value={strategy} onChange={(e) => setStrategy(e.target.value as SearchStrategy)}>
                        <Radio.Button value="auto">自动</Radio.Button>
                        <Radio.Button value="grid">Grid</Radio.Button>
                        <Radio.Button value="random">Random</Radio.Button>
                      </Radio.Group>
                      {/* 说明必须跟在选择器旁边，且用真实行为描述：
                          只给两个算法名、不说什么意思，用户只能靠猜（这正是本次要修的问题）。 */}
                      <div style={{ marginTop: 8 }}>
                        <Text type="secondary" style={{ display: 'block', fontSize: 12, lineHeight: '18px' }}>
                          {STRATEGY_HINTS[strategy]}
                        </Text>
                        <Text type="secondary" style={{ display: 'block', marginTop: 6, fontSize: 12, lineHeight: '18px' }}>
                          模型可用时，候选由模型按性能证据生成；这里的算法只决定模型不可用 / 生成失败时的兜底采样，实际用了哪个会写进任务事件。
                        </Text>
                      </div>
                    </div>

                    <div>
                      <div style={{ marginBottom: 8, fontWeight: 500 }}>每轮候选数</div>
                      <Space align="center">
                        <InputNumber
                          min={1}
                          max={64}
                          value={limits.candidates_per_round_min}
                          onChange={(v) => patchLimits({ candidates_per_round_min: v ?? DEFAULT_GENERATION_LIMITS.candidates_per_round_min })}
                        />
                        <span>~</span>
                        <InputNumber
                          min={1}
                          max={64}
                          value={limits.candidates_per_round_max}
                          onChange={(v) => patchLimits({ candidates_per_round_max: v ?? DEFAULT_GENERATION_LIMITS.candidates_per_round_max })}
                        />
                        <span>个</span>
                      </Space>
                      <Text type="secondary" style={{ display: 'block', marginTop: 6, fontSize: 12, lineHeight: '18px' }}>
                        模型每轮至少要给出下限个候选：给少了不算完事，平台会用规则采样补到下限，并在任务事件里写明补了几个
                        （补出来的候选照样要跑完整实验与评价，不会被直接采纳）。上限同时约束「预算 ÷ 轮数」算出的每轮目标数，防止单轮把预算一次跑穿。
                      </Text>
                    </div>

                    <div>
                      <div style={{ marginBottom: 8, fontWeight: 500 }}>假设数量</div>
                      <Space align="center">
                        <InputNumber
                          min={1}
                          max={16}
                          value={limits.hypotheses_min}
                          onChange={(v) => patchLimits({ hypotheses_min: v ?? DEFAULT_GENERATION_LIMITS.hypotheses_min })}
                        />
                        <span>~</span>
                        <InputNumber
                          min={1}
                          max={16}
                          value={limits.hypotheses_max}
                          onChange={(v) => patchLimits({ hypotheses_max: v ?? DEFAULT_GENERATION_LIMITS.hypotheses_max })}
                        />
                        <span>条</span>
                      </Space>
                      <Text type="secondary" style={{ display: 'block', marginTop: 6, fontSize: 12, lineHeight: '18px' }}>
                        假设少于下限时先让模型重试一次；仍不足会明确告知并按实际条数继续 —— 平台不会替你编造假设。超过上限的部分会被截断。
                      </Text>
                    </div>
                  </Space>
                ),
              },
            ]}
          />
        </div>
      </Space>
    </Drawer>
  );
}
