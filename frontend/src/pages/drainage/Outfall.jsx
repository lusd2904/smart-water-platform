// 排口河道：排口点位地图、列表（晴天出流疑似混接突出）、河道分布、水质监测曲线
import React, { useEffect, useMemo, useRef, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, DataTable, Pager, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { useMap, MapBox, divIcon, fitTo, OUT_KIND, OUT_STATUS, barOpt, grad, Kpi, Field, PointSeries, AiCard, hhRiskTag, permitTag } from './common'
import './drainage.css'

const SIZE = 9
const CLS_C = { 1: '#2ee6a6', 2: '#2ee6a6', 3: '#3ff2ff', 4: '#ffc53d', 5: '#ff8a3d', 6: '#ff4d4f' }

export default function Outfall() {
  const [mref, map] = useMap({ zoom: 11 })
  const stats = useApi(() => dapi.outfallStats(), [])
  const all = useApi(() => api.outfalls({ size: 500 }), [])
  const [f, setF] = useState({ kind: '', dry_flow: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const list = useApi(() => api.outfalls({ ...f, page, size: SIZE }), [f.kind, f.dry_flow, page])
  const pts = useApi(() => sel ? dapi.pointsByTarget('outfall', sel.id) : Promise.resolve([]), [sel?.id])
  const ring = useRef()
  const [ltab, setLtab] = useState('out')
  const rivers = useApi(() => dapi.riverSections(), [])
  const [sec, setSec] = useState(null)
  const secSer = useApi(() => sec ? dapi.riverSeries(sec.id) : Promise.resolve(null), [sec?.id])
  // 河道断面点位（三角形，颜色=当前水质类别）
  useEffect(() => {
    if (!map || !rivers.data) return
    const g = L.layerGroup().addTo(map)
    rivers.data.list.forEach(x => L.marker([x.lat, x.lng], { icon: L.divIcon({ className: '', html: `<div class="dr-sec" style="--c:${CLS_C[x.cls]}"></div>`, iconSize: [16, 14], iconAnchor: [8, 7] }), zIndexOffset: 300 })
      .bindTooltip(`<b>${x.name}</b><br/>当前 ${x.class}（目标 ${x.target}）${x.reach ? '' : ' <b style="color:#ff4d4f">未达标</b>'}<br/>COD ${x.cod} · 氨氮 ${x.nh3} · 总磷 ${x.tp} mg/L`, { className: 'dr-tt', direction: 'top' })
      .on('click', () => { setSec(x); setLtab('river') }).addTo(g))
    return () => g.remove()
  }, [map, rivers.data])
  const [tr, setTr] = useState(null) // 溯源结果 { loading, data, err }
  const [sus, setSus] = useState(null)
  const runTrace = o => {
    setTr({ loading: true, id: o.id }); setSus(null)
    dapi.outfallTrace(o.id).then(d => setTr({ data: d, id: o.id })).catch(e => setTr({ err: e.message, id: o.id }))
  }
  // 溯源图层：反向上游管网（按追溯深度渐变）+ 可疑排水户
  useEffect(() => {
    if (!map || !tr?.data) return
    const d = tr.data, r = L.svg({ padding: 0.3 }), g = L.layerGroup().addTo(map)
    const maxD = Math.max(1, ...d.lines.map(x => x[3]))
    d.lines.forEach(([, , dia, dep, c]) => {
      const a = dep / maxD
      L.polyline([[c[1], c[0]], [c[3], c[2]]], { renderer: r, color: `rgb(${Math.round(63 + a * 192)},${Math.round(242 - a * 120)},${Math.round(255 - a * 200)})`, weight: Math.max(2, Math.min(6, dia / 250)), opacity: 0.95, className: 'dr-flow', dashArray: '8 6' }).addTo(g)
    })
    d.suspects.forEach((x, i) => L.circleMarker([x.h.lat, x.h.lng], { renderer: r, radius: i < 3 ? 8 : 5, color: '#fff', weight: 1.5, fillColor: x.score >= 60 ? '#ff4d4f' : x.score >= 40 ? '#ff8a3d' : '#ffc53d', fillOpacity: 0.95 })
      .bindTooltip(`<b>${i + 1}. ${x.h.name}</b><br/>${x.h.industry} · 可疑度 ${Math.round(x.score)}<br/>${x.reasons.join('；')}`, { className: 'dr-tt', direction: 'top', permanent: i === 0 })
      .on('click', () => setSus(x)).addTo(g))
    const pts = d.lines.flatMap(([, , , , c]) => [[c[1], c[0]], [c[3], c[2]]]).concat(d.suspects.map(x => [x.h.lat, x.h.lng]), [[d.outfall.lat, d.outfall.lng]])
    fitTo(map, pts, 0.25)
    return () => g.remove()
  }, [map, tr?.data])
  useEffect(() => { if (map && sus) map.setView([sus.h.lat, sus.h.lng], Math.max(map.getZoom(), 16)) }, [sus, map])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }

  useEffect(() => {
    if (!map || !all.data) return
    const g = L.layerGroup().addTo(map)
    all.data.list.forEach(o => L.marker([o.lat, o.lng], { icon: divIcon('out ' + (o.dryFlow ? 'dry' : o.kind === 'plant' ? 'plant' : ''), o.dryFlow ? 16 : 13), zIndexOffset: o.dryFlow ? 500 : 0 })
      .bindTooltip(`${o.code} · ${OUT_KIND[o.kind]}<br/>受纳水体：${o.river} · DN${o.diameter}${o.dryFlow ? '<br/><b style="color:#ff4d4f">晴天出流 · 疑似混接</b>' : ''}`, { className: 'dr-tt', direction: 'top' })
      .on('click', () => setSel(o)).addTo(g))
    fitTo(map, all.data.list.map(o => [o.lat, o.lng]), 0.03)
    return () => g.remove()
  }, [map, all.data])

  useEffect(() => {
    if (!map) return
    ring.current?.remove()
    if (!sel) return
    ring.current = L.circleMarker([sel.lat, sel.lng], { radius: 16, color: '#fff', weight: 2, fill: false, dashArray: '4 4' }).addTo(map)
    if (!tr || tr.id !== sel.id) map.setView([sel.lat, sel.lng], Math.max(map.getZoom(), 14))
    // eslint-disable-next-line
  }, [sel, map])

  const s = stats.data
  const k = kk => s?.kind?.find(x => x.k === kk)?.n || 0
  const riverO = useMemo(() => s && barOpt(s.river.map(x => x.k), [
    { name: '排口数', data: s.river.map(x => x.n), stack: 'a', itemStyle: { color: grad('#2fb4ff', 'rgba(47,180,255,.15)') } },
    { name: '疑似混接', data: s.river.map(x => x.v), itemStyle: { color: '#ff4d4f' } }],
    { grid: { left: 36, right: 10, top: 26, bottom: 44 }, rotate: 30 }), [s])

  const secO = useMemo(() => {
    const d = secSer.data; if (!d) return null
    return {
      grid: { left: 40, right: 40, top: 28, bottom: 22 }, tooltip: { trigger: 'axis' },
      legend: { textStyle: { color: '#9cc9f0' }, top: 0, left: 'center', itemWidth: 12, itemHeight: 8 },
      xAxis: { type: 'time', axisLabel: { color: '#7fb0dd', fontSize: 10, formatter: '{MM}-{dd}' } },
      yAxis: [{ type: 'value', name: 'COD', nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', name: '氨氮/总磷', splitLine: { show: false }, nameTextStyle: { color: '#7fb0dd' } }],
      series: [
        { name: 'COD', type: 'line', showSymbol: false, smooth: true, data: d.series.map(x => [x.ts, x.cod]), lineStyle: { color: '#3ff2ff' },
          markLine: { silent: true, symbol: 'none', lineStyle: { color: '#ffc53d', type: 'dashed' }, label: { color: '#ffc53d', formatter: 'Ⅳ类 30' }, data: [{ yAxis: 30 }] } },
        { name: '氨氮', type: 'line', yAxisIndex: 1, showSymbol: false, smooth: true, data: d.series.map(x => [x.ts, x.nh3]), lineStyle: { color: '#2ee6a6' } },
        { name: '总磷', type: 'line', yAxisIndex: 1, showSymbol: false, smooth: true, data: d.series.map(x => [x.ts, x.tp]), lineStyle: { color: '#b37feb' } },
      ],
    }
  }, [secSer.data])

  const cols = [
    { k: 'code', t: '排口编号', r: r => <b style={{ color: r.dryFlow ? '#ff6b6b' : '#cfe8ff', fontWeight: 500 }}>{r.code}</b> },
    { k: 'kind', t: '类型', r: r => OUT_KIND[r.kind] || r.kind },
    { k: 'river', t: '受纳水体' },
    { k: 'diameter', t: '口径', r: r => 'DN' + r.diameter },
    { k: 'status', t: '状态', r: r => r.status === 'normal' ? <Tag c="green">正常</Tag> : <Tag c="yellow">{OUT_STATUS[r.status] || r.status}</Tag> },
    { k: 'dryFlow', t: '晴天出流', r: r => r.dryFlow ? <span className="dr-blink"><Tag c="red">疑似混接</Tag></span> : <span className="muted">无</span> },
  ]

  return <div className="dr-grid" style={{ gridTemplateColumns: '1fr 640px' }}>
    <div className="dr-col">
      <Panel title="排口点位一张图" ext={<span>共 {all.data?.total ?? '--'} 个排口 · 红色闪烁为晴天出流</span>} style={{ flex: 1 }} bodyStyle={{ padding: 0 }}>
        <MapBox mref={mref}>
          <div className="dr-ovl bl"><div className="row">
            <span className="dr-lg"><i className="dot" style={{ background: '#3ff2ff', borderRadius: 1 }} />雨水/溢流排口</span>
            <span className="dr-lg"><i className="dot" style={{ background: '#b37feb', borderRadius: 1 }} />厂区排口</span>
            <span className="dr-lg"><i className="dot" style={{ background: '#ff4d4f', borderRadius: 1 }} />晴天出流·疑似混接</span>
            <span className="dr-lg"><span className="dr-sec sm" style={{ '--c': '#ffc53d' }} />河道断面（颜色=水质类别）</span></div></div>
        </MapBox>
      </Panel>
      <Panel title={ltab === 'out' ? '河道排口分布' : `河道断面水质${rivers.data ? `（达标 ${rivers.data.reach}/${rivers.data.total}）` : ''}`}
        ext={<div className="dr-tabs">{[['out', '排口分布'], ['river', '断面水质']].map(([k, n]) => <button key={k} className={ltab === k ? 'on' : ''} onClick={() => setLtab(k)}>{n}</button>)}</div>}
        style={{ height: 280, flex: 'none' }} bodyStyle={ltab === 'river' ? { display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 } : undefined}>
        {ltab === 'out' ? <Chart option={riverO} /> : <>
          <div style={{ overflow: 'auto', minHeight: 0 }}>
            {rivers.loading && !rivers.data && <div className="loading">加载中…</div>}
            {(rivers.data?.list || []).map(x => <div key={x.id} className={'dr-li' + (sec?.id === x.id ? ' on' : '')} style={{ marginBottom: 4, padding: '4px 6px' }} onClick={() => { setSec(x); map?.setView([x.lat, x.lng], Math.max(map.getZoom(), 13)) }}>
              <span className="no" style={{ background: CLS_C[x.cls], color: '#021028', width: 34 }}>{x.class.replace('类', '')}</span>
              <div className="m"><b>{x.name}</b><span>目标 {x.target} · COD {x.cod} · 氨氮 {x.nh3} · 总磷 {x.tp}</span></div>
              {x.reach ? <Tag c="green">达标</Tag> : <Tag c="red">超标</Tag>}</div>)}
          </div>
          <div style={{ minHeight: 0 }}>{!sec ? <div className="empty">选择断面查看近 7 天水质</div> : secO ? <Chart option={secO} /> : <div className="loading">加载中…</div>}</div>
        </>}
      </Panel>
    </div>
    <div className="dr-col">
      <div className="dr-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)', flex: 'none' }}>
        <Kpi k="排口总数" v={s?.total ?? '--'} unit="个" sub={`雨水 ${k('rain')} · 溢流 ${k('cso')} · 厂区 ${k('plant')}`} />
        <Kpi k="晴天出流（疑似混接）" v={s?.dryFlow ?? '--'} unit="个" c="#ff4d4f" sub={s ? `占比 ${fmt(s.dryFlow / s.total * 100, 1)}%` : ''} />
        <Kpi k="水质超限排口" v={s?.qualityOver ?? '--'} unit="个" c="#ff8a3d" sub={`淤堵 ${s?.status?.find(x => x.k === 'silted')?.n || 0} 个`} />
      </div>
      {tr ? <Panel title={`污染溯源 · ${tr.data?.outfall?.code || sel?.code || ''}`} ext={<button className="btn ghost sm" onClick={() => { setTr(null); setSus(null); all.data && fitTo(map, all.data.list.map(o => [o.lat, o.lng]), 0.03) }}>返回清单</button>} style={{ flex: 1 }}>
        {tr.loading && <div className="loading">沿管网反向追溯上游中…</div>}
        {tr.err && <div className="empty">{tr.err}</div>}
        {tr.data && <>
          <AiCard ai={tr.data.ai} level={tr.data.suspects.length ? 'orange' : 'blue'}>
            <div className="ops"><span className="hint">溯源结论供排查参考，现场核实后再采取执法/整改措施</span></div>
          </AiCard>
          <div className="dr-kpis" style={{ gridTemplateColumns: 'repeat(4,1fr)', margin: '8px 0' }}>
            <Kpi k="上游管段" v={fmt(tr.data.segments, 0)} unit="段" c="#3ff2ff" sub={`${fmt(tr.data.lengthKm, 2)} km`} />
            <Kpi k="上游检查井" v={fmt(tr.data.manholes, 0)} unit="座" />
            <Kpi k="关联排水户" v={fmt(tr.data.households, 0)} unit="户" c="#ffc53d" sub={`周边疑似混接 ${tr.data.nearHouseholds}`} />
            <Kpi k="排口水质" v={tr.data.qualityOver ? '超限' : '正常'} c={tr.data.qualityOver ? '#ff4d4f' : '#2ee6a6'} sub={tr.data.outfall.dryFlow ? '晴天出流' : '无晴天出流'} />
          </div>
          <div className="panel-h" style={{ height: 30, padding: 0, border: 0, fontSize: 14 }}>可疑排水户排序<div className="ext">点击定位 · 地图颜色越暖=追溯越远</div></div>
          {!tr.data.suspects.length && <div className="empty">上游未发现登记排水户，建议排查私接混接点</div>}
          {tr.data.suspects.map((x, i) => <div key={x.h.id} className={'dr-sus' + (sus?.h.id === x.h.id ? ' on' : '')} onClick={() => setSus(x)}>
            <span className={'dr-no' + (i < 3 ? ' top' : '')}>{i + 1}</span>
            <div className="m"><b>{x.h.name}</b> <span className="muted">{x.h.industry} · {x.h.level}</span> {hhRiskTag(x.h.risk)} {permitTag(x.h.permit)}
              <div className="rs">{x.reasons.map(r => <i key={r}>{r}</i>)}</div></div>
            <span className="sc" style={{ color: x.score >= 60 ? '#ff4d4f' : x.score >= 40 ? '#ff8a3d' : '#ffc53d' }}>{Math.round(x.score)}</span></div>)}
        </>}
      </Panel> : <>
      <Panel title="排口清单" style={{ flex: 1 }}>
        <div className="toolbar">
          <select className="dr-sel" value={f.kind} onChange={e => set('kind', e.target.value)}><option value="">全部类型</option>{Object.entries(OUT_KIND).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
          <label className="flex" style={{ gap: 4, fontSize: 13, cursor: 'pointer' }}><input type="checkbox" checked={f.dry_flow === '1'} onChange={e => set('dry_flow', e.target.checked ? '1' : '')} />仅看疑似混接</label>
        </div>
        <DataTable columns={cols} rows={list.data?.list} onRow={setSel} selected={sel?.id} />
        {list.data && <Pager page={page} size={SIZE} total={list.data.total} onChange={setPage} />}
      </Panel>
      <Panel title={sel ? `${sel.code} 水质监测（近72小时）` : '排口水质监测'} ext={sel && <><span>{sel.river} · {OUT_KIND[sel.kind]}</span><button className="btn sm" onClick={() => runTrace(sel)}>溯源分析</button></>} style={{ height: 300, flex: 'none' }}>
        {!sel ? <div className="empty">点击地图或清单中的排口查看</div>
          : <>{sel.dryFlow && <div className="dr-tip" style={{ color: '#ff6b6b' }}>⚠ 晴天有出流，疑似存在雨污混接，建议点击右上角“溯源分析”沿上游管网排查</div>}
            <div style={{ height: sel.dryFlow ? 220 : 240 }}><PointSeries points={pts.data} empty="该排口未安装水质在线监测" /></div></>}
      </Panel>
      </>}
    </div>
  </div>
}
