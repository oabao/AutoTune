import { Card, Table, Typography } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { api } from '../../api/client';
import type { Candidate } from '../../api/types';
import StatusTag from '../../components/StatusTag';

const { Text } = Typography;

interface Row {
  candidate_id: string;
  task_id: string;
  program: string;
  classification: string;
  correctness: boolean;
  metrics: Record<string, number>;
}

export default function CandidatesPage() {
  const navigate = useNavigate();
  const { data } = useQuery({ queryKey: ['tasks'], queryFn: api.listTasks });

  const rows: Row[] =
    data?.tasks?.flatMap((t) =>
      (t.candidates ?? []).map((c: Candidate) => ({
        candidate_id: c.candidate_id,
        task_id: t.task_id,
        program: t.program_name,
        classification: c.classification,
        correctness: c.correctness,
        metrics: c.metrics,
      })),
    ) ?? [];

  const columns = [
    { title: '候选 ID', dataIndex: 'candidate_id', render: (v: string) => <Text className="mono">{v.slice(0, 16)}…</Text> },
    { title: '程序', dataIndex: 'program' },
    {
      title: '分类',
      dataIndex: 'classification',
      render: (s: string) => <StatusTag status={s} />,
    },
    {
      title: '正确性',
      dataIndex: 'correctness',
      render: (v: boolean) => (v ? <Text type="success">通过</Text> : <Text type="danger">失败</Text>),
    },
    {
      title: '指标',
      dataIndex: 'metrics',
      render: (m: Record<string, number>) => (
        <Text className="mono" style={{ fontSize: 12 }}>
          {Object.entries(m)
            .map(([k, v]) => `${k}=${v?.toFixed?.(2)}`)
            .join('  ')}
        </Text>
      ),
    },
    {
      title: '操作',
      key: 'op',
      render: (_: unknown, r: Row) => (
        <a onClick={() => navigate(`/optimization/tasks/${r.task_id}`)}>查看任务</a>
      ),
    },
  ];

  return (
    <div className="page">
      <h2 className="page-title">候选 Candidates</h2>
      <p className="page-subtitle">跨任务浏览所有候选与评价分类（ControlPlane §6.4 / §7）。</p>
      <Card>
        <Table rowKey="candidate_id" columns={columns} dataSource={rows} pagination={{ pageSize: 20 }} />
      </Card>
    </div>
  );
}
