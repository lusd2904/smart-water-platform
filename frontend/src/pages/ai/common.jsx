import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../api'
import { DataTable, fmt } from '../../components/ui'
import { HudAiCard, HudChart, HudDropdown, HudKv, HudSeg, HudTag, Icon } from '../../components/hud'
import { aiApi } from './api'

// 注意：biz/ConfigAI.jsx 复用本文件的纯函数（CHART_LABEL / dslRows / exportCSV / focusKey / limitMap / rangeText / tm / useEngine / valueCols），签名与行为保持不变

export const PRESET_LABEL = { today: '今天', yesterday: '昨天', last_24h: '近24小时', last_7d: '近7天', last_30d: '近30天', this_month: '本月', last_month: '上月' }
export const AGG_LABEL = { sum: '求和（累计）', avg: '平均值', max: '最大值', min: '最小值' }
export const CHART_LABEL = { line: '趋势折线图', rank: '排名条形图', bar: '对比柱状图', kpi: '指标卡', table: '数据表' }
export const GROUP_LABEL = { none: '整体汇总', plant: '按厂站', time: '按时间' }
export const GRAN_LABEL = { hour: '小时', day: '天', month: '月' }

// HUD 图表色（与 --hud-* 令牌一致）
export const C = { primary: '#38bdf8', aqua: '#2dd4bf', ai: '#a78bfa', ok: '#34d399', warn: '#fbbf24', orange: '#fb923c', danger: '#f87171', t3: '#7f9bb8' }

const d2 = s => { const d = new Date(s); return isNaN(d) || d.getFullYear() < 2000 ? '' : `${d.getMonth() + 1}月${d.getDate()}日 ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}` }

export function rangeText(tr) {
  if (!tr) return '--'
  const label = PRESET_LABEL[tr.preset]
  const span = tr.start && d2(tr.start) ? `${d2(tr.start)} 至 ${d2(tr.end)}` : ''
  if (label) return span ? `${label}（${span}）` : label
  return span || '近7天'
}

// 业务口径的中文描述：dsl + 指标目录 + 厂站目录
export function dslRows(q, defs = [], plants = [], scopeCount) {
  if (!q) return []
  const dm = Object.fromEntries(defs.map(d => [d.code, d]))
  const metrics = (q.metrics || []).map(c => dm[c] ? `${dm[c].name}（${dm[c].unit}）` : c)
  if (q.metrics?.includes('power') && q.metrics?.includes('inflow')) metrics.push('派生：吨水电耗 = 用电量 ÷ 处理水量')
  const pm = Object.fromEntries(plants.map(p => [p.id, p.shortName || p.name]))
  const ids = q.plantIds || []
  const all = !ids.length || (scopeCount && ids.length >= scopeCount)
  const plantTxt = all ? `当前视角全部厂站${ids.length ? `（${ids.length} 座）` : ''}` : ids.map(i => pm[i] || `#${i}`).join('、')
  const agg = q.agg ? AGG_LABEL[q.agg] : '默认口径：' + (q.metrics || []).map(c => `${dm[c]?.name || c}${dm[c]?.agg === 'sum' ? '求和' : '取均值'}`).join('，')
  let dim = GROUP_LABEL[q.groupBy] || '整体汇总'
  if (q.groupBy === 'time') dim += `，每${GRAN_LABEL[q.granularity] || '天'}一个点`
  const order = q.order ? `${dm[q.order.by]?.name || q.order.by} ${q.order.desc ? '从高到低' : '从低到高'}` : (q.metrics?.includes('power') && q.metrics?.includes('inflow') && q.groupBy === 'plant' ? '吨水电耗从高到低' : '默认（按维度）')
  return [
    ['查询指标', metrics.join('；')],
    ['厂站范围', plantTxt],
    ['时间范围', rangeText(q.timeRange)],
    ['统计维度', dim],
    ['聚合方式', agg],
    ['排序', order + (q.limit && q.limit < 500 ? `，取前 ${q.limit}` : '')],
    ['展示方式', CHART_LABEL[q.chart] || '指标卡'],
  ]
}

export function DslView({ q, defs, plants, scopeCount }) {
  return <div className="ai-dsl">{dslRows(q, defs, plants, scopeCount).map(([k, v]) =>
    <div key={k} className="r"><span className="k">{k}</span><span className="v">{v}</span></div>)}</div>
}

// 结论口径列：吨水电耗优先，否则第一个指标
export function focusKey(result) {
  const cols = result?.columns || []
  return cols.find(c => c.key === 'kwh_t')?.key || result?.query?.metrics?.[0]
}

export function valueCols(result) { return (result?.columns || []).filter(c => c.key !== 'dim') }

