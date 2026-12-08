// 防汛排涝：降雨监测 → 易涝点积水（实时 / 过程回放 / 情景推演）→ 预案启动、应急资源、预警联动
import React, { useEffect, useMemo, useRef, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { dapi } from './api'
import { useMap, MapBox, fitTo, grad, Kpi, Seg, AiCard, useToast, tsLabel, DEPTH_COLOR, depthLevel, LEVEL_NAME, LEVEL_COLOR } from './common'
import './drainage.css'

const RES_ICON = { 移动泵车: '泵', 抢险队伍: '队', 防汛物资: '物', 发电车: '电' }
const SCEN = [[30, 2], [50, 2], [80, 3], [120, 3]]

export default function Flood() {
  const ov = useApi(() => dapi.floodOverview(), [])
  const rp = useApi(() => dapi.floodReplay(168), [])
  const [lver, setLver] = useState(0)
  const launches = useApi(() => dapi.floodLaunches(), [lver])
  const [mode, setMode] = useState('replay') // now | replay | predict
  const [idx, setIdx] = useState(null)
  const [play, setPlay] = useState(false)
  const [scen, setScen] = useState(1)
  const [pred, setPred] = useState(null)
  const [selPt, setSelPt] = useState(null)
  const [toast, say] = useToast()
  const [mref, map] = useMap({ zoom: 10.5 })
  const layers = useRef({})

  const o = ov.data, r = rp.data
  // 回放默认定位到 7 日内雨强峰值时刻
  useEffect(() => {
    if (!r || idx != null) return
    let m = 0
    r.rain.forEach((v, i) => { if (v > r.rain[m]) m = i })
    setIdx(m)
  }, [r])
  useEffect(() => {
    if (!play || !r) return
    const t = setInterval(() => setIdx(i => (i + 1) % r.ts.length), 450)
    return () => clearInterval(t)
  }, [play, r])
  const runPred = k => {
    setScen(k); setPred({ loading: true })
    dapi.floodPredict(...SCEN[k]).then(d => setPred({ data: d })).catch(e => setPred({ err: e.message }))
  }
  useEffect(() => { if (mode === 'predict' && !pred) runPred(scen) }, [mode])

  // 当前展示的积水深度
  const depthOf = useMemo(() => {
    const m = {}
    if (!o) return m
    if (mode === 'now') o.points.forEach(p => m[p.id] = p.depth)
    else if (mode === 'replay' && r && idx != null) o.points.forEach(p => m[p.id] = r.depth[p.id]?.[idx] ?? 0)
    else if (mode === 'predict' && pred?.data) pred.data.points.forEach(p => m[p.id] = p.depth)
    return m
  }, [o, r, idx, mode, pred])

  // 地图：易涝点（深度着色）+ 推演片区风险圈 + 应急资源
  useEffect(() => {
    if (!map || !o) return
    const g = L.layerGroup().addTo(map), sv = L.svg({ padding: 0.3 })
    layers.current = { g, sv }
    o.resources.filter(x => x.kind !== '防汛物资').forEach(x => L.marker([x.lat, x.lng], {
      icon: L.divIcon({ className: '', html: `<div class="dr-resico">${RES_ICON[x.kind] || '资'}</div>`, iconSize: [18, 18], iconAnchor: [9, 9] }),
    }).bindTooltip(`${x.name}<br/>${x.kind} · ${fmt(x.qty, 0)}${x.unit} · ${x.status}`, { className: 'dr-tt', direction: 'top' }).addTo(g))
    const fit = () => { map.invalidateSize(); fitTo(map, o.points.map(p => [p.lat, p.lng]), 0.15) }
    fit(); const t = setTimeout(fit, 400)
    return () => { clearTimeout(t); g.remove() }
  }, [map, o])
  const ptLayer = useRef()
  useEffect(() => {
    if (!map || !o) return
    ptLayer.current?.remove()
    const g = L.layerGroup().addTo(map), sv = L.svg({ padding: 0.3 })
    ptLayer.current = g
    if (mode === 'predict' && pred?.data) pred.data.zones.filter(z => z.level !== '低').forEach(z => L.circleMarker([z.lat, z.lng], {
      renderer: sv, radius: 28, color: z.level === '高' ? '#ff4d4f' : '#ff8a3d', weight: 1, fillOpacity: 0.16, dashArray: '4 4', interactive: false }).addTo(g))
    o.points.forEach(p => {
      const d = depthOf[p.id] || 0, lv = depthLevel(d)
      L.circleMarker([p.lat, p.lng], { renderer: sv, radius: 4 + Math.min(12, d / 4), color: '#fff', weight: selPt?.id === p.id ? 2.5 : 1, fillColor: DEPTH_COLOR[lv], fillOpacity: 0.92, className: lv === 'red' ? 'dr-pulse' : '' })
        .bindTooltip(`<b>${p.name}</b>（${p.plant}）<br/>积水 <b style="color:${DEPTH_COLOR[lv]}">${fmt(d, 1)} cm</b> · 历史最大 ${p.histMax} cm<br/>关联泵站：${p.pumpName || '--'}`, { className: 'dr-tt', direction: 'top' })
        .on('click', () => setSelPt(p)).addTo(g)
    })
    return () => g.remove()
  }, [map, o, depthOf, selPt?.id, mode, pred])

  const curTs = r && idx != null ? r.ts[idx] : null
  const rainO = useMemo(() => r && {
    grid: { left: 36, right: 40, top: 34, bottom: 24 }, tooltip: { trigger: 'axis' },
    legend: { textStyle: { color: '#9cc9f0' }, top: 0, left: 'center', itemWidth: 12, itemHeight: 8 },
    xAxis: { type: 'category', data: r.ts.map(tsLabel), axisLabel: { color: '#7fb0dd', fontSize: 10, interval: 23, formatter: v => v.slice(0, 5) } },
    yAxis: [{ type: 'value', name: 'mm/h', nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', name: 'cm', nameTextStyle: { color: '#7fb0dd' }, splitLine: { show: false } }],
    series: [
      { name: '面雨量', type: 'bar', data: r.rain, barMaxWidth: 5, itemStyle: { color: grad('#3ff2ff', 'rgba(47,180,255,.2)') },
        markLine: mode === 'replay' && idx != null ? { silent: true, symbol: 'none', lineStyle: { color: '#fff', type: 'solid' }, label: { show: false }, data: [{ xAxis: idx }] } : undefined },
      { name: '最大积水深', type: 'line', yAxisIndex: 1, showSymbol: false, smooth: true, lineStyle: { color: '#ff8a3d', width: 1.5 },
        data: r.ts.map((_, i) => Math.max(0, ...Object.values(r.depth).map(a => a[i] || 0))) },
    ],
  }, [r, idx, mode])

  const onChartClick = useMemo(() => p => { if (p.dataIndex != null) { setMode('replay'); setPlay(false); setIdx(p.dataIndex) } }, [])
  const pts = o?.points || []
  const cntL = lv => pts.filter(p => depthLevel(depthOf[p.id] || 0) === lv).length
  const alerts = useMemo(() => pts.map(p => ({ ...p, d: depthOf[p.id] || 0 })).filter(p => p.d > 15).sort((a, b) => b.d - a.d), [pts, depthOf])
  // 预案等级：与后端同口径（雨强阈值，或积水超阈值点数），按当前视图（实时/回放时刻/推演）计算
  const curRain = mode === 'now' ? o?.rain.last1h : mode === 'replay' ? r?.rain[idx] : SCEN[scen][0] / SCEN[scen][1]
  const sugLevel = useMemo(() => {
    if (!o) return 0
    if (mode === 'predict') return pred?.data?.suggestLevel || 0
    const ds = pts.map(p => depthOf[p.id] || 0)
    let lv = 0
    o.plans.forEach(p => { if (((curRain || 0) >= p.rain || ds.filter(d => d > p.depth).length >= p.points) && (!lv || p.level < lv)) lv = p.level })
    return lv
  }, [o, mode, pred, depthOf, curRain])
  const launch = lv => {
    if (!window.confirm(`确认生成${LEVEL_NAME[lv]}防汛预案启动单？（草稿，需防汛指挥人工确认）`)) return
    const reason = mode === 'predict' && pred?.data ? pred.data.ai.conclusion : `${modeTxt}：面雨量 ${fmt(curRain, 1)} mm/h，积水>27cm ${cntL('red')} 处、15–27cm ${cntL('yellow')} 处`
    dapi.floodLaunch(lv, reason).then(x => { say(`已生成${LEVEL_NAME[lv]}预案启动单 ${x.batch}（覆盖 ${x.plants} 个厂站片区），待人工确认`); setLver(v => v + 1) })
      .catch(e => say('启动失败：' + e.message, true))
  }
  const setLaunch = (batch, st) => dapi.floodLaunchUpdate(batch, st).then(() => { say({ confirmed: '预案已确认启动', cancelled: '启动单已撤销', closed: '预案已解除' }[st]); setLver(v => v + 1) }).catch(e => say(e.message, true))
  const modeTxt = { now: '实时', replay: curTs ? '回放 ' + tsLabel(curTs) : '回放', predict: '推演' }[mode]

  return <div className="dr-grid" style={{ gridTemplateColumns: '430px 1fr 440px' }}>
    {toast}
    <div className="dr-col">
      <Panel title="降雨监测" ext={o && <span>雨量站 {o.rain.stations} 座</span>} style={{ height: 330, flex: 'none' }}>
        {ov.loading && !o && <div className="loading">加载中…</div>}
        {ov.error && <div className="empty">{ov.error}</div>}
        {o && <div className="dr-kpis" style={{ gridTemplateColumns: 'repeat(4,1fr)' }}>
          <Kpi k="近1h" v={fmt(o.rain.last1h, 1)} unit="mm" c="#3ff2ff" />
          <Kpi k="24h累计" v={fmt(o.rain.cum24h, 1)} unit="mm" />
          <Kpi k="72h累计" v={fmt(o.rain.cum72h, 1)} unit="mm" />
          <Kpi k="7日最大雨强" v={fmt(o.rain.peak, 1)} unit="mm/h" c="#ffc53d" />
        </div>}
        <div style={{ height: 210, marginTop: 8 }}>{rainO ? <Chart option={rainO} onClick={onChartClick} /> : <div className="loading">加载中…</div>}</div>
      </Panel>
      <Panel title="降雨雷达" ext={<Tag c="gray">接入预留</Tag>} style={{ height: 160, flex: 'none' }}>
        <div className="dr-radar"><div className="disk" /><div className="txt"><b>雷达回波 / 短临预报</b><br />0–2h 分区雨量（二期接入气象雷达）<br />当前以雨量站实测驱动推演</div></div>
      </Panel>
      <Panel title="内涝风险推演" ext={<span>降雨情景</span>} style={{ flex: 1 }}>
        <div className="toolbar">
          <Seg value={mode === 'predict' ? scen : -1} onChange={k => { setMode('predict'); setPlay(false); runPred(k) }} options={SCEN.map(([a, b], i) => [i, `${a}mm/${b}h`])} />
        </div>
        {mode !== 'predict' && <div className="empty" style={{ padding: '20px 0' }}>选择降雨情景，推演各片区内涝风险与易涝点积水</div>}
        {mode === 'predict' && pred?.loading && <div className="loading">推演中…</div>}
        {mode === 'predict' && pred?.err && <div className="empty">{pred.err}</div>}
        {mode === 'predict' && pred?.data && <>
          <AiCard ai={pred.data.ai} level={pred.data.suggestLevel && pred.data.suggestLevel <= 2 ? 'orange' : 'yellow'} compact />
          <div className="dr-mini" style={{ marginTop: 6 }}>
            {pred.data.zones.slice(0, 4).map(z => <div key={z.zoneId} className="row"><span>{z.zone} · {z.plant}</span><b style={{ color: z.level === '高' ? '#ff4d4f' : z.level === '中' ? '#ff8a3d' : '#2ee6a6' }}>{z.level}风险 {fmt(z.score, 0)}</b></div>)}
          </div>
        </>}
      </Panel>
    </div>

    <Panel title="易涝点积水一张图" ext={<span>{modeTxt} · &gt;27cm <b style={{ color: '#ff4d4f' }}>{cntL('red')}</b> · 15–27cm <b style={{ color: '#ffc53d' }}>{cntL('yellow')}</b> · 共 {pts.length} 个易涝点</span>} bodyStyle={{ padding: 0 }}>
      <MapBox mref={mref}>
        <div className="dr-ovl tl"><div className="row"><span className="muted">视图</span>
          <Seg value={mode} onChange={v => { setMode(v); setPlay(false) }} options={[['now', '实时'], ['replay', '过程回放'], ['predict', '情景推演']]} /></div></div>
        <div className="dr-ovl tr"><div className="row">
          {['red', 'yellow', 'blue', 'none'].map(k => <span key={k} className="dr-lg"><i className="dot" style={{ background: DEPTH_COLOR[k] }} />{{ red: '>27cm', yellow: '15–27cm', blue: '0.5–15cm', none: '无积水' }[k]}</span>)}
          <span className="dr-lg"><span className="dr-resico sm">泵</span>应急资源</span></div></div>
        {mode === 'replay' && r && <div className="dr-ovl bc"><div className="dr-slider">
          <button className="btn sm" onClick={() => setPlay(p => !p)}>{play ? '暂停' : '播放'}</button>
          <input type="range" min={0} max={r.ts.length - 1} value={idx ?? 0} onChange={e => { setPlay(false); setIdx(+e.target.value) }} />
          <span className="t">{curTs && tsLabel(curTs)}</span><span className="muted">面雨量 <b className="num" style={{ color: '#3ff2ff' }}>{fmt(r.rain[idx], 1)}</b> mm/h</span>
        </div></div>}
      </MapBox>
    </Panel>

    <div className="dr-col">
      <Panel title="防汛预案" ext={sugLevel ? <span style={{ color: LEVEL_COLOR[sugLevel] }}>{modeTxt} · 建议启动 {LEVEL_NAME[sugLevel]}</span> : <span>{modeTxt} · 未达启动条件</span>} style={{ height: 236, flex: 'none' }}>
        {o && <div className="dr-plans">{[...o.plans].reverse().map(p => <div key={p.level} className={'dr-plan' + (sugLevel === p.level ? ' sug' : '')} style={{ color: LEVEL_COLOR[p.level] }} title={p.action} onClick={() => launch(p.level)}>
          <b>{p.name.slice(0, 2)}</b><span>雨强≥{p.rain}mm/h</span><span>或≥{p.points}处积水&gt;{p.depth}cm</span></div>)}</div>}
        <div className="dr-tip" style={{ margin: '6px 0 4px' }}>点击等级生成预案启动单（草稿，需人工确认）</div>
        <div className="dr-mini">
          {(launches.data || []).slice(0, 3).map(x => <div key={x.batch} className="row" style={{ alignItems: 'center' }}><span><b style={{ color: LEVEL_COLOR[x.level] }}>{LEVEL_NAME[x.level]}</b> {x.batch} · {x.issuer}</span>
            <span className="flex" style={{ gap: 4 }}>{{ draft: <Tag c="gray">待确认</Tag>, confirmed: <Tag c="red">已启动</Tag>, cancelled: <Tag c="gray">已撤销</Tag>, closed: <Tag c="green">已解除</Tag> }[x.status]}
              {x.status === 'draft' && <><button className="btn sm" onClick={() => setLaunch(x.batch, 'confirmed')}>确认启动</button><button className="btn ghost sm" onClick={() => setLaunch(x.batch, 'cancelled')}>撤销</button></>}
              {x.status === 'confirmed' && <button className="btn ghost sm" onClick={() => setLaunch(x.batch, 'closed')}>解除</button>}</span></div>)}
          {launches.data && !launches.data.length && <div className="muted" style={{ fontSize: 12 }}>暂无启动记录</div>}
        </div>
      </Panel>
      <Panel title="应急资源" ext={<span>待命</span>} style={{ height: 232, flex: 'none' }}>
        {o && <><div className="dr-res">
          <Kpi k="移动泵车" v={fmt(o.resSum['移动泵车'] || 0, 0)} unit="台" c="#3ff2ff" />
          <Kpi k="抢险队伍" v={fmt(o.resSum['抢险队伍'] || 0, 0)} unit="支" sub={`${fmt(o.resSum['抢险人员'] || 0, 0)} 人`} />
          <Kpi k="防汛沙袋" v={fmt((o.resSum['防汛物资'] || 0) / 1000, 1)} unit="千袋" />
          <Kpi k="发电车" v={fmt(o.resSum['发电车'] || 0, 0)} unit="台" />
        </div>
        <div className="dr-mini" style={{ marginTop: 6 }}>{(o.rainPumps || []).map(x => <div key={x.k} className="row"><span>雨水泵站 · {{ running: '运行', standby: '待机', fault: '故障', maintain: '检修', stopped: '停机' }[x.k] || x.k}</span><b>{x.n} 座 · {fmt(x.v, 0)} m³/h</b></div>)}</div></>}
      </Panel>
      <Panel title="积水预警" ext={<span>{modeTxt}</span>} style={{ flex: 1 }}>
        {selPt && <div className="dr-trace" style={{ marginTop: 0, marginBottom: 8 }}>
          <div className="flex" style={{ justifyContent: 'space-between' }}><b>{selPt.name}</b><button className="btn ghost sm" onClick={() => setSelPt(null)}>✕</button></div>
          <div className="dr-tip">当前 {fmt(depthOf[selPt.id], 1)} cm · 7日最大 {fmt(selPt.max7d, 1)} cm · 历史最大 {selPt.histMax} cm · 关联泵站 {selPt.pumpName || '--'} · 不透水率 {fmt(selPt.imperv * 100, 0)}%</div>
        </div>}
        {!alerts.length && <div className="empty">当前视图无积水超 15cm 的易涝点</div>}
        {alerts.map(p => <div key={p.id} className={'dr-li' + (selPt?.id === p.id ? ' on' : '')} style={{ marginBottom: 6 }} onClick={() => { setSelPt(p); map?.setView([p.lat, p.lng], 14) }}>
          <span className="no" style={{ background: p.d > 27 ? '#ff4d4f' : '#c9961f' }}>{p.d > 27 ? '红' : '黄'}</span>
          <div className="m"><b>{p.name}</b><span>{p.plant} · 关联泵站 {p.pumpName || '--'}</span></div>
          <b className="num" style={{ color: p.d > 27 ? '#ff4d4f' : '#ffc53d', fontSize: 16 }}>{fmt(p.d, 1)}<small className="muted" style={{ fontSize: 11 }}>cm</small></b></div>)}
        {o?.levelOver?.length > 0 && <div className="dr-tip" style={{ marginTop: 6 }}>另有 {o.levelOver.length} 个检查井液位超限（实时）</div>}
      </Panel>
    </div>
  </div>
}
