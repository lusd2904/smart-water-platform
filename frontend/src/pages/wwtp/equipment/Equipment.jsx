import { PlantDetail } from '../shared/P5Plant'
import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { useApp } from '../../../ctx'
import { DataTable, Pager, Drawer, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudTag, HudDropdown, HudDeepLink, Icon } from '../../../components/hud'
import { LEG } from '../shared/common'
import { WwTop, Loading, Empty } from '../shared/hud'
import { eqApi } from './api'
import { procCodes4, procSeries } from './procSeries'
import Spares from './Spares'
import Inspect from './Inspect'
import '../shared/wwtp.css'
import './equipment.css'

// 设备运维 /wwtp/equipment（E 范式）：顶部页签条 + 各页签「5 张 KPI + 2 行卡片」；台账与办理一律深链业务系统
export const ST = { plant: '厂内', pump: '泵站', rural: '农污' }
const STATUS = { running: '运行', stopped: '备用/停机', fault: '故障', maintain: '检修' }
const STATUS_COLOR = { running: '#34d399', stopped: '#7f9bb8', fault: '#f87171', maintain: '#fbbf24' }
const STATUS_TAG = { running: 'green', stopped: 'gray', fault: 'red', maintain: 'amber' }
const stTag = s => <HudTag c={STATUS_TAG[s] || 'gray'}>{STATUS[s] || s || '--'}</HudTag>
const LV = { normal: ['green', '良好'], attention: ['amber', '关注'], warning: ['orange', '预警'], danger: ['red', '危险'] }
export const hColor = h => h < 75 ? '#f87171' : h < 85 ? '#fbbf24' : '#34d399'
const tfmt = s => s ? new Date(s).toLocaleString('zh-CN', { hour12: false, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }) : '--'
const KIND_C = { 维修: 'orange', 大修: 'red', 保养: 'blue', 巡检: 'green' }

function HBar({ v }) {
  return <span className="eq-hbar"><i><b style={{ width: `${Math.max(0, Math.min(100, v || 0))}%`, background: hColor(v) }} /></i>
    <span className="num" style={{ color: hColor(v) }}>{fmt(v, 1)}</span></span>
}

// 仅按既有 PHM 报警/停机值示例划区，不将阈值套作所有机型的标准限值。
const zones = [[2.3, 'A/B', '#55e6c3'], [4.5, 'B/C 报警', '#fbbf24'], [7.1, 'C/D 停机', '#f87171']]
const zoneOf = v => 'ABCD'[zones.filter(([edge]) => v >= edge).length]

// 页签：设备台账/PHM | 备品备件 | 巡检管理
const TABS = [{ k: 'ledger', t: '设备台账 · 预测性维护' }, { k: 'spares', t: '备品备件' }, { k: 'inspect', t: '巡检管理' }]
const TIPS = {
  ledger: '设备资产台账、健康度、振动趋势外推剩余寿命，一键生成维修工单（需人工确认）',
  spares: '备件库存、安全库存预警、出入库流水；领用出库 / 采购入库到业务系统办理',
  inspect: '巡检计划（路线 / 周期）、巡检执行记录，异常一键转维修工单',
}
export default function Equipment() {
  const [tab, setTabState] = useState(() => TABS.some(t => t.k === localStorage.getItem('sw_eq_tab')) ? localStorage.getItem('sw_eq_tab') : 'ledger')
  const setTab = t => { localStorage.setItem('sw_eq_tab', t); setTabState(t) }
  return <div className="eq-w">
    <WwTop left={<><HudSeg items={TABS} value={tab} onChange={setTab} /><PlantDetail kind="equipment" /><span className="t-muted eq-tip">{TIPS[tab]}</span></>}
      right={<HudDeepLink inline to={`/biz/equip/${tab}`}>台账与办理：去业务系统办理</HudDeepLink>} />
    <div className="eq-body">{tab === 'ledger' ? <Ledger /> : tab === 'spares' ? <Spares /> : <Inspect />}</div>
  </div>
}

const F0 = { station_type: '', category: '', status: '', critical: false, keyword: '', sort: '' }

