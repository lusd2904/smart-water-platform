import React from 'react'
import { OpsWorkspace } from './DataAssetOpenApiOps'

const f = (k, label, type = 'text') => ({ k, label, type })
const plant = f('plantId', '归属厂站', 'plant')
const cols = (...pairs) => pairs.map(([k, t]) => ({ k, t }))
const act = (title, suffix, fields = []) => ({ title, suffix, fields })
const sections = [
  { k: 'models', title: '行业模型', url: '/t60-ai-ops/models', fields: [f('name', '模型名称'), f('version', '版本'), f('benchmarkScore', '基准评分'), f('safetyScore', '安全评分')], columns: cols(['name', '模型名称'], ['version', '版本'], ['benchmarkScore', '基准分'], ['safetyScore', '安全分'], ['trafficPercent', '灰度比例'], ['status', '状态']), actions: [act('审批上线', '/approve'), act('调整灰度流量', '/traffic', [f('percent', '流量比例（0至100）')]), act('版本回滚', '/rollback')] },
  { k: 'nodes', title: '边缘节点', url: '/t60-ai-ops/nodes', scoped: true, fields: [plant, f('name', '节点名称'), f('algorithmHash', '当前算法包摘要'), f('expectedHash', '目标算法包摘要')], columns: cols(['name', '节点名称'], ['plantId', '厂站'], ['online', '心跳在线'], ['hash', '算法摘要'], ['upgradeStatus', '升级状态'], ['grayPercent', '灰度比例']), actions: [act('预检并灰度升级', '/upgrade', [f('hash', '待升级算法包摘要'), f('grayPercent', '灰度比例（0至100）')])] },
  { k: 'relations', title: '应急知识关系', url: '/t60-ai-ops/kg/relations', scoped: true, fields: [plant, f('fromNode', '起点节点'), f('relation', '关系名称'), f('toNode', '目标节点'), f('criticalAction', '关键动作', 'check'), f('humanSigned', '确认人工签审通过', 'check')], columns: cols(['plantId', '厂站'], ['fromNode', '起点'], ['relation', '关系'], ['toNode', '目标'], ['criticalAction', '关键动作'], ['humanSigned', '人工签审']), actions: [act('人工签审', '/sign', [f('humanSigned', '确认人工签审通过', 'check')])], query: { title: '检索关联路径', url: '/t60-ai-ops/kg/path', query: true, fields: [f('from', '起点节点'), f('to', '目标节点')] } },
]
export default function AiModelEdgeKgOps() { return <OpsWorkspace title="模型、边缘节点与应急知识图谱" sections={sections} /> }
