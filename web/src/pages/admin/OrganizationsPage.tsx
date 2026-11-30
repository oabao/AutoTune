import { useState } from 'react';
import { Card, Table, Tag, Typography, Button, Space, Input, message } from 'antd';
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';

const { Text } = Typography;

function formatTime(t: string): string {
  const d = new Date(t);
  return isNaN(d.getTime()) ? t : d.toLocaleString();
}

export default function OrganizationsPage() {
  const qc = useQueryClient();
  const [name, setName] = useState('');
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['organizations'],
    queryFn: api.listOrganizations,
  });

  const createMut = useMutation({
    mutationFn: api.createOrganization,
    onSuccess: () => {
      message.success('组织已创建');
      setName('');
      qc.invalidateQueries({ queryKey: ['organizations'] });
    },
    onError: (e: Error) => message.error(e.message),
  });

  const orgs = data?.organizations ?? [];

  const columns = [
    { title: '名称', dataIndex: 'name', render: (n: string) => <Text strong>{n}</Text> },
    {
      title: '状态',
      dataIndex: 'status',
      width: 120,
      render: (s: string) => <Tag color={s === 'ACTIVE' ? 'green' : 'default'}>{s}</Tag>,
    },
    {
      title: '描述',
      dataIndex: 'description',
      render: (d: string) => <Text type="secondary">{d || '-'}</Text>,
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
      message.warning('请输入组织名称');
      return;
    }
    createMut.mutate(name.trim());
  };

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">组织 Organizations</h2>
          <p className="page-subtitle">租户与组织管理（ControlPlane §8），每个组织独立承载项目与优化任务。</p>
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
            placeholder="组织名称"
            value={name}
            onChange={(e) => setName(e.target.value)}
            onPressEnter={submit}
            style={{ width: 240 }}
          />
          <Button type="primary" icon={<PlusOutlined />} loading={createMut.isPending} onClick={submit}>
            新建组织
          </Button>
        </Space>

        <Table
          rowKey="id"
          loading={isLoading}
          columns={columns}
          dataSource={orgs}
          pagination={false}
        />
      </Card>
    </div>
  );
}
