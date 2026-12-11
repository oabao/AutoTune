import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { KnowledgeItem } from '../src/api/types';
import { knowledgeDetails, knowledgeSource } from '../src/pages/knowledge/priorDetails';

const old: KnowledgeItem = {
  knowledge_id: 'k', knowledge_type: 'VALIDATED_PATTERN', title: '参数组合',
  confidence: { level: 'K4', score: 0.8 }, status: 'ACTIVE', created_at: '',
};

test('历史 K4 的来源、版本及制品如实显示缺失', () => {
  assert.equal(knowledgeSource(old.source), '来源未知');
  const fields = Object.fromEntries(knowledgeDetails(old));
  assert.equal(fields['已验证版本'], '未记录');
  assert.equal(fields['制品 ID'], '未记录');
});

test('显示实测差值、证据和参数失效条件', () => {
  const fields = Object.fromEntries(knowledgeDetails({
    ...old, source: 'EXPERIMENT', expected_delta: { cost: -2, queued: 0 },
    evidence: { artifact_ids: ['a'], source_experiment_ids: ['e'] },
    validity: { verified_versions: ['1'], unverified_versions: ['2'], invalid_if_missing_parameters: ['limit'] },
  }));
  assert.equal(fields['候选相对基线的实测差值'], 'cost -2、queued 0');
  assert.equal(fields['实验 ID'], 'e');
  assert.equal(fields['制品 ID'], 'a');
  assert.equal(fields['任一参数缺失即失效'], 'limit');
  assert.equal(fields['未验证版本'], '2');
});
