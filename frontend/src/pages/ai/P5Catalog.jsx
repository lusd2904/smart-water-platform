import React, { useEffect, useState } from 'react'
import { HudKpi, HudKpis, HudPanel, HudTag, HudDeepLink } from '../../components/hud'
import { aiApi } from './api'
import { useApp } from '../../ctx'
import './subpro/subpro.css'
import './p5c.css'

const WATER_MODELS = [
  { code: 'hydraulic', name: '水力平差', family: '机理模型 · 管网', scene: '压力分区、节点水头与管段流量校核', input: '管网拓扑、管径粗糙度、泵阀工况、边界压力', boundary: '拓扑、阀态或用户需水量缺失会显著影响结果；需用在线压力点校准，不能替代调度复核。', to: '/supply/dispatch', board: '供水调度驾驶舱' },
  { code: 'demand', name: '需水预测', family: '时序预测 · 供水', scene: '分区与时段需水趋势、供水计划辅助', input: '历史流量、天气、日历、用户结构与调度记录', boundary: '节假日、突发停水和新增用户可能造成分布漂移；预测区间需与实测值并列查看。', to: '/supply/overview', board: '供水总览驾驶舱' },
  { code: 'dma', name: 'DMA 漏损', family: '异常检测 · 供水', scene: '夜间最小流量筛查、分区异常排序', input: 'DMA 边界、进出水流量、压力、抄表与工单', boundary: '计量误差、边界阀常开及合法夜间用水会产生疑似项；告警须经分区核验后定性。', to: '/supply/leak', board: '分区计量与漏损驾驶舱' },
  { code: 'dosing', name: '智能加药', family: '工艺优化 · 污水处理', scene: '结合进水负荷与出水目标给出药耗建议', input: '在线水质、烧杯试验、药剂浓度、流量与工艺约束', boundary: '建议受传感器校准、药剂批次和水质化验影响；只提供决策参考，投加设定由工艺人员确认。', to: '/wwtp/control', board: '污水厂工艺控制驾驶舱' },
  { code: 'vision', name: '视觉防汛', family: '视觉识别 · 排水防汛', scene: '积水、漂浮物、人员与设施异常的画面筛查', input: '摄像头画面、点位标注、天气与现场复核记录', boundary: '遮挡、夜间、雨雾会降低识别质量；图像识别不能单独作为险情确认或执法依据。', to: '/drainage/flood', board: '排水防汛驾驶舱' },
  { code: 'phm', name: '设备 PHM', family: '健康评估 · 设备运维', scene: '泵机、风机等设备的状态趋势与检修优先级', input: '振动、温度、电流、启停记录、检修与故障台账', boundary: '缺少传感器或维修标签时健康判断不完整；寿命估计依赖设备工况，检修仍需现场诊断。', to: '/wwtp/equipment', board: '污水厂设备运维驾驶舱' },
]

