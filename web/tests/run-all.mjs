import { spawnSync } from 'node:child_process';

const suites = [
  'test:core-hygiene-verdict',
  'test:evolution-admission',
  'test:task-object',
  'test:knowledge-prior',
  'test:components',
];

for (const suite of suites) {
  // npm test 提供 npm_execpath，子入口沿用启动本轮的 npm。
  const { status, error } = spawnSync(process.execPath, [process.env.npm_execpath, 'run', suite], {
    stdio: 'inherit',
  });
  if (error) console.error(suite, error);
  if (status !== 0) process.exitCode = 1;
}
