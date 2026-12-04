import { useState } from 'react';
import { Card, Table, Button, Space, Tag, Alert, Typography, message } from 'antd';
import { ExperimentOutlined, ReloadOutlined } from '@ant-design/icons';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { MetaIterationResult, StrategyInfo } from '../../api/types';
import MarkdownSummary from '../../components/MarkdownSummary';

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

export default function MetaStrategiesPage() {
  const qc = useQueryClient();
  const [last, setLast] = useState<MetaIterationResult | null>(null);
  const { data, refetch } = useQuery({
    queryKey: ['meta-strategies'],
    queryFn: api.listStrategies,
  });

  const runMut = useMutation({
    mutationFn: api.runMetaOptimize,
    onSuccess: (res) => {
      setLast(res);
      qc.invalidateQueries({ queryKey: ['meta-strategies'] });
    },
    onError: (e: Error) => message.error(e.message),
  });

  const strategies = data?.strategies ?? [];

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
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">策略库 Strategy Library</h2>
          <p className="page-subtitle">Meta-Optimizer：用历史实验改进优化策略（D02 §5.2.7），不修改正确性门禁。</p>
        </div>
        <Space>
          <Button icon={<ReloadOutlined />} onClick={() => refetch()}>
            刷新
          </Button>
          <Button
            type="primary"
            icon={<ExperimentOutlined />}
            loading={runMut.isPending}
            onClick={() => runMut.mutate()}
          >
            运行一轮 Meta 优化
          </Button>
        </Space>
      </div>

      {last && (
        <Alert
          style={{ marginBottom: 16 }}
          type={last.promoted ? 'success' : 'info'}
          showIcon
          message={`策略改进已生成（${TYPE_LABEL[last.strategy_type] ?? last.strategy_type} v${last.version}，${
            last.promoted ? '已晋级 ACTIVE' : '保持 CANDIDATE 待观察'
          }）`}
          description={
            <Space direction="vertical" size={8} style={{ width: '100%' }}>
              <MarkdownSummary text={last.rationale} expandLabel="展开完整说明" summaryLines={3} />
              {last.shadow_reason && <Text type="secondary">{last.shadow_reason}</Text>}
              {(last.replay_notices?.length ?? 0) > 0 && (
                <Alert
                  type="warning"
                  showIcon
                  message={`本次影子回放有 ${last.replay_notices?.length} 处降级：结论只能当「用当前配置重跑」，不能当历史复现`}
                  description={
                    <ul style={{ margin: 0, paddingLeft: 18 }}>
                      {(last.replay_notices ?? []).map((n) => (
                        <li key={n} style={{ fontSize: 12 }}>
                          {n}
                        </li>
                      ))}
                    </ul>
                  }
                />
              )}
            </Space>
          }
        />
      )}

      <Card>
        <Table
          rowKey={(r: StrategyInfo) => `${r.id}-${r.version}`}
          columns={columns}
          dataSource={strategies}
          pagination={false}
        />
      </Card>
    </div>
  );
}
