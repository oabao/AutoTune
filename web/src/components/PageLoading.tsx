import { Spin } from 'antd';

/**
 * 路由级懒加载的统一占位。
 *
 * 体积不大但很关键：没有它，`React.lazy` 的异步 chunk 下载期间页面会白屏，
 * 用户会以为点坏了。这里给一块与内容区等高的居中 Spin，视觉上不跳动。
 */
export default function PageLoading({ tip = '加载中…' }: { tip?: string }) {
  return (
    <div
      style={{
        display: 'flex',
        flexDirection: 'column',
        alignItems: 'center',
        justifyContent: 'center',
        gap: 12,
        minHeight: '55vh',
        color: '#93a3bd',
        fontSize: 12,
      }}
    >
      <Spin size="large" />
      <span>{tip}</span>
    </div>
  );
}
