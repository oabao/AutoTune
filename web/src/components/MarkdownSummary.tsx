import { useMemo, useState } from 'react';
import { Button, Typography } from 'antd';

const { Text } = Typography;

/**
 * MarkdownSummary —— 用于展示 LLM 产出的 Markdown 长文本（改码说明 / 验证结果）。
 *
 * 背景：后端 `summary` / `rationale` 字段是 LLM 写的 Markdown 原文，含 `##`、`**`、表格 `|`、代码块。
 * 直接平铺渲染会变成一坨难读的源码符号；完整渲染 Markdown 又会把卡片撑成一页技术报告。
 *
 * 策略：默认只显示「剥掉标记的纯文本摘要」（前 N 行），全文放进折叠面板用等宽字体展示。
 * 不引入 Markdown 渲染库 —— 这段内容本质是技术日志，等宽预格式化反而更合适。
 */
export interface MarkdownSummaryProps {
  /** Markdown 原文。 */
  text: string;
  /** 折叠面板标题。 */
  expandLabel?: string;
  /** 摘要最多显示几行（按行数截断）。 */
  summaryLines?: number;
  /** 摘要最多显示多少字符（超出再加省略号）。 */
  summaryChars?: number;
}

/** 去掉 Markdown 标记，得到适合做摘要的纯文本行。 */
export function stripMarkdown(md: string): string[] {
  const lines: string[] = [];
  for (const raw of md.split(/\r?\n/)) {
    let line = raw;

    // 代码围栏整行丢掉（```lang / ```）
    if (/^\s*```/.test(line)) continue;
    // 分隔线整行丢掉
    if (/^\s*(-{3,}|\*{3,}|_{3,})\s*$/.test(line)) continue;

    // 标题：### xxx -> xxx
    line = line.replace(/^\s{0,3}#{1,6}\s+/, '');
    // 引用：> xxx
    line = line.replace(/^\s{0,3}>\s?/, '');
    // 列表前缀：- / * / + / 1.
    line = line.replace(/^\s*(?:[-*+]|\d+[.)])\s+/, '');
    // 表格分隔行（|---|---|）丢掉
    if (/^\s*\|?[\s:|-]+\|[\s:|-]*$/.test(line) && line.includes('|')) {
      if (!/[A-Za-z\u4e00-\u9fa5]/.test(line)) continue;
    }
    // 表格行：| a | b | -> a · b
    if (/^\s*\|.*\|\s*$/.test(line)) {
      const cells = line
        .trim()
        .replace(/^\|/, '')
        .replace(/\|$/, '')
        .split('|')
        .map((c) => c.trim())
        .filter(Boolean);
      if (cells.length === 0) continue;
      line = cells.join(' · ');
    }

    // 行内标记：**bold** / __bold__ / *em* / _em_ / `code` / ~~del~~
    line = line
      .replace(/\*\*([^*]+)\*\*/g, '$1')
      .replace(/__([^_]+)__/g, '$1')
      .replace(/(^|[\s(])\*([^*\s][^*]*)\*/g, '$1$2')
      .replace(/(^|[\s(])_([^_\s][^_]*)_/g, '$1$2')
      .replace(/~~([^~]+)~~/g, '$1')
      .replace(/`([^`]+)`/g, '$1');
    // 链接 [text](url) -> text
    line = line.replace(/\[([^\]]+)\]\([^)]*\)/g, '$1');

    line = line.trim();
    if (line) lines.push(line);
  }
  return lines;
}

export default function MarkdownSummary({
  text,
  expandLabel = '展开完整说明',
  summaryLines = 3,
  summaryChars = 240,
}: MarkdownSummaryProps) {
  const [expanded, setExpanded] = useState(false);

  const { preview, hasMore } = useMemo(() => {
    const lines = stripMarkdown(text);
    if (lines.length === 0) return { preview: '', hasMore: false };

    // 取前 summaryLines 行，超长再按字符截断
    let taken = lines.slice(0, summaryLines);
    let joined = taken.join(' ');
    let more = lines.length > summaryLines;
    if (joined.length > summaryChars) {
      joined = `${joined.slice(0, summaryChars)}…`;
      more = true;
    }
    return { preview: joined, hasMore: more };
  }, [text, summaryLines, summaryChars]);

  if (!preview && !text.trim()) return null;

  return (
    <div style={{ marginTop: 6 }}>
      <Text style={{ fontSize: 12, color: '#cbd5e1', lineHeight: 1.6 }}>{preview}</Text>

      {hasMore && (
        <div style={{ marginTop: 6 }}>
          <Button
            type="link"
            size="small"
            style={{ padding: 0, height: 'auto', fontSize: 11.5 }}
            onClick={() => setExpanded((v) => !v)}
          >
            {expanded ? '收起' : expandLabel}
          </Button>
        </div>
      )}

      {expanded && (
        <pre
          style={{
            marginTop: 8,
            padding: 10,
            maxHeight: 320,
            overflow: 'auto',
            background: '#0b1220',
            border: '1px solid #1a2540',
            borderRadius: 6,
            fontSize: 11.5,
            lineHeight: 1.65,
            color: '#cbd5e1',
            whiteSpace: 'pre-wrap',
            wordBreak: 'break-word',
            fontFamily:
              'ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace',
          }}
        >
          {text}
        </pre>
      )}
    </div>
  );
}
