import { useEffect, useMemo, useRef, useState } from 'react';
import { useParams } from 'react-router-dom';
import {
  Alert,
  Button,
  Card,
  Col,
  Descriptions,
  Empty,
  List,
  Row,
  Space,
  Switch,
  Table,
  Tag,
  Tooltip,
  Typography,
  Collapse,
  message,
} from 'antd';
import { DownloadOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import type {
  BarSeriesOption,
  EChartsOption,
  LineSeriesOption,
  ScatterSeriesOption,
} from '../../components/echartsSetup';
import { api, saveFile } from '../../api/client';
import type { Candidate, FinalCandidate, OptimizationTask } from '../../api/types';
import EChart from '../../components/EChart';
import EvolutionRing, { ReplayBar } from '../../components/EvolutionRing';
import DiffViewer from '../../components/DiffViewer';
import EvidencePanel from '../../components/EvidencePanel';
import GlassPanel from '../../components/GlassPanel';
import GlowRing from '../../components/GlowRing';
import StageRings from '../../components/StageRings';
import StatusTag from '../../components/StatusTag';
import MarkdownSummary from '../../components/MarkdownSummary';
import { useAnimatePreference, useTaskEvents } from '../../hooks/useTaskEvents';
import { usePrefersReducedMotion } from '../../hooks/usePrefersReducedMotion';
import { chartColors } from '../../theme';

const { Text, Title } = Typography;

const ROLE_LABEL: Record<string, string> = {
  planner: '规划',
  analyst: '分析',
  hypothesis: '假设',
  optimizer: '优化',
  experiment: '实验',
  evaluator: '评价',
  meta_optimizer: '元优化',
};

/** 任务终态：到达终态后不再订阅 SSE，只做历史回放。 */
const TERMINAL_STATUS = new Set(['COMPLETED', 'FAILED', 'CANCELLED']);

export default function TaskWorkspace() {
  const { taskId = '' } = useParams();
  const eventsEndRef = useRef<HTMLDivElement>(null);
  const eventsBoxRef = useRef<HTMLDivElement>(null);
  /** 实时动画开关（性能开关），持久化在 localStorage。 */
  const [animate, setAnimate] = useAnimatePreference();
  const reducedMotion = usePrefersReducedMotion();

  const { data: task, isFetching } = useQuery({
    queryKey: ['task', taskId],
    queryFn: () => api.getTask(taskId),
    refetchInterval: (q) => {
      const s = q.state.data?.status;
      const running = s && !TERMINAL_STATUS.has(s);
      return running ? 2000 : false;
    },
  });

  const status = task?.status ?? 'CREATED';
  const isTerminal = TERMINAL_STATUS.has(status);

  // 事件时间线：历史 API（落库事实）+ SSE（运行中实时增量）+ Task.events 兜底。
  const timeline = useTaskEvents(taskId, {
    live: Boolean(taskId) && !isTerminal,
    fallbackEvents: task?.events,
  });

  const { visibleEvents, atEnd, live } = timeline;
  const replayStatus = timeline.error !== null ? 'unknown' : timeline.loading ? 'loading' : timeline.playing ? 'running' : 'idle';

  // 事件列表自动跟随最新：只滚动「事件卡片自身」的滚动容器（scrollTop），
  // 绝不调用 scrollIntoView —— 那会连带滚动整个页面，把用户看圆环/图表的视线抢走。
  // 且仅当用户本来就贴在底部时才跟随；用户向上翻阅历史时不打扰。
  useEffect(() => {
    const box = eventsBoxRef.current;
    const end = eventsEndRef.current;
    if (!box || !end) return;
    const distanceToBottom = box.scrollHeight - box.scrollTop - box.clientHeight;
    // 首次渲染 scrollTop=0 时也算「在底部」（内容不满一屏的情况）
    if (distanceToBottom > 80 && box.scrollTop > 0) return;
    box.scrollTop = box.scrollHeight;
  }, [visibleEvents]);

  /**
   * 回放期间圆环不参与「任务终态」收尾着色 —— 否则回放到中途时会被强制显示全部完成。
   * 只有在跟随时间线末尾时才把真实状态交给圆环。
   */
  const ringStatus = atEnd ? status : '';

  /** 进化曲线的候选上限：回放中只展示「已评价过」的候选，跟随末尾时展示全部。 */
  const replayLimit = useMemo(() => {
    if (atEnd) return Number.POSITIVE_INFINITY;
    return visibleEvents.filter((e) => e.type === 'evaluation').length;
  }, [atEnd, visibleEvents]);

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 16 }}>
        <div>
          <Space align="center" size={12}>
            <Title level={4} style={{ margin: 0 }}>
              {task?.program_name ?? '优化任务'}
            </Title>
            {task && <StatusTag status={task.status} />}
            {isFetching && <Text type="secondary">同步中…</Text>}
          </Space>
          <div style={{ marginTop: 6, color: '#93a3bd' }}>
            <Text className="mono" type="secondary">
              {taskId}
            </Text>
            <span style={{ margin: '0 8px' }}>·</span>
            <span>模式：实验环境（不直接改生产）</span>
          </div>
        </div>

        {/* 性能开关：关闭后圆环静态展示最终状态，无脉冲 / 流动动画。 */}
        <Tooltip title="关闭后圆环静态展示最终状态（无脉冲 / 流动光效），偏好保存在本地">
          <Space size={8} align="center" style={{ paddingTop: 4 }}>
            <ThunderboltOutlined style={{ color: animate ? '#f59e0b' : '#64748b', fontSize: 14 }} />
            <Text type="secondary" style={{ fontSize: 12 }}>
              实时动画
            </Text>
            <Switch size="small" checked={animate} onChange={setAnimate} />
          </Space>
        </Tooltip>
      </div>

      {/* 失败/取消原因（原先在「优化进度」卡片里，卡片移除后移到这里，保证错误信息不丢） */}
      {task?.error && (
        <Alert
          type="error"
          showIcon
          style={{ marginTop: 12 }}
          message="任务异常"
          description={
            <span style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>{task.error}</span>
          }
        />
      )}

      {/* 进化圆环（主视觉）+ 回放控制条 */}
      <div style={{ marginTop: 16 }}>
        <GlassPanel
          title="RSI 进化圆环 Evolution Ring"
          actions={
            <Space size={6}>
              <Tag color={live ? 'cyan' : 'default'} style={{ marginInlineEnd: 0 }}>
                {live ? '实时' : '历史'}
              </Tag>
              <Tag color={atEnd ? 'green' : 'orange'} style={{ marginInlineEnd: 0 }}>
                {atEnd ? '已到末尾' : '回放中'}
              </Tag>
              <Text type="secondary" style={{ fontSize: 11.5 }}>数据源 {timeline.source}</Text>
            </Space>
          }
        >
          <EvolutionRing events={visibleEvents} status={ringStatus} animate={animate && !reducedMotion} atEnd={atEnd} live={live} />
          <div className="fe0-replay">
            <GlowRing label="事件回放" size={112} tone="blue" status={replayStatus}
              value={timeline.total > 0 ? visibleEvents.length : null} max={timeline.total}
              active={timeline.playing && !atEnd} animate={animate} />
            <div><ReplayBar timeline={timeline} /></div>
          </div>
          {timeline.error && (
            <Alert style={{ marginTop: 10 }} type="warning" showIcon
              message="历史事件加载失败，回放可能不完整" description={timeline.error} />
          )}
        </GlassPanel>
      </div>

      {/*
        四阶段进度（全局口径）：这里回答「平台四个阶段各自做到哪一步」，
        与上面的 EvolutionRing（本任务的 10 个运行态节点）是两个不同粒度的问题。
        放在圆环下方，让「本任务进度」与「平台阶段能力」相邻但语义分明的呈现。
      */}
      <Card
        size="small"
        title="四阶段进度 Stage Progress"
        style={{ marginTop: 16 }}
        extra={
          <Text type="secondary" style={{ fontSize: 11.5 }}>
            全局阶段口径（非本任务进度）
          </Text>
        }
      >
        <StageRings animate={animate} />
      </Card>

      {/* 进化曲线 + 事件流（左右分栏） */}
      <Row gutter={16} style={{ marginTop: 16 }}>
        <Col span={12}>
          <Card size="small" title="进化曲线 Evolution">
            <EvolutionCurve task={task} limit={replayLimit} />
          </Card>
        </Col>
        <Col span={12}>
          <Card
            size="small"
            title="Agent 事件流 Activity"
            extra={
              <Text type="secondary" style={{ fontSize: 11.5 }}>
                {`回放 ${visibleEvents.length} / ${timeline.total}`}
              </Text>
            }
            styles={{ body: { padding: 0 } }}
          >
            <div ref={eventsBoxRef} style={{ maxHeight: 300, overflow: 'auto', padding: 12 }}>
              {visibleEvents.length === 0 ? (
              <Empty
                description={timeline.loading ? '读取历史事件…' : '暂无事件（等待实验推进）'}
                image={Empty.PRESENTED_IMAGE_SIMPLE}
              />
            ) : (
              <div>
                {visibleEvents.map((e, i) => (
                  <div className="agent-event" key={`${e.seq}-${i}`}>
                    <Tag color="blue" style={{ height: 'fit-content', marginTop: 2 }}>
                      {ROLE_LABEL[e.role] ?? e.role}
                    </Tag>
                    <div style={{ flex: 1, fontSize: 12.5 }}>
                      <div style={{ color: '#e6edf7' }}>{e.message}</div>
                      <div style={{ color: '#64748b' }}>
                        {e.round ? `第 ${e.round} 轮 · ` : ''}
                        {new Date(e.at).toLocaleTimeString('zh-CN', { hour12: false })}
                      </div>
                    </div>
                  </div>
                ))}
                <div ref={eventsEndRef} />
              </div>
            )}
            </div>
          </Card>
        </Col>
      </Row>

      {/* 最终方案（采纳候选 + 导出） */}
      <FinalPlanCard taskId={taskId} task={task} />

      {/* 目标 / 约束 */}
      <Row gutter={16} style={{ marginTop: 16 }}>
        <Col span={12}>
          <Card size="small" title="优化目标 Goal">
            <Descriptions column={1} size="small" colon={false}>
              <Descriptions.Item label="最小化">
                {(task?.goal.minimize ?? []).map((m) => (
                  <Tag key={m} color="blue">
                    {m}
                  </Tag>
                ))}
              </Descriptions.Item>
              <Descriptions.Item label="实验预算">{task?.goal.max_experiments ?? '-'} 个候选</Descriptions.Item>
            </Descriptions>
          </Card>
        </Col>
        <Col span={12}>
          <Card size="small" title="约束 Constraints">
            <Descriptions column={1} size="small" colon={false}>
              {(task?.goal.constraints ?? []).map((c, i) => (
                <Descriptions.Item key={i} label={c.metric}>
                  <Text className="mono">
                    {c.operator} {c.value}
                  </Text>
                </Descriptions.Item>
              ))}
              {(!task?.goal.constraints?.length && <Descriptions.Item label="正确性">REQUIRED（强制门禁）</Descriptions.Item>)}
            </Descriptions>
          </Card>
        </Col>
      </Row>

      {/* 优化进度 Steps 已移除：与顶部圆环流水线信息重复，且占地大。错误信息改在页头展示。 */}

      {/* AI 分析 + 当前假设 */}
      <Card size="small" title="AI 分析 Analysis" style={{ marginTop: 16 }} styles={{ body: { maxHeight: 300, overflow: 'auto' } }}>
        {task?.hypothesis ? (
          <div>
            <Text type="secondary">当前假设（Current Hypothesis）</Text>
            <div style={{ marginTop: 8, padding: 12, background: '#0f172a', borderRadius: 8 }}>
              <MarkdownSummary text={task.hypothesis} expandLabel="展开完整假设" summaryLines={4} />
            </div>
          </div>
        ) : (
          <Empty description="等待 AI 分析产出假设" image={Empty.PRESENTED_IMAGE_SIMPLE} />
        )}
      </Card>

      {/* 候选 + 实验 */}
      <Row gutter={16} style={{ marginTop: 16 }}>
        <Col span={14}>
          <CandidatePanel task={task} />
        </Col>
        <Col span={10}>
          <ExperimentPanel task={task} />
        </Col>
      </Row>

      {/* 性能对比图 */}
      <Card size="small" title="候选性能对比 Performance" style={{ marginTop: 16 }}>
        <PerformanceChart task={task} />
      </Card>
    </div>
  );
}

