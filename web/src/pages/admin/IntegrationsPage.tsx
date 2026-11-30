import { Card, Table, Tag, Typography, Button, Space } from 'antd';
import { ApiOutlined, ReloadOutlined } from '@ant-design/icons';
import { useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';

const { Text } = Typography;

export default function IntegrationsPage() {
  const navigate = useNavigate();
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['adapters'],
    queryFn: api.listAdapters,
  });

  const adapters = data?.adapters ?? [];

  const columns = [
    { title: '名称', dataIndex: 'adapter_name', render: (n: string) => <Text strong>{n}</Text> },
    { title: '类型', dataIndex: 'adapter_type', render: (t: string) => <Tag>{t}</Tag> },
    {
      title: '适配器版本',
      dataIndex: 'adapter_version',
      render: (v: string) => <Text className="mono">{v}</Text>,
    },
    {
      title: 'SDK 版本',
      dataIndex: 'sdk_version',
      render: (v: string) => <Text className="mono">{v}</Text>,
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 140,
      render: (s: string) => (
        <Tag color={s === 'REGISTERED' ? 'green' : 'default'}>{s}</Tag>
      ),
    },
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">集成 Integrations</h2>
          <p className="page-subtitle">适配器注册列表（docs《核心数据模型》§7），连接被优化程序与执行引擎。</p>
        </div>
        <Space>
          <Button icon={<ApiOutlined />} onClick={() => navigate('/admin/models')}>
            模型配置
          </Button>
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
          dataSource={adapters}
          pagination={false}
        />
      </Card>
    </div>
  );
}