export function P5Overlay({ children, onClose }) {
  useEffect(() => {
    const onKey = e => { if (e.key === 'Escape') onClose() }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [onClose])
  return <div className="p5c-overlay" role="dialog" aria-modal="true"
    onMouseDown={e => { if (e.target === e.currentTarget) onClose() }}>
    <button className="p5c-close" onClick={onClose}>关闭</button>
    {children}
  </div>
}

export function P5Vision() {
  const [d, setD] = useState(null)
  useEffect(() => {
    let alive = true
    aiApi.p5Vision().then(x => alive && setD(x)).catch(() => {})
    return () => { alive = false }
  }, [])
  const items = d?.items || []
  const n = items.length
  return <div className="p5c-page">
    <HudKpis>
      <HudKpi k="视觉场景" v={d ? n : null} unit="类" />
      <HudKpi k="复核通过率" v={n ? Math.round(items.reduce((a, x) => a + x.reviewRate, 0) / n * 100) : null} unit="%" />
      <HudKpi k="误报率" v={n ? Math.round(items.reduce((a, x) => a + x.falseRate, 0) / n * 100) : null} unit="%" />
    </HudKpis>
    <HudPanel ai title="视觉算法目录" ext={<HudDeepLink inline to="/biz/work/alarms">复核与转单</HudDeepLink>}>
      <div className="p5c-grid">
        {items.map(x => <div className="p5c-card" key={x.code}>
          <b>{x.name}</b>
          <HudTag c="cyan">{x.status}</HudTag>
          <span>复核通过率 {Math.round(x.reviewRate * 100)}%</span>
          <span>误报率 {Math.round(x.falseRate * 100)}%</span>
        </div>)}
      </div>
      <p className="p5c-note">{d?.caliber}</p>
    </HudPanel>
  </div>
}

export function P5Agent() {
  const { orgId } = useApp()
  const [m, setM] = useState(null)
  const [c, setC] = useState(null)
  const [failures, setFailures] = useState([])
  const [reload, setReload] = useState(0)
  useEffect(() => {
    let alive = true
    setM(null); setC(null); setFailures([])
    Promise.allSettled([aiApi.p5Models(), aiApi.p5Cases()]).then(([models, cases]) => {
      if (!alive) return
      if (models.status === 'fulfilled') setM(models.value)
      if (cases.status === 'fulfilled') setC(cases.value)
      setFailures([...(models.status === 'rejected' ? ['模型资产'] : []), ...(cases.status === 'rejected' ? ['案例数据'] : [])])
    })
    return () => { alive = false }
  }, [orgId, reload])
  return <div className="p5c-page p5-water-catalog">
    <HudKpis>
      <HudKpi k="专业算法类别" v={WATER_MODELS.length} unit="类" />
      <HudKpi k="已签发报告" v={c?.signedReports} unit="份" />
      <HudKpi k="案例引用" v={c?.citations ?? c?.items?.reduce((a, x) => a + x.citeCount, 0)} unit="次" />
    </HudKpis>
    <HudPanel ai title="水务六大类专业 AI 算法" ext={<HudDeepLink inline to="/biz/config">模型配置</HudDeepLink>}>
      <p className="p5c-note">六类能力说明与适用驾驶舱索引，具体部署、验证状态和适用厂站须到模型配置核对；本目录不宣称模型已上线或通过验收。</p>
      <div className="p5-domain-grid">
        {WATER_MODELS.map(x => <article className="p5-domain-card" key={x.code}>
          <div className="p5-domain-title"><b>{x.name}</b><HudTag c="cyan">{x.family}</HudTag></div>
          <p>{x.scene}</p>
          <div className="p5-domain-meta"><span><b>所需数据：</b>{x.input}</span></div>
          <div className="p5-boundary"><b>可信边界：</b>{x.boundary}</div>
          <div className="p5-model-link"><HudDeepLink inline to={x.to}>{x.board} · 直达</HudDeepLink></div>
        </article>)}
      </div>
      <details className="p5-legacy-models"><summary>L0–L3 模型资产与案例 · 演示口径</summary>
      {failures.length > 0 && <div className="p5-catalog-error" role="status">{failures.join('、')}加载失败；六类能力索引仍可查看。<button type="button" onClick={() => setReload(n => n + 1)}>重新加载</button></div>}
      {!m && !c && !failures.length && <p className="p5c-note">正在加载模型资产与案例…</p>}
      <div className="p5c-grid">{(m?.items || []).map(x => <div className="p5c-card" key={x.code}>
        <b>{x.level} · {x.name}</b><span>{x.version} · 上线 {x.onlineAt}</span>
        <span>示例准确率 {Number.isFinite(x.accuracy) ? Math.round(x.accuracy * 100) + '%' : '未提供'}</span><small>{x.scene}</small>
      </div>)}</div>
      <div className="p5c-list">
        {(c?.items || []).map(x => <div key={x.code}>
          <b>{x.title}</b>
          <span>{x.state} · 被引用 {x.citeCount} 次</span>
        </div>)}
      </div>
      {(m || c) && !m?.items?.length && !c?.items?.length && <p className="p5c-note">当前组织暂无可见模型资产或案例。</p>}
      <p className="p5c-note">{m?.caliber || c?.caliber || '资产与案例为演示口径，非考核'}；示例准确率不代表当前场景的实测效果。</p>
      </details>
    </HudPanel>
  </div>
}
