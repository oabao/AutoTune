import assert from 'node:assert/strict';
import { test } from 'node:test';
import { programTarget, taskObjectLabel } from '../src/pages/optimization/taskObject';

test('任务创建发送相同的单对象及旧程序投影', () => {
  assert.deepEqual(programTarget('workload-a'), {
    objects: [{ kind: 'program', id: 'workload-a' }],
    program_id: 'workload-a',
  });
});

test('无显示名时，历史任务展示逻辑对象 ID', () => {
  assert.equal(taskObjectLabel({
    program_name: '', program_id: 'prg_user-key', object: { kind: 'program', id: 'user-key' },
  }), 'user-key');
});

test('旧任务仍显示程序名称', () => {
  assert.equal(taskObjectLabel({ program_name: '历史程序', program_id: 'old' }), '历史程序');
});

test('无名称、无对象的旧响应回退到 program_id', () => {
  assert.equal(taskObjectLabel({ program_name: '', program_id: 'old' }), 'old');
});
