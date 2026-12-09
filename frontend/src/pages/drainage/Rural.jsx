// 农村污水：1200 座站点 canvas 点位分布 + 状态/工艺/镇街统计 + 站点列表
// T22-3：抽检登记、故障登记/响应/修复在业务系统「运行填报 › 农污抽检 / 故障登记」办理，此处只读展示
import React, { useEffect, useMemo, useRef, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, DataTable, Pager, Tag, Drawer, fmt, statusTag } from '../../components/ui'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { useMap, MapBox, fitTo, RURAL_STATUS, STATUS_COLOR, pieOpt, barOpt, hgrad, Kpi, Field, dateLabel } from './common'
import './drainage.css'

const SIZE = 8
const rTag = s => <Tag c={{ running: 'green', offline: 'yellow', fault: 'red' }[s] || 'gray'}>{RURAL_STATUS[s] || s}</Tag>

export default function Rural() {
  const [mref, map] = useMap({ zoom: 10 })
  const stats = useApi(() => dapi.ruralStats(), [])
  const geo = useApi(() => dapi.ruralGeo(), [])
  const [f, setF] = useState({ town: '', status: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const [only, setOnly] = useState('')
  const list = useApi(() => api.rural({ ...f, page, size: SIZE }), [f.town, f.status, page])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const ring = useRef()
  const [rtab, setRtab] = useState('town')
  const vendors = useApi(() => dapi.ruralVendors(), [])
  const [det, setDet] = useState(null)
  useEffect(() => { if (sel) setDet(sel.id) }, [sel?.id])

  useEffect(() => {
    if (!map || !geo.data) return
    const r = L.canvas({ padding: 0.2, tolerance: 4 })
    const g = L.layerGroup().addTo(map)
    // 先画正常站点，再画异常站点，保证异常在上层
    const rows = [...geo.data].filter(x => !only || x[3] === only).sort((a, b) => (a[3] === 'running') - (b[3] === 'running')).reverse()
    rows.forEach(([id, lng, lat, st, comp]) => L.circleMarker([lat, lng], {
      renderer: r, radius: st === 'running' ? 3.5 : 5.5, weight: comp ? 1 : 2, color: comp ? STATUS_COLOR[st] : '#ff8a3d',
      fillColor: STATUS_COLOR[st], fillOpacity: st === 'running' ? 0.65 : 0.95,
    }).on('click', () => dapi.ruralOne(id).then(setSel).catch(() => {})).addTo(g))
    if (!fitted.current) { fitted.current = true; fitTo(map, geo.data.map(x => [x[2], x[1]]), 0.02) }
    return () => g.remove()
  }, [map, geo.data, only])

  const fitted = useRef(false)

  useEffect(() => {
    if (!map) return
    ring.current?.remove(); ring.current = null
    if (!sel) return
    ring.current = L.circleMarker([sel.lat, sel.lng], { radius: 14, color: '#fff', weight: 2, fill: false, dashArray: '4 4' }).addTo(map)
    map.setView([sel.lat, sel.lng], Math.max(map.getZoom(), 13))
    ring.current.bindPopup(`<b style="color:#3ff2ff">${sel.name}</b><br/>${sel.town ? sel.town + ' · ' + sel.process + '<br/>' : ''}${sel.capacity ? `规模 ${sel.capacity} m³/d · 服务 ${sel.households} 户<br/>负荷率 ${fmt(sel.loadRate, 1)}% · ` : ''}${RURAL_STATUS[sel.status]} · ${sel.compliant ? '出水达标' : '<span style="color:#ff8a3d">出水超标</span>'}`, { closeButton: false }).openPopup()
  }, [sel, map])

  const s = stats.data
  const n = k => s?.status?.find(x => x.k === k)?.n || 0
  const stO = useMemo(() => s && pieOpt(['running', 'offline', 'fault'].map(k => ({ name: RURAL_STATUS[k], value: n(k), itemStyle: { color: STATUS_COLOR[k] } })), { center: ['30%', '52%'] }), [s])
  const prO = useMemo(() => s && barOpt(s.process.map(x => x.k), [{ name: '站点数', data: s.process.map(x => x.n), itemStyle: { color: hgrad('rgba(47,180,255,.2)', '#3ff2ff') }, barMaxWidth: 9, label: { show: true, position: 'right', color: '#cfe8ff', fontSize: 11 } }],
    { horizontal: true, grid: { left: 92, right: 34, top: 4, bottom: 4 } }), [s])
  if (prO) prO.xAxis = { ...prO.xAxis, show: false }

  const tcols = [
    { k: 'k', t: '镇街' }, { k: 'n', t: '站点', r: r => <span className="num">{r.n}</span> },
    { k: 'running', t: '运行', r: r => <span className="num" style={{ color: '#2ee6a6' }}>{r.running}</span> },
    { k: 'fault', t: '故障', r: r => <span className="num" style={{ color: r.fault ? '#ff4d4f' : '#678' }}>{r.fault}</span> },
    { k: 'offline', t: '离线', r: r => <span className="num" style={{ color: r.offline ? '#ffc53d' : '#678' }}>{r.offline}</span> },
    { k: 'compliant', t: '达标率', r: r => <span className="num">{fmt(r.compliant / r.n * 100, 1)}%</span> },
    { k: 'load', t: '平均负荷', r: r => <span className="num">{fmt(r.load, 1)}%</span> },
  ]
  const vcols = [
    { k: 'vendor', t: '运维单位' }, { k: 'stations', t: '站点', r: r => <span className="num">{r.stations}</span> },
    { k: 'online', t: '在线率', r: r => <span className="num">{fmt(r.online, 1)}%</span> },
    { k: 'passRate', t: '抽检达标', r: r => <span className="num">{fmt(r.passRate, 1)}%</span> },
    { k: 'respH', t: '平均响应', r: r => <span className="num" style={{ color: r.respH > 4 ? '#ff8a3d' : '#cfe8ff' }}>{fmt(r.respH, 1)}h</span> },
    { k: 'fixH', t: '平均修复', r: r => <span className="num" style={{ color: r.fixH > 24 ? '#ff8a3d' : '#cfe8ff' }}>{fmt(r.fixH, 1)}h</span> },
    { k: 'open', t: '未修复', r: r => <span className="num" style={{ color: r.open ? '#ff4d4f' : '#678' }}>{r.open}</span> },
    { k: 'score', t: '得分', r: r => <><b className="num" style={{ color: r.score >= 85 ? '#2ee6a6' : r.score >= 70 ? '#ffc53d' : '#ff4d4f' }}>{fmt(r.score, 1)}</b> <Tag c={r.score >= 85 ? 'green' : r.score >= 70 ? 'yellow' : 'red'}>{r.grade}</Tag></> },
  ]
  const cols = [
    { k: 'code', t: '编号', w: 90 }, { k: 'name', t: '站点名称' }, { k: 'town', t: '镇街' }, { k: 'process', t: '工艺' },
    { k: 'capacity', t: '规模', r: r => r.capacity + ' m³/d' },
    { k: 'loadRate', t: '负荷率', r: r => <span className="num" style={{ color: r.loadRate > 100 ? '#ff8a3d' : r.loadRate < 40 ? '#ffc53d' : '#cfe8ff' }}>{fmt(r.loadRate, 1)}%</span> },
    { k: 'status', t: '状态', r: r => <>{rTag(r.status)}{!r.compliant && <Tag c="orange">超标</Tag>}</> },
  ]

  return <div className="dr-grid" style={{ gridTemplateColumns: '1fr 760px' }}>
    <Panel title="农污设施分布" ext={<span>{fmt(geo.data?.length, 0)} 座站点 · canvas 点位渲染</span>} bodyStyle={{ padding: 0 }}>
      <MapBox mref={mref}>
        <div className="dr-ovl tl"><div className="row"><span className="muted">显示</span>
          <select className="dr-sel" value={only} onChange={e => setOnly(e.target.value)}><option value="">全部站点</option>{Object.entries(RURAL_STATUS).map(([k, v]) => <option key={k} value={k}>仅{v}</option>)}</select></div></div>
        <div className="dr-ovl bl"><div className="row">{Object.entries(RURAL_STATUS).map(([k, v]) => <span key={k} className="dr-lg"><i className="dot" style={{ background: STATUS_COLOR[k] }} />{v}</span>)}
          <span className="dr-lg"><i className="dot" style={{ border: '2px solid #ff8a3d', background: 'transparent' }} />出水超标</span></div></div>
      </MapBox>
    </Panel>
    <div className="dr-col">
      <div className="dr-kpis" style={{ gridTemplateColumns: 'repeat(4,1fr)', flex: 'none' }}>
        <Kpi k="站点总数" v={fmt(s?.total, 0)} unit="座" sub={`总规模 ${fmt(s?.capacity, 0)} m³/d`} />
        <Kpi k="运行 / 故障 / 离线" v={<>{n('running')}<small>/</small><span style={{ color: '#ff4d4f' }}>{n('fault')}</span><small>/</small><span style={{ color: '#ffc53d' }}>{n('offline')}</span></>} sub={`运行率 ${s ? fmt(n('running') / s.total * 100, 1) : '--'}%`} />
        <Kpi k="出水达标率" v={s ? fmt(s.compliant / s.total * 100, 1) : '--'} unit="%" c="#2ee6a6" sub={`超标 ${s ? s.total - s.compliant : '--'} 座`} />
        <Kpi k="平均负荷率" v={fmt(s?.avgLoad, 1)} unit="%" sub={`服务农户 ${fmt(s?.households, 0)} 户`} />
      </div>
      <div className="dr-grid" style={{ gridTemplateColumns: '1fr 1fr', height: 200, flex: 'none' }}>
        <Panel title="运行状态"><Chart option={stO} /></Panel>
        <Panel title="处理工艺"><Chart option={prO} /></Panel>
      </div>
      <Panel title={rtab === 'town' ? '镇街分布' : '运维单位考核'} ext={<div className="dr-tabs">{[['town', '镇街分布'], ['vendor', '运维考核']].map(([k, n]) => <button key={k} className={rtab === k ? 'on' : ''} onClick={() => setRtab(k)}>{n}</button>)}</div>} style={{ flex: 1 }}>
        {rtab === 'town' ? <DataTable columns={tcols} rows={s?.town} rowKey="k" selected={f.town} onRow={r => set('town', f.town === r.k ? '' : r.k)} />
          : <>{vendors.error && <div className="empty">{vendors.error}</div>}<DataTable columns={vcols} rows={vendors.data} rowKey="vendor" />
            <div className="dr-tip" style={{ marginTop: 4 }}>综合得分 = 在线率×0.3 + 抽检达标率×0.3 + 响应时效 20 分（≤2h 满分）+ 修复时效 20 分（≤12h 满分）</div></>}
      </Panel>
      <Panel title={`站点列表${f.town ? ' · ' + f.town : ''}`} ext={<span><a href="/biz/report/rural" style={{ color: '#3ff2ff', marginRight: 8 }}>农污抽检登记 ›</a><a href="/biz/report/fault" style={{ color: '#3ff2ff', marginRight: 8 }}>故障登记 ›</a></span>} style={{ flex: 'none', height: 352 }}>
        <div className="toolbar">
          <select className="dr-sel" value={f.status} onChange={e => set('status', e.target.value)}><option value="">全部状态</option>{Object.entries(RURAL_STATUS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
          {f.town && <button className="btn ghost" style={{ padding: '2px 10px' }} onClick={() => set('town', '')}>清除镇街：{f.town} ✕</button>}
        </div>
        <DataTable columns={cols} rows={list.data?.list} onRow={setSel} selected={sel?.id} />
        {list.data && <Pager page={page} size={SIZE} total={list.data.total} onChange={setPage} />}
      </Panel>
    </div>
    {det && <RuralDrawer id={det} onClose={() => setDet(null)} />}
  </div>
}

function RuralDrawer({ id, onClose }) {
  const d = useApi(() => dapi.ruralDetail(id), [id])
  const st = d.data?.station
  return <Drawer title={st ? st.name : '站点详情'} onClose={onClose} width={620}>
    {d.loading && <div className="loading">加载中…</div>}
    {d.error && <div className="empty">{d.error}</div>}
    {st && <>
      <div className="flex" style={{ marginBottom: 8 }}>{rTag(st.status)}{st.compliant ? <Tag c="green">出水达标</Tag> : <Tag c="orange">出水超标</Tag>}<span className="muted">{st.code} · 运维单位 {d.data.vendor}</span></div>
      <div className="dr-fields">
        <Field label="镇街">{st.town}</Field><Field label="工艺">{st.process}</Field>
        <Field label="设计规模">{st.capacity} m³/d</Field><Field label="服务农户">{st.households} 户</Field>
        <Field label="负荷率">{fmt(st.loadRate, 1)}%</Field><Field label="坐标">{st.lng.toFixed(4)}, {st.lat.toFixed(4)}</Field>
      </div>
      <div className="panel-h" style={{ margin: '12px -14px 6px', background: 'linear-gradient(90deg,rgba(0,120,255,.25),transparent)' }}>站点设备运行（{d.data.devices.length} 台）</div>
      <table className="tb"><thead><tr><th>设备</th><th>类别</th><th>功率</th><th>累计运行</th><th>健康度</th><th>状态</th></tr></thead>
        <tbody>{d.data.devices.map(x => <tr key={x.id}><td>{x.name}</td><td>{x.category}</td><td>{x.powerKw ?? x.powerKW} kW</td><td className="num">{fmt(x.runHours, 0)} h</td>
          <td className="num" style={{ color: x.health < 75 ? '#ff4d4f' : x.health < 85 ? '#ffc53d' : '#2ee6a6' }}>{fmt(x.health, 1)}</td><td>{statusTag(x.status)}</td></tr>)}</tbody></table>
      <div className="panel-h" style={{ margin: '12px -14px 6px', background: 'linear-gradient(90deg,rgba(0,120,255,.25),transparent)' }}>出水抽检（限值 COD 60 / 氨氮 8 / 总磷 1.5 mg/L）</div>
      {!d.data.samples.length ? <div className="empty" style={{ padding: 12 }}>近 6 个月无抽检记录</div> :
        <table className="tb"><thead><tr><th>日期</th><th>COD</th><th>氨氮</th><th>总磷</th><th>结论</th><th>检测单位</th></tr></thead>
          <tbody>{d.data.samples.map(x => <tr key={x.id}><td>{dateLabel(x.sampledAt)}</td><td className="num" style={{ color: x.cod > 60 ? '#ff4d4f' : undefined }}>{x.cod}</td>
            <td className="num" style={{ color: x.nh3 > 8 ? '#ff4d4f' : undefined }}>{x.nh3}</td><td className="num" style={{ color: x.tp > 1.5 ? '#ff4d4f' : undefined }}>{x.tp}</td>
            <td>{x.pass ? <Tag c="green">合格</Tag> : <Tag c="red">不合格</Tag>}</td><td className="muted">{x.agency}</td></tr>)}</tbody></table>}
      <div className="panel-h" style={{ margin: '12px -14px 6px', background: 'linear-gradient(90deg,rgba(0,120,255,.25),transparent)' }}>故障与响应记录（近 90 天）</div>
      {!d.data.faults.length ? <div className="empty" style={{ padding: 12 }}>无故障记录</div> :
        <table className="tb"><thead><tr><th>报修时间</th><th>故障</th><th>响应</th><th>修复</th><th>状态</th></tr></thead>
          <tbody>{d.data.faults.map(x => { const h = (a, b) => b ? ((new Date(b) - new Date(a)) / 36e5).toFixed(1) + 'h' : '--'; return <tr key={x.id}><td>{dateLabel(x.reportedAt)}</td><td>{x.kind}</td>
            <td className="num">{h(x.reportedAt, x.respondedAt)}</td><td className="num">{h(x.reportedAt, x.fixedAt)}</td><td>{x.fixedAt ? <Tag c="green">已修复</Tag> : <Tag c="red">处理中</Tag>}</td></tr> })}</tbody></table>}
      <div className="dr-tip" style={{ marginTop: 8 }}>在业务系统办理 ›　<a href="/biz/report/rural" style={{ color: '#3ff2ff', marginRight: 8 }}>农污抽检登记 ›</a><a href="/biz/report/fault" style={{ color: '#3ff2ff', marginRight: 8 }}>故障登记 ›</a></div>
    </>}
  </Drawer>
}
