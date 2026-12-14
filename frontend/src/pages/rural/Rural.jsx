// 农村污水 T25 全景驾驶舱（独立模块，不改 pages/drainage/Rural.jsx）
// 覆盖缺口：R01 正常运行率(天数比)与 DB32 地方标准达标率；R02 离线时长与连续零电量疑似停机；
// R03 运维单位合同三率（正常运行率/出水达标率/巡检到位率）；R04 关键站视频叠加与弹窗；
// R05 单站 72h 进出水过程曲线与限值；R06 故障响应与修复时效。
import React, { Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { DataTable, fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudBar, HudAlertList, HudChart, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { ruralApi } from './api'
import RuralVideoPopup from './RuralVideoPopup'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addPointLayer, bindInteraction, setData, setVisible, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import './rural.css'

const RuralStation3D = React.lazy(() => import('./rural3d/RuralStation3D'))

const SIZE = 8
const STATUS_NAME = { running: '运行', offline: '离线', fault: '故障' }
const STATUS_COLOR = { running: '#2ee6a6', offline: '#ffc53d', fault: '#ff4d4f' }
const DEV_TAG = { running: ['green', '运行'], stopped: ['gray', '停机'], standby: ['gray', '待机'], fault: ['red', '故障'], maintain: ['yellow', '检修'], offline: ['gray', '离线'] }
const rTag = s => <HudTag c={{ running: 'green', offline: 'yellow', fault: 'red' }[s] || 'gray'}>{STATUS_NAME[s] || s}</HudTag>
const devTag = s => { const [c, t] = DEV_TAG[s] || ['gray', s]; return <HudTag c={c}>{t}</HudTag> }
const pad2 = n => String(n).padStart(2, '0')
const dateLabel = t => t ? new Date(t).toLocaleDateString('zh-CN') : '--'
const tsHH = t => { const d = new Date(t); return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:00` }

const pieOpt = data => ({
  tooltip: { trigger: 'item', formatter: '{b}<br/>{c} 座（{d}%）' },
  legend: { orient: 'vertical', right: 8, top: 'middle', textStyle: { color: '#9cc9f0', fontSize: 12 }, itemWidth: 10, itemHeight: 8 },
  series: [{ type: 'pie', radius: ['48%', '72%'], center: ['30%', '52%'], label: { show: false }, itemStyle: { borderColor: '#021028', borderWidth: 2 }, data }],
})

function pointColor(p, mode) {
  if (mode === 'offline') {
    if (p.offlineH > 24) return '#f87171'
    if (p.offlineH > 6) return '#fb923c'
    if (p.offlineH > 0) return '#fbbf24'
    return '#2ee6a6'
  }
  if (mode === 'power') {
    if (p.powerAnom) return '#e879f9'
    if (p.dailyKwh <= 0) return '#fbbf24'
    return '#2ee6a6'
  }
  return STATUS_COLOR[p.st] || '#8aa'
}

function pointRadius(p, mode) {
  if (mode === 'offline') return p.offlineH > 24 ? 6.5 : p.offlineH > 0 ? 5 : 3.4
  if (mode === 'power') return p.powerAnom ? 6.8 : 3.5
  return p.st === 'running' ? 3.5 : 5.5
}

export default function Rural() {
  const ov = useApi(() => ruralApi.overview(), [])
  const geo = useApi(() => ruralApi.geo(), [])
  const vendors = useApi(() => ruralApi.vendors(), [])
  const sla = useApi(() => ruralApi.faultsSla(), [])

  const [f, setF] = useState({ town: '', status: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [videoId, setVideoId] = useState(null)
  const [mapMode, setMapMode] = useState('status') // status | offline | power
  const [only, setOnly] = useState('') // '' | running | offline | fault | powerAnom | nonComp
  const [showCam, setShowCam] = useState(true)
  const [ltab1, setLtab1] = useState('status') // status | std | sla
  const [ltab2, setLtab2] = useState('offline') // offline | power
  const [rtab, setRtab] = useState('vendor') // vendor | town
  const [stageMode, setStageMode] = useState('map') // map | 3d

  const list = useApi(() => ruralApi.stations({ town: f.town, status: f.status, page, size: SIZE }), [f.town, f.status, page])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const pick = r => { setSel(r); setPop(true) }
  const open3D = station => { if (station) setSel(station); setStageMode('3d') }

  const k = ov.data?.kpi || {}
  const stO = useMemo(() => ov.data && pieOpt([
    { name: '运行', value: k.runningCount || 0, itemStyle: { color: STATUS_COLOR.running } },
    { name: '离线', value: k.offlineCount || 0, itemStyle: { color: STATUS_COLOR.offline } },
    { name: '故障', value: k.faultCount || 0, itemStyle: { color: STATUS_COLOR.fault } },
  ]), [ov.data])

  const slaO = useMemo(() => {
    const rows = sla.data?.byKind || []
    if (!rows.length) return null
    return {
      grid: { left: 68, right: 18, top: 26, bottom: 22 },
      legend: { textStyle: { color: '#94b2d0', fontSize: 11 }, top: 0, right: 8, itemWidth: 10, itemHeight: 8 },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: { type: 'value', name: '小时', nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', fontSize: 11 } },
      yAxis: { type: 'category', data: rows.map(x => x.kind), inverse: true, axisLabel: { color: '#cbd5e1', fontSize: 11 } },
      series: [
        { name: '响应', type: 'bar', data: rows.map(x => x.avgRespH), barMaxWidth: 9, itemStyle: { color: '#38bdf8', borderRadius: [0, 3, 3, 0] } },
        { name: '修复', type: 'bar', data: rows.map(x => x.avgFixH), barMaxWidth: 9, itemStyle: { color: '#fb923c', borderRadius: [0, 3, 3, 0] } },
      ],
    }
  }, [sla.data])

  const vCols = [
    { k: 'vendor', t: '运维单位' },
    { k: 'runRate', t: '运行率', r: r => <span className="num" style={{ color: r.runRate >= r.targetRunRate ? 'var(--hud-ok)' : 'var(--hud-danger)' }}>{fmt(r.runRate, 1)}%</span> },
    { k: 'passRate', t: '达标率', r: r => <span className="num" style={{ color: r.passRate >= r.targetPassRate ? 'var(--hud-ok)' : 'var(--hud-orange)' }}>{fmt(r.passRate, 1)}%</span> },
    { k: 'inspectRate', t: '巡检率', r: r => <span className="num" style={{ color: r.inspectRate >= r.targetInspectRate ? 'var(--hud-ok)' : 'var(--hud-warn)' }}>{fmt(r.inspectRate, 1)}%</span> },
    { k: 'avgFixH', t: '修复', r: r => <span className="num">{fmt(r.avgFixH, 1)}h</span> },
    { k: 'allMet', t: '合同', r: r => r.allMet ? <HudTag c="green">达标</HudTag> : <HudTag c="orange">待提升</HudTag> },
  ]
  const tCols = [
    { k: 'town', t: '镇街' },
    { k: 'total', t: '站', r: r => <span className="num">{r.total}</span> },
    { k: 'runRate', t: '运行率', r: r => <span className="num t-ok">{fmt(r.runRate, 1)}%</span> },
    { k: 'passRate', t: '达标率', r: r => <span className="num">{fmt(r.passRate, 1)}%</span> },
    { k: 'powerAnomaly', t: '电量异常', r: r => <span className="num" style={{ color: r.powerAnomaly ? '#e879f9' : 'var(--hud-t3)' }}>{r.powerAnomaly}</span> },
    { k: 'avgFixH', t: '修复', r: r => <span className="num">{r.avgFixH ? fmt(r.avgFixH, 1) + 'h' : '--'}</span> },
  ]

  const anomList = ltab2 === 'offline' ? (ov.data?.offlineTop || []) : (ov.data?.powerTop || [])
  const anomItems = anomList.map(r => ({
    id: r.id, r,
    lv: (r.offlineHours > 24 || r.zeroPowerDays >= 2) ? 1 : 2,
    tag: ltab2 === 'offline' ? <HudTag c={r.offlineHours > 24 ? 'red' : 'yellow'}>{fmt(r.offlineHours, 1)}h</HudTag> : <HudTag c="ai">{r.zeroPowerDays}日0电</HudTag>,
    title: `${r.name} · ${r.town}`,
    time: ltab2 === 'offline' ? (r.zeroPowerDays ? `${r.zeroPowerDays}日0电` : '心跳中断') : `日电 ${fmt(r.dailyKwh, 1)} kWh`,
  }))

  const listItems = list.data ? list.data.list.map(r => ({
    id: r.id, r, lv: r.status === 'fault' ? 1 : !r.compliant ? 2 : r.status === 'offline' ? 3 : 4, tag: rTag(r.status),
    title: `${r.code} · ${r.name} · ${r.town} · ${r.capacity} m³/d${r.compliant ? '' : ' · 超标'}`,
    time: `负荷 ${fmt(r.loadRate, 1)}%`,
  })) : null

  const left = <>
    <HudPanel title="运行 · 标准 · 修复时效" icon="activity" style={{ flex: 'none', height: 218 }}
      ext={<HudSeg items={[{ k: 'status', t: '状态' }, { k: 'std', t: '地方标准' }, { k: 'sla', t: '修复时效' }]} value={ltab1} onChange={setLtab1} />}>
      {ltab1 === 'status' && (stO ? <HudChart option={stO} /> : <div className="hud-skel" style={{ flex: 1 }} />)}
      {ltab1 === 'std' && <div className="rr-scroll">
        {(ov.data?.byStd || []).map(x => <div key={x.level} className="rr-std-row">
          <div><b>{x.level}</b> <span className="rr-hint">({x.total}座 · {x.rule})</span></div>
          <span className="num" style={{ color: x.passRate >= 90 ? 'var(--hud-ok)' : 'var(--hud-orange)' }}>{fmt(x.passRate, 1)}%</span>
        </div>)}
        <div className="rr-hint">依据 DB32/3462-2020 江苏省农污排放标准按规模分档判定</div>
      </div>}
      {ltab1 === 'sla' && (slaO ? <>
        <div className="rr-hint" style={{ marginBottom: 4 }}>24h 修复率 <b className="num t-ok">{fmt(k.fix24hRate, 1)}%</b> · 超48h <b className="num t-danger">{k.overdue48hCount ?? 0}</b> 起</div>
        <HudChart option={slaO} />
      </> : <div className="hud-empty">暂无故障统计</div>)}
    </HudPanel>

    <HudPanel title={ltab2 === 'offline' ? '连续离线 Top10（R02）' : '零电量疑似停机（R02）'} icon="zap" style={{ flex: 'none', height: 210 }}
      ext={<HudSeg items={[{ k: 'offline', t: '离线时长' }, { k: 'power', t: '零电量停机' }]} value={ltab2} onChange={setLtab2} />}>
      <div className="rr-scroll">
        <HudAlertList items={anomItems} empty={ltab2 === 'offline' ? '全网通讯在线' : '无连续零电量停机站点'}
          onItem={a => ruralApi.detail(a.id).then(d => { if (d?.station) pick(d.station) }).catch(() => {})} />
      </div>
    </HudPanel>

    <HudPanel title={rtab === 'vendor' ? '运维单位三率考核（R03）' : '镇街运行与达标（R01）'} icon={rtab === 'vendor' ? 'users' : 'map'}
      ext={<HudSeg items={[{ k: 'vendor', t: '三率考核' }, { k: 'town', t: '镇街分布' }]} value={rtab} onChange={setRtab} />} flex={1}>
      <div className="rr-scroll">
        {rtab === 'vendor'
          ? <DataTable columns={vCols} rows={vendors.data?.list} rowKey="vendor" />
          : <DataTable columns={tCols} rows={ov.data?.towns} rowKey="town" selected={f.town} onRow={r => set('town', f.town === r.town ? '' : r.town)} />}
      </div>
      <div className="rr-hint" style={{ flex: 'none', marginTop: 4 }}>
        {rtab === 'vendor'
          ? '三率按外委合同（运行≥95%/达标≥92%/巡检≥95%）对比；正式考核见业务系统'
          : '点击镇街可筛选右侧站点；运行率按近30日天数比统计'}
      </div>
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={`站点列表${f.town ? ' · ' + f.town : ''}`} icon="list" ext={list.data && <span className="num">{fmt(list.data.total, 0)} 座</span>} flex={0.9}>
      <div className="rr-bar">
        <HudSeg items={[{ k: '', t: '全部' }, { k: 'running', t: '运行' }, { k: 'offline', t: '离线' }, { k: 'fault', t: '故障' }]}
          value={f.status} onChange={v => set('status', v)} />
        {f.town && <button className="hud-btn ghost sm" onClick={() => set('town', '')}>清除 {f.town}<Icon n="x" s={12} /></button>}
      </div>
      <div className="rr-scroll">
        {list.error ? <div className="hud-empty">{list.error}</div>
          : <HudAlertList items={listItems} onItem={a => pick(a.r)} empty="无符合条件的站点" />}
      </div>
      {list.data && <div className="rr-pager"><span>共 <b className="num t-cyan">{fmt(list.data.total, 0)}</b> 座</span>
        <button className="hud-btn ghost sm" disabled={page <= 1} onClick={() => setPage(page - 1)}><Icon n="chevLeft" s={13} /></button>
        <span className="num">{page} / {Math.max(1, Math.ceil((list.data.total || 0) / SIZE))}</span>
        <button className="hud-btn ghost sm" disabled={page >= Math.ceil((list.data.total || 0) / SIZE)} onClick={() => setPage(page + 1)}><Icon n="chevRight" s={13} /></button></div>}
    </HudPanel>

    <HudPanel title={sel ? sel.name : '站点详情与 72h 过程'} icon="leaf" flex={1.35}
      ext={sel && geo.data?.some(x => x.id === sel.id && x.hasCam) && <button className="hud-btn ghost sm" onClick={() => setVideoId(sel.id)} title="打开站点视频监控"><Icon n="video" s={13} />视频</button>}>
      {sel ? <RuralDetail id={sel.id} onOpenVideo={setVideoId} onOpen3D={open3D} /> : <div className="hud-empty">请在地图或列表中选择农污站点</div>}
    </HudPanel>
  </>

  // 3D owns a real foreground stage. GIS HUDs and their charts must leave the render tree.
  if (stageMode === '3d') return <div className="rr-3d-stage" style={{ position: 'fixed', inset: '122px 16px 68px', zIndex: 32, overflow: 'hidden' }} role="region" aria-label="一体化农污站三维舞台">
    <Suspense fallback={<div className="loading">农污站三维透视舱加载中…</div>}><RuralStation3D station={sel || list.data?.list?.[0]} onClose={() => setStageMode('map')} /></Suspense>
  </div>
  const stageBg = <RuralGisBg geoData={geo.data} selected={sel} mapMode={mapMode} only={only} showCam={showCam} onPick={pick} onCamera={setVideoId} />

  return <HudStage bg={stageBg}>
    <HudCols left={left} right={right} />
    <div className="rr-mid">
      <HudKpis>
        <HudKpi k="站点总数" icon="leaf" v={k.total} n={0} unit="座" sub={`规模 ${fmt(k.capacity, 0)} m³/d · ${fmt(k.households, 0)} 户`} />
        <HudKpi kind="gauge" k="正常运行率(R01)" icon="activity" v={k.normalRunRate} pct={k.normalRunRate} n={1} unit="%" ringColor="var(--hud-ok)"
          sub={`近30日天数口径 · 瞬时 ${fmt(k.instantRunRate, 1)}%`} />
        <HudKpi kind="gauge" k="出水达标率(R01)" icon="shield" v={k.compliantRate} pct={k.compliantRate} n={1} unit="%" ringColor="var(--hud-primary)"
          sub={`DB32地方标准 · 超标 ${k.total != null ? k.total - (k.compliantCount || 0) : '--'} 座`} />
        <HudKpi kind="dual" k="离线与电量异常(R02)" icon="zap" n={0} glow={k.powerAnomalyCount ? 'warn' : undefined} sv={[
          { k: `离线(>24h ${k.offlineOver24h ?? 0}座)`, v: k.offlineCount, color: k.offlineCount ? 'var(--hud-warn)' : 'var(--hud-ok)' },
          { k: '0电量疑似停机', v: k.powerAnomalyCount, color: k.powerAnomalyCount ? '#e879f9' : 'var(--hud-ok)' },
        ]} />
        <HudKpi k="平均修复时长(R06)" icon="clock" v={k.avgFixH} n={1} unit="h" color={k.avgFixH > 24 ? 'var(--hud-orange)' : 'var(--hud-ok)'}
          sub={`响应 ${fmt(k.avgRespH, 1)}h · 视频在线 ${fmt(k.cameraOnlineRate, 0)}%`} />
      </HudKpis>

      <div className="rr-row">
        <div className="rr-float rr-mode-bar"><div className="row">
          <button className={stageMode === 'map' ? 'hud-btn ai sm' : 'hud-btn ghost sm'} onClick={() => setStageMode('map')}>宏观 GIS</button>
          <button className={stageMode === '3d' ? 'hud-btn ai sm rr-3d-btn' : 'hud-btn ghost sm rr-3d-btn'} onClick={() => open3D(sel || list.data?.list?.[0])}>🏠 一体化农污站 3D 透视</button>
          <span className="t-muted">着色</span>
          <HudSeg items={[{ k: 'status', t: '运行状态' }, { k: 'offline', t: '离线时长(R02)' }, { k: 'power', t: '电量异常(R02)' }]} value={mapMode} onChange={setMapMode} />
          <label className="rr-chk"><input type="checkbox" checked={showCam} onChange={e => setShowCam(e.target.checked)} />视频点({k.cameraTotal ?? 0})</label>
        </div></div>
        <div className="rr-float"><div className="row">
          <HudSeg items={[{ k: '', t: '全部' }, { k: 'fault', t: '仅故障' }, { k: 'offline', t: '仅离线' }, { k: 'powerAnom', t: '零电量' }, { k: 'nonComp', t: '超标' }]} value={only} onChange={setOnly} />
        </div></div>
      </div>
    </div>

    <div className="rr-bl rr-float"><div className="row">
      {mapMode === 'status' && Object.entries(STATUS_NAME).map(([key, v]) => <span key={key} className="rr-lg"><i className="dot" style={{ background: STATUS_COLOR[key] }} />{v}</span>)}
      {mapMode === 'offline' && <>
        <span className="rr-lg"><i className="dot" style={{ background: '#2ee6a6' }} />在线</span>
        <span className="rr-lg"><i className="dot" style={{ background: '#fbbf24' }} />≤6h</span>
        <span className="rr-lg"><i className="dot" style={{ background: '#fb923c' }} />6–24h</span>
        <span className="rr-lg"><i className="dot" style={{ background: '#f87171' }} />&gt;24h</span>
      </>}
      {mapMode === 'power' && <>
        <span className="rr-lg"><i className="dot" style={{ background: '#2ee6a6' }} />电量正常</span>
        <span className="rr-lg"><i className="dot" style={{ background: '#e879f9' }} />连续0电量(疑似停机)</span>
      </>}
      <span className="rr-lg"><i className="dot" style={{ border: '2px solid #ff8a3d', background: 'transparent' }} />出水超标</span>
      {showCam && <span className="rr-lg"><i className="dot" style={{ background: '#38bdf8', border: '2px solid #a78bfa' }} />视频通道</span>}
    </div></div>

    {sel && pop && <div className="hud-map-popup rr-pop">
      <div className="rr-pop-h"><span>{sel.name}</span>
        <span className="rr-x" onClick={() => setPop(false)} title="关闭"><Icon n="x" s={14} /></span></div>
      <div className="rr-bar" style={{ marginBottom: 0 }}>{rTag(sel.status)}
        {sel.compliant ? <HudTag c="green">出水达标</HudTag> : <HudTag c="orange">出水超标</HudTag>}
        <span className="t-muted">{sel.town} · {sel.process}</span></div>
      <button className="hud-btn ai rr-3d-btn" onClick={() => open3D(sel)}>🏠 一体化农污站 3D 透视</button>
      <HudKv cols={3} items={[
        { k: '规模', v: sel.capacity, unit: 'm³/d', n: 0 },
        { k: '服务农户', v: sel.households, unit: '户', n: 0 },
        { k: '负荷率', v: sel.loadRate, unit: '%', n: 1 },
      ]} />
    </div>}

    {videoId && <RuralVideoPopup stationId={videoId} onClose={() => setVideoId(null)} />}
  </HudStage>
}

function RuralGisBg({ geoData, selected, mapMode, only, showCam, onPick, onCamera }) {
  const m = useMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const fitted = useRef(false)
  const callbacks = useRef({ onPick, onCamera })
  callbacks.current = { onPick, onCamera }
  const landmarks = useRef(null)

  useEffect(() => {
    if (!ready || !map) return
    const city = applyCity3DStyle(map)
    return () => city.remove()
  }, [ready, map])

  useEffect(() => {
    if (!ready || !map || !ml) return
    const pt = id => addPointLayer(map, id, {
      data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'],
      strokeColor: ['get', 'sc'], strokeWidth: ['get', 'sw'], opacity: id === 'rural-ok' ? 0.68 : 0.95,
    })
    pt('rural-ok'); pt('rural-bad')
    addPointLayer(map, 'rural-cam', { data: EMPTY_FC, color: ['get', 'c'], radius: 6, strokeColor: '#a78bfa', strokeWidth: 2, opacity: 0.92 })
    addPointLayer(map, 'sel-ring', { data: EMPTY_FC, color: '#ffffff', radius: 14, strokeColor: '#ffffff', strokeWidth: 2, opacity: 0 })
    const offPts = bindInteraction(map, ml, ['rural-bad', 'rural-ok'], {
      tip: feat => {
        const p = feat.properties
        return '<b>' + escapeHtml(p.name) + '</b>' + (p.code ? ' · ' + escapeHtml(p.code) : '') + '<br/>'
          + escapeHtml(STATUS_NAME[p.st] || p.st) + ' · 标准 ' + escapeHtml(p.stdLevel || 'DB32') + '<br/>'
          + '离线 ' + fmt(+p.offlineH, 1) + 'h · 日电 ' + fmt(+p.dailyKwh, 1) + ' kWh'
          + (p.powerAnom === true || p.powerAnom === 'true' ? '<br/><b style="color:#e879f9">连续' + p.zeroDays + '日零电量·疑似停机</b>' : '')
          + (p.comp === true || p.comp === 'true' ? '' : '<br/><b style="color:#ff8a3d">出水超标</b>')
      },
      onClick: feat => { ruralApi.detail(feat.properties.id).then(d => { if (d?.station) callbacks.current.onPick(d.station) }).catch(() => {}) },
    })
    const offCam = bindInteraction(map, ml, ['rural-cam'], {
      tip: feat => {
        const p = feat.properties
        return '<b>[视频] ' + escapeHtml(p.name) + '</b><br/>通道：' + (p.camOn === true || p.camOn === 'true' ? '在线' : '离线')
          + (+p.camPend > 0 ? ' · <b style="color:#fb923c">待处理事件 ' + p.camPend + ' 条</b>' : '') + '<br/><span style="opacity:.7">点击打开只读实时视频</span>'
      },
      onClick: feat => callbacks.current.onCamera(feat.properties.id),
    })
    return () => { offPts(); offCam() }
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !ml || !geoData) return
    const ranked = geoData.filter(x => x.lng && x.lat && (x.hasCam || x.st === 'fault' || x.powerAnom || x.offlineH > 24))
      .sort((a, b) => {
        const rank = x => (x.st === 'fault' || x.powerAnom || x.offlineH > 24 ? 4 : 0) + (x.hasCam ? 2 : 0)
        return rank(b) - rank(a)
      })
      .slice(0, 36)
      .map(x => ({ id: x.id, name: x.name, lng: x.lng, lat: x.lat, kind: 'rural', state: x.st === 'fault' || x.powerAnom || x.offlineH > 24 ? 'alert' : 'normal' }))
    if (!landmarks.current) landmarks.current = addThreeLandmarkLayer(map, ml, 'rural-lm-3d', { items: ranked })
    else landmarks.current.update(ranked)
    return () => { landmarks.current?.remove(); landmarks.current = null }
  }, [ready, map, ml, geoData])

  useEffect(() => {
    if (!ready || !map || !geoData) return
    const rows = geoData.filter(x => {
      if (!x.lng || !x.lat) return false
      if (only === 'powerAnom') return !!x.powerAnom
      if (only === 'nonComp') return !x.comp
      if (only) return x.st === only
      return true
    })
    const toFeat = x => pointFeature(x.lng, x.lat, {
      id: x.id, st: x.st, comp: !!x.comp, name: x.name || '', code: x.code || '', stdLevel: x.stdLevel || '',
      offlineH: x.offlineH || 0, dailyKwh: x.dailyKwh || 0, zeroDays: x.zeroDays || 0, powerAnom: !!x.powerAnom,
      c: pointColor(x, mapMode), r: pointRadius(x, mapMode),
      sc: x.comp ? (x.powerAnom ? '#e879f9' : pointColor(x, mapMode)) : '#ff8a3d', sw: x.comp ? (x.powerAnom ? 2 : 1) : 2,
    })
    const isHi = x => x.st !== 'running' || x.powerAnom || !x.comp || x.offlineH > 0
    setData(map, 'rural-ok', fc(rows.filter(x => !isHi(x)).map(toFeat)))
    setData(map, 'rural-bad', fc(rows.filter(isHi).map(toFeat)))
    setData(map, 'rural-cam', fc(geoData.filter(x => x.hasCam && x.lng && x.lat).map(x => pointFeature(x.lng, x.lat, {
      id: x.id, name: x.name, camOn: !!x.camOn, camPend: x.camPend || 0,
      c: x.camPend > 0 ? '#fb923c' : (x.camOn ? '#38bdf8' : '#64748b'),
    }))))
    setVisible(map, 'rural-cam', showCam)
    if (!fitted.current && geoData.length) {
      fitted.current = true
      m.fitPoints(geoData.filter(x => x.lng && x.lat).map(x => [x.lng, x.lat]), { pad: [220, 460, 80, 460] })
    }
  }, [ready, map, geoData, mapMode, only, showCam, m.fitPoints])

  useEffect(() => {
    if (!ready || !map) return
    if (!selected || selected.lat == null || selected.lng == null) { setData(map, 'sel-ring', EMPTY_FC); return }
    setData(map, 'sel-ring', fc([pointFeature(selected.lng, selected.lat, {})]))
    m.flyTo([selected.lng, selected.lat], Math.max(map.getZoom(), 13))
  }, [selected, ready, map, m.flyTo])

  return <Map3D m={m} />
}

function RuralDetail({ id, onOpenVideo, onOpen3D }) {
  const d = useApi(() => ruralApi.detail(id), [id])
  const ser = useApi(() => ruralApi.series(id), [id])
  const [tab, setTab] = useState('series')
  const [chartMode, setChartMode] = useState('wq') // wq | flow

  const st = d.data?.station
  const rs = d.data?.runStat
  const cam = d.data?.camera
  const sd = ser.data

  const chartOpt = useMemo(() => {
    if (!sd?.series?.length) return null
    const lim = sd.limits || {}
    const rows = sd.series
    if (chartMode === 'flow') {
      return {
        grid: { left: 44, right: 44, top: 30, bottom: 24 },
        legend: { textStyle: { color: '#94b2d0', fontSize: 11 }, top: 0, left: 'center' },
        tooltip: { trigger: 'axis' },
        xAxis: { type: 'category', data: rows.map(r => tsHH(r.ts)), axisLabel: { color: '#7f9bb8', fontSize: 10 } },
        yAxis: [
          { type: 'value', name: 'm³/h', nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', fontSize: 11 } },
          { type: 'value', name: 'kWh', position: 'right', splitLine: { show: false }, nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', fontSize: 11 } },
        ],
        series: [
          { name: '处理水量', type: 'line', smooth: true, showSymbol: false, data: rows.map(r => r.flow), itemStyle: { color: '#2dd4bf' }, areaStyle: { color: 'rgba(45,212,191,0.18)' } },
          { name: '小时电耗', type: 'bar', yAxisIndex: 1, barMaxWidth: 6, data: rows.map(r => r.kwh), itemStyle: { color: '#38bdf8' } },
        ],
      }
    }
    return {
      grid: { left: 42, right: 44, top: 30, bottom: 24 },
      legend: { textStyle: { color: '#94b2d0', fontSize: 11 }, top: 0, left: 'center' },
      tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: rows.map(r => tsHH(r.ts)), axisLabel: { color: '#7f9bb8', fontSize: 10 } },
      yAxis: [
        { type: 'value', name: 'COD mg/L', nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', fontSize: 11 } },
        { type: 'value', name: '氨氮/TP', position: 'right', splitLine: { show: false }, nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', fontSize: 11 } },
      ],
      series: [
        { name: '出水COD', type: 'line', smooth: true, showSymbol: false, data: rows.map(r => r.cod), itemStyle: { color: '#38bdf8' },
          markLine: lim.cod ? { silent: true, symbol: 'none', lineStyle: { color: '#f87171', type: 'dashed' }, label: { color: '#f87171', formatter: `COD≤${lim.cod}`, fontSize: 10 }, data: [{ yAxis: lim.cod }] } : undefined },
        { name: '氨氮', type: 'line', smooth: true, showSymbol: false, yAxisIndex: 1, data: rows.map(r => r.nh3), itemStyle: { color: '#fbbf24' } },
        { name: '总磷', type: 'line', smooth: true, showSymbol: false, yAxisIndex: 1, data: rows.map(r => r.tp), itemStyle: { color: '#a78bfa' } },
      ],
    }
  }, [sd, chartMode])

  if (d.error) return <div className="hud-empty">{d.error}</div>
  if (!st) return <div className="hud-skel" style={{ flex: 1, minHeight: 120 }} />
  const hh = (a, b) => b ? ((new Date(b) - new Date(a)) / 36e5).toFixed(1) + 'h' : '--'

  const items = tab === 'dev' ? (d.data.devices || []).map(x => ({
    id: x.id, lv: x.status === 'fault' ? 1 : x.health < 75 ? 2 : 4, tag: devTag(x.status),
    title: `${x.name} · ${x.category} · ${x.powerKw ?? x.powerKW} kW`, time: `健康 ${fmt(x.health, 1)}`,
  })) : tab === 'sample' ? (d.data.samples || []).map(x => ({
    id: x.id, lv: x.pass ? 4 : 1, tag: x.pass ? <HudTag c="green">合格</HudTag> : <HudTag c="red">超标</HudTag>,
    title: `${dateLabel(x.sampledAt)} · COD ${x.cod} · 氨氮 ${x.nh3} · TP ${x.tp}`, time: x.agency,
  })) : (d.data.faults || []).map(x => ({
    id: x.id, lv: x.fixedAt ? 4 : 1, tag: x.fixedAt ? <HudTag c="green">已修复</HudTag> : <HudTag c="red">处理中</HudTag>,
    title: `${dateLabel(x.reportedAt)} · ${x.kind}`, time: `响应 ${hh(x.reportedAt, x.respondedAt)} · 修复 ${hh(x.reportedAt, x.fixedAt)}`,
  }))

  return <>
    <div className="rr-bar">
      {rTag(st.status)}
      <HudTag c={st.compliant ? 'green' : 'orange'}>{st.compliant ? '达标' : '超标'}</HudTag>
      {rs?.stdLevel && <HudTag c="cyan">{rs.stdLevel}</HudTag>}
      {rs?.powerAnomaly && <HudTag c="ai">连续{rs.zeroPowerDays}日0电量</HudTag>}
      <span className="rr-sp" />
      <button className="hud-btn ai sm rr-3d-btn" onClick={() => onOpen3D(st)}>🏠 一体化农污站 3D 透视</button>
      {cam && <button className="hud-btn ai sm" onClick={() => onOpenVideo(st.id)}>
        <Icon n="video" s={12} />{cam.online ? '实时视频' : '视频离线'}{d.data.videoPending > 0 ? `(${d.data.videoPending})` : ''}
      </button>}
    </div>
    <div style={{ flex: 'none' }}><HudKv cols={3} items={[
      { k: '镇街 / 运维', v: `${st.town}` },
      { k: '30日运行率', v: d.data.normalRunPct, unit: '%', n: 1, color: d.data.normalRunPct >= 95 ? 'var(--hud-ok)' : 'var(--hud-warn)' },
      { k: '连续离线', v: rs?.offlineHours, unit: 'h', n: 1, color: (rs?.offlineHours || 0) > 24 ? 'var(--hud-danger)' : undefined },
      { k: '日电量', v: rs?.dailyKwh, unit: 'kWh', n: 1, color: rs?.powerAnomaly ? '#e879f9' : undefined },
      { k: '设计规模', v: st.capacity, unit: 'm³/d', n: 0 },
      { k: '工艺', v: st.process },
    ]} /></div>

    <div className="rr-bar" style={{ margin: '8px 0 6px' }}>
      <HudSeg items={[
        { k: 'series', t: '72h过程(R05)' },
        { k: 'dev', t: `设备 ${(d.data.devices || []).length}` },
        { k: 'sample', t: `抽检 ${(d.data.samples || []).length}` },
        { k: 'fault', t: `故障 ${(d.data.faults || []).length}` },
      ]} value={tab} onChange={setTab} />
      {tab === 'series' && <>
        <span className="rr-sp" />
        <HudSeg items={[{ k: 'wq', t: '水质' }, { k: 'flow', t: '水量电量' }]} value={chartMode} onChange={setChartMode} />
      </>}
    </div>

    {tab === 'series'
      ? (chartOpt ? <>
        <div style={{ flex: 1, minHeight: 0 }}><HudChart option={chartOpt} /></div>
        {sd?.limits && <div className="rr-hint" style={{ marginTop: 2 }}>
          执行标准 {sd.limits.stdLevel}：COD≤{sd.limits.cod} · 氨氮≤{sd.limits.nh3} · 总磷≤{sd.limits.tp} mg/L（{sd.dataMeta?.source || 'ext_seed'}）
        </div>}
      </> : <div className="hud-empty">{ser.error || '加载 72h 过程曲线…'}</div>)
      : <div className="rr-scroll"><HudAlertList items={items} empty="暂无记录" /></div>}

    <div className="rr-bar" style={{ margin: '6px 0 0', gap: 14 }}>
      <HudDeepLink to="/biz/report/rural" params={{ id: st.id }} inline>农污抽检登记</HudDeepLink>
      <HudDeepLink to="/biz/report/fault" params={{ id: st.id }} inline>故障登记</HudDeepLink>
    </div>
  </>
}
