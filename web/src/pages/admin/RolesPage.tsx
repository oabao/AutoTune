import { Card, Table, Tag, Typography, Button, Space } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';

const { Text } = Typography;

export default function RolesPage() {
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['roles'],
    queryFn: api.listRoles,
  });

  const roles = data?.roles ?? [];

  const columns = [
    {
      title: '角色',
      dataIndex: 'role',
      width: 240,
      render: (r: string) => <Tag color="geekblue" className="mono">{r}</Tag>,
    },
    { title: '描述', dataIndex: 'description', render: (d: string) => <Text>{d}</Text> },
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">角色 Roles</h2>
          <p className="page-subtitle">RBAC 静态角色（ControlPlane §8.5 权限模型），角色 → 权限点集合。</p>
        </div>
        <Space>
          <Button icon={<ReloadOutlined />} onClick={() => refetch()}>
            刷新
          </Button>
        </Space>
      </div>

      <Card>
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
