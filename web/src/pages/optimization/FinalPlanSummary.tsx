import { Space, Tag, Typography } from 'antd';
import EvidencePanel from '../../components/EvidencePanel';
import StatusTag from '../../components/StatusTag';
import { adoptionEvidence } from './adoptionEvidence';

const { Text } = Typography;

export interface FinalPlanSummaryData {
  candidate_id?: string | null;
  candidate_name?: string | null;
  candidate_type?: string | null;
  status?: string | null;
  selection_reason?: string | null;
  candidate_count?: number | null;
}

/** 名称缺失才退回截断 ID；两者都缺失时显示「—」，不得对缺失 ID 调 slice。 */
export function candidateTitle(name?: string | null, id?: string | null): string {
  if (name) return name;
  return id ? `${id.slice(0, 14)}…` : '—';
}

export default function FinalPlanSummary({ data, gain }: {
  data: FinalPlanSummaryData;
  gain?: { color: string; text: string };
}) {
  const adoption = adoptionEvidence(data.candidate_id, data.selection_reason);
  const type = data.candidate_type;
  const typeLabel = type == null ? '类型未提供'
    : type === 'source' ? '源码优化' : type === 'parameter' ? '配置优化' : '类型未知';
  const typeColor = type === 'source' ? 'purple' : type === 'parameter' ? 'blue' : 'default';
  return (
    <Space size={12} wrap>
      <Text strong style={{ fontSize: 14 }}>{candidateTitle(data.candidate_name, data.candidate_id)}</Text>
      <Tag color={typeColor}>{typeLabel}</Tag>
      <StatusTag status={data.status ?? ''} />
      {gain && <Tag color={gain.color}>{`综合${gain.text}`}</Tag>}
      <details className="fe0-disclosure">
        <summary>{adoption.heading}（共 {data.candidate_count ?? '—'} 个候选）</summary>
        <EvidencePanel title="采纳依据" loading={false} hasMore={false} evidence={adoption.evidence} />
      </details>
    </Space>
  );
}