/**
 * 进化曲线：候选指标随「进化推进」的变化 + 历史最优包络 + 基线参考线。
 *
 * 回放期间（limit 有限）只画已经评价过的候选，让曲线与圆环回放进度保持一致。
 */
function EvolutionCurve({ task, limit }: { task?: OptimizationTask; limit: number }) {
  const option = useMemo<EChartsOption>(() => {
    const primary = task?.goal.minimize?.[0] ?? '';
    const all = task?.candidates ?? [];
    const baseline = task?.baseline ?? {};
    const shown = Number.isFinite(limit) ? all.slice(0, Math.max(0, limit)) : all;

    const values: (number | null)[] = shown.map((c) => c.metrics?.[primary] ?? null);
    let best = Number.POSITIVE_INFINITY;
    const bestSoFar: (number | null)[] = values.map((v) => {
      if (typeof v === 'number' && Number.isFinite(v)) best = Math.min(best, v);
      return Number.isFinite(best) ? Number(best.toFixed(4)) : null;
    });

    const series: LineSeriesOption[] = [
      {
        name: '候选指标',
        type: 'line',
        data: values,
        symbolSize: 5,
        smooth: true,
        itemStyle: { color: chartColors.primary },
        lineStyle: { width: 1.5, color: chartColors.primary, opacity: 0.85 },
      },
      {
        name: '历史最优',
        type: 'line',
        data: bestSoFar,
        step: 'end',
        symbol: 'none',
        itemStyle: { color: chartColors.green },
        lineStyle: { width: 2, color: chartColors.green, type: 'dashed' },
      },
    ];

    const baseValue = baseline[primary];
    if (primary && baseValue !== undefined && baseValue !== null) {
      series[1].markLine = {
        silent: true,
        symbol: 'none',
        data: [{ yAxis: baseValue, name: '基线' }],
        lineStyle: { color: chartColors.orange, type: 'dotted' },
        label: { color: chartColors.orange, formatter: '基线', position: 'insideEndTop' },
      };
    }

    return {
      backgroundColor: 'transparent',
      grid: { left: 56, right: 24, top: 34, bottom: 34 },
      tooltip: { trigger: 'axis' },
      legend: { textStyle: { color: chartColors.axis }, top: 0, right: 0 },
      xAxis: {
        type: 'category',
        data: shown.map((_, i) => `#${i + 1}`),
        axisLabel: { color: chartColors.axis },
        axisLine: { lineStyle: { color: chartColors.splitLine } },
      },
      yAxis: {
        type: 'value',
        name: primary,
        nameTextStyle: { color: chartColors.axis },
        axisLabel: { color: chartColors.axis },
        splitLine: { lineStyle: { color: chartColors.splitLine } },
      },
      series,
    };
  }, [task, limit]);

  const candidates = task?.candidates ?? [];
  const shownCount = Number.isFinite(limit) ? Math.min(limit, candidates.length) : candidates.length;

  if (shownCount === 0) {
    return (
      <Empty
        description={candidates.length > 0 ? '回放尚未推进到候选评价阶段' : '实验完成后展示进化曲线'}
        image={Empty.PRESENTED_IMAGE_SIMPLE}
      />
    );
  }
  return <EChart option={option} height={300} />;
}

