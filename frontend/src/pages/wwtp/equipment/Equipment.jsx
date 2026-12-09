import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../../../api'
import { useApp } from '../../../ctx'
import { Panel, Stat, Chart, DataTable, Pager, Drawer, Tag, statusTag, fmt } from '../../../components/ui'
import { eqApi } from './api'
import Spares from './Spares'
import Inspect from './Inspect'
import '../shared/wwtp.css'
import './equipment.css'

// 设备运维：统计 / 健康度最低关键设备 / 台账 / 详情（曲线、维保、预测性维护、一键工单）
export const ST = { plant: '厂内', pump: '泵站', rural: '农污' }
const STATUS = { running: '运行', stopped: '备用/停机', fault: '故障', maintain: '检修' }
const STATUS_COLOR = { running: '#2ee6a6', stopped: '#6f8fae', fault: '#ff4d4f', maintain: '#ffc53d' }
const LV = { normal: '良好', attention: '关注', warning: '预警', danger: '危险' }
export const hColor = h => h < 75 ? '#ff4d4f' : h < 85 ? '#ffc53d' : '#2ee6a6'
const tfmt = s => s ? new Date(s).toLocaleString('zh-CN', { hour12: false, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }) : '--'

function HBar({ v }) {
  return <span className="hbar"><i><b style={{ width: `${v}%`, background: hColor(v), boxShadow: `0 0 6px ${hColor(v)}` }} /></i>
    <span className="num" style={{ color: hColor(v) }}>{fmt(v, 1)}</span></span>
}

// 设备运维页签：设备台账/PHM（原页面）| 备品备件 | 巡检管理（T10 收尾新增）
const TABS = [['ledger', '设备台账 · 预测性维护'], ['spares', '备品备件'], ['inspect', '巡检管理']]
export default function Equipment() {
  const go = useNavigate()
  const [tab, setTabState] = useState(() => TABS.some(t => t[0] === localStorage.getItem('sw_eq_tab')) ? localStorage.getItem('sw_eq_tab') : 'ledger')
  const setTab = t => { localStorage.setItem('sw_eq_tab', t); setTabState(t) }
  return <div className="eq-wrap">
    <div className="eq-tabs">
      <div className="ww-seg">{TABS.map(([k, t]) => <button key={k} className={tab === k ? 'on' : ''} onClick={() => setTab(k)}>{t}</button>)}</div>
      <span className="muted">{{ ledger: '设备资产台账、健康度、振动趋势外推剩余寿命，一键生成维修工单（需人工确认）', spares: '备件库存、安全库存预警、出入库流水；设备 BOM 见设备详情', inspect: '巡检计划（路线/周期）、巡检执行记录，异常一键转维修工单' }[tab]}</span>
      <button className="btn ghost" style={{ marginLeft: 'auto' }} onClick={() => go(`/biz/equip/${tab}`)}>台账与办理：在业务系统办理 ›</button>
    </div>
    <div className="eq-body">{tab === 'ledger' ? <Ledger /> : tab === 'spares' ? <Spares /> : <Inspect />}</div>
  </div>
}

