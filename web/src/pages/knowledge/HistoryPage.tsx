import { Card, Table, Tag, Typography, Button, Space } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { KnowledgeItem } from '../../api/types';

const { Text } = Typography;

const TYPE_LABEL: Record<string, string> = {
  RAW_EVIDENCE: '原始证据',
  STRUCTURED_FACT: '结构化事实',
  HYPOTHESIS: '优化假设',
  VALIDATED_PATTERN: '已验证模式',
  GENERALIZED_KNOWLEDGE: '通用知识',
};

const TYPE_COLOR: Record<string, string> = {
  RAW_EVIDENCE: 'default',
  STRUCTURED_FACT: 'orange',
  HYPOTHESIS: 'purple',
  VALIDATED_PATTERN: 'green',
  GENERALIZED_KNOWLEDGE: 'cyan',
};

function formatTime(t: string): string {
  const d = new Date(t);
  return isNaN(d.getTime()) ? t : d.toLocaleString();
}

export default function HistoryPage() {
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['knowledge', 'history'],
    queryFn: () => api.listKnowledge('history'),
  });

  const items = [...(data?.items ?? [])].sort(
    (a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime(),
  );

  const columns = [
    {
      title: '类型',
      dataIndex: 'knowledge_type',
      width: 140,
      render: (t: string) => <Tag color={TYPE_COLOR[t] ?? 'default'}>{TYPE_LABEL[t] ?? t}</Tag>,
    },
    { title: '标题', dataIndex: 'title', render: (t: string) => <Text strong>{t}</Text> },
    {
      title: '可信度',
      dataIndex: 'confidence',
      width: 100,
      render: (c: KnowledgeItem['confidence']) => <Text className="mono">{c?.level}</Text>,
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
          <h2 className="page-title">实验历史 History</h2>
          <p className="page-subtitle">
            全部知识按时间倒序（D05 §10.3 检索维度）。知识为进程内存储，重启后清空（生产接 PostgreSQL，D05 §9）。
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
          pagination={{ pageSize: 20 }}
          locale={{ emptyText: '暂无知识（运行优化任务后自动沉淀）' }}
        />
      </Card>
    </div>
  );
}