/** 卡片中最多展示的参数行数（配置可能很长，超出部分给出计数提示）。 */
const MAX_PARAM_ROWS = 8;

/** 候选配置里的「非参数」键：源码 diff / 说明文本，不放进参数表。 */
const CONFIG_DESCRIPTIVE_KEYS = new Set(['source_diff', 'summary', 'rationale']);

/** 改善率展示：正数=指标下降（变好），负数=指标上升（变差）。 */
function fmtGain(v: number): { text: string; color: string } {
  if (v > 0) return { text: `改善 ${(v * 100).toFixed(1)}%`, color: '#22c55e' };
  if (v < 0) return { text: `退化 ${(Math.abs(v) * 100).toFixed(1)}%`, color: '#f59e0b' };
  return { text: '持平 0.0%', color: '#93a3bd' };
}

/** 把配置里的值转成表格可读文本（数组/对象用 JSON）。 */
function paramText(v: unknown): string {
  if (v === null || v === undefined) return '—';
  if (typeof v === 'string') return v;
  if (typeof v === 'number' || typeof v === 'boolean') return String(v);
  try {
    return JSON.stringify(v);
  } catch {
    return String(v);
  }
}

/**
 * 最终方案卡片：展示后端判定的「采纳候选」并支持导出配置 / 源码 patch。
 *
 * 采纳判定完全由后端决定（显式 ACCEPTED/APPROVED → PARETO_OPTIMAL → 改善幅度最大），
 * 前端只负责展示与下载，避免两端规则漂移。
 */
