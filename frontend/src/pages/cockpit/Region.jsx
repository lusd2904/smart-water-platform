import React, { useMemo, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { useApi } from '../../api'
import { useApp } from '../../ctx'
import { fmt, DataTable } from '../../components/ui'
import { Icon, HudKpis, HudKpi, HudPanel, HudSeg, HudKv, HudTag, HudDeepLink, CaliberPopover } from '../../components/hud'
import { ck } from './api'
import { CtxBar, Load } from './widgets'
import WaterBalance from './pro/WaterBalance'
import PlantDrill from './pro/PlantDrill'
import PlantMap from './PlantMap'
import './cockpit.css'

// 区域公司驾驶舱（G03、X31）。数据来自 GET /cockpit/region，按登录组织的 PlantIDs 过滤。
const DEV_C = { 滞后预警: 'red', 轻度滞后: 'orange', 超额完成: 'green', 正常: 'cyan' }
const health = (value, kind) => {
  if (value == null || !Number.isFinite(Number(value))) return 'gray'
  const v = Number(value)
  if (kind === 'load') return v >= 75 && v <= 95 ? 'green' : v < 60 || v > 100 ? 'red' : 'orange'
  if (kind === 'energy') return v <= .35 ? 'green' : v <= .5 ? 'orange' : 'red'
  return v >= 80 ? 'green' : v >= 60 ? 'orange' : 'red'
}
const metricCell = (value, kind, digits) => {
  const tone = health(value, kind)
  const color = tone === 'green' ? 'var(--hud-ok)' : tone === 'orange' ? 'var(--hud-warn)' : tone === 'red' ? 'var(--hud-danger)' : 'var(--hud-muted)'
  return <span className="ck-num" style={{ color }}>{fmt(value, digits)}</span>
}

export default function Region() {
  const { ver } = useApp()
  const { search } = useLocation()
  const queryRegion = Number(new URLSearchParams(search).get('regionId')) || null
  const [selection, setSelection] = useState({ ver, id: queryRegion })
  const rid = selection.ver === ver ? selection.id : null
  const setRid = id => setSelection({ ver, id })
  const st = useApi(() => ck.region(rid), [ver, rid])
  const d = st.loading ? null : st.data
  const regions = d?.regions || []
  const sum = d?.selectedSummary || {}
  const plants = d?.plants || []

  const mapItems = useMemo(() => plants.filter(p => p.lng && p.lat).map(p => ({
    id: p.plantId, name: p.shortName, lat: p.lat, lng: p.lng,
    size: Math.min(1, (p.capacity || 1) / 20),
    color: p.onePlantPolicy ? '#ffc53d' : p.instantOver > 0 ? '#ff4d4f' : '#3ff2ff',
    label: p.shortName,
    popup: `<b>${p.name}</b><br/>规模 ${p.capacity} 万m³/d<br/>负荷 ${fmt(p.loadRate, 1)}%<br/>收集率 ${fmt(p.collectionRate, 1)}%`,
  })), [d])

  return <div className="ck-e ck-region">
    <CtxBar icon={<Icon n="map" s={15} />} title="区域公司" note={<><span>按当前账号可见厂站汇总</span><CaliberPopover label="口径" title="区域指标口径" width={390} direction="down"><p>负荷率按小时进水量与设计规模折算；吨水电耗按厂站电耗/处理水量；收集率按污水收集量/合法用水量。</p><p>水量平衡效率指标缺测显示“—”，分母为 0 时不计算。</p></CaliberPopover></>}>
      <HudSeg items={regions.map(r => ({ k: String(r.regionId), t: r.name }))} value={sum.regionId != null ? String(sum.regionId) : ''} onChange={k => setRid(+k)} />
    </CtxBar>
    <HudKpis>
      <HudKpi kind="dual" k="厂站 / 规模" icon="factory" sv={[{ k: '厂站', v: sum.plantCount, unit: '座', n: 0 }, { k: '规模', v: sum.capacity, unit: '万m³/d', n: 1 }]} />
      <HudKpi k="集中收集率" icon="drop" v={sum.collectionRate} n={1} unit="%" sub="口径：生活污水收集量/产生量" />
      <HudKpi k="月计划执行" icon="target" v={sum.planExecRate} n={1} unit="%" sub="本月累计水量 / 按已过天数折算的计划" />
      <HudKpi k="许可日均达标" icon="shield" v={sum.dailyCompRate} n={1} unit="%" sub={`瞬时超限 ${fmt(sum.instantOver, 0)} 次`} />
      <HudKpi kind="dual" k="一厂一策 / 超期工单" icon="alert"
        sv={[{ k: 'BOD<100', v: sum.onePlantCount, unit: '座', n: 0, color: sum.onePlantCount ? 'var(--hud-warn)' : undefined },
          { k: '超期工单', v: sum.overdueWorkOrders, unit: '件', n: 0 }]} />
    </HudKpis>
    <WaterBalance regionId={sum.regionId} summary={sum} plants={plants} />
    <div className="ck-row" style={{ flex: '1.4 1 0', gridTemplateColumns: 'minmax(0,1.1fr) minmax(0,1fr)' }}>
      <HudPanel title="区域厂站分布" icon="pin" bodyStyle={{ padding: 0, position: 'relative' }}>
        <PlantMap items={mapItems} showStorm={false} />
        <div className="ck-note" style={{ position: 'absolute', left: 12, bottom: 10, right: 12 }}>黄点为一厂一策（进水 BOD5 &lt; 100 mg/L），红点为今日存在瞬时超限。来源：/cockpit/region。</div>
      </HudPanel>
      <HudPanel title="计划偏差" icon="target" bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
        <Load st={st} data={d && (d.planDeviations || [])} empty="当前区域无计划">
          <div className="ck-scroll"><DataTable rows={d?.planDeviations || []} rowKey="key" columns={[
            { k: 'name', t: '指标' },
            { k: 'planValue', t: '计划', r: x => <span className="ck-num">{fmt(x.planValue, 2)} {x.unit}</span> },
            { k: 'actualValue', t: '实际', r: x => <span className="ck-num">{fmt(x.actualValue, 2)}</span> },
            { k: 'diffPct', t: '偏差', r: x => <span className="ck-num">{fmt(x.diffPct, 1)}%</span> },
            { k: 'status', t: '状态', r: x => <HudTag c={DEV_C[x.status] || 'gray'}>{x.status}</HudTag> },
          ]} /></div>
        </Load>
      </HudPanel>
    </div>
    <div className="ck-row" style={{ flex: '1 1 0', minHeight: 128, gridTemplateColumns: 'minmax(0,1.3fr) minmax(0,1fr)' }}>
      <HudPanel title="厂站明细" icon="list" bodyStyle={{ display: 'flex', flexDirection: 'column', minHeight: 0 }}>
        <div className="ck-scroll" style={{ minHeight: 0, overflow: 'auto' }}><DataTable rows={plants} rowKey="plantId" columns={[
          { k: 'shortName', t: '厂站', r: p => <PlantDrill plantId={p.plantId}>{p.shortName}</PlantDrill> },
          { k: 'processName', t: '工艺' },
          { k: 'capacity', t: '规模', r: p => <span className="ck-num">{p.capacity}</span> },
          { k: 'loadRate', t: '负荷%', r: p => metricCell(p.loadRate, 'load', 1) },
          { k: 'kwhT', t: '吨水电耗', r: p => metricCell(p.kwhT, 'energy', 3) },
          { k: 'collectionRate', t: '收集率', r: p => metricCell(p.collectionRate, 'collection', 1) },
          { k: 'onePlantPolicy', t: '一厂一策', r: p => p.onePlantPolicy ? <HudTag c="yellow">是</HudTag> : '否' },
          { k: 'overdueWorkOrders', t: '超期工单', r: p => <span className="ck-num">{p.overdueWorkOrders}</span> },
          { k: 'action', t: '经营钻取', r: p => <HudDeepLink inline to="/biz/assess/score" params={{ plantId: p.plantId, regionId: sum.regionId }}>绩效考核</HudDeepLink> },
        ]} /></div>
      </HudPanel>
      <HudPanel title="共性问题" icon="alert" bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6, minHeight: 0, overflow: 'hidden' }}>
        <Load st={st} data={d && (d.commonIssues || [])} empty="当前区域未归纳出共性问题">
          <div style={{ minHeight: 0, overflowY: 'auto', paddingRight: 4 }}>{(d?.commonIssues || []).map(x => <div key={x.code} className="ck-note" style={{ borderBottom: '1px solid rgba(148,195,240,.12)', paddingBottom: 5, marginBottom: 5 }}>
            <b style={{ color: '#e2e8f0' }}>{x.title}</b> <HudTag c={x.severity === '高' ? 'red' : 'orange'}>{x.severity}</HudTag>
            <div>{x.metricSummary}</div>
            <div>{x.suggestion}</div>
          </div>)}</div>
        </Load>
        {sum.regionId != null && <HudKv cols={2} items={[
          { k: '吨水电耗', v: sum.kwhT, unit: 'kWh/m³', n: 3 },
          { k: '吨水药耗', v: sum.drugT, unit: 'g/m³', n: 1 },
        ]} />}
      </HudPanel>
    </div>
  </div>
}