function Ledger() {
  const { ver } = useApp()
  const [stats, setStats] = useState(null)
  const [crit, setCrit] = useState({})
  const [plants, setPlants] = useState({})
  const [f, setF] = useState(F0)
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [list, setList] = useState({ list: null, total: 0 })
  const [sel, setSel] = useState(null)
  const [tab, setTab] = useState('health')
  const [rank, setRank] = useState(null)
  const size = 17

  useEffect(() => {
    api.deviceStats().then(setStats).catch(() => setStats({ byStatus: [], byCategory: [], lowestHealth: [] }))
    api.plants().then(ps => setPlants(Object.fromEntries(ps.map(p => [p.id, p.shortName || p.name])))).catch(() => {})
    setRank(null); eqApi.phmRank(20).then(setRank).catch(() => setRank({ list: [], monitored: 0 }))
    Promise.all([eqApi.criticalCount(), eqApi.criticalFault()]).then(([a, b]) => setCrit({ total: a.total, fault: b.total })).catch(() => {})
  }, [ver])

  useEffect(() => {
    setList(l => ({ ...l, list: null }))
    const p = { page, size }
    Object.entries(f).forEach(([k, v]) => { if (v) p[k] = k === 'critical' ? 1 : v })
    api.devices(p).then(setList).catch(() => setList({ list: [], total: 0 }))
  }, [f, page, ver])

  const setFilter = (k, v) => { setPage(1); setF(o => ({ ...o, [k]: v })) }

  // 汇总统计
  const agg = useMemo(() => {
    if (!stats) return null
    const a = { total: 0, hsum: 0, status: {}, type: {} }
    stats.byStatus.forEach(r => {
      a.total += r.n; a.hsum += r.n * r.health
      a.status[r.status] = (a.status[r.status] || 0) + r.n
      const t = a.type[r.stationType] ||= { n: 0, hsum: 0, status: {} }
      t.n += r.n; t.hsum += r.n * r.health; t.status[r.status] = (t.status[r.status] || 0) + r.n
    })
    a.health = a.total ? a.hsum / a.total : null
    return a
  }, [stats])

  const typeOpt = useMemo(() => {
    if (!agg || !agg.total) return null
    const types = ['plant', 'pump', 'rural'].filter(t => agg.type[t])
    return {
      legend: { ...LEG, top: 0, left: 'center', itemGap: 8 }, grid: { left: 46, right: 40, top: 40, bottom: 24 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: { type: 'category', data: types.map(t => ST[t]) },
      yAxis: [{ type: 'value' }, { type: 'value', min: 60, max: 100, splitLine: { show: false } }],
      series: [...Object.keys(STATUS).map(s => ({
        name: STATUS[s], type: 'bar', stack: 'a', barWidth: 34, itemStyle: { color: STATUS_COLOR[s] },
        data: types.map(t => agg.type[t].status[s] || 0),
      })), {
        name: '平均健康度', type: 'line', yAxisIndex: 1, symbolSize: 8, itemStyle: { color: '#2dd4bf' }, lineStyle: { color: '#2dd4bf' },
        label: { show: true, color: '#f1f5f9', backgroundColor: 'rgba(10,24,46,.9)', borderRadius: 4, padding: [2, 6], position: 'top', formatter: p => '健康度 ' + p.value.toFixed(1) },
        data: types.map(t => +(agg.type[t].hsum / agg.type[t].n).toFixed(1)),
      }],
    }
  }, [agg])

  const catOpt = useMemo(() => {
    if (!stats?.byCategory?.length) return null
    const top = stats.byCategory.slice(0, 10).reverse()
    return {
      grid: { left: 80, right: 50, top: 6, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: { type: 'value' }, yAxis: { type: 'category', data: top.map(c => c.category) },
      series: [{
        type: 'bar', barWidth: 12, data: top.map(c => c.n), label: { show: true, position: 'right', color: '#cbd5e1', fontFamily: 'var(--font-num)' },
        itemStyle: { borderRadius: [0, 3, 3, 0], color: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: 'rgba(56,189,248,.25)' }, { offset: 1, color: '#38bdf8' }] } },
      }],
    }
  }, [stats])

  const onCatClick = useMemo(() => p => p?.name && setFilter('category', p.name), [])

  const cols = [
    { k: 'code', t: '设备编码', r: r => <span className="num" style={{ color: 'var(--hud-primary)' }}>{r.code}</span> },
    { k: 'name', t: '设备名称', r: r => <span title={r.name} className="eq-ell" style={{ maxWidth: 230 }}>{r.name}</span> },
    { k: 'stationType', t: '归属', r: r => <HudTag c={r.stationType === 'plant' ? 'blue' : r.stationType === 'pump' ? 'orange' : 'green'}>{ST[r.stationType]}</HudTag> },
    { k: 'plantId', t: '所属厂站', r: r => plants[r.plantId] || r.plantId },
    { k: 'category', t: '类别' },
    { k: 'powerKw', t: '功率kW', r: r => <span className="num">{fmt(r.powerKw, 1)}</span> },
    { k: 'installYear', t: '投运', r: r => <span className="num">{r.installYear}</span> },
    { k: 'critical', t: '关键', r: r => r.critical ? <HudTag c="red">关键</HudTag> : <span className="t-muted">--</span> },
    { k: 'status', t: '状态', r: r => stTag(r.status) },
    { k: 'health', t: '健康度', r: r => <HBar v={r.health} /> },
  ]

  const typeItems = [{ k: '', t: '全部归属' }, ...Object.entries(ST).map(([k, t]) => ({ k, t }))]
  const catItems = [{ k: '', t: '全部类别' }, ...(stats?.byCategory || []).map(c => ({ k: c.category, t: c.category, r: c.n }))]
  const stItems = [{ k: '', t: '全部状态' }, ...Object.entries(STATUS).map(([k, t]) => ({ k, t }))]
  const runRate = agg?.total ? 100 * (agg.status.running || 0) / agg.total : null

  return <div className="ww-e eq-ledger">
    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k="设备总数" icon="cpu" v={agg?.total} n={0} unit="台"
        sub={agg ? `厂内 ${fmt(agg.type.plant?.n || 0, 0)} · 泵站 ${fmt(agg.type.pump?.n || 0, 0)} · 农污 ${fmt(agg.type.rural?.n || 0, 0)}` : null} />
      <HudKpi k="运行率" icon="activity" kind="gauge" v={runRate} pct={runRate || 0} n={1} unit="%" ringColor="var(--hud-ok)" color="var(--hud-ok)"
        sub={agg ? `运行 ${fmt(agg.status.running || 0, 0)} 台` : null} />
      <HudKpi k="故障 / 检修" icon="wrench" kind="dual" sv={[
        { k: '故障设备', v: agg ? agg.status.fault || 0 : null, n: 0, unit: '台', color: 'var(--hud-danger)' },
        { k: '检修中', v: agg ? agg.status.maintain || 0 : null, n: 0, unit: '台', color: 'var(--hud-warn)' },
      ]} />
      <HudKpi k="关键设备" icon="shield" kind="dual" sv={[
        { k: '关键设备', v: crit.total, n: 0, unit: '台' },
        { k: '其中故障', v: crit.fault, n: 0, unit: '台', color: crit.fault ? 'var(--hud-danger)' : 'var(--hud-ok)' },
      ]} />
      <HudKpi k="平均健康度" icon="gauge" v={agg?.health} n={1} unit="分" color={agg?.health != null ? hColor(agg.health) : undefined} sub="低于 75 预警 · 低于 85 关注" />
    </HudKpis>

    <HudPanel className="eq-l1" title="归属类型 · 状态与健康度" icon="chart">
      {!stats ? <div className="hud-skel" style={{ flex: 1 }} /> : typeOpt ? <HudChart option={typeOpt} /> : <Empty text="暂无设备统计" />}
    </HudPanel>
    <HudPanel className="eq-l2" title="设备类别 Top10" icon="layers" ext={<span>点击柱条筛选台账</span>}>
      {!stats ? <div className="hud-skel" style={{ flex: 1 }} /> : catOpt ? <HudChart option={catOpt} onClick={onCatClick} /> : <Empty text="暂无设备类别" />}
    </HudPanel>

    <HudPanel className="eq-mid" title="设备台账" icon="list" ext={<span>点击行查看详情 · 预测性维护</span>}
      bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 8, padding: '8px 12px' }}>
      <div className="eq-bar">
        <HudDropdown value={f.station_type} items={typeItems} onChange={k => setFilter('station_type', k)} />
        <HudDropdown value={f.category} items={catItems} onChange={k => setFilter('category', k)} menuWidth={200} />
        <HudDropdown value={f.status} items={stItems} onChange={k => setFilter('status', k)} />
        <button className={'hud-pill' + (f.critical ? ' active' : '')} onClick={() => setFilter('critical', !f.critical)}>
          <Icon n={f.critical ? 'checkSq' : 'shield'} s={14} />仅关键设备</button>
        <button className={'hud-pill' + (f.sort === 'health' ? ' active' : '')} onClick={() => setFilter('sort', f.sort === 'health' ? '' : 'health')}>
          <Icon n={f.sort === 'health' ? 'checkSq' : 'trendUp'} s={14} />健康度升序</button>
        <input className="eq-ipt" style={{ width: 180, marginLeft: 'auto' }} placeholder="设备编码，如 P01-U04" value={kw}
          onChange={e => setKw(e.target.value)} onKeyDown={e => e.key === 'Enter' && setFilter('keyword', kw.trim())} />
        <button className="hud-btn sm" onClick={() => setFilter('keyword', kw.trim())}><Icon n="search" s={13} />查询</button>
        <button className="hud-btn ghost sm" onClick={() => { setKw(''); setPage(1); setF(F0) }}>重置</button>
      </div>
      <div className="ww-scroll">
        <DataTable columns={cols} rows={list.list} onRow={r => setSel(r)} selected={sel?.id} />
        {list.list && !list.list.length && <Empty text="没有符合条件的设备" />}
      </div>
      <Pager page={page} size={size} total={list.total} onChange={setPage} />
    </HudPanel>

    <HudPanel className="eq-r" title={tab === 'health' ? '健康度最低 · 关键设备 Top20' : '振动趋势预警 · PHM Top20'} icon={tab === 'health' ? 'gauge' : 'activity'}
      ext={<HudSeg items={[{ k: 'health', t: '健康度' }, { k: 'phm', t: '剩余寿命' }]} value={tab} onChange={setTab} />}
      bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      {tab === 'health' ? (!stats ? <Loading /> : !stats.lowestHealth?.length ? <Empty text="暂无关键设备" /> :
        <div className="ww-scroll eq-rank">{stats.lowestHealth.map((d, i) => <div key={d.id} className="it" onClick={() => setSel(d)}>
          <span className={'rk' + (i < 3 ? ' top' : '')}>{i + 1}</span>
          <div style={{ minWidth: 0 }}>
            <div className="nm" title={d.name}>{d.name}</div>
            <div className="sub"><span className="num">{d.code}</span> · {plants[d.plantId] || ''} · {ST[d.stationType]} · {STATUS[d.status] || d.status}</div>
          </div>
          <div className="hv num" style={{ color: hColor(d.health) }}>{fmt(d.health, 1)}</div>
        </div>)}</div>)
      : (!rank ? <Loading text="振动趋势外推计算中…" /> : !rank.list.length ? <Empty text="无振动在线监测设备" /> : <>
        <div className="t-muted" style={{ fontSize: 12, marginBottom: 8, flex: 'none' }}>在线振动监测 <b className="num" style={{ color: '#f1f5f9' }}>{rank.monitored}</b> 台，按外推至 7.1 mm/s 排序 · 寿命仅供参考</div>
        <div className="ww-scroll eq-rank">{rank.list.map((r, i) => <div key={r.deviceId} className="it" onClick={() => setSel(r.device)}>
          <span className={'rk' + (i < 3 ? ' top' : '')}>{i + 1}</span>
          <div style={{ minWidth: 0 }}>
            <div className="nm" title={r.name}>{r.name}</div>
            <div className="sub"><span className="num">{r.code}</span> · {plants[r.device.plantId] || ''} · 振动 <span className="num">{r.current}</span> mm/s · 斜率 <span className="num">{r.slopePerDay > 0 ? '+' : ''}{fmt(r.slopePerDay, 2)}</span>/天</div>
          </div>
          <div className="hv num" style={{ color: r.daysToTrip >= 0 && r.daysToTrip < 7 ? 'var(--hud-danger)' : r.daysToTrip >= 0 && r.daysToTrip < 30 ? 'var(--hud-orange)' : 'var(--hud-warn)' }}>
            {r.daysToTrip < 0 || r.rulDays >= 365 ? '>365' : fmt(r.rulDays, 1)}<small>天</small></div>
        </div>)}</div></>)}
    </HudPanel>

    {sel && <DeviceDrawer dev={sel} plantName={plants[sel.plantId]} onClose={() => setSel(null)} />}
  </div>
}

