import React from 'react'
import { HudDeepLink, HudPanel, HudTag } from '../../../components/hud'
import { DOMAINS, alarmDomain, contextParams } from './domain'
import './pro.css'

const CHAINS = {
  supply: [
    ['监测触发点', '压力 / DMA 流量异常', '核对传感器时效、夜间最小流量及压力突降是否同步。', '/supply/leak'],
    ['疑似上游成因', '漏点 / 阀门 / 泵组变更', '逐项核查阀门作业、泵组切换与合法夜间用水；尚未确认爆管。', '/supply/dispatch'],
    ['受影响下游设施', 'DMA 用户与二次供水', '在业务图上核实隔离边界、末梢压力与重点用户。', '/supply/secondary'],
    ['建议干预环节', '巡检定位 → 复核签发', '先核查现场与停水影响，形成经人工签发的处置记录。', '/biz/work/alarms'],
  ],
  drainage: [
    ['监测触发点', '溢流 / 液位 / 积水异常', '对齐排口流量、雨量、井液位与拍门状态。', '/drainage/outfall'],
    ['疑似上游成因', '错混接 / 淤堵 / 外江顶托', '晴天查来水与错接，雨天联查外江水位及闸泵。', '/drainage/network'],
    ['受影响下游设施', '泵站 / 排口 / 低洼片区', '按已登记拓扑核查泵站余量、排口和下游积水点。', '/drainage/flood'],
    ['建议干预环节', '清疏 / 调蓄 / 抽排复核', '复核抽排边界与受纳水体约束后签发处置。', '/biz/work/alarms'],
  ],
  wwtp: [
    ['监测触发点', '进出水 / 工艺 / 设备异常', '复核在线仪表与化验，核对异常时间及负荷变化。', '/wwtp/production'],
    ['疑似上游成因', '排水户负荷 / 调蓄 / 设备', '反查上游来水与运行记录；相关性不能直接证明根因。', '/drainage/network'],
    ['受影响下游设施', '生物池 / 深度处理 / 排放口', '核查 DO、回流、出水裕度及受影响工艺单元。', '/wwtp/quality'],
    ['建议干预环节', '调蓄削峰 → 工艺复核签发', '现场核实后形成工艺调整与巡检工单，记录复测结果。', '/biz/work/alarms'],
  ],
  hydro: [
    ['监测触发点', '河湖水位 / 视频异常', '核对站点水位、视频抓拍与发生位置。', '/hydro/levee'],
    ['疑似上游成因', '降雨来水 / 岸线活动', '联查雨情与现场巡查记录，不直接判定违法事实。', '/hydro/rain'],
    ['受影响下游设施', '堤防 / 排口 / 沿河片区', '复核堤段巡查与排口顶托影响。', '/hydro/flood'],
    ['建议干预环节', '巡查取证 → 复核签发', '由责任人现场复核并签发巡查与清理任务。', '/biz/work/alarms'],
  ],
}

export default function CausalChain({ analysis, alarm, context }) {
  const current = analysis?.alarm || alarm
  const domain = current ? alarmDomain(current, context) : context.domain
  const chain = CHAINS[domain]
  const params = contextParams(context, { alarmId: current?.id, plantId: current?.plantId })
  return <HudPanel ai title="水务事件因果溯源链条" className="ai-pro-chain-panel"
    ext={<HudTag c="amber">待核查假设链 · 非已证实因果</HudTag>}>
    <div className="ai-pro-heading"><b>{current?.title || '选择预警以关联事件'}</b>
      {domain && <HudTag c="cyan">{DOMAINS[domain].name}</HudTag>}
      <span className="ai-pro-note">{current ? '事件 #' + current.id + ' · ' + (current.plantName || '设施待核验') : '暂无关联事件'}</span></div>
    {!chain ? <p className="ai-pro-note">尚未识别水务专业，请先选择可核验的预警事件。</p> : <ol className="ai-pro-chain" aria-label="事件因果核查链条">
      {chain.map(([stage, title, note, to], i) => <li key={stage}>
        <span className="ai-pro-stage">{String(i + 1).padStart(2, '0')} · {stage}</span>
        <strong>{title}</strong><p>{note}</p>
        <HudDeepLink inline to={to} params={to === '/biz/work/alarms'
          ? { ...params, id: current?.id, status: 'all' } : params}>{i === 3 ? '打开预警复核签发' : '进入驾驶舱核查'}</HudDeepLink>
      </li>)}</ol>}
    <details className="ai-pro-note">
      <summary>展开证据关联与核查来源</summary>
      <p>{analysis ? '当前研判关联 ' + (analysis.evidence?.length || 0) + ' 条证据。' : '选择预警后关联研判证据。'}指标、设备、规程与案例须回到原始业务记录核验时间、版本和适用范围；证据相关性不能单独证明因果。</p>
      <p>实际资产拓扑以业务系统登记和现场核验为准；完成现场复核、责任人签发与工单复测后，再更新事件状态。</p>
    </details>
    <p className="ai-pro-note" role="note">安全复核：本链条提供核查方向与待验证假设，现场处置和指令下发须由值班责任人确认。</p>
  </HudPanel>
}
