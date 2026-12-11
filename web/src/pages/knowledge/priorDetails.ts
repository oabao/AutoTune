import type { KnowledgeItem } from '../../api/types';

export function knowledgeSource(source: KnowledgeItem['source']): string {
  switch (source) {
    case 'EXPERIMENT': return '实验';
    case 'ADAPTER_IMPORT': return '适配器导入';
    case 'MODEL_HYPOTHESIS': return '模型假设';
    default: return '来源未知';
  }
}

export function knowledgeDetails(row: KnowledgeItem): [string, string][] {
  const list = (values?: string[]) => values?.join('、') || '未记录';
  const delta = Object.entries(row.expected_delta ?? {})
    .map(([metric, value]) => `${metric} ${value > 0 ? '+' : ''}${value}`).join('、');
  return [
    ['知识主张', row.description || '未记录'],
    ['程序', row.scope?.program_id || '未记录'],
    ['语言', list(row.scope?.language)],
    ['领域', list(row.scope?.domain)],
    ['运行环境', list(row.scope?.runtime)],
    ['进化假设', row.hypothesis || '未记录'],
    ['候选相对基线的实测差值', delta || '未记录'],
    ['任务 ID', row.evidence?.source_task_id || '未记录'],
    ['实验 ID', list(row.evidence?.source_experiment_ids)],
    ['制品 ID', list(row.evidence?.artifact_ids)],
    ['已验证版本', list(row.validity?.verified_versions)],
    ['未验证版本', list(row.validity?.unverified_versions)],
    ['任一参数缺失即失效', list(row.validity?.invalid_if_missing_parameters)],
  ];
}