// ---------------- 详情抽屉 ----------------
const SERIES = [
  { code: 'current', name: '电流', unit: 'A', color: '#38bdf8' },
  { code: 'bearing_temp', name: '轴承温度', unit: '℃', color: '#fb923c' },
  { code: 'freq', name: '运行频率', unit: 'Hz', color: '#34d399' },
]

export function DeviceDrawer({ dev, plantName, onClose }) {
  const [tele, setTele] = useState(null)
  const [maint, setMaint] = useState(null)
  const [phm, setPhm] = useState(null)
  const [wo, setWo] = useState(null)
  const [busy, setBusy] = useState(false)
  const [toast, setToast] = useState(null)
  const [mtab, setMtab] = useState('maint')
  const [bom, setBom] = useState(null)
  const d = tele?.device || dev

  useEffect(() => {
    setTele(null); setMaint(null); setPhm(null)
    api.deviceTelemetry(dev.id).then(setTele).catch(() => setTele({ series: {} }))
    api.deviceMaint(dev.id).then(setMaint).catch(() => setMaint([]))
    eqApi.phm(dev.id).then(setPhm).catch(e => setPhm({ error: e.message }))
    setBom(null); eqApi.bom(dev.id).then(setBom).catch(() => setBom({ items: [] }))
  }, [dev.id])

  const vibOpt = useMemo(() => {
    const v = tele?.series?.vibration
    if (!v?.length || !phm) return null
    const n = v.length
    const real = v.map((p, i) => [+((i - (n - 1)) / 24).toFixed(3), p[1]])
    const fit = phm.fit ? [[real[0][0], phm.fit[0][1]], [0, phm.fit[1][1]]] : []
    const proj = (phm.projection || []).map((p, i) => [i, p[1]])
    const xmax = proj.length ? proj.length - 1 : 1
    return {
      grid: { containLabel: true, left: 4, right: 12, top: 28, bottom: 3 },
      legend: { ...LEG, top: 0, right: 6, textStyle: { ...LEG.textStyle, fontSize: 11 } },
      tooltip: { trigger: 'axis', valueFormatter: x => x == null ? '--' : (+x).toFixed(2) + ' mm/s' },
      xAxis: { type: 'value', splitNumber: 4, min: -7, max: Math.max(xmax, 1), axisLabel: { hideOverlap: true, color: '#7f9bb8', formatter: x => x === 0 ? '现在' : (x > 0 ? '+' : '') + x + 'd' } },
      yAxis: { type: 'value', splitNumber: 4, axisLabel: { hideOverlap: true }, min: 0, max: v => Math.max(9, Math.ceil(v.max + .5)) },
      series: [
        { name: '实测振动', type: 'line', showSymbol: false, data: real, lineStyle: { width: 1.2, color: '#2dd4bf' }, itemStyle: { color: '#2dd4bf' },
          markLine: { symbol: 'none', silent: true, data: zones.map(([yAxis, name, color]) => ({
            yAxis, lineStyle: { color, type: 'dashed' }, label: { formatter: `${name} ${yAxis}`, color, fontSize: 10, position: 'insideStartTop' },
          })) } },
        { name: '趋势拟合', type: 'line', showSymbol: false, data: fit, lineStyle: { width: 2, color: '#a78bfa' }, itemStyle: { color: '#a78bfa' } },
        { name: '外推预测', type: 'line', showSymbol: true, symbolSize: 4, data: proj, lineStyle: { width: 2, type: 'dashed', color: '#fb923c' }, itemStyle: { color: '#fb923c' },
          areaStyle: { color: 'rgba(251,146,60,.08)' } },
      ],
    }
  }, [tele, phm])

  const lineOpt = (s, v = tele?.series?.[s.code]) => {
    if (!v?.length) return null
    return {
      grid: { left: 40, right: 12, top: 26, bottom: 24 }, legend: { show: false },
      title: { text: `${s.name}（${s.unit}）`, textStyle: { color: '#94a3b8', fontSize: 12, fontWeight: 400 }, left: 4, top: 0 },
      xAxis: { type: 'category', data: v.map(p => p[0]), axisLabel: { color: '#7f9bb8', interval: 47, formatter: x => x.slice(0, 5) } },
      yAxis: { type: 'value', scale: true },
      series: [{ name: s.name, type: 'line', showSymbol: false, data: v.map(p => p[1]), lineStyle: { width: 1.2, color: s.color }, itemStyle: { color: s.color },
        areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: s.color + '55' }, { offset: 1, color: s.color + '00' }] } } }],
    }
  }
  const opts = useMemo(() => SERIES.map(s => lineOpt(s)), [tele])
  const hasTele = tele && Object.keys(tele.series || {}).length > 0
  // T23：设备未接入在线遥测 → 所属单元工艺曲线兜底（厂站级小时值，界面标注来源）
  const [proc, setProc] = useState(null)
  useEffect(() => {
    setProc(null)
    if (!tele || hasTele) return
    const pid = d.plantId
    if (!pid) { setProc({ codes: [], series: {} }); return }
    let alive = true
    ;(async () => {
      let stage = ''
      if (d.unitId) {
        try { const us = await api.plantUnits(pid); const arr = Array.isArray(us) ? us : us?.list || us?.items || []; stage = arr.find(u => u.id === d.unitId)?.stage || '' } catch { /* 无单元信息时按设备类别映射 */ }
      }
      const codes = procCodes4(stage, d.category)
      let series = {}
      try { series = (await api.plantSeries(pid, codes, 168)) || {} } catch { /* 无工艺数据 */ }
      alive && setProc({ stage, codes, series })
    })()
    return () => { alive = false }
  }, [tele, hasTele])
  const pOpts = useMemo(() => proc ? procSeries(proc.codes).map(s => lineOpt({ ...s, name: s.name + ' · 工艺' }, proc.series?.[s.code])) : [], [proc])
  const showProc = !!tele && !hasTele && pOpts.some(Boolean)
  const waitP = !tele || (!hasTele && !proc)

  // 白名单第 2 类：一键派单（生成维修工单草稿，需人工确认后派发）
  const openWo = () => {
    const pri = { danger: 1, warning: 2 }[phm?.level] || 3
    const lines = [`设备：${d.code} ${d.name}（${plantName || ''} · ${ST[d.stationType]} · ${d.category}）`,
      `健康度：${fmt(d.health, 1)}；当前状态：${STATUS[d.status] || d.status}`]
    if (phm && !phm.error) {
      lines.push(`预测性维护结论：${phm.conclusion}`)
      if (phm.hasData) lines.push(`振动 ${phm.current} mm/s，趋势 ${phm.slopePerDay > 0 ? '+' : ''}${phm.slopePerDay} mm/s/天，R²=${phm.r2}；轴承温度 ${phm.tempNow}℃`)
      lines.push('处置建议：' + (phm.advice || []).map((a, i) => `${i + 1}.${a}`).join('；'))
    }
    setWo({ plantId: d.plantId, type: '维修', priority: pri, title: `【预测性维护】${d.name}（${d.code}）`, content: lines.join('\n'), fromAi: true, status: 'draft' })
  }
  const submitWo = () => {
    setBusy(true)
    api.workorderCreate(wo).then(w => { setWo(null); setToast({ ok: true, msg: `已生成维修工单 ${w.code}（草稿，待人工确认）` }) })
      .catch(e => setToast({ ok: false, msg: '生成失败：' + e.message }))
      .finally(() => setBusy(false))
  }
  useEffect(() => { if (toast) { const t = setTimeout(() => setToast(null), 6000); return () => clearTimeout(t) } }, [toast])
  const lv = LV[phm?.level]

  return <Drawer title={<>设备详情 · <span className="num" style={{ color: 'var(--hud-aqua)' }}>{d.code}</span> {d.name}</>} onClose={onClose} width={1180}>
    {toast && <div className="eq-toastwrap"><div className={'ww-hudtoast' + (toast.ok ? '' : ' err')}><Icon n={toast.ok ? 'check' : 'alert'} s={15} />{toast.msg}
      {toast.ok && <HudDeepLink inline to="/biz/equip/ledger" params={{ id: d.id, plantId: d.plantId }}>去业务系统确认</HudDeepLink>}</div></div>}
    <div className="eq-d">
      <div className="col">
        <div className="sec"><h4><Icon n="info" s={14} />基本信息</h4>
          <div className="kv">
            <div><span>所属</span><b>{plantName || d.plantId}</b></div>
            <div><span>归属</span><b>{ST[d.stationType]}{d.stationId ? ` #${d.stationId}` : ''}</b></div>
            <div><span>类别</span><b>{d.category}</b></div>
            <div><span>型号</span><b className="num">{d.model}</b></div>
            <div><span>厂家</span><b>{d.maker}</b></div>
            <div><span>功率</span><b className="num">{fmt(d.powerKw, 1)} kW</b></div>
            <div><span>投运</span><b className="num">{d.installYear} 年</b></div>
            <div><span>累计运行</span><b className="num">{fmt(d.runHours, 0)} h</b></div>
            <div><span>状态</span><b>{stTag(d.status)} {d.critical && <HudTag c="red">关键设备</HudTag>}</b></div>
            <div><span>健康度</span><b><HBar v={d.health} /></b></div>
          </div>
          <div style={{ marginTop: 8 }}><HudDeepLink inline to="/biz/equip/ledger" params={{ id: d.id, plantId: d.plantId }}>设备台账：去业务系统办理</HudDeepLink></div>
        </div>
        <div className="sec phm"><h4><Icon n="spark" s={14} />预测性维护（PHM）</h4>
          {!phm ? <Loading text="模型计算中…" /> : phm.error ? <Empty text={phm.error} /> : <>
            <div className="hd">
              <div className="rul num" style={{ color: { danger: '#f87171', warning: '#fb923c', attention: '#fbbf24' }[phm.level] || '#34d399' }}>
                {phm.hasData ? (phm.daysToTrip === 0 ? '0' : phm.daysToTrip < 0 || phm.rulDays >= 365 ? '>365' : fmt(phm.rulDays, 0)) : '--'}<small>天</small></div>
              <div><div className="t-muted" style={{ fontSize: 12, marginBottom: 4 }}>剩余寿命（外推仅供参考）</div>
                {lv && <HudTag c={lv[0]}>{lv[1]}</HudTag>}</div>
              <button className="hud-btn ai sm" style={{ marginLeft: 'auto' }} disabled={!!wo} onClick={openWo}><Icon n="dispatch" s={13} />一键生成维修工单</button>
            </div>
            <div className="concl">{phm.conclusion}</div>
            {phm.hasData && <div className="p5a-note"><HudTag c={phm.current >= 4.5 ? 'amber' : 'cyan'}>振动烈度 {zoneOf(phm.current)} 区</HudTag>　参照 GB/T 29531、GB/T 6075 分区思路，2.3 / 4.5 / 7.1 mm/s 为示例边界，须按机型与支承复核。演示口径，非考核。</div>}
            {phm.hasData && <div className="mt">
              <div><span>当前振动 mm/s</span><b style={{ color: phm.current >= 4.5 ? 'var(--hud-orange)' : 'var(--hud-ok)' }}>{phm.current}</b></div>
              <div><span>趋势 mm/s/天</span><b style={{ color: phm.slopePerDay > 0.05 ? 'var(--hud-warn)' : undefined }}>{phm.slopePerDay > 0 ? '+' : ''}{phm.slopePerDay}</b></div>
              <div><span>拟合 R²</span><b>{phm.r2}</b></div>
              <div><span>24h 峰值</span><b>{phm.max24h}</b></div>
              <div><span>轴承温度 ℃</span><b>{phm.tempNow}</b></div>
              <div><span>距报警阈值</span><b>{phm.daysToAlarm < 0 ? '无趋势' : phm.daysToAlarm === 0 ? '已超' : fmt(phm.daysToAlarm, 1) + '天'}</b></div>
            </div>}
            <ul>{phm.advice?.map((a, i) => <li key={i}>{a}</li>)}</ul>
            <div className="ft">方法：{phm.method}{phm.samples ? `，样本 ${phm.samples} 点` : ''}。结论由 AI 推算，工单需人工确认后派发。</div>
          </>}
        </div>
      </div>
      <div className="col">
        <div className="charts">
          {showProc ? pOpts.map((o, i) => <div className="sec" key={proc.codes[i]}>{o ? <HudChart option={o} /> : <Empty text={`${procSeries([proc.codes[i]])[0].name}：近 7 天无数据`} />}</div>) : <>
          <div className="sec">{waitP ? <Loading /> : vibOpt ? <HudChart option={vibOpt} /> : <Empty text="该设备未接入振动在线监测" />}</div>
          {SERIES.map((s, i) => <div className="sec" key={s.code}>{waitP ? <Loading /> : opts[i] ? <HudChart option={opts[i]} /> :
            <Empty text={`${s.name}：无在线数据`} />}</div>)}</>}
        </div>
        <div className="sec maint"><h4>
          <HudSeg items={[
            { k: 'maint', t: `维保记录${maint ? `（${maint.length}）` : ''}` },
            { k: 'bom', t: `设备 BOM${bom?.items ? `（${bom.items.length}）` : ''}${bom?.dueCount ? ` · ${bom.dueCount} 项临近更换` : ''}` },
          ]} value={mtab} onChange={setMtab} />
          {mtab === 'maint' && maint && <span className="t-muted eq-h4sub">累计费用 ¥{fmt(maint.reduce((s, m) => s + m.cost, 0), 0)}</span>}
          {mtab === 'bom' && <span className="t-muted eq-h4sub">{d.category} 标准部件 · 剩余寿命按运行小时推算</span>}
          {!hasTele && tele && (showProc || mtab === 'maint') && <span className="t-muted eq-h4sub" style={{ marginLeft: 'auto' }}>{showProc ? `设备未接入在线遥测 · 曲线为${proc.stage ? `「${proc.stage}」` : '所属厂站'}工艺小时值（厂站级）` : '近 7 天无运行曲线'}</span>}</h4>
          <div className="ww-scroll">
            {mtab === 'maint' ? (!maint ? <Loading /> : !maint.length ? <Empty text="暂无维保记录" /> : <DataTable rows={maint} columns={[
              { k: 'doneAt', t: '日期', r: r => <span className="num">{tfmt(r.doneAt)}</span>, w: 150 },
              { k: 'kind', t: '类型', r: r => <HudTag c={KIND_C[r.kind] || 'gray'}>{r.kind}</HudTag>, w: 60 },
              { k: 'content', t: '内容' },
              { k: 'operator', t: '执行人', w: 70 },
              { k: 'cost', t: '费用(元)', r: r => <span className="num">{fmt(r.cost, 0)}</span>, w: 80 },
            ]} />) : !bom ? <Loading /> : !bom.items.length ? <Empty text="该类设备暂无标准 BOM" /> :
              <DataTable rows={bom.items.map(x => ({ ...x, id: x.item.id }))} columns={[
                { k: 'name', t: '部件', r: x => <span>{x.item.partName} <span className="t-muted">{x.item.spec}</span></span> },
                { k: 'cat', t: '分类', w: 70, r: x => <span className="t-muted">{x.item.partCat}</span> },
                { k: 'qty', t: '用量', w: 60, r: x => <span className="num">{x.item.qty} {x.item.unit}</span> },
                { k: 'life', t: '更换周期', w: 80, r: x => x.item.lifeHours ? <span className="num">{fmt(x.item.lifeHours, 0)} h</span> : <span className="t-muted">视状态</span> },
                { k: 'remain', t: '剩余寿命', w: 130, r: x => x.remainPct == null ? <span className="t-muted">--</span> :
                  <span className="eq-hbar"><i><b style={{ width: `${x.remainPct}%`, background: x.due ? '#f87171' : x.remainPct < 35 ? '#fbbf24' : '#34d399' }} /></i><span className="num" style={{ color: x.due ? 'var(--hud-danger)' : undefined }}>{fmt(x.remainHours, 0)}h</span></span> },
                { k: 'spare', t: '本厂备件库存', w: 120, r: x => x.spare ? <span className="num" style={{ color: x.spare.stock === 0 ? 'var(--hud-danger)' : x.spare.stock < x.spare.safeStock ? 'var(--hud-warn)' : 'var(--hud-ok)' }}>
                  {fmt(x.spare.stock, 0)} {x.spare.unit}<span className="t-muted"> · {x.spare.location}</span></span> : <span className="t-muted">未建档</span> },
              ]} />}
          </div>
        </div>
      </div>
    </div>
    {wo && <div className="eq-modal-mask"><div className="eq-modal">
      <div className="hd"><Icon n="dispatch" s={16} />生成维修工单 <HudTag c="ai">AI 生成</HudTag></div>
      <div className="bd">
        <div className="warn"><Icon n="alert" s={14} />该工单由 AI 根据预测性维护结论自动生成，将以「草稿」状态提交，需在业务系统人工确认后才会派发执行。</div>
        <div className="row"><span>标题</span><input className="eq-ipt" value={wo.title} onChange={e => setWo({ ...wo, title: e.target.value })} /></div>
        <div className="row"><span>类型</span><HudDropdown value={wo.type} items={['维修', '保养', '巡检'].map(x => ({ k: x, t: x }))} onChange={k => setWo({ ...wo, type: k })} width={160} /></div>
        <div className="row"><span>优先级</span><HudDropdown value={wo.priority} items={[{ k: 1, t: '1 紧急' }, { k: 2, t: '2 重要' }, { k: 3, t: '3 一般' }]} onChange={k => setWo({ ...wo, priority: +k })} width={160} /></div>
        <div className="row"><span>内容</span><textarea className="eq-ipt" rows={8} value={wo.content} onChange={e => setWo({ ...wo, content: e.target.value })} /></div>
      </div>
      <div className="ops"><button className="hud-btn ghost sm" disabled={busy} onClick={() => setWo(null)}>取消</button>
        <button className="hud-btn ai sm" disabled={busy} onClick={submitWo}><Icon n="check" s={13} />{busy ? '提交中…' : '确认提交草稿'}</button></div>
    </div></div>}
  </Drawer>
}
