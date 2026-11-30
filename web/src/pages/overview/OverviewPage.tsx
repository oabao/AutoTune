import { Card, Col, Row, Statistic, Tag, Space, List, Typography } from 'antd';
import {
  PlayCircleOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import { useNavigate } from 'react-router-dom';
import type { OptimizationTask } from '../../api/types';
import StatusTag from '../../components/StatusTag';

const { Text } = Typography;

export default function OverviewPage() {
  const navigate = useNavigate();
  const { data: tasksData } = useQuery({ queryKey: ['tasks'], queryFn: api.listTasks });
  const { data: programsData } = useQuery({ queryKey: ['programs'], queryFn: api.listPrograms });

  const tasks = tasksData?.tasks ?? [];
  const programs = programsData?.programs ?? [];

  const running = tasks.filter((t) => !['COMPLETED', 'FAILED', 'CANCELLED'].includes(t.status)).length;
  const completed = tasks.filter((t) => t.status === 'COMPLETED').length;
  const failed = tasks.filter((t) => t.status === 'FAILED' || t.status === 'CANCELLED').length;

  const improvements = tasks
    .filter((t) => t.report?.improvement)
    .flatMap((t) => Object.entries(t.report!.improvement).map(([m, v]) => ({ m, v })));

  return (
    <div className="page">
      <h2 className="page-title">总览 Overview</h2>
      <p className="page-subtitle">平台运行指标 · 程序接入 · 优化效果（ControlPlane §11）。</p>

      <Row gutter={16}>
        <Col span={6}>
          <Card>
            <Statistic title="运行中任务" value={running} prefix={<PlayCircleOutlined style={{ color: '#3b82f6' }} />} />
          </Card>
        </Col>
        <Col span={6}>
          <Card>
            <Statistic title="已完成任务" value={completed} prefix={<CheckCircleOutlined style={{ color: '#22c55e' }} />} />
          </Card>
        </Col>
        <Col span={6}>
          <Card>
            <Statistic title="失败/取消" value={failed} prefix={<CloseCircleOutlined style={{ color: '#ef4444' }} />} />
          </Card>
        </Col>
        <Col span={6}>
          <Card>
            <Statistic title="已接入程序" value={programs.length} prefix={<ThunderboltOutlined style={{ color: '#2dd4bf' }} />} />
          </Card>
        </Col>
      </Row>

      <Row gutter={16} style={{ marginTop: 16 }}>
        <Col span={12}>
          <Card size="small" title="程序 Program" extra={<a onClick={() => navigate('/projects')}>查看全部</a>}>
            <List
              size="small"
              dataSource={programs}
              renderItem={(p) => (
                <List.Item
                  onClick={() => navigate(`/projects/demo/programs/${p.id}`)}
                  style={{ cursor: 'pointer' }}
                >
                  <Space>
                    <StatusTag status={p.status} />
                    <Text>{p.name}</Text>
                    <Tag>{p.language}</Tag>
                  </Space>
                </List.Item>
              )}
            />
          </Card>
        </Col>
        <Col span={12}>
          <Card size="small" title="最近任务 Recent Tasks">
            <List
              size="small"
              dataSource={tasks.slice(0, 8)}
              renderItem={(t: OptimizationTask) => (
                <List.Item
                  onClick={() => navigate(`/optimization/tasks/${t.task_id}`)}
                  style={{ cursor: 'pointer' }}
                >
                  <Space>
                    <StatusTag status={t.status} />
                    <Text className="mono" style={{ fontSize: 12 }}>
                      {t.task_id}
                    </Text>
                    <Text type="secondary">{t.program_name}</Text>
                  </Space>
                </List.Item>
              )}
            />
          </Card>
        </Col>
      </Row>

      {improvements.length > 0 && (
        <Card size="small" title="优化效果 Improvement" style={{ marginTop: 16 }}>
          <Space wrap size={16}>
            {improvements.map(({ m, v }, i) => (
              <span key={i}>
                <Text type="secondary">{m}</Text>{' '}
                <Text className="mono" style={{ color: v > 0 ? '#22c55e' : '#f59e0b', fontSize: 16 }}>
                  {v >= 0 ? '-' : '+'}
                  {(Math.abs(v) * 100).toFixed(1)}%
                </Text>
              </span>
            ))}
          </Space>
        </Card>
      )}
    </div>
  );
}
