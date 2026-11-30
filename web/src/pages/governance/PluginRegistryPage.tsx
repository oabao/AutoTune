import { useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Descriptions,
  Drawer,
  Input,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Tooltip,
  Typography,
  Upload,
  message,
} from 'antd';
import {
  EyeOutlined,
  PauseCircleOutlined,
  PlayCircleOutlined,
  PlusOutlined,
  ReloadOutlined,
  UploadOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { AdapterInfo, AdapterStatus, UploadResult } from '../../api/types';

const { Text } = Typography;

const CAPABILITY_LABEL: Record<string, string> = {
  program_discovery: '程序发现',
  parameter_discovery: '参数发现',
  runtime_tuning: '运行时调优',
  profiling: '性能剖析',
  benchmark: '基准测试',
  correctness_validation: '正确性校验',
  source_analysis: '源码分析',
  source_patch: '源码补丁',
  build: '构建',
  dependency_tuning: '依赖调优',
  distributed_optimization: '分布式优化',
  domain_compaction_metrics: 'Compaction 指标',
  domain_query_profile: '查询 Profile',
  domain_config_rollback: '配置安全变更与回滚',
  domain_data_validation: '数据正确性验证',
  domain_message_integrity: '消息完整性验证',
  domain_recovery_validation: '故障恢复验证',
  domain_broker_metrics: 'Broker 指标',
};

const STATUS_LABEL: Record<string, string> = {
  enabled: '启用',
  disabled: '停用',
  error: '错误',
};

const STATUS_DOT_COLOR: Record<string, string> = {
  enabled: '#22c55e',
  disabled: '#64748b',
  error: '#ef4444',
};

const TYPE_OPTIONS = [
  { value: '', label: '全部类型' },
  { value: 'generic', label: 'generic' },
  { value: 'language', label: 'language' },
  { value: 'domain', label: 'domain' },
];

const LANGUAGE_OPTIONS = [
  { value: '', label: '全部语言' },
  { value: 'go', label: 'go' },
  { value: 'python', label: 'python' },
  { value: 'cpp', label: 'cpp' },
  { value: 'java', label: 'java' },
];

const STATUS_OPTIONS = [
  { value: '', label: '全部状态' },
  { value: 'enabled', label: '启用' },
  { value: 'disabled', label: '停用' },
  { value: 'error', label: '错误' },
];

function capabilityLabel(cap: string): string {
  return CAPABILITY_LABEL[cap] ?? cap;
}

function StatusDot({ status }: { status: string }) {
  return (
    <span
      style={{
        width: 8,
        height: 8,
        borderRadius: '50%',
        background: STATUS_DOT_COLOR[status] ?? '#64748b',
        display: 'inline-block',
      }}
    />
  );
}

function CapabilitiesCell({ caps }: { caps: string[] }) {
  const shown = caps.slice(0, 4);
  const rest = caps.length - shown.length;
  return (
    <Space wrap size={4}>
      {shown.map((c) => (
        <Tag key={c} color="blue">
          {capabilityLabel(c)}
        </Tag>
      ))}
      {rest > 0 && (
        <Tag key="__more" color="default">
          +{rest}
        </Tag>
      )}
    </Space>
  );
}

export default function PluginRegistryPage() {
  const qc = useQueryClient();
  const [type, setType] = useState<string>('');
  const [language, setLanguage] = useState<string>('');
  const [status, setStatus] = useState<string>('');
  const [detail, setDetail] = useState<AdapterInfo | null>(null);

  // 注册插件抽屉状态。
  const [registerOpen, setRegisterOpen] = useState(false);
  const [regAdapterId, setRegAdapterId] = useState('');
  const [regArtifactUri, setRegArtifactUri] = useState('');
  const [uploadMeta, setUploadMeta] = useState<UploadResult & { name: string } | null>(null);
  const [uploading, setUploading] = useState(false);
  const [registerError, setRegisterError] = useState<string | null>(null);

  const resetRegisterForm = () => {
    setRegAdapterId('');
    setRegArtifactUri('');
    setUploadMeta(null);
    setRegisterError(null);
  };

  const handleUpload = async (file: File) => {
    setUploading(true);
    setRegisterError(null);
    try {
      const up = await api.uploadAdapterArtifact(file);
      setUploadMeta({ ...up, name: file.name });
      setRegArtifactUri(up.artifact_uri);
      message.success('制品已上传');
    } catch (e) {
      setRegisterError((e as Error).message);
    } finally {
      setUploading(false);
    }
  };

  const registerMut = useMutation({
    mutationFn: () =>
      api.registerAdapter({ adapter_id: regAdapterId.trim(), artifact_uri: regArtifactUri.trim() }),
    onSuccess: (res) => {
      if (res.status === 'error') {
        message.warning(`插件已注册但启动失败：${res.error_reason ?? '未知原因'}`);
      } else {
        message.success('插件注册成功');
      }
      setRegisterOpen(false);
      resetRegisterForm();
      qc.invalidateQueries({ queryKey: ['adapters'] });
    },
    onError: (err: Error) => {
      setRegisterError(err.message);
    },
  });

  const queryKey = ['adapters', type, language, status];
  const { data, isLoading, isError, error, refetch } = useQuery({
    queryKey,
    queryFn: () =>
      api.listAdapters({
        type: type || undefined,
        language: language || undefined,
        status: status || undefined,
      }),
  });
  const adapters = data?.adapters ?? [];

  const statusMut = useMutation({
    mutationFn: (v: { id: string; next: AdapterStatus }) =>
      v.next === 'enabled' ? api.enableAdapter(v.id) : api.disableAdapter(v.id),
    onMutate: async (v) => {
      await qc.cancelQueries({ queryKey });
      const prev = qc.getQueryData<{ adapters: AdapterInfo[] }>(queryKey);
      qc.setQueryData<{ adapters: AdapterInfo[] }>(queryKey, (old) => ({
        adapters: (old?.adapters ?? []).map((a) =>
          a.adapter_id === v.id ? { ...a, status: v.next } : a,
        ),
      }));
      return { prev };
    },
    onError: (err: Error, _v, ctx) => {
      if (ctx?.prev) qc.setQueryData(queryKey, ctx.prev);
      message.error(err.message);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ['adapters'] }),
  });

  const columns = [
    {
      title: '适配器 ID',
      dataIndex: 'adapter_id',
      render: (id: string) => (
        <Text className="mono" strong>
          {id}
        </Text>
      ),
    },
    {
      title: '类型',
      dataIndex: 'type',
      width: 100,
      render: (t: string) => <Tag>{t}</Tag>,
    },
    {
      title: '版本',
      dataIndex: 'version',
      width: 100,
      render: (v: string) => <Text className="mono">{v}</Text>,
    },
    {
      title: '语言',
      dataIndex: 'language',
      width: 90,
      render: (l: string) => <Text className="mono">{l || '-'}</Text>,
    },
    {
      title: '能力',
      dataIndex: 'capabilities',
      render: (caps: string[]) => <CapabilitiesCell caps={caps ?? []} />,
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 130,
      render: (s: string, r: AdapterInfo) => {
        const dot = (
          <Space size={6}>
            <StatusDot status={s} />
            <Text>{STATUS_LABEL[s] ?? s}</Text>
          </Space>
        );
        if (s === 'error' && r.error_reason) {
          return <Tooltip title={r.error_reason}>{dot}</Tooltip>;
        }
        return dot;
      },
    },
    {
      title: '权限',
      dataIndex: 'permissions',
      width: 140,
      render: (p: string) => <Text type="secondary">{p}</Text>,
    },
    {
      title: '操作',
      key: 'op',
      width: 190,
      render: (_: unknown, r: AdapterInfo) => {
        const isDisabled = r.status === 'disabled';
        const isError = r.status === 'error';
        const next: AdapterStatus = isDisabled || isError ? 'enabled' : 'disabled';
        return (
          <Space>
            <Popconfirm
              title={next === 'enabled' ? '确认启用该插件？' : '确认停用该插件？'}
              description={
                next === 'enabled'
                  ? `启用 ${r.adapter_id}`
                  : `停用 ${r.adapter_id}，相关程序解析将降级`
              }
              onConfirm={() => statusMut.mutate({ id: r.adapter_id, next })}
              okText="确认"
              cancelText="取消"
            >
              <Button
                size="small"
                danger={next === 'disabled'}
                icon={next === 'enabled' ? <PlayCircleOutlined /> : <PauseCircleOutlined />}
                loading={statusMut.isPending && statusMut.variables?.id === r.adapter_id}
              >
                {isDisabled ? '启用' : isError ? '启用（重试）' : '停用'}
              </Button>
            </Popconfirm>
            <Button size="small" icon={<EyeOutlined />} onClick={() => setDetail(r)}>
              详情
            </Button>
          </Space>
        );
      },
    },
  ];

  return (
    <div className="page">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 className="page-title">插件管理 Plugins</h2>
          <p className="page-subtitle">
            内置插件由启动时自动注册，此处提供状态查询与启停（P1 插件治理）。
          </p>
        </div>
        <Space>
          <Button type="primary" icon={<PlusOutlined />} onClick={() => setRegisterOpen(true)}>
            注册插件
          </Button>
          <Button icon={<ReloadOutlined />} onClick={() => refetch()}>
            刷新
          </Button>
        </Space>
      </div>

      <Card style={{ marginBottom: 16 }}>
        <Space wrap>
          <Select
            value={type}
            onChange={setType}
            style={{ width: 140 }}
            options={TYPE_OPTIONS}
            placeholder="类型"
          />
          <Select
            value={language}
            onChange={setLanguage}
            style={{ width: 140 }}
            options={LANGUAGE_OPTIONS}
            placeholder="语言"
          />
          <Select
            value={status}
            onChange={setStatus}
            style={{ width: 140 }}
            options={STATUS_OPTIONS}
            placeholder="状态"
          />
        </Space>
      </Card>

      <Card>
        <Table
          rowKey="adapter_id"
          loading={isLoading}
          columns={columns}
          dataSource={adapters}
          pagination={false}
          locale={{ emptyText: isError ? '加载失败，请重试' : '暂无插件（内置插件场景不应为空）' }}
        />
        {isError && (
          <div style={{ marginTop: 12, textAlign: 'center' }}>
            <Text type="danger">{error?.message ?? '加载失败'}</Text>
            <Button size="small" onClick={() => refetch()} style={{ marginLeft: 8 }}>
              重试
            </Button>
          </div>
        )}
      </Card>

      <Drawer
        title={detail ? `插件详情 · ${detail.adapter_id}` : '插件详情'}
        width={540}
        open={detail !== null}
        onClose={() => setDetail(null)}
      >
        {detail && (
          <Descriptions column={1} bordered size="small">
            <Descriptions.Item label="Adapter ID">
              <Text className="mono">{detail.adapter_id}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="名称">{detail.name || '-'}</Descriptions.Item>
            <Descriptions.Item label="类型">
              <Tag>{detail.type}</Tag>
            </Descriptions.Item>
            <Descriptions.Item label="版本">
              <Text className="mono">{detail.version}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="SDK 版本">
              <Text className="mono">{detail.sdk_version}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="语言">
              <Text className="mono">{detail.language || '-'}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="能力分级">
              <Text className="mono">{detail.capability_level || '-'}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="状态">
              <Space size={6}>
                <StatusDot status={detail.status} />
                <Text>{STATUS_LABEL[detail.status] ?? detail.status}</Text>
              </Space>
            </Descriptions.Item>
            <Descriptions.Item label="权限">{detail.permissions}</Descriptions.Item>
            {detail.error_reason && (
              <Descriptions.Item label="错误原因">
                <Text type="danger" style={{ fontSize: 12 }}>
                  {detail.error_reason}
                </Text>
              </Descriptions.Item>
            )}
            <Descriptions.Item label="制品">
              {detail.source === 'external' ? (
                <Text className="mono" style={{ fontSize: 12, wordBreak: 'break-all' }}>
                  {detail.artifact_uri || '-'}
                </Text>
              ) : (
                <Text type="secondary">内置（无制品）</Text>
              )}
            </Descriptions.Item>
            {detail.source === 'external' && (
              <Descriptions.Item label="权限清单">
                <pre
                  style={{
                    margin: 0,
                    fontSize: 11,
                    maxHeight: 180,
                    overflow: 'auto',
                    background: 'rgba(255,255,255,0.03)',
                    padding: 8,
                    borderRadius: 4,
                  }}
                >
                  {JSON.stringify(detail.permission_manifest ?? {}, null, 2)}
                </pre>
              </Descriptions.Item>
            )}
            {detail.compatibility && (
              <Descriptions.Item label="兼容性状态">
                <Space direction="vertical" size={2} style={{ width: '100%' }}>
                  <Text style={{ fontSize: 12 }}>
                    SDK {detail.compatibility.sdk_compatible ? '✓' : '✗'}（{detail.compatibility.sdk_version} vs{' '}
                    {detail.compatibility.runtime_sdk_version}）
                  </Text>
                  <Text style={{ fontSize: 12 }}>
                    OS {detail.compatibility.os_compatible ? '✓' : '✗'}（{detail.compatibility.os}）
                  </Text>
                  <Text style={{ fontSize: 12 }}>
                    架构 {detail.compatibility.arch_compatible ? '✓' : '✗'}（{detail.compatibility.architecture}）
                  </Text>
                  <Text style={{ fontSize: 12 }}>
                    隔离级别：{detail.compatibility.isolation_level}
                  </Text>
                  {detail.compatibility.error && (
                    <Text type="danger" style={{ fontSize: 12 }}>
                      {detail.compatibility.error}
                    </Text>
                  )}
                </Space>
              </Descriptions.Item>
            )}
            <Descriptions.Item label="能力">
              <CapabilitiesCell caps={detail.capabilities ?? []} />
            </Descriptions.Item>
            <Descriptions.Item label="支持语言">
              <Space wrap size={4}>
                {(detail.supported_languages ?? []).map((l) => (
                  <Tag key={l}>{l}</Tag>
                ))}
              </Space>
            </Descriptions.Item>
            <Descriptions.Item label="支持程序类型">
              <Space wrap size={4}>
                {(detail.supported_program_types ?? []).map((t) => (
                  <Tag key={t}>{t}</Tag>
                ))}
              </Space>
            </Descriptions.Item>
            {(detail.domain_operations ?? []).length > 0 && (
              <Descriptions.Item label="领域操作">
                <Space direction="vertical" size={4} style={{ width: '100%' }}>
                  {(detail.domain_operations ?? []).map((op) => (
                    <Text key={op.name} className="mono" style={{ fontSize: 12 }}>
                      {op.name} — {op.label}（{op.description}）
                    </Text>
                  ))}
                </Space>
              </Descriptions.Item>
            )}
            {(detail.metric_schemas ?? []).length > 0 && (
              <Descriptions.Item label="指标 Schema">
                <Space direction="vertical" size={2}>
                  {(detail.metric_schemas ?? []).map((m) => (
                    <Text key={m.name} type="secondary" style={{ fontSize: 12 }}>
                      {m.name}（{m.type}，{m.unit ?? '-'}）
                    </Text>
                  ))}
                </Space>
              </Descriptions.Item>
            )}
            {detail.runtime_requirements &&
              ((detail.runtime_requirements.supported_os ?? []).length > 0 ||
                (detail.runtime_requirements.supported_architectures ?? []).length > 0) && (
                <Descriptions.Item label="运行环境">
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    OS: {(detail.runtime_requirements.supported_os ?? []).join(', ') || '-'} ·
                    Arch:{' '}
                    {(detail.runtime_requirements.supported_architectures ?? []).join(', ') || '-'}
                  </Text>
                </Descriptions.Item>
              )}
          </Descriptions>
        )}
      </Drawer>

      <Drawer
        title="注册插件"
        width={480}
        open={registerOpen}
        onClose={() => {
          setRegisterOpen(false);
          resetRegisterForm();
        }}
        extra={
          <Space>
            <Button
              onClick={() => {
                setRegisterOpen(false);
                resetRegisterForm();
              }}
            >
              取消
            </Button>
            <Button
              type="primary"
              loading={registerMut.isPending}
              disabled={!regAdapterId.trim() || !regArtifactUri.trim()}
              onClick={() => registerMut.mutate()}
            >
              提交注册
            </Button>
          </Space>
        }
      >
        <Space direction="vertical" size={16} style={{ width: '100%' }}>
          {registerError && <Alert type="error" message={registerError} showIcon />}
          <div>
            <Text strong>Adapter ID</Text>
            <Input
              style={{ marginTop: 6 }}
              placeholder="如 demo-remote-adapter"
              value={regAdapterId}
              onChange={(e) => setRegAdapterId(e.target.value)}
            />
          </div>
          <div>
            <Text strong>制品（上传 tar.gz）</Text>
            <div style={{ marginTop: 6 }}>
              <Upload
                accept=".tar.gz,.tgz"
                showUploadList={false}
                beforeUpload={(file) => {
                  void handleUpload(file);
                  return false;
                }}
              >
                <Button loading={uploading} icon={<UploadOutlined />}>
                  上传 tar.gz
                </Button>
              </Upload>
            </div>
            {uploadMeta && (
              <Alert
                style={{ marginTop: 8 }}
                type="success"
                message={
                  <Space direction="vertical" size={0}>
                    <Text style={{ fontSize: 12 }}>文件：{uploadMeta.name}</Text>
                    <Text style={{ fontSize: 12 }} className="mono">
                      SHA256：{uploadMeta.sha256}
                    </Text>
                    <Text style={{ fontSize: 12 }}>大小：{uploadMeta.size_bytes} 字节</Text>
                  </Space>
                }
              />
            )}
          </div>
          <div>
            <Text strong>或直接填写 artifact_uri</Text>
            <Input
              style={{ marginTop: 6 }}
              placeholder="受控本地 tar.gz 路径"
              value={regArtifactUri}
              onChange={(e) => setRegArtifactUri(e.target.value)}
            />
          </div>
        </Space>
      </Drawer>
    </div>
  );
}
