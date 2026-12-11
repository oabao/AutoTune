import { spawnSync } from 'node:child_process';
import { build } from 'esbuild';

// 内存中的单文件包交给 Node，多个 worktree 不会覆盖同一个临时产物。
const { outputFiles } = await build({
  entryPoints: ['tests/components.test.tsx'],
  platform: 'node',
  format: 'cjs',
  bundle: true,
  write: false,
});
const result = spawnSync(process.execPath, ['--input-type=commonjs', '-'], {
  input: outputFiles[0].contents,
  stdio: ['pipe', 'inherit', 'inherit'],
});
if (result.error) throw result.error;
process.exitCode = result.status ?? 1;
