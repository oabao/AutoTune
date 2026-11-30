import { Card, Table, Typography, Tag } from 'antd';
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
  type: string;
  classification: string;
  correctness: boolean;
  metrics: Record<string, number>;
}

export default function ExperimentsPage() {
  const navigate = useNavigate();
  const { data } = useQuery({ queryKey: ['tasks'], queryFn: api.listTasks });

  const rows: Row[] =
    data?.tasks?.flatMap((t) =>
      (t.candidates ?? []).map((c: Candidate) => ({
        candidate_id: c.candidate_id,
        task_id: t.task_id,
        program: t.program_name,
        type: (c.config && 'source_patch' in c.config ? '源码优化' : '参数优化') as string,
        classification: c.classification,
        correctness: c.correctness,
        metrics: c.metrics,
      })),
    ) ?? [];

  const columns = [
    { title: '实验 ID', dataIndex: 'candidate_id', render: (v: string) => <Text className="mono">{v.slice(0, 14)}…</Text> },
    { title: '程序', dataIndex: 'program' },
    {
      title: '类型',
      dataIndex: 'type',
      render: (t: string) => <Tag color={t === '源码优化' ? 'purple' : 'blue'}>{t}</Tag>,
    },
    { title: '分类', dataIndex: 'classification', render: (s: string) => <StatusTag status={s} /> },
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
      <h2 className="page-title">实验 Experiments</h2>
      <p className="page-subtitle">跨任务汇总所有候选的执行实验与评价（ControlPlane §6.5 实验区）。</p>
      <Card>
        <Table rowKey="candidate_id" columns={columns} dataSource={rows} pagination={{ pageSize: 20 }} />
      </Card>
    </div>
  );
}
