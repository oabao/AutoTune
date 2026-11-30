import { Card, Col, Row, Statistic, Table, Tag, Typography } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { api } from '../../api/client';

const { Text } = Typography;

function fmtPct(v: number) {
  const pct = v >= 0 ? -v * 100 : Math.abs(v) * 100;
  return `${v >= 0 ? '-' : '+'}${pct.toFixed(1)}%`;
}

export default function ResultsPage() {
  const navigate = useNavigate();
  const { data } = useQuery({ queryKey: ['tasks'], queryFn: api.listTasks });
  const tasks = data?.tasks ?? [];
  const completed = tasks.filter((t) => t.status === 'COMPLETED');

  const totalPareto = completed.reduce((n, t) => n + (t.report?.pareto_front?.length ?? 0), 0);
  const totalCands = completed.reduce((n, t) => n + (t.candidates?.length ?? 0), 0);

  const rows = completed.map((t) => ({
    task_id: t.task_id,
    program: t.program_name,
    minimize: t.goal?.minimize?.join(' + ') ?? '-',
    improvement: t.report?.improvement ?? {},
    pareto: t.report?.pareto_front?.length ?? 0,
    candidates: t.candidates?.length ?? 0,
    finished_at: t.finished_at ?? '-',
  }));

  const columns = [
    { title: '任务', dataIndex: 'task_id', render: (v: string) => <Text className="mono">{v.slice(0, 14)}…</Text> },
    { title: '程序', dataIndex: 'program' },
    { title: '优化目标', dataIndex: 'minimize' },
    {
      title: '改善率',
      dataIndex: 'improvement',
      render: (imp: Record<string, number>) =>
        Object.entries(imp).length === 0 ? (
          <Text type="secondary">-</Text>
        ) : (
          <span className="mono">
            {Object.entries(imp).map(([m, v]) => (
              <Tag key={m} color={v > 0 ? 'green' : 'orange'}>
                {m}: {fmtPct(v)}
              </Tag>
            ))}
          </span>
        ),
    },
    { title: 'Pareto 最优', dataIndex: 'pareto', render: (n: number) => <Tag color="green">{n}</Tag> },
    { title: '候选数', dataIndex: 'candidates' },
    {
      title: '操作',
      key: 'op',
      render: (_: unknown, r: (typeof rows)[number]) => (
        <a onClick={() => navigate(`/optimization/tasks/${r.task_id}`)}>查看报告</a>
      ),
    },
  ];

  return (
    <div className="page">
      <h2 className="page-title">优化结果 Results</h2>
      <p className="page-subtitle">跨任务汇总已完成的优化成果（ControlPlane §7 优化报告）。</p>

      <Row gutter={16} style={{ marginBottom: 16 }}>
        <Col span={6}>
          <Card>
            <Statistic title="完成任务" value={completed.length} />
          </Card>
        </Col>
        <Col span={6}>
          <Card>
            <Statistic title="Pareto 最优候选" value={totalPareto} valueStyle={{ color: '#22c55e' }} />
          </Card>
        </Col>
        <Col span={6}>
          <Card>
            <Statistic title="总候选数" value={totalCands} />
          </Card>
        </Col>
        <Col span={6}>
          <Card>
            <Statistic title="运行中任务" value={tasks.length - completed.length} />
          </Card>
        </Col>
      </Row>

      <Card>
        <Table rowKey="task_id" columns={columns} dataSource={rows} pagination={{ pageSize: 20 }} />
      </Card>
    </div>
  );
}
