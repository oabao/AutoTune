import type { ObjectRef, OptimizationTask } from '../../api/types';

export function programTarget(id: string): { program_id: string; objects: [ObjectRef] } {
  return { program_id: id, objects: [{ kind: 'program', id }] };
}

export function taskObjectLabel(task: Pick<OptimizationTask, 'program_name' | 'program_id' | 'object'>): string {
  return task.program_name || task.object?.id || task.program_id;
}
