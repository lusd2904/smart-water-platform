// 农村污水（T23 A 范式）：1200 座站点点位全屏地图 + HUD 浮层（状态/工艺/镇街/运维考核 · 站点列表 / 站点详情）
// T22-3：抽检登记、故障登记/响应/修复在业务系统「运行填报 › 农污抽检 / 故障登记」办理，此处只读展示
// T24：地图由 Leaflet 迁到 MapLibre 三维底座（components/map3d）。图层在 ready 后只建一次，之后只 setData；交互统一 bindInteraction。
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { DataTable, fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudChart, HudDropdown, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { MiniPager, RURAL_STATUS, STATUS_COLOR, pieOpt, barOpt, hgrad, dateLabel } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import './drainage.css'
import './drainage-hud.css'

const SIZE = 8
const rTag = s => <HudTag c={{ running: 'green', offline: 'yellow', fault: 'red' }[s] || 'gray'}>{RURAL_STATUS[s] || s}</HudTag>
const DEV_TAG = { running: ['green', '运行'], stopped: ['gray', '停机'], standby: ['gray', '待机'], fault: ['red', '故障'], maintain: ['yellow', '检修'], offline: ['gray', '离线'] }
const devTag = s => { const [c, t] = DEV_TAG[s] || ['gray', s]; return <HudTag c={c}>{t}</HudTag> }

// geo 行 [id,lng,lat,st,comp,name,code] → 点要素：运行站点小而淡，异常站点大而亮；出水超标用橙色描边
const ruralFeature = ([id, lng, lat, st, comp, name, code]) => pointFeature(lng, lat, {
  id, st, comp: !!comp, name: name || '', code: code || '', c: STATUS_COLOR[st] || '#8aa', sc: comp ? (STATUS_COLOR[st] || '#8aa') : '#ff8a3d',
  r: st === 'running' ? 3.5 : 5.5, sw: comp ? 1 : 2,
})

export default function Rural() {
  const m = useMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const stats = useApi(() => dapi.ruralStats(), [])
  const geo = useApi(() => dapi.ruralGeo(), [])
  const [f, setF] = useState({ town: '', status: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [only, setOnly] = useState('')
  const list = useApi(() => api.rural({ ...f, page, size: SIZE }), [f.town, f.status, page])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const fitted = useRef(false)
  const [rtab, setRtab] = useState('town')
  const vendors = useApi(() => dapi.ruralVendors(), [])
  const pick = r => { setSel(r); setPop(true) }
  const pickRef = useRef(pick); pickRef.current = pick

  // 图层只建一次（数据为空）：先建正常站点，再建异常站点，保证异常在上层；其后只 setData
  useEffect(() => {
    if (!ready || !map || !ml) return
    const pt = id => addPointLayer(map, id, { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: ['get', 'sw'], opacity: id === 'rural-ok' ? 0.65 : 0.95 })
    pt('rural-ok'); pt('rural-bad')
    // 选中环（空心）
    addPointLayer(map, 'sel-ring', { data: EMPTY_FC, color: '#ffffff', radius: 14, strokeColor: '#ffffff', strokeWidth: 2, opacity: 0 })
    const off = bindInteraction(map, ml, ['rural-bad', 'rural-ok'], {
      tip: f => { const p = f.properties; return `${p.name ? `<b>${escapeHtml(p.name)}</b>${p.code ? ` · ${escapeHtml(p.code)}` : ''}<br/>` : p.code ? `<b>${escapeHtml(p.code)}</b><br/>` : ''}${escapeHtml(RURAL_STATUS[p.st] || p.st)}${p.comp === true || p.comp === 'true' ? '' : '<br/><b style="color:#ff8a3d">出水超标</b>'}` },
      onClick: f => { dapi.ruralOne(f.properties.id).then(r => pickRef.current(r)).catch(() => {}) },
    })
    return () => off()
  }, [ready, map, ml])

  // 站点数据（按「显示」过滤）
  useEffect(() => {
    if (!ready || !map || !geo.data) return
    const rows = geo.data.filter(x => x[1] && x[2] && (!only || x[3] === only))
    setData(map, 'rural-ok', fc(rows.filter(x => x[3] === 'running').map(ruralFeature)))
    setData(map, 'rural-bad', fc(rows.filter(x => x[3] !== 'running').map(ruralFeature)))
    if (!fitted.current) {
      fitted.current = true
      m.fitPoints(geo.data.filter(x => x[1] && x[2]).map(x => [x[1], x[2]]))
    }
    // eslint-disable-next-line
  }, [ready, map, geo.data, only])

  // 选中环 + 定位
  useEffect(() => {
    if (!ready || !map) return
    if (!sel || sel.lat == null || sel.lng == null) { setData(map, 'sel-ring', EMPTY_FC); return }
    setData(map, 'sel-ring', fc([pointFeature(sel.lng, sel.lat, {})]))
    m.flyTo([sel.lng, sel.lat], Math.max(map.getZoom(), 13))
    // eslint-disable-next-line
  }, [sel, ready, map])

  const s = stats.data
  const n = k => s?.status?.find(x => x.k === k)?.n || 0
  const stO = useMemo(() => s && pieOpt(['running', 'offline', 'fault'].map(k => ({ name: RURAL_STATUS[k], value: n(k), itemStyle: { color: STATUS_COLOR[k] } })), { center: ['30%', '52%'] }), [s])
  const prO = useMemo(() => {
    if (!s) return null
    const o = barOpt(s.process.map(x => x.k), [{ name: '站点数', data: s.process.map(x => x.n), itemStyle: { color: hgrad('rgba(47,180,255,.2)', '#3ff2ff') }, barMaxWidth: 9, label: { show: true, position: 'right', color: '#cfe8ff', fontSize: 11 } }],
      { horizontal: true, grid: { left: 92, right: 34, top: 4, bottom: 4 } })
    o.xAxis = { ...o.xAxis, show: false }
    return o
  }, [s])

  const tcols = [
    { k: 'k', t: '镇街' }, { k: 'n', t: '站点', r: r => <span className="num">{r.n}</span> },
    { k: 'running', t: '运行', r: r => <span className="num t-ok">{r.running}</span> },
    { k: 'fault', t: '故障', r: r => <span className="num" style={{ color: r.fault ? 'var(--hud-danger)' : 'var(--hud-t3)' }}>{r.fault}</span> },
    { k: 'offline', t: '离线', r: r => <span className="num" style={{ color: r.offline ? 'var(--hud-warn)' : 'var(--hud-t3)' }}>{r.offline}</span> },
    { k: 'compliant', t: '达标率', r: r => <span className="num">{fmt(r.compliant / r.n * 100, 1)}%</span> },
  ]
  const vcols = [
    { k: 'vendor', t: '运维单位' },
    { k: 'online', t: '在线率', r: r => <span className="num">{fmt(r.online, 1)}%</span> },
    { k: 'passRate', t: '抽检', r: r => <span className="num">{fmt(r.passRate, 1)}%</span> },
    { k: 'respH', t: '响应', r: r => <span className="num" style={{ color: r.respH > 4 ? 'var(--hud-orange)' : undefined }}>{fmt(r.respH, 1)}h</span> },
    { k: 'fixH', t: '修复', r: r => <span className="num" style={{ color: r.fixH > 24 ? 'var(--hud-orange)' : undefined }}>{fmt(r.fixH, 1)}h</span> },
    { k: 'score', t: '得分', r: r => <><b className="num" style={{ color: r.score >= 85 ? 'var(--hud-ok)' : r.score >= 70 ? 'var(--hud-warn)' : 'var(--hud-danger)' }}>{fmt(r.score, 1)}</b> <HudTag c={r.score >= 85 ? 'green' : r.score >= 70 ? 'yellow' : 'red'}>{r.grade}</HudTag></> },
  ]
  const listItems = list.data ? list.data.list.map(r => ({
    id: r.id, r, lv: r.status === 'fault' ? 1 : !r.compliant ? 2 : r.status === 'offline' ? 3 : 4, tag: rTag(r.status),
    title: `${r.code} · ${r.name} · ${r.town} · ${r.process} · ${r.capacity} m³/d${r.compliant ? '' : ' · 出水超标'}`,
    time: `负荷 ${fmt(r.loadRate, 1)}%`,
  })) : null

  const left = <>
    <HudPanel title="运行状态" icon="activity" ext={<span className="num">{fmt(s?.total, 0)} 座</span>} style={{ flex: 'none', height: 190 }}>
      {stO ? <HudChart option={stO} /> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
    <HudPanel title="处理工艺" icon="layers" style={{ flex: 'none', height: 200 }}>
      {prO ? <HudChart option={prO} /> : s ? <div className="hud-empty">暂无工艺数据</div> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
    <HudPanel title={rtab === 'town' ? '镇街分布' : '运维单位考核'} icon={rtab === 'town' ? 'map' : 'users'}
      ext={<HudSeg items={[{ k: 'town', t: '镇街分布' }, { k: 'vendor', t: '运维考核' }]} value={rtab} onChange={setRtab} />} flex={1}>
      <div className="drh-scroll">
        {rtab === 'town'
          ? (s && !s.town?.length ? <div className="hud-empty">暂无镇街数据</div> : <DataTable columns={tcols} rows={s?.town} rowKey="k" selected={f.town} onRow={r => set('town', f.town === r.k ? '' : r.k)} />)
          : vendors.error ? <div className="hud-empty">{vendors.error}</div>
            : vendors.data && !vendors.data.length ? <div className="hud-empty">暂无运维单位</div>
              : <DataTable columns={vcols} rows={vendors.data} rowKey="vendor" />}
      </div>
      {rtab === 'town' ? <div className="drh-hint" style={{ flex: 'none', marginTop: 6 }}>点击镇街筛选右侧站点列表</div>
        : <div className="drh-hint" style={{ flex: 'none', marginTop: 6 }}>综合得分 = 在线率×0.3 + 抽检达标率×0.3 + 响应时效 20 分（≤2h 满分）+ 修复时效 20 分（≤12h 满分）</div>}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={`站点列表${f.town ? ' · ' + f.town : ''}`} icon="list" ext={list.data && <span className="num">{fmt(list.data.total, 0)} 座</span>} flex={1}>
      <div className="drh-bar">
        <HudDropdown value={f.status} onChange={v => set('status', v)} items={[{ k: '', t: '全部状态' }, ...Object.entries(RURAL_STATUS).map(([k, t]) => ({ k, t }))]} />
        {f.town && <button className="hud-btn ghost sm" onClick={() => set('town', '')}>清除镇街：{f.town}<Icon n="x" s={12} /></button>}
      </div>
      <div className="drh-scroll">
        {list.error ? <div className="hud-empty">{list.error}</div>
          : <HudAlertList items={listItems} onItem={a => pick(a.r)} empty="无符合条件的站点" />}
      </div>
      {list.data && <MiniPager page={page} size={SIZE} total={list.data.total} onChange={setPage} />}
    </HudPanel>
    <HudPanel title={sel ? sel.name : '站点详情'} icon="leaf" flex={1.25}>
      {sel ? <RuralDetail id={sel.id} /> : <div className="hud-empty">请在地图或列表中选择站点</div>}
    </HudPanel>
  </>

  return <HudStage bg={<Map3D m={m} />}>
    <HudCols left={left} right={right} />
    <div className="drh-mid">
      <HudKpis>
        <HudKpi k="站点总数" icon="leaf" v={s?.total} n={0} unit="座" sub={`总规模 ${fmt(s?.capacity, 0)} m³/d`} />
        <HudKpi k="运行" icon="play" v={s ? n('running') : null} n={0} unit="座" color="var(--hud-ok)" sub={`运行率 ${s && s.total ? fmt(n('running') / s.total * 100, 1) : '--'}%`} />
        <HudKpi k="故障 / 离线" icon="alert" v={s ? n('fault') : null} n={0} unit="座" color="var(--hud-danger)" glow={n('fault') ? 'danger' : undefined} sub={`离线 ${n('offline')} 座`} />
        <HudKpi k="出水达标率" kind="gauge" v={s && s.total ? s.compliant / s.total * 100 : null} pct={s && s.total ? s.compliant / s.total * 100 : null} unit="%" ringColor="var(--hud-ok)" sub={`超标 ${s ? s.total - s.compliant : '--'} 座`} />
        <HudKpi k="平均负荷率" icon="gauge" v={s?.avgLoad} n={1} unit="%" sub={`服务农户 ${fmt(s?.households, 0)} 户`} />
      </HudKpis>
      <div className="drh-row">
        <div className="drh-float"><div className="row"><span className="t-muted">显示</span>
          <HudSeg items={[{ k: '', t: '全部站点' }, ...Object.entries(RURAL_STATUS).map(([k, v]) => ({ k, t: '仅' + v }))]} value={only} onChange={setOnly} /></div></div>
        <span className="drh-hint" style={{ pointerEvents: 'none' }}>{fmt(geo.data?.length, 0)} 座站点 · WebGL 点位渲染</span>
      </div>
    </div>
    <div className="drh-bl drh-float"><div className="row">{Object.entries(RURAL_STATUS).map(([k, v]) => <span key={k} className="drh-lg"><i className="dot" style={{ background: STATUS_COLOR[k] }} />{v}</span>)}
      <span className="drh-lg"><i className="dot" style={{ border: '2px solid #ff8a3d', background: 'transparent' }} />出水超标</span></div></div>
    {sel && pop && <div className="hud-map-popup drh-pop">
      <div className="drh-pop-h"><span>{sel.name}</span>
        <span className="drh-x" onClick={() => setPop(false)} title="关闭"><Icon n="x" s={14} /></span></div>
      <div className="drh-bar" style={{ marginBottom: 0 }}>{rTag(sel.status)}{sel.compliant ? <HudTag c="green">出水达标</HudTag> : <HudTag c="orange">出水超标</HudTag>}
        {sel.town && <span className="t-muted">{sel.town} · {sel.process}</span>}</div>
      {sel.capacity != null && <HudKv cols={3} items={[
        { k: '规模', v: sel.capacity, unit: 'm³/d', n: 0 },
        { k: '服务农户', v: sel.households, unit: '户', n: 0 },
        { k: '负荷率', v: sel.loadRate, unit: '%', n: 1, color: sel.loadRate > 100 ? 'var(--hud-orange)' : undefined },
      ]} />}
    </div>}
  </HudStage>
}

// 站点详情（原抽屉改为右栏 HudPanel 内容）：基本信息 + 设备 / 抽检 / 故障记录
function RuralDetail({ id }) {
  const d = useApi(() => dapi.ruralDetail(id), [id])
  const [tab, setTab] = useState('dev')
  const st = d.data?.station
  if (d.error) return <div className="hud-empty">{d.error}</div>
  if (!st) return <div className="hud-skel" style={{ flex: 1, minHeight: 120 }} />
  const hh = (a, b) => b ? ((new Date(b) - new Date(a)) / 36e5).toFixed(1) + 'h' : '--'
  const items = tab === 'dev' ? d.data.devices.map(x => ({
    id: x.id, lv: x.status === 'fault' ? 1 : x.health < 75 ? 2 : x.health < 85 ? 3 : 4, tag: devTag(x.status),
    title: `${x.name} · ${x.category} · ${x.powerKw ?? x.powerKW} kW · 累计 ${fmt(x.runHours, 0)} h`, time: `健康 ${fmt(x.health, 1)}`,
  })) : tab === 'sample' ? d.data.samples.map(x => ({
    id: x.id, lv: x.pass ? 4 : 1, tag: x.pass ? <HudTag c="green">合格</HudTag> : <HudTag c="red">不合格</HudTag>,
    title: `${dateLabel(x.sampledAt)} · COD ${x.cod} · 氨氮 ${x.nh3} · 总磷 ${x.tp} · ${x.agency}`,
  })) : d.data.faults.map(x => ({
    id: x.id, lv: x.fixedAt ? 4 : 1, tag: x.fixedAt ? <HudTag c="green">已修复</HudTag> : <HudTag c="red">处理中</HudTag>,
    title: `${dateLabel(x.reportedAt)} · ${x.kind}`, time: `响应 ${hh(x.reportedAt, x.respondedAt)} · 修复 ${hh(x.reportedAt, x.fixedAt)}`,
  }))
  return <>
    <div className="drh-bar">{rTag(st.status)}{st.compliant ? <HudTag c="green">出水达标</HudTag> : <HudTag c="orange">出水超标</HudTag>}<span className="t-muted">{st.code} · 运维 {d.data.vendor}</span></div>
    <div style={{ flex: 'none' }}><HudKv cols={3} items={[
      { k: '镇街', v: st.town }, { k: '工艺', v: st.process }, { k: '设计规模', v: st.capacity, unit: 'm³/d', n: 0 },
      { k: '服务农户', v: st.households, unit: '户', n: 0 }, { k: '负荷率', v: st.loadRate, unit: '%', n: 1 },
      { k: '坐标', v: `${st.lng.toFixed(4)}, ${st.lat.toFixed(4)}` },
    ]} /></div>
    <div className="drh-bar" style={{ margin: '10px 0 8px' }}>
      <HudSeg items={[{ k: 'dev', t: `设备 ${d.data.devices.length}` }, { k: 'sample', t: `抽检 ${d.data.samples.length}` }, { k: 'fault', t: `故障 ${d.data.faults.length}` }]} value={tab} onChange={setTab} />
      <span className="drh-sp" /><span className="drh-hint">{tab === 'sample' ? '限值 COD 60 / 氨氮 8 / 总磷 1.5' : tab === 'fault' ? '近 90 天' : ''}</span></div>
    <div className="drh-scroll"><HudAlertList items={items} empty={tab === 'dev' ? '暂无设备' : tab === 'sample' ? '近 6 个月无抽检记录' : '无故障记录'} /></div>
    <div className="drh-bar" style={{ margin: '8px 0 0', gap: 16 }}>
      <HudDeepLink to="/biz/report/rural" params={{ id: st.id }} inline>农污抽检登记</HudDeepLink>
      <HudDeepLink to="/biz/report/fault" params={{ id: st.id }} inline>故障登记</HudDeepLink>
    </div>
  </>
}