function Ledger() {
  const { ver } = useApp()
  const [stats, setStats] = useState(null)
  const [crit, setCrit] = useState({})
  const [plants, setPlants] = useState({})
  const [f, setF] = useState({ station_type: '', category: '', status: '', critical: false, keyword: '', sort: '' })
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [list, setList] = useState({ list: null, total: 0 })
  const [sel, setSel] = useState(null)
  const [tab, setTab] = useState('health')
  const [rank, setRank] = useState(null)
  const size = 17

  useEffect(() => {
    api.deviceStats().then(setStats).catch(() => {})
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
    if (!agg) return null
    const types = ['plant', 'pump', 'rural'].filter(t => agg.type[t])
    return {
      legend: { top: 0, left: 'center', itemGap: 8, itemWidth: 12, itemHeight: 8, textStyle: { color: '#9cc9f0' } }, grid: { left: 46, right: 40, top: 40, bottom: 24 },
      xAxis: { type: 'category', data: types.map(t => ST[t]) },
      yAxis: [{ type: 'value' }, { type: 'value', min: 60, max: 100, splitLine: { show: false } }],
      series: [...Object.keys(STATUS).map(s => ({
        name: STATUS[s], type: 'bar', stack: 'a', barWidth: 34, itemStyle: { color: STATUS_COLOR[s] },
        data: types.map(t => agg.type[t].status[s] || 0),
      })), {
        name: '平均健康度', type: 'line', yAxisIndex: 1, symbolSize: 8, itemStyle: { color: '#3ff2ff' },
        label: { show: true, color: '#fff', backgroundColor: 'rgba(2,24,60,.85)', padding: [2, 4], position: 'top', formatter: p => '健康度 ' + p.value.toFixed(1) },
        data: types.map(t => +(agg.type[t].hsum / agg.type[t].n).toFixed(1)),
      }],
    }
  }, [agg])

  const catOpt = useMemo(() => {
    if (!stats) return null
    const top = stats.byCategory.slice(0, 10).reverse()
    return {
      grid: { left: 80, right: 50, top: 6, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: { type: 'value' }, yAxis: { type: 'category', data: top.map(c => c.category) },
      series: [{
        type: 'bar', barWidth: 12, data: top.map(c => c.n), label: { show: true, position: 'right', color: '#cfe8ff' },
        itemStyle: { color: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: 'rgba(47,180,255,.2)' }, { offset: 1, color: '#3ff2ff' }] } },
      }],
    }
  }, [stats])

  const onCatClick = useMemo(() => p => p?.name && setFilter('category', p.name), [])

  const cols = [
    { k: 'code', t: '设备编码', r: r => <span className="num" style={{ color: '#8fd0ff' }}>{r.code}</span> },
    { k: 'name', t: '设备名称', r: r => <span title={r.name} style={{ display: 'inline-block', maxWidth: 250, overflow: 'hidden', textOverflow: 'ellipsis', verticalAlign: 'middle' }}>{r.name}</span> },
    { k: 'stationType', t: '归属', r: r => <Tag c={r.stationType === 'plant' ? 'blue' : r.stationType === 'pump' ? 'orange' : 'green'}>{ST[r.stationType]}</Tag> },
    { k: 'plantId', t: '所属厂站', r: r => plants[r.plantId] || r.plantId },
    { k: 'category', t: '类别' },
    { k: 'powerKw', t: '功率kW', r: r => <span className="num">{fmt(r.powerKw, 1)}</span> },
    { k: 'installYear', t: '投运', r: r => <span className="num">{r.installYear}</span> },
    { k: 'critical', t: '关键', r: r => r.critical ? <Tag c="red">关键</Tag> : <span className="muted">-</span> },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    { k: 'health', t: '健康度', r: r => <HBar v={r.health} /> },
  ]

  return <div className="eq">
    <div className="eq-stats">
      <Stat k="设备总数" v={fmt(agg?.total, 0)} unit="台" />
      <Stat k="厂内设备" v={fmt(agg?.type.plant?.n || 0, 0)} unit="台" />
      <Stat k="泵站设备" v={fmt(agg?.type.pump?.n || 0, 0)} unit="台" />
      <Stat k="农污设备" v={fmt(agg?.type.rural?.n || 0, 0)} unit="台" />
      <Stat k="运行率" v={agg ? fmt(100 * (agg.status.running || 0) / agg.total, 1) : null} unit="%" color="#2ee6a6" />
      <Stat k="故障设备" v={fmt(agg?.status.fault || 0, 0)} unit="台" color="#ff4d4f" />
      <Stat k="检修中" v={fmt(agg?.status.maintain || 0, 0)} unit="台" color="#ffc53d" />
      <Stat k="关键设备 / 故障" v={crit.total != null ? `${fmt(crit.total, 0)}` : null} unit={crit.fault != null ? `/ ${crit.fault} 台` : '台'} />
      <Stat k="平均健康度" v={fmt(agg?.health, 1)} unit="分" color={agg ? hColor(agg.health) : null} />
    </div>

    <Panel className="c-left1" title="归属类型 · 状态与健康度"><Chart option={typeOpt} /></Panel>
    <Panel className="c-left2" title="设备类别 Top10" ext="点击柱条筛选台账"><Chart option={catOpt} onClick={onCatClick} /></Panel>

    <Panel className="c-mid" title="设备台账" ext={<span>点击行查看详情 · 预测性维护</span>}
      bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
      <div className="toolbar">
        <select className="ipt" value={f.station_type} onChange={e => setFilter('station_type', e.target.value)}>
          <option value="">全部归属</option>{Object.entries(ST).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
        </select>
        <select className="ipt" value={f.category} onChange={e => setFilter('category', e.target.value)}>
          <option value="">全部类别</option>{stats?.byCategory.map(c => <option key={c.category} value={c.category}>{c.category}（{c.n}）</option>)}
        </select>
        <select className="ipt" value={f.status} onChange={e => setFilter('status', e.target.value)}>
          <option value="">全部状态</option>{Object.entries(STATUS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
        </select>
        <label className="eq-chk"><input type="checkbox" checked={f.critical} onChange={e => setFilter('critical', e.target.checked)} />仅关键设备</label>
        <label className="eq-chk"><input type="checkbox" checked={f.sort === 'health'} onChange={e => setFilter('sort', e.target.checked ? 'health' : '')} />按健康度升序</label>
        <input className="ipt" style={{ width: 180, marginLeft: 'auto' }} placeholder="设备编码，如 P01-U04" value={kw}
          onChange={e => setKw(e.target.value)} onKeyDown={e => e.key === 'Enter' && setFilter('keyword', kw.trim())} />
        <button className="btn" onClick={() => setFilter('keyword', kw.trim())}>查询</button>
        <button className="btn ghost" onClick={() => { setKw(''); setPage(1); setF({ station_type: '', category: '', status: '', critical: false, keyword: '', sort: '' }) }}>重置</button>
      </div>
      <div style={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
        <DataTable columns={cols} rows={list.list} onRow={r => setSel(r)} selected={sel?.id} />
      </div>
      <Pager page={page} size={size} total={list.total} onChange={setPage} />
    </Panel>

    <Panel className="c-right" title={tab === 'health' ? '健康度最低 · 关键设备 Top20' : '振动趋势预警 · PHM Top20'} ext={<span className="seg-eq">
      <button className={tab === 'health' ? 'on' : ''} onClick={() => setTab('health')}>健康度</button>
      <button className={tab === 'phm' ? 'on' : ''} onClick={() => setTab('phm')}>剩余寿命</button></span>}>
      {tab === 'health' ? (!stats ? <div className="loading">加载中…</div> : !stats.lowestHealth?.length ? <div className="empty">暂无关键设备</div> :
        <div className="worst">{stats.lowestHealth.map((d, i) => <div key={d.id} className="it" onClick={() => setSel(d)}>
          <div className="rk">{i + 1}</div>
          <div style={{ minWidth: 0 }}>
            <div className="nm" title={d.name}>{d.name}</div>
            <div className="sub"><span className="num">{d.code}</span> · {plants[d.plantId] || ''} · {ST[d.stationType]} · {STATUS[d.status] || d.status}</div>
          </div>
          <div className="hv" style={{ color: hColor(d.health) }}>{fmt(d.health, 1)}</div>
        </div>)}</div>)
      : (!rank ? <div className="loading">振动趋势外推计算中…</div> : !rank.list.length ? <div className="empty">无振动在线监测设备</div> : <>
        <div className="muted" style={{ fontSize: 12, marginBottom: 6 }}>在线振动监测 <b className="num" style={{ color: '#fff' }}>{rank.monitored}</b> 台，按外推至停机阈值 7.1 mm/s 的天数排序</div>
        <div className="worst">{rank.list.map((r, i) => <div key={r.deviceId} className="it" onClick={() => setSel(r.device)}>
          <div className="rk">{i + 1}</div>
          <div style={{ minWidth: 0 }}>
            <div className="nm" title={r.name}>{r.name}</div>
            <div className="sub"><span className="num">{r.code}</span> · {plants[r.device.plantId] || ''} · 振动 <span className="num">{r.current}</span> mm/s ↑<span className="num">{fmt(r.slopePerDay, 2)}</span>/天</div>
          </div>
          <div className="hv" style={{ color: r.daysToTrip >= 0 && r.daysToTrip < 7 ? '#ff4d4f' : r.daysToTrip >= 0 && r.daysToTrip < 30 ? '#ff8a3d' : '#ffc53d' }}>
            {r.daysToTrip < 0 || r.rulDays >= 365 ? '>365' : fmt(r.rulDays, 1)}<small style={{ fontSize: 12, color: '#6f9cc8' }}>天</small></div>
        </div>)}</div></>)}
    </Panel>

    {sel && <DeviceDrawer dev={sel} plantName={plants[sel.plantId]} onClose={() => setSel(null)} />}
  </div>
}

// ---------------- 详情抽屉 ----------------
const SERIES = [
  { code: 'current', name: '电流', unit: 'A', color: '#2fb4ff' },
  { code: 'bearing_temp', name: '轴承温度', unit: '℃', color: '#ff8a3d' },
  { code: 'freq', name: '运行频率', unit: 'Hz', color: '#2ee6a6' },
]

export function DeviceDrawer({ dev, plantName, onClose }) {
  const go = useNavigate()
  const [tele, setTele] = useState(null)
  const [maint, setMaint] = useState(null)
  const [phm, setPhm] = useState(null)
  const [wo, setWo] = useState(null)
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
      grid: { left: 40, right: 14, top: 30, bottom: 24 },
      legend: { top: 0, right: 6, textStyle: { color: '#9cc9f0', fontSize: 11 } },
      tooltip: { trigger: 'axis', valueFormatter: x => x == null ? '--' : (+x).toFixed(2) + ' mm/s' },
      xAxis: { type: 'value', min: -7, max: Math.max(xmax, 1), axisLabel: { color: '#7fb0dd', formatter: x => x === 0 ? '现在' : (x > 0 ? '+' : '') + x + 'd' } },
      yAxis: { type: 'value', min: 0, max: v => Math.max(8, Math.ceil(v.max + .5)) },
      series: [
        { name: '实测振动', type: 'line', showSymbol: false, data: real, lineStyle: { width: 1.2, color: '#3ff2ff' }, itemStyle: { color: '#3ff2ff' },
          markLine: { symbol: 'none', silent: true, data: [
            { yAxis: 4.5, lineStyle: { color: '#ffc53d', type: 'dashed' }, label: { formatter: '报警 4.5', color: '#ffc53d', position: 'insideStartTop' } },
            { yAxis: 7.1, lineStyle: { color: '#ff4d4f', type: 'dashed' }, label: { formatter: '停机 7.1', color: '#ff4d4f', position: 'insideStartTop' } }] } },
        { name: '趋势拟合', type: 'line', showSymbol: false, data: fit, lineStyle: { width: 2, color: '#b37feb' }, itemStyle: { color: '#b37feb' } },
        { name: '外推预测', type: 'line', showSymbol: true, symbolSize: 4, data: proj, lineStyle: { width: 2, type: 'dashed', color: '#ff8a3d' }, itemStyle: { color: '#ff8a3d' },
          areaStyle: { color: 'rgba(255,138,61,.08)' } },
      ],
    }
  }, [tele, phm])

  const lineOpt = s => {
    const v = tele?.series?.[s.code]
    if (!v?.length) return null
    return {
      grid: { left: 40, right: 12, top: 26, bottom: 24 }, legend: { show: false },
      title: { text: `${s.name}（${s.unit}）`, textStyle: { color: '#8fd0ff', fontSize: 12, fontWeight: 400 }, left: 4, top: 0 },
      xAxis: { type: 'category', data: v.map(p => p[0]), axisLabel: { color: '#7fb0dd', interval: 47, formatter: x => x.slice(0, 5) } },
      yAxis: { type: 'value', scale: true },
      series: [{ name: s.name, type: 'line', showSymbol: false, data: v.map(p => p[1]), lineStyle: { width: 1.2, color: s.color }, itemStyle: { color: s.color },
        areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: s.color + '55' }, { offset: 1, color: s.color + '00' }] } } }],
    }
  }
  const opts = useMemo(() => SERIES.map(lineOpt), [tele])
  const hasTele = tele && Object.keys(tele.series || {}).length > 0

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
  const submitWo = () => api.workorderCreate(wo).then(w => { setWo(null); setToast({ ok: true, msg: `已生成维修工单 ${w.code}（草稿，待人工确认）` }) })
    .catch(e => setToast({ ok: false, msg: '生成失败：' + e.message }))
  useEffect(() => { if (toast) { const t = setTimeout(() => setToast(null), 6000); return () => clearTimeout(t) } }, [toast])

  return <Drawer title={<>设备详情 · <span className="num" style={{ color: '#3ff2ff' }}>{d.code}</span> {d.name}</>} onClose={onClose} width={1180}>
    {toast && <div className={'eq-toast' + (toast.ok ? '' : ' err')}>{toast.msg}{toast.ok && <button className="btn ghost" onClick={() => go('/biz/work/home')}>去业务系统确认</button>}</div>}
    <div className="eqd">
      <div className="col">
        <div className="sec"><h4>基本信息</h4>
          <div className="kv">
            <div><span>所属</span><b>{plantName || d.plantId}</b></div>
            <div><span>归属</span><b>{ST[d.stationType]}{d.stationId ? ` #${d.stationId}` : ''}</b></div>
            <div><span>类别</span><b>{d.category}</b></div>
            <div><span>型号</span><b className="num">{d.model}</b></div>
            <div><span>厂家</span><b>{d.maker}</b></div>
            <div><span>功率</span><b className="num">{fmt(d.powerKw, 1)} kW</b></div>
            <div><span>投运</span><b className="num">{d.installYear} 年</b></div>
            <div><span>累计运行</span><b className="num">{fmt(d.runHours, 0)} h</b></div>
            <div><span>状态</span><b>{statusTag(d.status)} {d.critical && <Tag c="red">关键设备</Tag>}</b></div>
            <div><span>健康度</span><b><HBar v={d.health} /></b></div>
          </div>
        </div>
        <div className="sec phm"><h4>预测性维护（PHM）</h4>
          {!phm ? <div className="loading">模型计算中…</div> : phm.error ? <div className="empty">{phm.error}</div> : <>
            <div className="hd">
              <div className={'rul lv-' + phm.level}>{phm.hasData ? (phm.daysToTrip === 0 ? '0' : phm.daysToTrip < 0 || phm.rulDays >= 365 ? '>365' : fmt(phm.rulDays, 0)) : '--'}<small>天</small></div>
              <div><div className="muted" style={{ fontSize: 12 }}>剩余寿命（至停机阈值）</div>
                <span className={'lv lv-' + phm.level}>{LV[phm.level]}</span></div>
              <button className="btn" style={{ marginLeft: 'auto' }} onClick={openWo}>一键生成维修工单</button>
            </div>
            <div className="concl">{phm.conclusion}</div>
            {phm.hasData && <div className="mt">
              <div><span>当前振动 mm/s</span><b style={{ color: phm.current >= 4.5 ? '#ff8a3d' : '#2ee6a6' }}>{phm.current}</b></div>
              <div><span>趋势 mm/s/天</span><b style={{ color: phm.slopePerDay > 0.05 ? '#ffc53d' : '#cfe8ff' }}>{phm.slopePerDay > 0 ? '+' : ''}{phm.slopePerDay}</b></div>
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
          <div className="sec">{!tele ? <div className="loading">加载中…</div> : vibOpt ? <Chart option={vibOpt} /> :
            <div className="empty">该设备未接入振动在线监测</div>}</div>
          {SERIES.map((s, i) => <div className="sec" key={s.code}>{!tele ? <div className="loading">加载中…</div> : opts[i] ? <Chart option={opts[i]} /> :
            <div className="empty">{s.name}：无在线数据</div>}</div>)}
        </div>
        <div className="sec maint"><h4><span className="seg-eq">
          <button className={mtab === 'maint' ? 'on' : ''} onClick={() => setMtab('maint')}>维保记录{maint ? `（${maint.length}）` : ''}</button>
          <button className={mtab === 'bom' ? 'on' : ''} onClick={() => setMtab('bom')}>设备 BOM{bom?.items ? `（${bom.items.length}）` : ''}{bom?.dueCount ? ` · ${bom.dueCount} 项临近更换` : ''}</button></span>
          {mtab === 'maint' && maint && <span className="muted" style={{ fontWeight: 400, fontSize: 12 }}>累计费用 ¥{fmt(maint.reduce((s, m) => s + m.cost, 0), 0)}</span>}
          {mtab === 'bom' && <span className="muted" style={{ fontWeight: 400, fontSize: 12 }}>{d.category} 标准部件 · 剩余寿命按运行小时推算</span>}
          {mtab === 'maint' && !hasTele && tele && <span className="muted" style={{ fontWeight: 400, fontSize: 12, marginLeft: 'auto' }}>近 7 天无运行曲线</span>}</h4>
          {mtab === 'maint' ? <DataTable rows={maint} columns={[
            { k: 'doneAt', t: '日期', r: r => <span className="num">{tfmt(r.doneAt)}</span>, w: 150 },
            { k: 'kind', t: '类型', r: r => <Tag c={{ 维修: 'orange', 大修: 'red', 保养: 'blue', 巡检: 'green' }[r.kind] || 'gray'}>{r.kind}</Tag>, w: 60 },
            { k: 'content', t: '内容' },
            { k: 'operator', t: '执行人', w: 70 },
            { k: 'cost', t: '费用(元)', r: r => <span className="num">{fmt(r.cost, 0)}</span>, w: 80 },
          ]} /> : !bom ? <div className="loading">加载中…</div> : !bom.items.length ? <div className="empty">该类设备暂无标准 BOM</div> :
            <DataTable rows={bom.items.map(x => ({ ...x, id: x.item.id }))} columns={[
              { k: 'name', t: '部件', r: x => <span>{x.item.partName} <span className="muted">{x.item.spec}</span></span> },
              { k: 'cat', t: '分类', w: 70, r: x => <span className="muted">{x.item.partCat}</span> },
              { k: 'qty', t: '用量', w: 60, r: x => <span className="num">{x.item.qty} {x.item.unit}</span> },
              { k: 'life', t: '更换周期', w: 80, r: x => x.item.lifeHours ? <span className="num">{fmt(x.item.lifeHours, 0)} h</span> : <span className="muted">视状态</span> },
              { k: 'remain', t: '剩余寿命', w: 130, r: x => x.remainPct == null ? <span className="muted">—</span> :
                <span className="hbar"><i><b style={{ width: `${x.remainPct}%`, background: x.due ? '#ff4d4f' : x.remainPct < 35 ? '#ffc53d' : '#2ee6a6' }} /></i><span className="num" style={{ color: x.due ? '#ff4d4f' : undefined }}>{fmt(x.remainHours, 0)}h</span></span> },
              { k: 'spare', t: '本厂备件库存', w: 120, r: x => x.spare ? <span className="num" style={{ color: x.spare.stock === 0 ? '#ff4d4f' : x.spare.stock < x.spare.safeStock ? '#ffc53d' : '#2ee6a6' }}>
                {fmt(x.spare.stock, 0)} {x.spare.unit}<span className="muted"> · {x.spare.location}</span></span> : <span className="muted">未建档</span> },
            ]} />}
        </div>
      </div>
    </div>
    {wo && <div className="eq-modal-mask"><div className="eq-modal">
      <div className="panel-h">生成维修工单 <Tag c="blue">AI 生成</Tag></div>
      <div className="bd">
        <div className="warn">⚠ 该工单由 AI 根据预测性维护结论自动生成，将以「草稿」状态提交，需在业务系统「我的工作」人工确认后才会派发执行。</div>
        <div className="row"><span>标题</span><input className="ipt" value={wo.title} onChange={e => setWo({ ...wo, title: e.target.value })} /></div>
        <div className="row"><span>类型</span><select className="ipt" value={wo.type} onChange={e => setWo({ ...wo, type: e.target.value })}>{['维修', '保养', '巡检'].map(x => <option key={x}>{x}</option>)}</select></div>
        <div className="row"><span>优先级</span><select className="ipt" value={wo.priority} onChange={e => setWo({ ...wo, priority: +e.target.value })}>
          <option value={1}>1 紧急</option><option value={2}>2 重要</option><option value={3}>3 一般</option></select></div>
        <div className="row"><span>内容</span><textarea className="ipt" rows={8} value={wo.content} onChange={e => setWo({ ...wo, content: e.target.value })} /></div>
      </div>
      <div className="ops"><button className="btn ghost" onClick={() => setWo(null)}>取消</button><button className="btn" onClick={submitWo}>确认提交草稿</button></div>
    </div></div>}
  </Drawer>
}
