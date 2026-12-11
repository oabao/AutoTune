import { Descriptions } from 'antd';
import type { KnowledgeItem } from '../../api/types';
import { knowledgeDetails } from './priorDetails';

export function renderKnowledgeDetails(row: KnowledgeItem) {
  return (
    <Descriptions size="small" column={{ xs: 1, md: 2 }}>
      {knowledgeDetails(row).map(([label, value]) => (
        <Descriptions.Item key={label} label={label}>{value}</Descriptions.Item>
      ))}
    </Descriptions>
  );
}
