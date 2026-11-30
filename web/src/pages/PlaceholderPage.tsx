import { Card, Empty } from 'antd';

/** 尚未实现的模块占位页（Phase 2/3 功能）。 */
export default function PlaceholderPage({ title }: { title: string }) {
  return (
    <div className="page">
      <h2 className="page-title">{title}</h2>
      <p className="page-subtitle">该模块属于后续阶段（Phase 2/3）能力，当前 MVP 尚未开放。</p>
      <Card>
        <Empty description="敬请期待" />
      </Card>
    </div>
  );
}
