import { Card, Table, Tag, Typography, Button, Space } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { WorkerInfo } from '../../api/types';
import TickDial from '../../components/TickDial';

const { Text } = Typography;

const STATUS_COLOR: Record<string, string> = {
  READY: 'green',
  BUSY: 'blue',
  OFFLINE: 'default',
  UNHEALTHY: 'red',
};

function formatTime(t: string): string {
  const d = new Date(t);
  return isNaN(d.getTime()) ? t : d.toLocaleString();
}

export function WorkerCapacity({ resources }: { resources?: Partial<WorkerInfo['resources']> }) {
  const total = resources?.cpu_total;
  const available = resources?.cpu_available;
  const valid = typeof available === 'number' && Number.isSafeInteger(available) &&
    available >= 0 && total !== undefined && available <= total;
  return (
    <details className="fe0-disclosure">
      <summary>
        CPU {available ?? '—'}/{total ?? '—'} · MEM {resources?.memory_available_mb ?? '—'}/{resources?.memory_total_mb ?? '—'} MB
      </summary>
      {total == null ? <p className="fe0-message">CPU 总核数未提供</p> : (
        <TickDial label="可用 CPU 快照" unit="核" min={0} max={total} ticks={total}
          value={available ?? null} status={valid ? 'idle' : 'unknown'} />
      )}
    </details>
  );
}

export default function WorkerPoolsPage() {
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['workers'],
    queryFn: api.listWorkers,
  });

  const workers = data?.workers ?? [];

  const columns = [
    { title: 'Worker', dataIndex: 'worker_id', render: (id: string) => <Text className="mono">{id}</Text> },
    {
      title: '状态',
      dataIndex: 'status',
      width: 120,
      render: (s: string) => <Tag color={STATUS_COLOR[s] ?? 'default'}>{s}</Tag>,
    },
    {
      title: '资源',
      dataIndex: 'resources',
      render: (resources: WorkerInfo['resources']) => <WorkerCapacity resources={resources} />,
    },
    {
      title: '能力',
      dataIndex: 'capabilities',
      render: (caps: string[]) => (
        <Space size={4}>
          {(caps ?? []).map((c) => (
            <Tag key={c}>{c}</Tag>
          ))}
        </Space>
      ),
    },
    {
      title: '最后心跳',
      dataIndex: 'last_heartbeat',
      width: 200,
      render: (t: string) => (
        <Text className="mono" style={{ fontSize: 12 }}>
          {formatTime(t)}
        </Text>
      ),
    },
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">Worker 池 Worker Pools</h2>
          <p className="page-subtitle">
            执行实验的计算节点（D04 §5）。当前为单机注册的本地 Worker（local-worker），进程内管理，重启后重新注册。
          </p>
        </div>
        <Space>
          <Button icon={<ReloadOutlined />} onClick={() => refetch()}>
            刷新
          </Button>
        </Space>
      </div>

      <Card>
        <Table
          rowKey="worker_id"
          loading={isLoading}
          columns={columns}
          dataSource={workers}
          pagination={false}
        />
      </Card>
    </div>
  );
}