const grad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })
export const areaGrad = (rgb, a = 0.3) => ({ type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: `rgba(${rgb},${a})` }, { offset: 1, color: `rgba(${rgb},0)` }] })
export const limitLine = (v, label = '限值') => ({ yAxis: v, lineStyle: { color: C.danger, type: 'dashed' }, label: { color: '#fca5a5', formatter: `${label} ${v}`, position: 'insideEndTop' } })

export function chartOption(result, limits = {}, typeOverride) {
  if (!result?.rows?.length) return null
  const q = result.query, type = typeOverride || q.chart || 'kpi'
  const cols = valueCols(result), fk = focusKey(result)
  if (type === 'line') {
    const rows = [...result.rows].sort((a, b) => String(a.dim).localeCompare(String(b.dim)))
    const show = fk === 'kwh_t' ? cols.filter(c => c.key === 'kwh_t') : cols
    const units = [...new Set(show.map(c => c.unit))]
    return {
      grid: { left: 56, right: units.length > 1 ? 56 : 24, top: 36, bottom: 28 },
      legend: { ...LEG, top: 0, right: 10 }, tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: rows.map(r => q.granularity === 'hour' ? String(r.dim).slice(11) : String(r.dim).slice(5)), boundaryGap: false },
      yAxis: units.map((u, i) => ({ type: 'value', name: u, scale: true, nameTextStyle: { color: C.t3 }, splitLine: i ? { show: false } : undefined })),
      series: show.map((c, i) => ({
        name: c.name, type: 'line', smooth: true, symbolSize: 5, yAxisIndex: units.indexOf(c.unit),
        data: rows.map(r => r[c.key]), areaStyle: i === 0 ? { color: areaGrad('56,189,248', 0.3) } : undefined,
        markLine: limits[c.key] ? { symbol: 'none', data: [limitLine(limits[c.key])] } : undefined,
        markPoint: i === 0 ? { symbolSize: 38, label: { fontSize: 10 }, data: [{ type: 'max', name: '峰值' }, { type: 'min', name: '谷值' }] } : undefined,
      })),
    }
  }
  if (type === 'rank') {
    const col = cols.find(c => c.key === fk)
    const rows = [...result.rows].filter(r => r[fk] != null).sort((a, b) => q.order && !q.order.desc && q.order.by === fk ? a[fk] - b[fk] : b[fk] - a[fk])
    return {
      grid: { left: 90, right: 90, top: 10, bottom: 10 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: { type: 'value', show: false }, yAxis: { type: 'category', inverse: true, data: rows.map(r => r.dim), axisTick: { show: false }, axisLabel: { color: '#cbd5e1', fontSize: 13 } },
      series: [{
        type: 'bar', barWidth: 10, name: col?.name, data: rows.map((r, i) => ({ value: r[fk], itemStyle: { color: i === 0 ? grad('rgba(251,191,36,.3)', C.warn) : grad('rgba(2,132,199,.6)', C.aqua), borderRadius: [0, 5, 5, 0] } })),
        label: { show: true, position: 'right', color: '#f8fafc', fontFamily: 'DIN Alternate,Bahnschrift,monospace', formatter: p => fmt(p.value, p.value > 100 ? 0 : 3) + ' ' + (col?.unit || '') },
        showBackground: true, backgroundStyle: { color: 'rgba(148,195,240,.08)', borderRadius: [0, 5, 5, 0] },
      }],
    }
  }
  if (type === 'bar' || type === 'table') {
    const rows = result.rows
    const units = [...new Set(cols.map(c => c.unit))]
    const leftUnit = units[0]
    return {
      grid: { left: 60, right: units.length > 1 ? 60 : 20, top: 36, bottom: 28 }, legend: { ...LEG, top: 0, right: 10 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: { type: 'category', data: rows.map(r => r.dim) },
      yAxis: [{ type: 'value', name: leftUnit, nameTextStyle: { color: C.t3 } }, ...(units.length > 1 ? [{ type: 'value', name: units.slice(1).join('/'), splitLine: { show: false }, nameTextStyle: { color: C.t3 } }] : [])],
      series: cols.map(c => c.unit === leftUnit
        ? { name: c.name, type: 'bar', barMaxWidth: 16, data: rows.map(r => r[c.key]), itemStyle: { borderRadius: [4, 4, 0, 0] } }
        : { name: c.name, type: 'line', yAxisIndex: 1, smooth: true, symbolSize: 6, data: rows.map(r => r[c.key]) }),
    }
  }
  return null
}

// 指标卡式结果：用公共 HudKv
export function Kpis({ result }) {
  const row = result?.rows?.[0] || {}
  const cols = valueCols(result)
  return <HudKv cols={Math.min(4, Math.max(2, cols.length))}
    items={cols.map(c => ({ k: c.name, v: row[c.key], unit: c.unit, n: row[c.key] > 100 ? 0 : 3 }))} />
}

export function ResultTable({ result, limits = {} }) {
  const cols = useMemo(() => (result?.columns || []).map(c => ({
    k: c.key, t: c.unit ? `${c.name}(${c.unit})` : c.name,
    r: c.key === 'dim' ? r => r.dim : r => {
      const v = r[c.key], lim = limits[c.key]
      return <span className="num" style={lim && v > lim ? { color: 'var(--hud-danger)' } : null}>{fmt(v, v > 100 ? 0 : 3)}</span>
    },
  })), [result, limits])
  if (!result) return null
  const rows = result.rows.map((r, i) => ({ ...r, _k: i }))
  return <DataTable columns={cols} rows={rows} rowKey="_k" />
}

export function AutoChart({ result, limits, height = 280 }) {
  const type = result?.query?.chart
  const opt = useMemo(() => chartOption(result, limits), [result, limits])
  if (!result?.rows?.length) return <div className="hud-empty">该时间范围内没有数据</div>
  if (type === 'kpi' || !opt) return <Kpis result={result} />
  return <HudChart option={opt} height={height} />
}

export function exportCSV(result, name = '报表') {
  if (!result) return
  const cols = result.columns
  const esc = v => { const s = v == null ? '' : String(v); return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s }
  const lines = [cols.map(c => esc(c.unit ? `${c.name}(${c.unit})` : c.name)).join(',')]
  result.rows.forEach(r => lines.push(cols.map(c => esc(r[c.key])).join(',')))
  const blob = new Blob(['﻿' + lines.join('\n')], { type: 'text/csv;charset=utf-8' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob); a.download = `${name}_${new Date().toISOString().slice(0, 10)}.csv`; a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

// 指标目录 → 限值映射
export const limitMap = defs => Object.fromEntries((defs || []).filter(d => d.limit > 0).map(d => [d.code, d.limit]))
export const LEG = { textStyle: { color: '#94b2d0' }, itemWidth: 12, itemHeight: 8 }
export const isAdmin = me => ['admin', 'group_mgr'].includes(me?.user?.role?.code)

// ===== T11 公共组件（T23 起全部改为 components/hud 组合） =====

// 对外统一名称（来自后端 SW_LLM_DISPLAY_NAME），以及是否已接入大模型（未接入时规则兜底）
let engineCache = null
export function useEngine() {
  const [e, setE] = useState(engineCache || { name: '苏水智脑·水务大模型', llm: false, mode: '' })
  useEffect(() => {
    if (engineCache) return
    aiApi.engine().then(x => { engineCache = x; setE(x) }).catch(() => {})
  }, [])
  return e
}

export function EngineBadge({ suffix }) {
  const e = useEngine()
  return <span className="ai-engine" title={e.llm ? '大模型在线' : '大模型未接入，当前由规则引擎兜底，功能完整可演示'}>
    <HudTag c="ai" icon="spark">{e.name}{suffix ? ` · ${suffix}` : ''}</HudTag>{!e.llm && <HudTag c="gray">规则兜底</HudTag>}</span>
}

// 置信度条（0-1）：复用公共 .hud-bar-track / .hud-bar-fill
export function ConfBar({ v, label = '置信度', w }) {
  const pct = Math.round((v || 0) * 100)
  const c = pct >= 90 ? 'ok' : pct >= 75 ? '' : pct >= 60 ? 'warn' : 'danger'
  return <div className="ai-conf" style={w ? { width: w } : null}><span className="l">{label}</span>
    <div className="hud-bar-track"><div className={'hud-bar-fill ' + c} style={{ width: pct + '%' }} /></div><b className="num">{pct}%</b></div>
}

// AI 结论卡：统一走 HudAiCard（结论 / 依据 / 置信度 / 建议 / 一键采纳）
// confLabel 不是「置信度」时（如回测准确率、识别置信度），不占用卡头的置信度位，改在卡内单列一条进度条，避免口径混淆
export function Verdict({ title, conclusion, basis = [], confidence, confLabel = '置信度', advice = [], draftNote, extra, onAdopt, adoptText, adopted, children }) {
  const e = useEngine()
  const head = confLabel === '置信度'
  return <HudAiCard title={title || `AI 研判 · ${e.name}`} conclusion={conclusion || '--'}
    basis={(basis || []).filter(Boolean).join('；') || null} conf={head ? confidence : null} tips={advice}
    onAdopt={onAdopt} adoptText={adoptText} adopted={adopted} extra={extra}>
    {!head && confidence != null && <ConfBar v={confidence} label={confLabel} />}
    {children}
    {draftNote && <div className="ai-note"><Icon n="info" s={13} />{draftNote}</div>}
  </HudAiCard>
}

// 本页 AI 能力：按 nav2 过滤 ai_models（0.4）
export function PageAbility({ nav2 }) {
  const [list, setList] = useState([])
  useEffect(() => { api.aiModels({ nav1: 'AI中枢' }).then(l => setList((l || []).filter(m => m.nav2 === nav2))).catch(() => {}) }, [nav2])
  if (!list.length) return null
  return <HudTag c="ai" icon="cpu" style={{ maxWidth: 360, overflow: 'hidden', textOverflow: 'ellipsis' }}
    title={list.map(m => `${m.code} ${m.name}（${m.algorithm}）`).join('\n')}>本页 AI 能力：{list.map(m => m.name).join('、')}</HudTag>
}

// 厂站选择（当前视角下的厂；厂长单厂只显示厂名）
export function usePlantPick(key = 'sw_ai_plant') {
  const [plants, setPlants] = useState(null)
  const [pid, setPidS] = useState(null)
  useEffect(() => {
    api.plants().then(ps => {
      ps.sort((a, b) => a.id - b.id); setPlants(ps)
      const saved = Number(localStorage.getItem(key))
      setPidS(ps.find(p => p.id === saved) ? saved : ps[0]?.id ?? null)
    }).catch(() => setPlants([]))
  }, [key])
  const setPid = id => { localStorage.setItem(key, id); setPidS(Number(id)) }
  return { plants, pid, setPid, plant: plants?.find(p => p.id === pid) }
}

// 厂站切换：≤6 座用分段，更多用玻璃下拉
export function PlantSeg({ plants, pid, setPid }) {
  if (!plants) return <span className="t-muted">加载厂站…</span>
  if (!plants.length) return <span className="t-muted">当前视角无污水厂</span>
  if (plants.length === 1) return <HudTag c="cyan" icon="factory">{plants[0].name}</HudTag>
  if (plants.length > 6) return <HudDropdown value={pid} icon="factory" onChange={k => setPid(k)}
    items={plants.map(p => ({ k: p.id, t: p.shortName || p.name }))} />
  return <HudSeg value={pid} onChange={setPid} items={plants.map(p => ({ k: p.id, t: p.shortName || p.name }))} />
}

// items: [[k, t]]
export function Seg({ items, value, onChange }) {
  return <HudSeg value={value} onChange={onChange} items={items.map(([k, t]) => ({ k, t }))} />
}

export const tm = s => { const d = new Date(s); return isNaN(d) ? '--' : `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}` }
export const LV = { 1: ['red', '紧急'], 2: ['orange', '重要'], 3: ['amber', '一般'] }
export const lvTag = l => <HudTag c={LV[l]?.[0] || 'gray'}>{LV[l]?.[1] || l}</HudTag>

// 工具调用轨迹（助手 / 智能体）
export function Trace({ steps = [], total }) {
  const sum = total ?? steps.reduce((a, s) => a + (s.ms || 0), 0)
  return <div className="ai-trace">
    {steps.map((s, i) => <div key={i} className={'tr ' + (s.kind || '')}>
      <div className="dotl"><i /></div>
      <div className="tb"><div className="th"><b>{s.name}</b><span className="num">{s.ms} ms</span></div>
        {s.args && <div className="ta">{s.args}</div>}<div className="ts">{s.summary}</div></div>
    </div>)}
    <div className="tr-total">共 <b className="num">{steps.length}</b> 步 · 耗时 <b className="num">{sum}</b> ms</div>
  </div>
}

// 对话气泡（问数 / 助手共用）：外观复用公共 .hud-msg，头像用 Icon
export function ChatRow({ me, children, wide, className, onClick, busy }) {
  return <div className={'ai-row' + (me ? ' me' : '')}>
    <span className={'ai-av' + (me ? ' me' : '') + (busy ? ' busy' : '')}><Icon n={me ? 'user' : 'bot'} s={15} /></span>
    <div className={'hud-msg ai-bub ' + (me ? 'q' : 'a') + (wide ? ' wide' : '') + (className ? ' ' + className : '')} onClick={onClick}>{children}</div>
  </div>
}

// 思考步骤（问数 / 助手 等待态）
export function ThinkSteps({ steps, cur }) {
  return <div className="ai-think">{steps.map((t, i) => <div key={t} className={i < cur ? 'ok' : i === cur ? 'on' : ''}>
    <Icon n={i < cur ? 'check' : i === cur ? 'refresh' : 'clock'} s={13} className={i === cur ? 'ai-spin' : undefined} />{t}</div>)}</div>
}

// 一组 KPI 的取值：null/undefined 统一显示 --
export const pct1 = v => v == null || isNaN(v) ? null : +(v * 100).toFixed(1)
