import { Card, Table, Tag, Typography, Button, Space } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { KnowledgeItem } from '../../api/types';

const { Text } = Typography;

function formatTime(t: string): string {
  const d = new Date(t);
  return isNaN(d.getTime()) ? t : d.toLocaleString();
}

export default function PatternsPage() {
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['knowledge', 'pattern'],
    queryFn: () => api.listKnowledge('pattern'),
  });

  const items = data?.items ?? [];

  const columns = [
    { title: '标题', dataIndex: 'title', render: (t: string) => <Text strong>{t}</Text> },
    {
      title: '可信度',
      dataIndex: 'confidence',
      render: (c: KnowledgeItem['confidence']) => <Tag color="green">{c?.level}</Tag>,
    },
    {
      title: '状态',
      dataIndex: 'status',
      render: (s: string) => <Tag color={s === 'ACTIVE' ? 'blue' : 'default'}>{s}</Tag>,
    },
    {
      title: '时间',
      dataIndex: 'created_at',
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
          <h2 className="page-title">优化模式 Patterns</h2>
          <p className="page-subtitle">
            已验证模式（VALIDATED_PATTERN，D05 §3.1 L4）：由优化实验抽取的有效参数组合。知识当前为进程内存储，重启后清空（生产接 PostgreSQL，D05 §9）。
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
          rowKey="knowledge_id"
          loading={isLoading}
          columns={columns}
          dataSource={items}
          pagination={false}
          locale={{ emptyText: '暂无已验证模式（运行优化任务后自动沉淀）' }}
        />
      </Card>
    </div>
  );
}
