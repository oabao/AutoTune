import { useState } from 'react';
import type { ReactNode } from 'react';
import { Card, Col, Row, Statistic, Tag, Space, List, Typography, Table } from 'antd';
import {
  PlayCircleOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  ThunderboltOutlined,
  RightOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import { useNavigate } from 'react-router-dom';
import type { OptimizationTask } from '../../api/types';
import StatusTag from '../../components/StatusTag';
import EvolutionStarMap from '../../components/EvolutionStarMap';
import StageRings from '../../components/StageRings';

const { Text } = Typography;

/**
 * 可点击的指标卡。
 *
 * 提供 cursor + 边框高亮的 hover 反馈：指标卡不是纯展示，点击后跳到对应的明细列表，
 * 让「总览 → 明细」的路径从卡片开始就可见（避免用户误以为是静态图表）。
 */
function StatCard({
  title,
  value,
  icon,
  accent,
  hint,
  onClick,
}: {
  title: string;
  value: number;
  icon: ReactNode;
  accent: string;
  hint: string;
  onClick: () => void;
}) {
  const [hovered, setHovered] = useState(false);

  return (
    <div
      role="button"
      tabIndex={0}
      onClick={onClick}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          onClick();
        }
      }}
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
      style={{ cursor: 'pointer', outline: 'none', height: '100%' }}
    >
      <Card
        style={{
          height: '100%',
          borderColor: hovered ? accent : undefined,
          boxShadow: hovered ? `0 0 0 1px ${accent}33, 0 8px 24px rgba(2, 8, 20, 0.45)` : undefined,
          transition: 'border-color 160ms ease, box-shadow 160ms ease, transform 160ms ease',
          transform: hovered ? 'translateY(-2px)' : 'none',
        }}
      >
        <Statistic title={title} value={value} prefix={icon} />
        <div
          style={{
            marginTop: 8,
            display: 'flex',
            alignItems: 'center',
            gap: 4,
            fontSize: 11.5,
            color: hovered ? accent : '#64748b',
            transition: 'color 160ms ease',
          }}
        >
          <span>{hint}</span>
          <RightOutlined style={{ fontSize: 9 }} />
        </div>
      </Card>
    </div>
  );
}

