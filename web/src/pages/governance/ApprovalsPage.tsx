import { Card, Table, Tag, Typography, Button, Space, message } from 'antd';
import { CheckOutlined, ReloadOutlined } from '@ant-design/icons';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { StrategyInfo } from '../../api/types';

const { Text } = Typography;

const TYPE_LABEL: Record<string, string> = {
  prompt: 'Prompt 改进',
  search_algorithm: '搜索算法',
  budget_allocation: '预算分配',
  candidate_ranking: '候选排序',
  knowledge_retrieval: '知识检索',
};

const STATUS_COLOR: Record<string, string> = {
  ACTIVE: 'green',
  CANDIDATE: 'blue',
  APPROVED: 'cyan',
  RETIRED: 'default',
};

export default function ApprovalsPage() {
  const qc = useQueryClient();
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['meta-strategies'],
    queryFn: api.listStrategies,
  });

  const promoteMut = useMutation({
    mutationFn: (id: string) => api.promoteStrategy(id),
    onSuccess: (res) => {
      message.success(`已晋级 v${res.version}`);
      qc.invalidateQueries({ queryKey: ['meta-strategies'] });
    },
    onError: (e: Error) => message.error(e.message),
  });

  const strategies = (data?.strategies ?? []).filter(
    (s) => s.status === 'CANDIDATE' || s.status === 'APPROVED',
  );

  const columns = [
    { title: '类型', dataIndex: 'type', render: (t: string) => TYPE_LABEL[t] ?? t },
    { title: '版本', dataIndex: 'version', render: (v: number) => <Text className="mono">v{v}</Text> },
    {
      title: '状态',
      dataIndex: 'status',
      render: (s: string) => <Tag color={STATUS_COLOR[s] ?? 'default'}>{s}</Tag>,
    },
    {
      title: '配置摘要',
      dataIndex: 'config',
      render: (c: Record<string, unknown>) => {
        const keys = Object.keys(c ?? {}).filter((k) => k !== 'prompt');
        const prompt = (c?.prompt as string) ?? '';
        return (
          <Text type="secondary" style={{ fontSize: 12 }}>
            {keys.join(', ') || '-'}
            {prompt && ` · prompt ${prompt.length} 字符`}
          </Text>
        );
      },
    },
    {
      title: '操作',
      key: 'op',
      render: (_: unknown, r: StrategyInfo) => (
        <Button
          size="small"
          type="primary"
          icon={<CheckOutlined />}
          loading={promoteMut.isPending}
          onClick={() => promoteMut.mutate(r.id)}
        >
          批准晋级
        </Button>
      ),
    },
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">审批 Approvals</h2>
          <p className="page-subtitle">D02 §10 审批流：对 CANDIDATE / APPROVED 状态的 Meta 策略候选进行人工批准晋级为 ACTIVE。</p>
        </div>
        <Space>
          <Button icon={<ReloadOutlined />} onClick={() => refetch()}>
            刷新
          </Button>
        </Space>
      </div>

      <Card>
        <Table
          rowKey={(r: StrategyInfo) => `${r.id}-${r.version}`}
          loading={isLoading}
          columns={columns}
          dataSource={strategies}
          pagination={false}
          locale={{ emptyText: '暂无待审批的策略候选' }}
        />
      </Card>
    </div>
  );
}
