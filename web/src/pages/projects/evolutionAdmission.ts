import type { AdmissionResult, CandidateAdmissionRequest, EvolutionContractResponse, EvolutionTarget } from '../../api/types';

export function contractBadges({ declared, feasibility }: EvolutionContractResponse) {
  const reason = typeof feasibility?.reason === 'string' ? feasibility.reason : '';
  const verified = feasibility?.status === 'VERIFIED' && reason.trim().length > 0;
  return {
    declaration: declared
      ? { state: 'declared', text: '已声明', color: 'blue' }
      : { state: 'undeclared', text: '未声明', color: 'gold' },
    feasibility: verified
      ? { state: 'verified', text: 'Adapter 能力已校验（VERIFIED）', color: 'blue', reason }
      : { state: 'unverified', text: '可实现性未校验（UNVERIFIED）', color: 'default', reason },
  };
}

export function decideAdmissionView(declared: boolean, result?: AdmissionResult) {
  if (!result) return { state: 'unchecked', text: '未校验', color: 'default' };
  switch (result.verdict) {
    case 'PASS':
      if (!result.declared) {
        return { state: 'undeclared', text: '未声明，按保守规则准入', color: 'gold' };
      }
      if (!declared) return { state: 'unchecked', text: '声明已变更，请刷新后重新校验', color: 'default' };
      return { state: 'pass', text: result.verdict, color: 'green' };
    case 'REJECTED':
      return { state: 'rejected', text: result.verdict, color: 'red' };
    case 'INVALID':
      return { state: 'invalid', text: result.verdict, color: 'orange' };
  }
}

function list(items: string[] | null | undefined): string {
  return items?.length ? items.join('、') : '—';
}

export function contractFields({ declared, contract }: EvolutionContractResponse): Array<[string, string]> {
  // §9.1 的拦截样本只翻转外层 declared，不能泄露内层旧声明。
  const body = declared || !contract.declared ? contract : undefined;
  const verification = Object.entries(body?.verification_by_level ?? {}).map(([level, id]) => `${level} → ${id}`);
  const priors = body?.priors?.map(p =>
    `${p.level}（${p.change_types?.length ? list(p.change_types) : '所有变更类型'}）${list(p.items)}`);
  return [
    ['最高支持层', declared ? contract.max_level || '—' : '未声明（按 L1 保守）'],
    ['支持的作用域', list(body?.scopes)],
    ['允许的变更类型', list(body ? body.allowed_change_types : ['PARAMETER', 'CONFIG'])],
    ['禁止修改的边界', list(body?.forbidden_targets?.map(t => `${t.kind}=${t.value}`))],
    ['对应验证契约', list(verification)],
    ['所需先验与审批等级', `先验：${list(priors)}；审批等级：${body?.approval_level || '—'}；审批角色：${list(body?.approval_roles)}`],
  ];
}

export interface AdmissionFormValues {
  kind: string;
  level: string;
  scopes: string;
  targetKind: EvolutionTarget['kind'];
  targetValue: string;
}

export function prescreenRequest(values: AdmissionFormValues): CandidateAdmissionRequest {
  const targetValue = values.targetValue.trim();
  const targets = targetValue ? [{ kind: values.targetKind, value: targetValue }] : [];
  return {
    stage: 'STAGE_PRESCREEN',
    facts: {
      kind: values.kind.trim(),
      level: values.level.trim(),
      touched_scopes: values.scopes.split(/[,，]/).map(s => s.trim()).filter(Boolean),
      targets,
    },
    binding: { writes: targets },
  };
}
