import { Card, Tag, Descriptions, Table, Typography, Space, Button, Form, Input, Select, Switch, message, Alert } from 'antd';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useParams } from 'react-router-dom';
import { useState } from 'react';
import { CheckCircleOutlined, MinusCircleOutlined, ExperimentOutlined, SaveOutlined, PlusOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { api } from '../../api/client';
import type {
  AdmissionResult, Parameter, BuildSpec, FunctionInfo, DomainCapability, ComponentOpResult, EvolutionContractResponse,
} from '../../api/types';
import { contractBadges, contractFields, decideAdmissionView, prescreenRequest } from './evolutionAdmission';
import type { AdmissionFormValues } from './evolutionAdmission';

const { Text } = Typography;

export default function ProgramPage() {
  const { programId = '' } = useParams();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [form] = Form.useForm();

  const { data, isLoading } = useQuery({
    queryKey: ['discovery', programId],
    queryFn: () => api.getDiscovery(programId),
    enabled: !!programId,
  });

  const { data: buildData } = useQuery({
    queryKey: ['build-spec', programId],
    queryFn: () => api.getBuildSpec(programId),
    enabled: !!programId,
  });

  const saveMutation = useMutation({
    mutationFn: (spec: BuildSpec) => api.updateBuildSpec(programId, spec),
    onSuccess: () => {
      message.success('已保存构建/测试/验证契约');
      qc.invalidateQueries({ queryKey: ['build-spec', programId] });
    },
  });

  const paramCols = [
    { title: '参数', dataIndex: 'name', render: (v: string) => <Text className="mono">{v}</Text> },
    { title: '类型', dataIndex: 'type' },
    { title: '范围', key: 'range', render: (_: unknown, p: Parameter) => (p.enum ? p.enum.join(' / ') : `${p.min} ~ ${p.max}`) },
    { title: '默认', dataIndex: 'default', render: (v: unknown) => String(v ?? '-') },
  ];

  const funcCols = [
    { title: '函数', dataIndex: 'name', render: (v: string) => <Text className="mono">{v}</Text> },
    { title: '行号', key: 'lines', render: (_: unknown, f: FunctionInfo) => `${f.line_start ?? '-'} ~ ${f.line_end ?? '-'}` },
    { title: '调用关系', dataIndex: 'calls', render: (calls: string[] | undefined) => (calls?.length ? calls.map((c) => <Tag key={c} className="mono" style={{ marginRight: 4 }}>{c}</Tag>) : '-') },
  ];

  const spec = buildData?.build_spec;

  return (
    <div className="page">
      <Space align="center" size={12}>
        <h2 className="page-title" style={{ margin: 0 }}>
          {programId} · 发现报告
        </h2>
        <Button icon={<ExperimentOutlined />} type="primary" onClick={() => navigate('/optimization/tasks?new=1')}>
          发起优化
        </Button>
      </Space>
      <p className="page-subtitle" style={{ marginTop: 8 }}>
        Program Discovery Report（ControlPlane §4.4 自动发现）。
      </p>

      <EvolutionAdmissionPanel key={programId} programId={programId} />

      <Card loading={isLoading}>
        <Descriptions column={2} size="small" bordered>
          <Descriptions.Item label="语言">{data?.language ?? '-'}</Descriptions.Item>
          <Descriptions.Item label="模块">{data?.module ?? '-'}</Descriptions.Item>
          {data?.go_version && <Descriptions.Item label="Go 版本">{data.go_version}</Descriptions.Item>}
        </Descriptions>

        <div style={{ margin: '16px 0 8px', fontWeight: 500 }}>已检测能力 Capabilities</div>
        <Space wrap>
          {(data?.capabilities ?? []).map((c) => (
            <Tag key={c} color="green" icon={<CheckCircleOutlined />}>
              {c}
            </Tag>
          ))}
          {(data?.limitations ?? []).map((c) => (
            <Tag key={c} icon={<MinusCircleOutlined />}>
              {c}
            </Tag>
          ))}
        </Space>

        <div style={{ margin: '16px 0 8px', fontWeight: 500 }}>可调参数 Parameters</div>
        <Table
          rowKey="name"
          size="small"
          columns={paramCols}
          dataSource={data?.parameters ?? []}
          pagination={false}
        />

        <div style={{ margin: '16px 0 8px', fontWeight: 500 }}>源码结构 Functions（统一程序模型 D03 §3.3.1）</div>
        <Table
          rowKey="name"
          size="small"
          columns={funcCols}
          dataSource={data?.functions ?? []}
          pagination={false}
        />

        {(data?.dependencies?.length ?? 0) > 0 && (
          <>
            <div style={{ margin: '16px 0 8px', fontWeight: 500 }}>依赖 Dependencies</div>
            <Space wrap>
              {data!.dependencies!.map((d) => (
                <Tag key={d} className="mono">{d}</Tag>
              ))}
            </Space>
          </>
        )}
      </Card>

      <DomainCapabilitiesPanel programId={programId} capabilities={data?.domain_capabilities ?? []} />

      <Card
        style={{ marginTop: 16 }}
        title="构建 / 测试 / 验证契约（Build & Correctness Contract，D03 §3.3 + D06 §4.6）"
      >
        <p className="page-subtitle">
          针对复杂开源项目（如 StarRocks/Pulsar），在此声明「怎么编译、怎么测试、怎么验证、怎么部署」。
          未填写时，Adapter 使用内置默认（demo 的单文件编译）。
        </p>
        <Form
          form={form}
          layout="vertical"
          initialValues={spec ?? {}}
          key={JSON.stringify(spec ?? {})}
          onFinish={(values: BuildSpec) => {
            const v = { ...values };
            v.checks = (values.checks ?? []).map((c) => {
              const raw = c as unknown as Record<string, unknown>;
              const { rules_json, ...rest } = raw;
              if (typeof rules_json === 'string' && rules_json.trim()) {
                try {
                  return { ...rest, rules: JSON.parse(rules_json) };
                } catch {
                  message.error(`检查项「${c.name}」的不变量规则 JSON 格式错误`);
                  return rest;
                }
              }
              return rest;
            }) as BuildSpec['checks'];
            saveMutation.mutate(v);
          }}
        >
          <Form.Item label="源码目录（相对项目根，可留空）" name="source_dir">
            <Input placeholder="如 starrocks/ 或 pulsar/" />
          </Form.Item>
          <Form.Item label="构建系统" name="build_system">
            <Select
              allowClear
              options={[
                { value: 'cmake', label: 'CMake' },
                { value: 'maven', label: 'Maven' },
                { value: 'make', label: 'Make' },
                { value: 'g++', label: 'g++（单文件）' },
                { value: 'javac', label: 'javac（单文件）' },
                { value: 'custom', label: '自定义' },
              ]}
            />
          </Form.Item>
          <Form.Item label="构建命令（shell）" name="build_command">
            <Input.TextArea rows={2} placeholder="如 cmake -B build && cmake --build build -j，或 mvn -q package -DskipTests" />
          </Form.Item>
          <Form.Item label="测试命令（shell）" name="test_command">
            <Input.TextArea rows={2} placeholder="如 ctest --test-dir build，或 mvn test" />
          </Form.Item>
          <Form.Item label="正确性验证命令（shell，退出码 0 = 通过）" name="validation_command">
            <Input.TextArea rows={2} placeholder="如 ./run-tests.sh，或 mvn verify" />
          </Form.Item>
          <Form.Item label="静态检查命令（shell，可选）" name="static_check_command">
            <Input placeholder="如 go vet ./... 或 clang-tidy，留空用语言默认" />
          </Form.Item>
          <Form.Item label="部署方式" name="deploy_type">
            <Select
              allowClear
              options={[
                { value: 'docker', label: 'Docker' },
                { value: 'binary', label: '二进制' },
                { value: 'cluster', label: '集群' },
              ]}
            />
          </Form.Item>
          <Form.Item label="部署配置（JSON）" name="deploy_spec">
            <Input.TextArea rows={2} placeholder='如 {"image": "starrocks:4.0.11"}' />
          </Form.Item>

          <Form.List name="checks">
            {(fields, { add, remove }) => (
              <div style={{ marginBottom: 16 }}>
                <div style={{ fontWeight: 500, marginBottom: 8 }}>
                  正确性检查项（D06 §4.6：多检查项 + 强制门禁 + 失败策略）
                </div>
                {fields.map(({ key, name, ...restField }) => (
                  <Card key={key} size="small" style={{ marginBottom: 8 }}>
                    <Space align="start" wrap style={{ display: 'flex' }}>
                      <Form.Item {...restField} name={[name, 'type']} label="类型" style={{ width: 170 }}>
                        <Select
                          options={[
                            { value: 'unit', label: '单元测试 Unit' },
                            { value: 'integration', label: '集成测试 Integration' },
                            { value: 'regression', label: '回归测试 Regression' },
                            { value: 'data_consistency', label: '数据一致性 Data' },
                            { value: 'protocol', label: '协议兼容 Protocol' },
                            { value: 'output_compare', label: '输出对比 Compare' },
                            { value: 'invariant', label: '不变量 Invariant' },
                            { value: 'custom', label: '自定义 Custom' },
                          ]}
                        />
                      </Form.Item>
                      <Form.Item {...restField} name={[name, 'name']} label="检查内容" style={{ width: 220 }}>
                        <Input placeholder="如 单元测试 / 数据一致性" />
                      </Form.Item>
                      <Form.Item {...restField} name={[name, 'mandatory']} label="强制门禁" valuePropName="checked" style={{ width: 100 }}>
                        <Switch />
                      </Form.Item>
                      <Form.Item {...restField} name={[name, 'failure_policy']} label="失败策略" style={{ width: 130 }}>
                        <Select
                          options={[
                            { value: 'reject', label: '拒绝候选' },
                            { value: 'warn', label: '仅告警' },
                          ]}
                        />
                      </Form.Item>
                      <MinusCircleOutlined onClick={() => remove(name)} style={{ marginTop: 30, color: '#ff4d4f' }} />
                    </Space>
                    <Form.Item {...restField} name={[name, 'command']} label="执行命令（shell）" style={{ marginBottom: 4 }}>
                      <Input placeholder="如 ./run-ut.sh 或 ctest --test-dir build" />
                    </Form.Item>
                    <Form.Item {...restField} name={[name, 'success_condition']} label="成功条件" style={{ marginBottom: 4 }}>
                      <Input placeholder="exit0（默认）/ contains:子串 / regex:正则 / always" />
                    </Form.Item>
                    <Form.Item noStyle shouldUpdate={(prev, cur) => prev.checks?.[name]?.type !== cur.checks?.[name]?.type}>
                      {({ getFieldValue }) => {
                        const t = getFieldValue(['checks', name, 'type']);
                        if (t === 'output_compare') {
                          return (
                            <Form.Item {...restField} name={[name, 'reference_file']} label="参考文件（baseline 输出，相对项目根）" style={{ marginBottom: 0 }}>
                              <Input placeholder="如 baseline-output.json" />
                            </Form.Item>
                          );
                        }
                        if (t === 'invariant') {
                          return (
                            <Form.Item {...restField} name={[name, 'rules_json']} label="不变量规则（JSON 数组）" style={{ marginBottom: 0 }}>
                              <Input.TextArea rows={2} placeholder='如 [{"name":"no_lost","left_field":"output_count","operator":"==","right_field":"input_count"}]' />
                            </Form.Item>
                          );
                        }
                        return null;
                      }}
                    </Form.Item>
                  </Card>
                ))}
                <Button type="dashed" icon={<PlusOutlined />} onClick={() => add({ type: 'unit', mandatory: true, failure_policy: 'reject' })} block>
                  添加检查项
                </Button>
              </div>
            )}
          </Form.List>

          <Button type="primary" htmlType="submit" icon={<SaveOutlined />} loading={saveMutation.isPending}>
            保存契约
          </Button>
        </Form>
      </Card>
    </div>
  );
}

function EvolutionAdmissionPanel({ programId }: { programId: string }) {
  const contract = useQuery({
    queryKey: ['evolution-contract', programId],
    queryFn: () => api.getEvolutionContract(programId),
    enabled: !!programId,
  });
  return (
    <Card title="进化能力声明" loading={contract.isLoading} style={{ marginBottom: 16 }}>
      {contract.isError ? (
        <Alert type="error" showIcon message="契约读取失败" description={contract.error.message}
          action={<Button size="small" onClick={() => contract.refetch()}>重试</Button>} />
      ) : contract.data && (
        <>
          <EvolutionContractDetails projection={contract.data} />
          <CandidateAdmissionForm key={contract.data.evolution_version} programId={programId} declared={contract.data.declared} />
        </>
      )}
    </Card>
  );
}

export function EvolutionContractDetails({ projection }: { projection: EvolutionContractResponse }) {
  const { declaration, feasibility } = contractBadges(projection);
  return (
    <>
      <Space wrap style={{ marginBottom: 12 }}>
        <Tag color={declaration.color}>
          <span data-testid="contract-badge" data-state={declaration.state}>{declaration.text}</span>
        </Tag>
        <Tag data-state={feasibility.state} color={feasibility.color}>{feasibility.text}</Tag>
        {feasibility.reason && <Text type="secondary">{feasibility.reason}</Text>}
        {!projection.declared && projection.contract.declared && (
          <Text type="secondary">路由拦截构造，不冒充真实后端</Text>
        )}
      </Space>
      <Descriptions column={1} size="small" bordered>
        {contractFields(projection).map(([label, value]) => (
          <Descriptions.Item key={label} label={label}>{value}</Descriptions.Item>
        ))}
      </Descriptions>
    </>
  );
}

function CandidateAdmissionForm({ programId, declared }: { programId: string; declared: boolean }) {
  const admission = useMutation({
    mutationFn: (values: AdmissionFormValues) => api.checkCandidateAdmission(programId, prescreenRequest(values)),
  });
  return (
    <>
      <Typography.Title level={5}>候选准入校验</Typography.Title>
      <Form<AdmissionFormValues>
        name="candidate-admission" layout="vertical" disabled={admission.isPending}
        initialValues={{ kind: 'PARAMETER', level: 'L1', scopes: 'runtime', targetKind: 'PARAM', targetValue: 'workers' }}
        onValuesChange={() => admission.reset()} onFinish={values => admission.mutate(values)}
      >
        <Space wrap align="start">
          <Form.Item name="kind" label="kind"><Input list="admission-kinds" /></Form.Item>
          <Form.Item name="level" label="level"><Input list="admission-levels" /></Form.Item>
          <Form.Item name="scopes" label="触及的作用域"><Input placeholder="多个作用域用逗号分隔" /></Form.Item>
          <Form.Item name="targetKind" label="写入目标类型">
            <Select options={['PARAM', 'PATH', 'MODULE', 'TOPOLOGY'].map(value => ({ value }))} />
          </Form.Item>
          <Form.Item name="targetValue" label="写入目标"><Input /></Form.Item>
        </Space>
        <datalist id="admission-kinds">
          {['PARAMETER', 'CONFIG', 'RUNTIME', 'SOURCE', 'ARTIFACT'].map(value => <option key={value} value={value} />)}
        </datalist>
        <datalist id="admission-levels">
          {['L1', 'L2', 'L3', 'L4', 'L5'].map(value => <option key={value} value={value} />)}
        </datalist>
        <Form.Item>
          <Button htmlType="submit" type="primary" loading={admission.isPending}>候选准入校验</Button>
        </Form.Item>
      </Form>
      <div aria-live="polite">
        {admission.isError ? (
          <Alert type="error" showIcon message="准入请求失败" description={admission.error.message} />
        ) : admission.isPending ? (
          <Text type="secondary">校验中…</Text>
        ) : (
          <AdmissionDecision declared={declared} result={admission.data} />
        )}
      </div>
    </>
  );
}

export function AdmissionDecision({ declared, result }: { declared: boolean; result?: AdmissionResult }) {
  const view = decideAdmissionView(declared, result);
  return (
    <Descriptions column={1} size="small" bordered>
      <Descriptions.Item label="verdict">
        <Tag data-state={view.state} color={view.color}>{view.text}</Tag>
      </Descriptions.Item>
      {result && <Descriptions.Item label="code">{result.code || '—'}</Descriptions.Item>}
      {result && <Descriptions.Item label="reason">{result.reason || '—'}</Descriptions.Item>}
      {result && <Descriptions.Item label="effective_level">{result.effective_level || '—'}</Descriptions.Item>}
      {result && <Descriptions.Item label="declared">{String(result.declared)}</Descriptions.Item>}
    </Descriptions>
  );
}

function DomainCapabilitiesPanel({ programId, capabilities }: { programId: string; capabilities: DomainCapability[] }) {
  const [result, setResult] = useState<{ op: string; label: string; res: ComponentOpResult } | null>(null);
  const [runningOp, setRunningOp] = useState<string | null>(null);
  const [applyConfig, setApplyConfig] = useState<string>('');

  const runMutation = useMutation({
    mutationFn: ({ op, config }: { op: string; config?: Record<string, unknown> }) =>
      api.invokeComponentOp(programId, op, config),
    onSuccess: (res, vars) => {
      const cap = capabilities.find((c) => c.name === vars.op);
      setResult({ op: vars.op, label: cap?.label ?? vars.op, res });
    },
    onSettled: () => setRunningOp(null),
  });

  if (capabilities.length === 0) return null;

  const run = (op: string) => {
    setRunningOp(op);
    runMutation.mutate({ op });
  };

  const runApplyConfig = (op: string) => {
    let cfg: Record<string, unknown> = {};
    try {
      cfg = JSON.parse(applyConfig || '{}');
    } catch {
      message.error('配置 JSON 格式错误');
      return;
    }
    setRunningOp(op);
    runMutation.mutate({ op, config: cfg });
  };

  const isConfigOp = (name: string) => name === 'apply_be_config' || name === 'apply_broker_config';

  return (
    <Card
      style={{ marginTop: 16 }}
      title="领域能力 Domain Capabilities（D03 §3.5 Component Adapter）"
    >
      <p className="page-subtitle">
        领域 Adapter 补充产品的领域知识（专用指标、领域正确性验证、安全配置变更）。这些是领域扩展，不依赖 RSI Core。
      </p>
      <Space wrap direction="vertical" style={{ width: '100%' }}>
        {capabilities.map((c) => (
          <div key={c.name} style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
            <Tag color={c.available ? 'geekblue' : 'default'}>{c.label}</Tag>
            <Text type="secondary" style={{ flex: 1, minWidth: 200 }}>{c.description}</Text>
            {c.available ? (
              isConfigOp(c.name) ? (
                <Space>
                  <Input
                    size="small"
                    style={{ width: 240 }}
                    placeholder='如 {"compact_threads": 8}'
                    value={applyConfig}
                    onChange={(e) => setApplyConfig(e.target.value)}
                  />
                  <Button
                    size="small"
                    icon={<ThunderboltOutlined />}
                    loading={runningOp === c.name}
                    onClick={() => runApplyConfig(c.name)}
                  >
                    应用配置
                  </Button>
                </Space>
              ) : (
                <Button
                  size="small"
                  icon={<ThunderboltOutlined />}
                  loading={runningOp === c.name}
                  onClick={() => run(c.name)}
                >
                  执行
                </Button>
              )
            ) : (
              <Text type="secondary">未实现</Text>
            )}
          </div>
        ))}
      </Space>

      {result && (
        <div style={{ marginTop: 16 }}>
          <Alert
            type={result.res.status === 'SUCCESS' ? 'success' : 'error'}
            message={`${result.label} — ${result.res.status === 'SUCCESS' ? '成功' : '失败'}`}
            description={
              result.res.status !== 'SUCCESS' ? (
                result.res.error ?? '操作失败'
              ) : (
                <ComponentResultView res={result.res} />
              )
            }
          />
        </div>
      )}
    </Card>
  );
}

function ComponentResultView({ res }: { res: ComponentOpResult }) {
  const metrics = res.metrics ?? {};
  const data = res.data ?? {};
  const metricKeys = Object.keys(metrics);
  const dataKeys = Object.keys(data);
  if (metricKeys.length === 0 && dataKeys.length === 0) return <Text>已执行</Text>;
  return (
    <Space direction="vertical" size={4} style={{ width: '100%' }}>
      {metricKeys.length > 0 && (
        <div>
          {metricKeys.map((k) => (
            <div key={k} className="mono" style={{ fontSize: 12 }}>
              {k}: {metrics[k].value.toFixed(3)} {metrics[k].unit ?? ''}
            </div>
          ))}
        </div>
      )}
      {dataKeys.length > 0 && (
        <pre className="mono" style={{ fontSize: 11, maxHeight: 180, overflow: 'auto', margin: 0, whiteSpace: 'pre-wrap' }}>
          {dataKeys.length <= 1 && typeof data[dataKeys[0]] === 'string'
            ? String(data[dataKeys[0]]).slice(0, 800)
            : JSON.stringify(data, null, 2).slice(0, 1200)}
        </pre>
      )}
    </Space>
  );
}