function FinalPlanCard({ taskId, task }: { taskId: string; task?: OptimizationTask }) {
  const [downloading, setDownloading] = useState<'config' | 'patch' | null>(null);

  // 有候选（评价已产出）或任务已完成时才查询，避免任务运行期反复 404。
  const ready = Boolean(task) && (task?.status === 'COMPLETED' || (task?.candidates?.length ?? 0) > 0);
  const { data, error, isFetching } = useQuery<FinalCandidate>({
    queryKey: ['final-candidate', taskId],
    queryFn: () => api.getFinalCandidate(taskId),
    enabled: ready,
    retry: false,
    refetchInterval: task?.status === 'COMPLETED' ? false : 5000,
  });

  const paramRows = useMemo(() => {
    const cfg = data?.config ?? {};
    return Object.entries(cfg)
      .filter(([k]) => !CONFIG_DESCRIPTIVE_KEYS.has(k))
      .slice(0, MAX_PARAM_ROWS)
      .map(([k, v]) => ({ key: k, param: k, value: paramText(v) }));
  }, [data?.config]);

  const totalParams = useMemo(
    () => Object.keys(data?.config ?? {}).filter((k) => !CONFIG_DESCRIPTIVE_KEYS.has(k)).length,
    [data?.config],
  );

  const sourceSummary = useMemo(() => {
    const cfg = (data?.config ?? {}) as Record<string, unknown>;
    const summary = typeof cfg.summary === 'string' ? cfg.summary : '';
    const rationale = typeof cfg.rationale === 'string' ? cfg.rationale : '';
    return summary || rationale;
  }, [data?.config]);

  const handleDownload = async (kind: 'config' | 'patch') => {
    if (!taskId) return;
    setDownloading(kind);
    try {
      const file = kind === 'config' ? await api.downloadFinalConfig(taskId) : await api.downloadFinalPatch(taskId);
      saveFile(file);
      message.success(`${file.name} 已开始下载`);
    } catch (e) {
      message.error((e as Error).message || '下载失败');
    } finally {
      setDownloading(null);
    }
  };

  const improvementTags = Object.entries(data?.improvement ?? {});
  const overall = data?.improvement_avg;

  const renderBody = () => {
    if (!ready) {
      return <Empty description="任务完成候选评价后可导出最终方案" image={Empty.PRESENTED_IMAGE_SIMPLE} />;
    }
    if (error) {
      const detail = (error as Error).message || '未知错误';
      const noCandidate = detail.includes('采纳候选');
      return (
        <Alert
          type="warning"
          showIcon
          message={noCandidate ? '暂无采纳候选' : '最终方案加载失败'}
          description={detail}
        />
      );
    }
    if (!data) {
      return <Empty description={isFetching ? '读取最终方案…' : '暂无最终方案'} image={Empty.PRESENTED_IMAGE_SIMPLE} />;
    }
    const gain = overall !== undefined ? fmtGain(overall) : undefined;
    return (
      <div>
        <Space size={12} wrap>
          <Text strong style={{ fontSize: 14 }}>
            {data.candidate_name || `${data.candidate_id.slice(0, 14)}…`}
          </Text>
          <Tag color={data.candidate_type === 'source' ? 'purple' : 'blue'}>
            {data.candidate_type === 'source' ? '源码优化' : '配置优化'}
          </Tag>
          <StatusTag status={data.status} />
          {gain && <Tag color={gain.color}>{`综合${gain.text}`}</Tag>}
          <details className="fe0-disclosure">
            <summary>{data.selection_reason || '采纳依据未提供'}（共 {data.candidate_count ?? '—'} 个候选）</summary>
            <EvidencePanel title="采纳依据" loading={false} hasMore={false}
              evidence={data.candidate_id && data.selection_reason ? [{
                id: data.candidate_id, kind: 'assertion', summary: data.selection_reason,
              }] : null} />
          </details>
        </Space>

        {sourceSummary && (
          <div style={{ marginTop: 10, padding: 10, background: '#0f172a', borderRadius: 8 }}>
            <Text type="secondary" style={{ fontSize: 11.5 }}>
              改码说明
            </Text>
            <MarkdownSummary text={sourceSummary} expandLabel="展开完整说明" summaryLines={3} />
          </div>
        )}

        <Row gutter={16} style={{ marginTop: 12 }}>
          <Col span={14}>
            <Text type="secondary" style={{ fontSize: 12 }}>
              关键参数（前 {paramRows.length} / {totalParams} 项）
            </Text>
            <Table
              size="small"
              style={{ marginTop: 6 }}
              pagination={false}
              dataSource={paramRows}
              locale={{ emptyText: '该候选无配置参数' }}
              columns={[
                { title: '参数', dataIndex: 'param', width: 180, render: (v: string) => <Text className="mono">{v}</Text> },
                {
                  title: '取值',
                  dataIndex: 'value',
                  render: (v: string) => (
                    <Text className="mono" ellipsis={{ tooltip: v }}>
                      {v}
                    </Text>
                  ),
                },
              ]}
            />
          </Col>
          <Col span={10}>
            <Text type="secondary" style={{ fontSize: 12 }}>
              相对基线的指标改善
            </Text>
            <div style={{ marginTop: 6 }}>
              {improvementTags.length === 0 ? (
                <Text type="secondary" style={{ fontSize: 12 }}>
                  无改善率数据（基线或指标缺失）
                </Text>
              ) : (
                improvementTags.map(([m, v]) => {
                  const g = fmtGain(v);
                  return (
                    <div key={m} className="mono" style={{ fontSize: 12.5, marginBottom: 4 }}>
                      <span style={{ color: '#93a3bd' }}>{m}: </span>
                      <span style={{ color: g.color }}>{g.text}</span>
                    </div>
                  );
                })
              )}
            </div>
            <div style={{ marginTop: 12 }}>
              <Space wrap>
                <Button
                  type="primary"
                  icon={<DownloadOutlined />}
                  loading={downloading === 'config'}
                  onClick={() => void handleDownload('config')}
                >
                  下载 config.json
                </Button>
                {data.has_patch ? (
                  <Button
                    icon={<DownloadOutlined />}
                    loading={downloading === 'patch'}
                    onClick={() => void handleDownload('patch')}
                  >
                    下载 patch
                  </Button>
                ) : (
                  <Tooltip title="该候选没有源码改动（配置类候选无 patch）">
                    <Button icon={<DownloadOutlined />} disabled>
                      下载 patch
                    </Button>
                  </Tooltip>
                )}
              </Space>
            </div>
          </Col>
        </Row>
      </div>
    );
  };

  return (
    <Card
      size="small"
      title="最终方案 Final Plan"
      style={{ marginTop: 16 }}
      extra={isFetching && ready ? <Text type="secondary">读取中…</Text> : null}
    >
      {renderBody()}
    </Card>
  );
}

