import { Tag } from 'antd';
import { statusColorMap } from '../theme';

/** 通用状态标签（任务/候选/实验/评价分类），颜色统一取自 statusColorMap。 */
export default function StatusTag({ status }: { status: string }) {
  const color = statusColorMap[status] ?? '#64748b';
  return (
    <Tag color={color} style={{ marginInlineEnd: 0 }}>
      {status}
    </Tag>
  );
}
