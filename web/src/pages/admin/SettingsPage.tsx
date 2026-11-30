import { Card, Table, Tag, Typography, Descriptions, Space, Button } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';

const { Text } = Typography;

const ROLE_LABEL: Record<string, string> = {
  default: '默认（兜底）',
  analyst: 'Analyst（瓶颈分析）',
  hypothesis: 'Hypothesis（假设生成）',
  optimizer_param: 'Optimizer（参数候选）',
  optimizer_source: 'Optimizer（源码编码）',
  meta_optimizer: 'Meta-Optimizer（策略）',
  report: 'Report（报告总结）',
};

export default function SettingsPage() {
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['config'],
    queryFn: api.getConfig,
  });

  const llmMode = data?.llm_mode ?? 'rule';
  const roles = data?.roles ?? [];

  const columns = [
    { title: '角色', dataIndex: 'role', render: (r: string) => <Text className="mono">{r}</Text> },
    { title: '职责', dataIndex: 'role', render: (r: string) => ROLE_LABEL[r] ?? r },
    { title: '模型', dataIndex: 'model', render: (m: string) => <Tag color="blue">{m}</Tag> },
    { title: '协议', dataIndex: 'api_format', render: (f: string) => <Tag>{f}</Tag> },
    {
      title: '端点',
      dataIndex: 'base_url',
      render: (b: string) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {b}
        </Text>
      ),
    },
    {
      title: '状态',
      dataIndex: 'enabled',
      render: (e: boolean) => <Tag color={e ? 'green' : 'default'}>{e ? '启用' : '停用'}</Tag>,
    },
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">平台设置 Settings</h2>
          <p className="page-subtitle">当前推理模式与各角色模型路由（DEC-009 模型网关），密钥不在此展示。</p>
        </div>
        <Space>
          <Button icon={<ReloadOutlined />} onClick={() => refetch()}>
            刷新
          </Button>
        </Space>
      </div>

      <Card style={{ marginBottom: 16 }}>
        <Descriptions column={2} size="small">
          <Descriptions.Item label="推理模式">
            <Tag color={llmMode === 'llm' ? 'green' : 'default'}>
              {llmMode === 'llm' ? 'LLM 多 Agent 模式' : '规则化搜索兜底'}
            </Tag>
          </Descriptions.Item>
          <Descriptions.Item label="已配置角色数">{roles.length}</Descriptions.Item>
        </Descriptions>
      </Card>

      <Card title="角色模型路由">
        <Table
          rowKey="role"
          loading={isLoading}
          columns={columns}
          dataSource={roles}
          pagination={false}
        />
      </Card>
    </div>
  );
}