function CandidatePanel({ task }: { task?: OptimizationTask }) {
  const candidates = task?.candidates ?? [];
  const metrics = task?.goal.minimize ?? [];
  return (
    <Card size="small" title={`候选 Candidates（${candidates.length}）`} styles={{ body: { maxHeight: 420, overflow: 'auto' } }}>
      {candidates.length === 0 ? (
        <Empty description="暂无候选" image={Empty.PRESENTED_IMAGE_SIMPLE} />
      ) : (
        <List
          size="small"
          dataSource={candidates}
          renderItem={(c: Candidate) => {
            const cfg = c.config ?? {};
            const { source_diff: diff, summary, ...rest } = cfg as Record<string, unknown>;
            const diffText = typeof diff === 'string' ? diff : '';
            const summaryText = typeof summary === 'string' ? summary : '';
            const isSourceCandidate = diffText !== '' || 'source_patch' in cfg;
            return (
              <List.Item>
                <List.Item.Meta
                  title={
                    <Space>
                      <Text className="mono" style={{ fontSize: 12 }}>
                        {c.candidate_id.slice(0, 12)}…
                      </Text>
                      <StatusTag status={c.classification} />
                      {isSourceCandidate && <Tag color="purple">源码优化</Tag>}
                      {!c.correctness && <Tag color="red">正确性失败</Tag>}
                    </Space>
                  }
                  description={
                    <div style={{ fontSize: 12 }}>
                      {Object.keys(rest).length > 0 && (
                        <div style={{ color: '#93a3bd' }}>
                          {Object.entries(rest)
                            .map(([k, v]) => `${k}=${String(v)}`)
                            .join('  ')}
                        </div>
                      )}
                      {summaryText && (
                        <MarkdownSummary text={summaryText} expandLabel="展开改码说明" />
                      )}
                      {diffText && (
                        <div style={{ marginTop: 8 }}>
                          <Collapse
                            size="small"
                            items={[
                              {
                                key: 'diff',
                                label: '源码改动 diff',
                                children: <DiffViewer patch={diffText} language="diff" mode="unified" loading={false} />,
                              },
                            ]}
                          />
                        </div>
                      )}
                      <div className="mono" style={{ color: '#e6edf7', marginTop: 6 }}>
                        {metrics.map((m) => `${m}: ${c.metrics?.[m]?.toFixed?.(2) ?? '—'}`).join('   ')}
                      </div>
                    </div>
                  }
                />
              </List.Item>
            );
          }}
        />
      )}
    </Card>
  );
}

