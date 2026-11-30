import { Card, Table, Tag, Typography, Button, Space } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { WorkerInfo } from '../../api/types';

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
      render: (r: WorkerInfo['resources']) => (
        <Text type="secondary">
          CPU {r?.cpu_available}/{r?.cpu_total} · MEM {r?.memory_available_mb}/{r?.memory_total_mb} MB
        </Text>
      ),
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
