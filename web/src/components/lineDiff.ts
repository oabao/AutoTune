export interface DiffLine {
  kind: 'context' | 'delete' | 'add';
  text: string;
  before?: number;
  after?: number;
}

type Comparison =
  | { state: 'ready'; lines: DiffLine[] }
  | { state: 'empty' | 'unknown' | 'equal'; message: string };

export function sourceLines(text: string): string[] {
  return text.match(/[^\r\n]*(?:\r\n|[\r\n])|[^\r\n]+$/g) ?? [];
}

// 只为首尾公共行之间的部分分配 LCS 表，最多 8 MiB。
const MAX_LCS_CELLS = (8 * 1024 * 1024) / Uint32Array.BYTES_PER_ELEMENT;

export function compareLines(before: string | null, after: string | null): Comparison {
  if ((before == null && after == null) || (before === '' && after === '')) {
    return { state: 'empty', message: '暂无 Diff' };
  }
  if (before == null || after == null) {
    return { state: 'unknown', message: before == null ? '原版本未提供，无法比较' : '新版本未提供，无法比较' };
  }
  if (before === after) return { state: 'equal', message: '无差异' };

  const left = sourceLines(before);
  const right = sourceLines(after);
  let start = 0;
  let endL = left.length;
  let endR = right.length;
  while (start < endL && start < endR && left[start] === right[start]) start++;
  while (endL > start && endR > start && left[endL - 1] === right[endR - 1]) {
    endL--;
    endR--;
  }

  const width = endR - start + 1;
  const cells = endL > start && endR > start ? (endL - start + 1) * width : 0;
  if (cells > MAX_LCS_CELLS) {
    return { state: 'unknown', message: '差异区过大，无法逐行对齐（原版 ' + (endL - start) + ' 行，新版 ' + (endR - start) + ' 行）' };
  }
  const lengths = new Uint32Array(cells);
  const index = (i: number, j: number) => (i - start) * width + (j - start);
  for (let i = endL - 1; i >= start; i--) {
    for (let j = endR - 1; j >= start; j--) {
      const at = index(i, j);
      lengths[at] = left[i] === right[j]
        ? 1 + lengths[at + width + 1]
        : Math.max(lengths[at + width], lengths[at + 1]);
    }
  }

  const lines: DiffLine[] = [];
  let i = 0;
  let j = 0;
  function context() {
    lines.push({ kind: 'context', text: left[i], before: i + 1, after: j + 1 });
    i++;
    j++;
  }
  while (i < start) context();
  while (i < endL || j < endR) {
    if (i < endL && j < endR && left[i] === right[j]) {
      context();
    } else if (i < endL && (j === endR || lengths[index(i + 1, j)] >= lengths[index(i, j + 1)])) {
      lines.push({ kind: 'delete', text: left[i], before: i + 1 });
      i++;
    } else {
      lines.push({ kind: 'add', text: right[j], after: j + 1 });
      j++;
    }
  }
  while (i < left.length) context();
  return { state: 'ready', lines };
}

interface LinePair { left?: DiffLine; right?: DiffLine }

/** 上下文是锚点。两锚点之间按各自原有顺序并列，多出来的行在另一侧留白。 */
export function pairLines(lines: DiffLine[]): LinePair[] {
  const pairs: LinePair[] = [];
  let removed: DiffLine[] = [];
  let added: DiffLine[] = [];
  function flush() {
    for (let i = 0; i < Math.max(removed.length, added.length); i++) {
      pairs.push({ left: removed[i], right: added[i] });
    }
    removed = [];
    added = [];
  }
  for (const line of lines) {
    if (line.kind === 'context') {
      flush();
      pairs.push({ left: line, right: line });
    } else if (line.kind === 'delete') removed.push(line);
    else added.push(line);
  }
  flush();
  return pairs;
}

/** 原始 patch 只按 hunk 的实际行数着色。文件头及工具诊断照原文显示。 */
export function patchLines(patch: string) {
  let oldRemaining = 0;
  let newRemaining = 0;
  return sourceLines(patch).map((text) => {
    const hunk = /^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@/.exec(text);
    let kind: DiffLine['kind'] = 'context';
    if (hunk) {
      oldRemaining = Number(hunk[1] ?? 1);
      newRemaining = Number(hunk[2] ?? 1);
    } else if (oldRemaining > 0 && text.startsWith('-')) {
      oldRemaining--;
      kind = 'delete';
    } else if (newRemaining > 0 && text.startsWith('+')) {
      newRemaining--;
      kind = 'add';
    } else if (oldRemaining > 0 && newRemaining > 0 && text.startsWith(' ')) {
      oldRemaining--;
      newRemaining--;
    } else if (!text.startsWith('\\')) {
      oldRemaining = 0;
      newRemaining = 0;
    }
    return { kind, text };
  });
}
