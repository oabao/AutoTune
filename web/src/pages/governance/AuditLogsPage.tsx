import { Card, Table, Tag, Typography, Button, Space } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';

const { Text } = Typography;

const ACTION_LABEL: Record<string, string> = {
  'optimization.task.create': '创建优化任务',
  'model.profile.update': '更新模型配置',
  'meta.strategy.promote': '晋级 Meta 策略',
  'organization.create': '创建组织',
  'user.create': '创建用户',
};

function formatTime(t: string): string {
  const d = new Date(t);
  return isNaN(d.getTime()) ? t : d.toLocaleString();
}

export default function AuditLogsPage() {
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['audit-logs'],
    queryFn: () => api.listAuditLogs(200),
  });

  const logs = data?.logs ?? [];

  const columns = [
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
    {
      title: '操作者',
      dataIndex: 'actor',
      width: 140,
      render: (a: string) => <Text className="mono">{a}</Text>,
    },
    {
      title: '动作',
      dataIndex: 'action',
      width: 180,
      render: (a: string) => <Tag color="blue">{ACTION_LABEL[a] ?? a}</Tag>,
    },
    {
      title: '资源',
      dataIndex: 'resource',
      render: (r: string) => (
        <Text className="mono" type="secondary" style={{ fontSize: 12 }}>
          {r || '-'}
        </Text>
      ),
    },
    {
      title: '结果',
      dataIndex: 'result',
      width: 100,
      render: (r: string) => <Tag color={r === 'OK' ? 'green' : 'red'}>{r}</Tag>,
    },
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">审计日志 Audit Logs</h2>
          <p className="page-subtitle">ControlPlane §16 审计事件：记录平台关键操作（创建任务、更新模型配置、策略晋级等）。</p>
        </div>
        <Space>
          <Button icon={<ReloadOutlined />} onClick={() => refetch()}>
            刷新
          </Button>
        </Space>
      </div>

      <Card>
        <Table
          rowKey="id"
          loading={isLoading}
          columns={columns}
          dataSource={logs}
          pagination={{ pageSize: 20 }}
        />
      </Card>
    </div>
  );
}
