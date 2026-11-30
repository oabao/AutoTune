import { useState } from 'react';
import {
  Card,
  Table,
  Button,
  Space,
  Tag,
  Drawer,
  Input,
  Select,
  InputNumber,
  Switch,
  message,
  Typography,
} from 'antd';
import { ReloadOutlined, EditOutlined } from '@ant-design/icons';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { ModelRoleInfo } from '../../api/types';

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

export default function ModelProfilesPage() {
  const qc = useQueryClient();
  const { data, isLoading, refetch } = useQuery({
    queryKey: ['model-profiles'],
    queryFn: api.listModelProfiles,
  });
  const [editing, setEditing] = useState<ModelRoleInfo | null>(null);

  const profiles = data?.profiles ?? [];

  const columns = [
    { title: '角色', dataIndex: 'role', render: (r: string) => <Text className="mono">{r}</Text> },
    { title: '职责', dataIndex: 'role', render: (r: string) => ROLE_LABEL[r] ?? r },
    { title: '模型', dataIndex: 'model', render: (m: string) => <Tag color="blue">{m}</Tag> },
    { title: '协议', dataIndex: 'api_format', render: (f: string) => <Tag>{f}</Tag> },
    {
      title: '端点',
      dataIndex: 'base_url',
      render: (b: string) => <Text type="secondary" style={{ fontSize: 12 }}>{b}</Text>,
    },
    {
      title: '状态',
      dataIndex: 'enabled',
      render: (e: boolean) => <Tag color={e ? 'green' : 'default'}>{e ? '启用' : '停用'}</Tag>,
    },
    {
      title: '操作',
      key: 'op',
      render: (_: unknown, r: ModelRoleInfo) => (
        <Button size="small" icon={<EditOutlined />} onClick={() => setEditing(r)}>
          编辑
        </Button>
      ),
    },
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">模型配置 Model Profiles</h2>
          <p className="page-subtitle">按角色路由模型（DEC-009），各 Agent 角色可独立挂不同模型，密钥加密存储。</p>
        </div>
        <Button icon={<ReloadOutlined />} onClick={() => refetch()}>
          刷新
        </Button>
      </div>

      <Card>
        <Table
          rowKey="role"
          loading={isLoading}
          columns={columns}
          dataSource={profiles}
          pagination={false}
        />
      </Card>

      <EditDrawer
        profile={editing}
        onClose={() => setEditing(null)}
        onSaved={() => {
          setEditing(null);
          qc.invalidateQueries({ queryKey: ['model-profiles'] });
          qc.invalidateQueries({ queryKey: ['config'] });
        }}
      />
    </div>
  );
}

function EditDrawer({
  profile,
  onClose,
  onSaved,
}: {
  profile: ModelRoleInfo | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [baseUrl, setBaseUrl] = useState('');
  const [apiFormat, setApiFormat] = useState('anthropic');
  const [model, setModel] = useState('');
  const [authToken, setAuthToken] = useState('');
  const [enabled, setEnabled] = useState(true);
  const [temperature, setTemperature] = useState<number>(0.3);
  const [maxTokens, setMaxTokens] = useState<number>(4096);
  const [initialized, setInitialized] = useState(false);

  // 打开时用 profile 初始化表单。
  if (profile && !initialized) {
    setBaseUrl(profile.base_url);
    setApiFormat(profile.api_format);
    setModel(profile.model);
    setEnabled(profile.enabled);
    setInitialized(true);
  }
  if (!profile && initialized) {
    setInitialized(false);
  }

  const mut = useMutation({
    mutationFn: (body: Record<string, unknown>) => api.updateModelProfile(profile!.role, body),
    onSuccess: () => {
      message.success('已保存');
      onSaved();
    },
    onError: (e: Error) => message.error(e.message),
  });

  const submit = () => {
    if (!baseUrl || !model) {
      message.warning('base_url 和 model 不能为空');
      return;
    }
    mut.mutate({
      base_url: baseUrl,
      api_format: apiFormat,
      model,
      auth_token: authToken,
      temperature,
      max_tokens: maxTokens,
      enabled,
    });
  };

  return (
    <Drawer
      title={`编辑模型配置 · ${profile?.role ?? ''}`}
      width={480}
      open={!!profile}
      onClose={onClose}
      extra={
        <Space>
          <Button onClick={onClose}>取消</Button>
          <Button type="primary" loading={mut.isPending} onClick={submit}>
            保存
          </Button>
        </Space>
      }
    >
      <Space direction="vertical" size={16} style={{ width: '100%' }}>
        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>Base URL</div>
          <Input value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} placeholder="https://api.deepseek.com/anthropic" />
        </div>
        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>协议</div>
          <Select
            style={{ width: '100%' }}
            value={apiFormat}
            onChange={setApiFormat}
            options={[
              { value: 'anthropic', label: 'Anthropic (/v1/messages)' },
              { value: 'openai', label: 'OpenAI (/chat/completions)' },
            ]}
          />
        </div>
        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>模型名</div>
          <Input value={model} onChange={(e) => setModel(e.target.value)} placeholder="deepseek-flash" />
        </div>
        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>Auth Token（留空则保留原值）</div>
          <Input.Password value={authToken} onChange={(e) => setAuthToken(e.target.value)} placeholder="sk-..." />
        </div>
        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>Temperature</div>
          <InputNumber min={0} max={2} step={0.1} value={temperature} onChange={(v) => setTemperature(v ?? 0.3)} />
        </div>
        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>Max Tokens</div>
          <InputNumber min={1} value={maxTokens} onChange={(v) => setMaxTokens(v ?? 4096)} />
        </div>
        <div>
          <div style={{ marginBottom: 8, fontWeight: 500 }}>启用</div>
          <Switch checked={enabled} onChange={setEnabled} />
        </div>
      </Space>
    </Drawer>
  );
}
