import React from 'react'
import { SupplyDeepWorkspace } from './SupplyWaterQualityDeepOps'

const OPERATIONS = {
  burst: {
    name: '爆管拓扑关阀与精准通知',
    hint: '重算将隔离爆管节点的相邻阀门，并生成受影响医院、学校、高层清单。先保存方案，再独立复核，最后下发通知；拓扑或关阀变更后须重新复核。',
    fields: [
      ['area', '影响片区', 'text'], ['broken', '爆管节点', 'text'],
      ['topology', '有向供水拓扑', 'json', 'JSON 数组：每条边填写 from（上游）、to（下游）、valve（阀门编号）。'],
      ['roots', '水源节点', 'json', 'JSON 字符串数组，填写拓扑中的供水起点。'],
      ['closed', '额外关闭阀门', 'json', 'JSON 字符串数组；无额外关闭阀门时填写空数组。'],
      ['customers', '用户清单', 'json', 'JSON 数组：每项填写 node（节点）、name（用户名称）、kind（医院、学校、高层或普通用户）。'],
      ['reviewed', '关阀方案已复核', 'bool'], ['notified', '下发精准停水通知', 'bool'],
    ],
    results: [['valves', '重算关阀清单'], ['critical', '受影响重点用户'], ['reviewed', '方案复核'], ['notified', '通知状态']],
  },
  dma: {
    name: '五级 DMA 漏损双账',
    hint: 'NRW=进水量−计费量；RBL=（夜间流量−合法夜间用水流量）×核算时长。两笔账独立保存，缺测保留为空，不补零。',
    fields: [
      ['zone', 'DMA 分区', 'text'], ['level', '层级（一至五级）', 'number'],
      ['input', '周期进水量（立方米）', 'number'], ['billed', '周期计费量（立方米）', 'number'],
      ['nightFlow', '夜间进水流量（立方米/小时）', 'number'],
      ['nightUse', '合法夜间用水流量（立方米/小时）', 'number'], ['hours', '核算时长（小时）', 'number'],
      ['dispatch', '派发查漏单', 'bool'],
    ],
    results: [['level', '层级'], ['nrw', 'NRW 产销差（立方米）'], ['rbl', 'RBL 真实漏损（立方米）'], ['task', '查漏任务']],
  },
  takeover: {
    name: '二供统建统管移交',
    hint: '竣工图、水质报告、设备台账、运维协议须齐套方可移交。按直线折旧估值，物业分摊比例为 0–1，水司承担剩余费用。',
    fields: [
      ['site', '二供设施', 'text'], ['drawing', '竣工图齐全', 'bool'], ['quality', '水质报告齐全', 'bool'],
      ['equipment', '设备台账齐全', 'bool'], ['agreement', '运维协议齐全', 'bool'],
      ['cost', '资产原值（元）', 'number'], ['years', '已使用年限', 'number'], ['life', '折旧总年限', 'number'],
      ['fee', '待分摊费用（元）', 'number'], ['propertyShare', '物业分摊比例（0–1）', 'number'],
      ['transferred', '确认移交', 'bool'],
    ],
    results: [['value', '资产估值（元）'], ['propertyFee', '物业承担（元）'], ['utilityFee', '水司承担（元）'], ['transferred', '移交状态']],
  },
}
export default function SupplyBurstDmaTakeoverOps() {
  return <SupplyDeepWorkspace title="城市生命线、五级 DMA 与二供统建统管" groups={OPERATIONS} />
}
