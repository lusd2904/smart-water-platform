import React, { useMemo, useState } from 'react'
import { HudChart, HudDeepLink } from '../../../components/hud'
import { fmt } from '../../../components/ui'
import { fullCost } from '../common'
import { costBreakdown, number, scoreBenchmark, supplyForRegion, sumKnown } from './models'
import PlantDrill from './PlantDrill'
import './pro.css'

const DIMENSIONS = ['供水产销差控制', '吨水全成本', '出水综合达标率', '单位绿电与低碳指数']
const escape = value => String(value ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]))
const nrwValue = (...sources) => {
  const value = sources.flatMap(source => [source?.nrwRate, source?.nrwPct, source?.nrwScore, source?.supplyNrw, source?.nrw, source?.nonRevenueWaterRate, source?.physicalLossPct]).map(number).find(value => value != null)
  return value != null && value >= 0 && value <= 1 ? value * 100 : value
}
const nrwScoreValue = (...sources) => sources.map(source => number(source?.nrwScore)).find(value => value != null)
export default function BenchmarkRadar({ rows, currentId, onSelect, costData, resources, regionData, supply, plants, flat, ext }) {
  const [level, setLevel] = useState('region')
  const [regionId, setRegionId] = useState(null)
  const entities = useMemo(() => {
    if (!rows?.length) return []
    const maintenance = new Map((costData?.byPlant || []).map(p => [String(p.plantId), p]))
    const resourceMap = new Map((resources?.rows || []).map(p => [String(p.plantId), p]))
    const compliance = new Map((ext?.plants || []).map(p => [String(p.plantId), p]))
    const regions = regionData?.regions || []
    const membersOf = region => rows.filter(row => {
      const plant = plants?.find(p => p.id === row.id)
      const org = flat?.find(o => o.id === plant?.orgId)
      return org?.path?.split('/').includes(String(region.regionId)) || (regionData?.selectedSummary?.regionId === region.regionId && regionData?.plants?.some(p => p.plantId === row.id))
    })
    const groups = level === 'region' ? regions.map(r => ({ id: r.regionId, name: r.name, region: r, members: membersOf(r) })) : rows.map(r => ({ id: r.id, name: r.name, members: [r], region: regions.find(region => membersOf(region).some(p => p.id === r.id)) }))
    return scoreBenchmark(groups.filter(g => g.members.length).map(group => {
      const sum = key => sumKnown(group.members.map(r => r[key]))
      const costs = group.members.map(r => fullCost(r, maintenance.get(String(r.id))))
      const aggregate = { inflow: sum('inflow'), ...Object.fromEntries(['drug', 'power', 'labor', 'sludge', 'repair'].map(key => [key, sumKnown(costs.map(c => c[key]))])) }
      const cost = costData ? costBreakdown(aggregate) : null
      const carbon = group.members.map(r => resourceMap.get(String(r.id)))
      const hasCarbon = carbon.every(r => number(r?.netKg) != null && number(r?.power) != null && number(r?.inflow) > 0)
      const power = hasCarbon ? sumKnown(carbon.map(r => r.power)) : null
      const flow = hasCarbon ? sumKnown(carbon.map(r => r.inflow)) : null
      const green = hasCarbon ? sumKnown(carbon.map(r => (number(r.pv_gen) || 0) + (number(r.gen) || 0))) : null
      const supplyScope = supplyForRegion(supply, group.region)
      const extEntity = (ext?.regions || ext?.groups || ext?.plants || []).find(row => String(row.regionId ?? row.plantId ?? row.id) === String(group.id))
      const nrwSources = level === 'region' ? [supplyScope, group.region, extEntity] : [extEntity, group.members[0]]
      const rates = group.members.map(r => number(compliance.get(String(r.id))?.dailyCompRate))
      return { ...group, costTon: cost?.ton ?? null,
        nrw: nrwScoreValue(...nrwSources) == null ? nrwValue(...nrwSources) : 100 - nrwScoreValue(...nrwSources), nrwScore: nrwScoreValue(...nrwSources),
        dailyCompRate: rates.every(v => v != null) ? rates.reduce((s, rate, i) => s + rate * group.members[i].inflow, 0) / sum('inflow') : null,
        carbonIntensity: hasCarbon ? sumKnown(carbon.map(r => r.netKg)) / flow : null,
        greenShare: power > 0 ? Math.min(100, green / power * 100) : null,
      }
    }))
  }, [rows, level, costData, resources, regionData, supply, plants, flat, ext])
  const selectedId = level === 'region' ? regionId : currentId
  const cur = entities.find(r => String(r.id) === String(selectedId)) || entities[0]
  const option = useMemo(() => {
    if (!cur) return null
    const mean = DIMENSIONS.map((_, i) => { const values = entities.map(r => r.scores[i]).filter(v => v != null); return values.length ? values.reduce((s, v) => s + v, 0) / values.length : null })
    const best = DIMENSIONS.map((_, i) => { const values = entities.map(r => r.scores[i]).filter(v => v != null); return values.length ? Math.max(...values) : null })
    return {
      tooltip: { trigger: 'item', confine: true, formatter: p => {
        const scored = DIMENSIONS.map((name, i) => name + '：' + (p.value[i] == null ? '待接入' : fmt(p.value[i], 1) + ' 分')).join('<br/>')
        const measured = p.seriesName === cur.name ? '<br/>实际指标：NRW ' + (cur.nrw == null ? '—' : fmt(cur.nrw, 1) + '%') + ' · 全成本 ' + (cur.costTon == null ? '—' : fmt(cur.costTon, 3) + ' 元/m³') + ' · 达标率 ' + (cur.dailyCompRate == null ? '—' : fmt(cur.dailyCompRate, 1) + '%') + ' · 绿电占比 ' + (cur.greenShare == null ? '—' : fmt(cur.greenShare, 1) + '%') : ''
        return escape(p.name) + '<br/>' + scored + measured
      } },
      legend: { bottom: 0, textStyle: { color: '#9cc9f0', fontSize: 10 }, itemWidth: 12 },
      radar: { center: ['50%', '45%'], radius: '64%', indicator: DIMENSIONS.map(name => ({ name, max: 100 })), splitNumber: 4, axisName: { color: '#a8d6f5', fontSize: 10 }, splitLine: { lineStyle: { color: 'rgba(70,170,235,.24)' } }, splitArea: { areaStyle: { color: ['rgba(0,90,200,.04)', 'rgba(0,90,200,.1)'] } }, axisLine: { lineStyle: { color: 'rgba(70,170,235,.28)' } } },
      series: [{ type: 'radar', data: [
        { name: '集团均值', value: mean, lineStyle: { color: '#ffc53d', type: 'dashed' }, itemStyle: { color: '#ffc53d' } },
        { name: '最优标杆', value: best, lineStyle: { color: '#2ee6a6', type: 'dotted' }, itemStyle: { color: '#2ee6a6' } },
        { name: cur.name, value: cur.scores, lineStyle: { color: '#3ff2ff', width: 2 }, itemStyle: { color: '#3ff2ff' }, areaStyle: { color: 'rgba(63,242,255,.16)' } },
      ] }],
    }
  }, [cur, entities])
  return <div className="pro-benchmark-radar">
    <div className="pro-toolbar"><div className="pro-toggle">{[['region', '区域'], ['plant', '厂站']].map(([key, label]) => <button key={key} aria-pressed={level === key} onClick={() => setLevel(key)}>{label}</button>)}</div>
      {cur && (level === 'plant' ? <PlantDrill plantId={cur.id}>厂站钻取</PlantDrill> : <HudDeepLink inline to="/cockpit/region" params={{ regionId: cur.id }}>区域钻取</HudDeepLink>)}
      <HudDeepLink inline to="/biz/assess/score" params={cur ? level === 'plant' ? { plantId: cur.id } : { regionId: cur.id } : {}}>绩效办理</HudDeepLink>
    </div>
    {option ? <HudChart option={option} style={{ minHeight: 160 }} /> : <div className="hud-empty">{rows ? '当前范围无可对标对象，可切换厂站视图' : '正在读取经营指标…'}</div>}
    <div className="pro-benchmark-select">{entities.map(r => <button key={r.id} className={r.id === cur?.id ? 'active' : ''} onClick={() => level === 'region' ? setRegionId(r.id) : onSelect(r.id)}>{r.name}</button>)}</div>
    <div className="pro-note">四维均为越外越优；均值限当前可见范围，标杆按各维择优。产销差=100−NRW；全成本含折旧场景0.12元/m³；达标率取近30日日均许可（按水量加权）；低碳=绿电占比与净间接碳排对标各50%。厂级未关联供水时该轴留空；非正式考核。</div>
  </div>
}