function ExperimentPanel({ task }: { task?: OptimizationTask }) {
  const exps = task?.experiments ?? [];
  return (
    <Card size="small" title={`实验 Experiments（${exps.length}）`} styles={{ body: { maxHeight: 340, overflow: 'auto' } }}>
      {exps.length === 0 ? (
        <Empty description="暂无实验" image={Empty.PRESENTED_IMAGE_SIMPLE} />
      ) : (
        <List
          size="small"
          dataSource={exps}
          renderItem={(e) => (
            <List.Item>
              <List.Item.Meta
                title={
                  <Space>
                    <Text className="mono" style={{ fontSize: 12 }}>
                      {e.experiment_id.slice(0, 12)}…
                    </Text>
                    <StatusTag status={e.status} />
                  </Space>
                }
                description={
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    轮次 {e.rounds} · 正确性 {e.correctness ? '通过' : '失败'}
                  </Text>
                }
              />
            </List.Item>
          )}
        />
      )}
    </Card>
  );
}

function PerformanceChart({ task }: { task?: OptimizationTask }) {
  const candidates = task?.candidates ?? [];
  const metrics = task?.goal.minimize ?? [];
  const baseline = task?.baseline ?? {};

  const option = useMemo<EChartsOption>(() => {
    // 单目标：柱状图；多目标：散点图（前两个目标）。
    if (metrics.length >= 2) {
      const [mx, my] = metrics;
      const pts = candidates
        .filter((c) => c.metrics?.[mx] != null && c.metrics?.[my] != null)
        .map((c) => ({
          name: c.candidate_id.slice(0, 10),
          value: [c.metrics[mx], c.metrics[my]] as [number, number],
          itemStyle: {
            color: c.classification === 'PARETO_OPTIMAL' ? chartColors.green : chartColors.primary,
          },
        }));
      const baseX = baseline[mx];
      const baseY = baseline[my];
      const series: ScatterSeriesOption[] = [
        { name: '候选', type: 'scatter', data: pts, symbolSize: 13 },
      ];
      if (baseX != null && baseY != null) {
        series.push({
          name: '基线',
          type: 'scatter',
          data: [{ name: 'Baseline', value: [baseX, baseY] }],
          symbolSize: 18,
          symbol: 'diamond',
          itemStyle: { color: chartColors.orange },
        });
      }
      return {
        backgroundColor: 'transparent',
        grid: { left: 60, right: 30, top: 30, bottom: 50 },
        xAxis: { name: mx, type: 'value', axisLabel: { color: chartColors.axis }, splitLine: { lineStyle: { color: chartColors.splitLine } } },
        yAxis: { name: my, type: 'value', axisLabel: { color: chartColors.axis }, splitLine: { lineStyle: { color: chartColors.splitLine } } },
        tooltip: { trigger: 'item' },
        legend: { textStyle: { color: chartColors.axis } },
        series,
      };
    }
    const m = metrics[0];
    const names = candidates.map((c) => c.candidate_id.slice(0, 10));
    const values = candidates.map((c) => c.metrics?.[m] ?? 0);
    const barSeries: BarSeriesOption = {
      name: m,
      type: 'bar',
      data: values,
      itemStyle: { color: chartColors.primary },
    };
    if (baseline[m] != null) {
      barSeries.markLine = {
        data: [{ yAxis: baseline[m], name: 'Baseline' }],
        lineStyle: { color: chartColors.orange },
        label: { color: chartColors.orange },
      };
    }
    return {
      backgroundColor: 'transparent',
      grid: { left: 60, right: 30, top: 30, bottom: 60 },
      xAxis: { type: 'category', data: names, axisLabel: { color: chartColors.axis, rotate: 30 } },
      yAxis: { name: m, type: 'value', axisLabel: { color: chartColors.axis }, splitLine: { lineStyle: { color: chartColors.splitLine } } },
      tooltip: { trigger: 'axis' },
      series: [barSeries],
    };
  }, [candidates, metrics, baseline]);

  if (candidates.length === 0) {
    return <Empty description="实验完成后展示候选性能对比" image={Empty.PRESENTED_IMAGE_SIMPLE} />;
  }
  return <EChart option={option} height={320} />;
}