export default function OverviewPage() {
  const navigate = useNavigate();
  const { data: tasksData } = useQuery({ queryKey: ['tasks'], queryFn: api.listTasks });
  const { data: programsData } = useQuery({ queryKey: ['programs'], queryFn: api.listPrograms });

  const tasks = tasksData?.tasks ?? [];
  const programs = programsData?.programs ?? [];

  const running = tasks.filter((t) => !['COMPLETED', 'FAILED', 'CANCELLED'].includes(t.status)).length;
  const completed = tasks.filter((t) => t.status === 'COMPLETED').length;
  const failed = tasks.filter((t) => t.status === 'FAILED' || t.status === 'CANCELLED').length;

  // 每个任务一行（按改善幅度从大到小排序，零改善的排最后）。
  // 每行只展示该任务改善最明显的至多 3 个指标，避免「同一指标名重复几十次」的信息噪音。
  const improvements = tasks
    .filter((t) => t.report?.improvement)
    .map((t) => {
      const entries = Object.entries(t.report!.improvement as Record<string, number>)
        // 过滤掉 ≤0 的（没有改善或不明确）以及 NaN，只保留真实改善项
        .filter(([, v]) => Number.isFinite(v) && v > 0)
        .sort((a, b) => b[1] - a[1])
        .slice(0, 3)
        .map(([m, v]) => ({ m, v }));
      const best = entries.length > 0 ? entries[0].v : 0;
      return {
        taskId: t.task_id,
        taskName: `${t.program_name} · ${t.task_id.slice(-8)}`,
        programName: t.program_name ?? '',
        status: t.status,
        metrics: entries,
        best,
      };
    })
    .filter((r) => r.metrics.length > 0)
    .sort((a, b) => b.best - a.best);

  return (
    <div className="page">
      <h2 className="page-title">总览 Overview</h2>
      <p className="page-subtitle">平台运行指标 · 程序接入 · 优化效果（ControlPlane §11）。</p>

      <Row gutter={16}>
        <Col span={6}>
          <StatCard
            title="运行中任务"
            value={running}
            icon={<PlayCircleOutlined style={{ color: '#3b82f6' }} />}
            accent="#3b82f6"
            hint="查看运行中的任务"
            onClick={() => navigate('/optimization/tasks?status=RUNNING')}
          />
        </Col>
        <Col span={6}>
          <StatCard
            title="已完成任务"
            value={completed}
            icon={<CheckCircleOutlined style={{ color: '#22c55e' }} />}
            accent="#22c55e"
            hint="查看已完成的任务"
            onClick={() => navigate('/optimization/tasks?status=COMPLETED')}
          />
        </Col>
        <Col span={6}>
          <StatCard
            title="失败/取消"
            value={failed}
            icon={<CloseCircleOutlined style={{ color: '#ef4444' }} />}
            accent="#ef4444"
            hint="查看失败与取消的任务"
            onClick={() => navigate('/optimization/tasks?status=FAILED')}
          />
        </Col>
        <Col span={6}>
          <StatCard
            title="已接入程序"
            value={programs.length}
            icon={<ThunderboltOutlined style={{ color: '#2dd4bf' }} />}
            accent="#2dd4bf"
            hint="前往程序中心"
            onClick={() => navigate('/projects')}
          />
        </Col>
      </Row>

      {/*
        四阶段进度（① 接入 / ② 进化 / ③ 调度 / ④ 执行）。
        放在指标卡与星图之间：指标卡回答「有多少」，这里回答「每个阶段做到哪一步」。
        数据全部来自后端只读 plan 接口，缺接口的阶段如实显示「未提供」而非编造进度。
      */}
      <Card
        size="small"
        title="四阶段进度 Stage Progress"
        style={{ marginTop: 18 }}
        extra={
          <Text type="secondary" style={{ fontSize: 11.5 }}>
            数据源：access/plan · evolution/plan · evolution/budget-plan · experiment/pipeline-status
          </Text>
        }
      >
        <StageRings />
      </Card>

      {/*
        进化星图（原「大屏监控」页）：3D 星球 + 平台仪表 + 实时事件流 + 任务进度。
        合并后总览页就是唯一入口 —— 顶部指标卡看数，星图看「正在发生什么」。
        自带全屏按钮（全屏时星球与数据占满屏幕）。
      */}
      <div style={{ marginTop: 18 }}>
        <EvolutionStarMap middleHeight={380} />
      </div>

      <Row gutter={16} style={{ marginTop: 16 }}>
        <Col span={12}>
          <Card size="small" title="程序 Program" extra={<a onClick={() => navigate('/projects')}>查看全部</a>}>
            <List
              size="small"
              dataSource={programs}
              renderItem={(p) => (
                <List.Item
                  onClick={() => navigate(`/projects/demo/programs/${p.id}`)}
                  style={{ cursor: 'pointer' }}
                >
                  <Space>
                    <StatusTag status={p.status} />
                    <Text>{p.name}</Text>
                    <Tag>{p.language}</Tag>
                  </Space>
                </List.Item>
              )}
            />
          </Card>
        </Col>
        <Col span={12}>
          <Card size="small" title="最近任务 Recent Tasks">
            <List
              size="small"
              dataSource={tasks.slice(0, 8)}
              renderItem={(t: OptimizationTask) => (
                <List.Item
                  onClick={() => navigate(`/optimization/tasks/${t.task_id}`)}
                  style={{ cursor: 'pointer' }}
                >
                  <Space>
                    <StatusTag status={t.status} />
                    <Text className="mono" style={{ fontSize: 12 }}>
                      {t.task_id}
                    </Text>
                    <Text type="secondary">{t.program_name}</Text>
                  </Space>
                </List.Item>
              )}
            />
          </Card>
        </Col>
      </Row>

      {improvements.length > 0 && (
        <Card size="small" title="优化效果 Improvement" style={{ marginTop: 16 }}>
          <Table
            rowKey="taskId"
            size="small"
            pagination={improvements.length > 10 ? { pageSize: 10, size: 'small' } : false}
            dataSource={improvements}
            columns={[
              {
                title: '任务',
                dataIndex: 'taskName',
                width: 220,
                render: (name: string, r) => (
                  <Space direction="vertical" size={0}>
                    <Text style={{ fontSize: 12 }}>{name}</Text>
                    <Text type="secondary" style={{ fontSize: 11 }}>
                      {r.programName}
                    </Text>
                  </Space>
                ),
              },
              {
                title: '状态',
                dataIndex: 'status',
                width: 110,
                render: (s: string) => <StatusTag status={s} />,
              },
              {
                title: '核心指标改善（取该任务最好的一项）',
                dataIndex: 'best',
                render: (_: unknown, r) => (
                  <Space wrap size={12}>
                    {r.metrics.map(({ m, v }) => (
                      <span key={m}>
                        <Text type="secondary" style={{ fontSize: 11 }}>
                          {m}
                        </Text>{' '}
                        <Text
                          className="mono"
                          style={{
                            color: v > 0 ? '#22c55e' : v < 0 ? '#ef4444' : '#64748b',
                            fontSize: 13,
                          }}
                        >
                          {v > 0 ? '-' : v < 0 ? '+' : ''}
                          {(Math.abs(v) * 100).toFixed(1)}%
                        </Text>
                      </span>
                    ))}
                  </Space>
                ),
              },
            ]}
            onRow={(r) => ({
              onClick: () => navigate(`/optimization/tasks/${r.taskId}`),
              style: { cursor: 'pointer' },
            })}
          />
        </Card>
      )}
    </div>
  );
}
