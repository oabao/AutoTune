import { useState } from 'react';
import { Card, Table, Typography, Button, Space, Input, message } from 'antd';
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';

const { Text } = Typography;

function formatTime(t: string): string {
  const d = new Date(t);
  return isNaN(d.getTime()) ? t : d.toLocaleString();
}

export default function UsersPage() {
  const qc = useQueryClient();
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [orgId, setOrgId] = useState('org_default');
  const [role, setRole] = useState('viewer');
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['users'],
    queryFn: api.listUsers,
  });

  const createMut = useMutation({
    mutationFn: api.createUser,
    onSuccess: () => {
      message.success('用户已创建');
      setName('');
      setEmail('');
      setOrgId('org_default');
      setRole('viewer');
      qc.invalidateQueries({ queryKey: ['users'] });
      qc.invalidateQueries({ queryKey: ['memberships'] });
    },
    onError: (e: Error) => message.error(e.message),
  });

  const users = data?.users ?? [];

  const columns = [
    { title: '名称', dataIndex: 'name', render: (n: string) => <Text strong>{n}</Text> },
    {
      title: '邮箱',
      dataIndex: 'email',
      render: (e: string) => <Text type="secondary">{e || '-'}</Text>,
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      width: 200,
      render: (t: string) => (
        <Text className="mono" style={{ fontSize: 12 }}>
          {formatTime(t)}
        </Text>
      ),
    },
  ];

  const submit = () => {
    if (!name.trim()) {
      message.warning('请输入用户名');
      return;
    }
    createMut.mutate({
      name: name.trim(),
      email: email.trim(),
      org_id: orgId.trim(),
      role: role.trim(),
    });
  };

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">用户 Users</h2>
          <p className="page-subtitle">平台用户管理（docs 17 节权限模型），通过 Membership 与组织/角色关联。</p>
        </div>
        <Space>
          <Button icon={<ReloadOutlined />} onClick={() => refetch()}>
            刷新
          </Button>
        </Space>
      </div>

      <Card>
        <Space style={{ marginBottom: 16 }}>
          <Input
            placeholder="用户名"
            value={name}
            onChange={(e) => setName(e.target.value)}
            onPressEnter={submit}
            style={{ width: 200 }}
          />
          <Input
            placeholder="邮箱（可选）"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            onPressEnter={submit}
            style={{ width: 240 }}
          />
          <Input
            placeholder="组织 ID（默认 org_default）"
            value={orgId}
            onChange={(e) => setOrgId(e.target.value)}
            onPressEnter={submit}
            style={{ width: 220 }}
          />
          <Input
            placeholder="角色（默认 viewer）"
            value={role}
            onChange={(e) => setRole(e.target.value)}
            onPressEnter={submit}
            style={{ width: 180 }}
          />
          <Button type="primary" icon={<PlusOutlined />} loading={createMut.isPending} onClick={submit}>
            新建用户
          </Button>
        </Space>

        <Table
          rowKey="id"
          loading={isLoading}
          columns={columns}
          dataSource={users}
          pagination={false}
        />
      </Card>
    </div>
  );
}
