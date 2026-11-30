import { Card, Table, Tag, Typography, Button, Space } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';

const { Text } = Typography;

function formatTime(t: string): string {
  const d = new Date(t);
  return isNaN(d.getTime()) ? t : d.toLocaleString();
}

function formatSize(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(2)} MB`;
}

export default function ArtifactStoragePage() {
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['artifacts'],
    queryFn: api.listArtifacts,
  });

  const artifacts = data?.artifacts ?? [];

  const columns = [
    {
      title: '类型',
      dataIndex: 'type',
      width: 120,
      render: (t: string) => <Tag color="blue">{t}</Tag>,
    },
    { title: '实验', dataIndex: 'experiment_id', render: (id: string) => <Text className="mono">{id}</Text> },
    {
      title: '候选',
      dataIndex: 'candidate_id',
      render: (id: string) => <Text className="mono" type="secondary">{id || '-'}</Text>,
    },
    {
      title: '哈希',
      dataIndex: 'hash',
      render: (h: string) => (
        <Text className="mono" type="secondary" style={{ fontSize: 12 }}>
          {h?.slice(0, 16)}…
        </Text>
      ),
    },
    {
      title: '大小',
      dataIndex: 'size',
      width: 100,
      render: (s: number) => <Text>{formatSize(s)}</Text>,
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
          <h2 className="page-title">产物存储 Artifact Storage</h2>
          <p className="page-subtitle">
            实验产物（D04 §17）：候选 metrics 以 JSON 落盘到 .rsi/artifacts，sha256 校验。单机文件存储，元数据在进程内。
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
          rowKey="artifact_id"
          loading={isLoading}
          columns={columns}
          dataSource={artifacts}
          pagination={{ pageSize: 20 }}
          locale={{ emptyText: '暂无产物（运行优化任务后自动落盘）' }}
        />
      </Card>
    </div>
  );
}
