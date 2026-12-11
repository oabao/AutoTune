import { useMemo, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Col,
  Empty,
  Row,
  Space,
  Table,
  Tooltip,
  Typography,
  message,
} from 'antd';
import { DownloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api, saveFile } from '../../api/client';
import type { FinalCandidate, OptimizationTask } from '../../api/types';
import MarkdownSummary from '../../components/MarkdownSummary';
import FinalPlanSummary from './FinalPlanSummary';

const { Text } = Typography;
const MAX_PARAM_ROWS = 8;
const CONFIG_DESCRIPTIVE_KEYS = new Set(['source_diff', 'summary', 'rationale']);

function fmtGain(v: number): { text: string; color: string } {
  if (v > 0) return { text: `改善 ${(v * 100).toFixed(1)}%`, color: '#22c55e' };
  if (v < 0) return { text: `退化 ${(Math.abs(v) * 100).toFixed(1)}%`, color: '#f59e0b' };
  return { text: '持平 0.0%', color: '#93a3bd' };
}

/** 把配置里的值转成表格可读文本（数组/对象用 JSON）。 */
function paramText(v: unknown): string {
  if (v === null || v === undefined) return '—';
  if (typeof v === 'string') return v;
  if (typeof v === 'number' || typeof v === 'boolean') return String(v);
  try {
    return JSON.stringify(v);
  } catch {
    return '—';
  }
}

/**
 * 最终方案卡片：展示后端判定的「采纳候选」并支持导出配置 / 源码 patch。
 *
 * 采纳判定完全由后端决定（显式 ACCEPTED/APPROVED → PARETO_OPTIMAL → 改善幅度最大），
 * 前端只负责展示与下载，避免两端规则漂移。
 */
