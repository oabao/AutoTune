import { Card, Table, Typography, Button, Space, Progress } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';

const { Text } = Typography;

export default function QuotasPage() {
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['quotas'],
    queryFn: api.listQuotas,
  });

  const allocations = data?.allocations ?? [];
  const nodeCPU = 12;
  const nodeMem = 24;

  const columns = [
    { title: '程序', dataIndex: 'program_id', render: (id: string) => <Text className="mono">{id}</Text> },
    {
      title: 'CPU 配额',
      dataIndex: 'cpu',
      render: (v: number) => (
        <div style={{ width: 180 }}>
          <Text className="mono">{v}</Text> 核
          <Progress percent={Math.round((v / nodeCPU) * 100)} size="small" showInfo={false} />
        </div>
      ),
    },
    {
      title: '内存配额',
      dataIndex: 'memory_gb',
      render: (v: number) => (
        <div style={{ width: 180 }}>
          <Text className="mono">{v}</Text> GB
          <Progress percent={Math.round((v / nodeMem) * 100)} size="small" showInfo={false} />
        </div>
      ),
    },
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">计算配额 Quotas</h2>
          <p className="page-subtitle">
            多程序共享资源下的预算分配（D11 §8.3 Greedy，MVP）。当前基于单机拓扑（local-node）为 3 个程序做静态分配，重启后按同样预算重新计算。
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
          rowKey="program_id"
          loading={isLoading}
          columns={columns}
          dataSource={allocations}
          pagination={false}
        />
      </Card>
    </div>
  );
}
