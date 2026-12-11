import { Card, Table, Tag, Typography, Button, Space } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { KnowledgeItem } from '../../api/types';

import { knowledgeSource } from './priorDetails';
import { renderKnowledgeDetails } from './KnowledgeDetails';

const { Text } = Typography;

function formatTime(t: string): string {
  const d = new Date(t);
  return isNaN(d.getTime()) ? t : d.toLocaleString();
}

export default function IssuesPage() {
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['knowledge', 'issue'],
    queryFn: () => api.listKnowledge('issue'),
  });

  const items = data?.items ?? [];

  const columns = [
    { title: '来源', key: 'source', render: (_: unknown, row: KnowledgeItem) => knowledgeSource(row.source) },
    { title: '标题', dataIndex: 'title', render: (t: string) => <Text strong>{t}</Text> },
    {
      title: '描述',
      dataIndex: 'description',
      render: (d: string) => <Text type="secondary">{d || '-'}</Text>,
    },
    {
      title: '可信度',
      dataIndex: 'confidence',
      render: (c: KnowledgeItem['confidence']) => <Tag color="orange">{c?.level}</Tag>,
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
          <h2 className="page-title">性能问题 Issues</h2>
          <p className="page-subtitle">
            查看实验失败、性能退化和适配器导入的观察记录。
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
          expandable={{ expandedRowRender: renderKnowledgeDetails }}
          pagination={false}
          locale={{ emptyText: '暂无性能问题记录' }}
        />
      </Card>
    </div>
  );
}