export default function FinalPlanCard({ taskId, task }: { taskId: string; task?: OptimizationTask }) {
  const [downloading, setDownloading] = useState<'config' | 'patch' | null>(null);

  // 有候选（评价已产出）或任务已完成时才查询，避免任务运行期反复 404。
  const ready = Boolean(task) && (task?.status === 'COMPLETED' || (task?.candidates?.length ?? 0) > 0);
  const { data, error, isFetching } = useQuery<FinalCandidate>({
    queryKey: ['final-candidate', taskId],
    queryFn: () => api.getFinalCandidate(taskId),
    enabled: ready,
    retry: false,
    refetchInterval: task?.status === 'COMPLETED' ? false : 5000,
  });

  const paramRows = useMemo(() => {
    const cfg = data?.config ?? {};
    return Object.entries(cfg)
      .filter(([k]) => !CONFIG_DESCRIPTIVE_KEYS.has(k))
      .slice(0, MAX_PARAM_ROWS)
      .map(([k, v]) => ({ key: k, param: k, value: paramText(v) }));
  }, [data?.config]);

  const totalParams = useMemo(
    () => Object.keys(data?.config ?? {}).filter((k) => !CONFIG_DESCRIPTIVE_KEYS.has(k)).length,
    [data?.config],
  );

  const sourceSummary = useMemo(() => {
    const cfg = (data?.config ?? {}) as Record<string, unknown>;
    const summary = typeof cfg.summary === 'string' ? cfg.summary : '';
    const rationale = typeof cfg.rationale === 'string' ? cfg.rationale : '';
    return summary || rationale;
  }, [data?.config]);

  const handleDownload = async (kind: 'config' | 'patch') => {
    if (!taskId) return;
    setDownloading(kind);
    try {
      const file = kind === 'config' ? await api.downloadFinalConfig(taskId) : await api.downloadFinalPatch(taskId);
      saveFile(file);
      message.success(`${file.name} 已开始下载`);
    } catch (e) {
      message.error((e as Error).message || '下载失败');
    } finally {
      setDownloading(null);
    }
  };

  const improvementTags = Object.entries(data?.improvement ?? {});
  const overall = data?.improvement_avg;

  const renderBody = () => {
    if (!ready) {
      return <Empty description="任务完成候选评价后可导出最终方案" image={Empty.PRESENTED_IMAGE_SIMPLE} />;
    }
    if (error) {
      const detail = (error as Error).message || '未知错误';
      const noCandidate = detail.includes('采纳候选');
      return (
        <Alert
          type="warning"
          showIcon
          message={noCandidate ? '暂无采纳候选' : '最终方案加载失败'}
          description={detail}
        />
      );
    }
    if (!data) {
      return <Empty description={isFetching ? '读取最终方案…' : '暂无最终方案'} image={Empty.PRESENTED_IMAGE_SIMPLE} />;
    }
    const gain = overall !== undefined ? fmtGain(overall) : undefined;
    return (
      <div>
        <FinalPlanSummary data={data} gain={gain} />

        {sourceSummary && (
          <div style={{ marginTop: 10, padding: 10, background: '#0f172a', borderRadius: 8 }}>
            <Text type="secondary" style={{ fontSize: 11.5 }}>
              改码说明
            </Text>
            <MarkdownSummary text={sourceSummary} expandLabel="展开完整说明" summaryLines={3} />
          </div>
        )}

        <Row gutter={16} style={{ marginTop: 12 }}>
          <Col span={14}>
            <Text type="secondary" style={{ fontSize: 12 }}>
              关键参数（前 {paramRows.length} / {totalParams} 项）
            </Text>
            <Table
              size="small"
              style={{ marginTop: 6 }}
              pagination={false}
              dataSource={paramRows}
              locale={{ emptyText: '该候选无配置参数' }}
              columns={[
                { title: '参数', dataIndex: 'param', width: 180, render: (v: string) => <Text className="mono">{v}</Text> },
                {
                  title: '取值',
                  dataIndex: 'value',
                  render: (v: string) => (
                    <Text className="mono" ellipsis={{ tooltip: v }}>
                      {v}
                    </Text>
                  ),
                },
              ]}
            />
          </Col>
          <Col span={10}>
            <Text type="secondary" style={{ fontSize: 12 }}>
              相对基线的指标改善
            </Text>
            <div style={{ marginTop: 6 }}>
              {improvementTags.length === 0 ? (
                <Text type="secondary" style={{ fontSize: 12 }}>
                  无改善率数据（基线或指标缺失）
                </Text>
              ) : (
                improvementTags.map(([m, v]) => {
                  const g = fmtGain(v);
                  return (
                    <div key={m} className="mono" style={{ fontSize: 12.5, marginBottom: 4 }}>
                      <span style={{ color: '#93a3bd' }}>{m}: </span>
                      <span style={{ color: g.color }}>{g.text}</span>
                    </div>
                  );
                })
              )}
            </div>
            <div style={{ marginTop: 12 }}>
              <Space wrap>
                <Button
                  type="primary"
                  icon={<DownloadOutlined />}
                  loading={downloading === 'config'}
                  onClick={() => void handleDownload('config')}
                >
                  下载 config.json
                </Button>
                {data.has_patch ? (
                  <Button
                    icon={<DownloadOutlined />}
                    loading={downloading === 'patch'}
                    onClick={() => void handleDownload('patch')}
                  >
                    下载 patch
                  </Button>
                ) : (
                  <Tooltip title="该候选没有源码改动（配置类候选无 patch）">
                    <Button icon={<DownloadOutlined />} disabled>
                      下载 patch
                    </Button>
                  </Tooltip>
                )}
              </Space>
            </div>
          </Col>
        </Row>
      </div>
    );
  };

  return (
    <Card
      size="small"
      title="最终方案 Final Plan"
      style={{ marginTop: 16 }}
      extra={isFetching && ready ? <Text type="secondary">读取中…</Text> : null}
    >
      {renderBody()}
    </Card>
  );
}
