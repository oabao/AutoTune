import type { EvidenceItem } from '../../components/EvidencePanel';

export interface AdoptionEvidence {
  heading: string;
  evidence: EvidenceItem[] | null;
}

/**
 * 只有 null/undefined 算缺失；空字符串是已返回的采纳依据，必须原样显示并保留记录。
 */
export function adoptionEvidence(
  candidateId: string | null | undefined,
  selectionReason: string | null | undefined,
): AdoptionEvidence {
  return {
    heading: selectionReason ?? '采纳依据未提供',
    evidence: candidateId != null && selectionReason != null
      ? [{ id: candidateId, kind: 'assertion', summary: selectionReason }]
      : null,
  };
}
