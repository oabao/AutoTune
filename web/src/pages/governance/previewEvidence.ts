import type { EvidenceItem } from '../../components/EvidencePanel';

export type ShowcaseScenario = 'active' | 'loading' | 'empty' | 'unknown';

/**
 * 场景决定记录是否存在；有效输入下 after 为空串也是已提供的原文，必须保留记录。
 */
export function previewEvidence(scenario: ShowcaseScenario, after: string): EvidenceItem[] | null {
  if (scenario === 'unknown') return null;
  if (scenario === 'empty') return [];
  return [{
    id: 'preview-after', kind: 'log', location: '#preview-after', output: after, href: '#preview-after',
  }];
}
