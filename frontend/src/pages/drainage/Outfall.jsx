// 排口溯源（T23 A 范式）：全屏排口 / 河道断面 / 溯源图层地图 + HUD 浮层。排口清单（晴天出流疑似混接突出）→ 水质曲线 → 污染溯源
// T24：地图由 Leaflet 迁到 MapLibre 三维底座（components/map3d）。图层在 ready 后只建一次，之后只 setData；交互统一 bindInteraction。
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudAiCard, HudChart, HudDropdown, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { MiniPager, aiProps, OUT_KIND, OUT_STATUS, barOpt, grad, PointSeries, hhRiskTag, permitTag } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { addPlainLine, lineFeature } from './geo3d'
import './drainage.css'
import './drainage-hud.css'

const SIZE = 9
const CLS_C = { 1: '#2ee6a6', 2: '#2ee6a6', 3: '#3ff2ff', 4: '#ffc53d', 5: '#ff8a3d', 6: '#ff4d4f' }
const scoreC = v => v >= 60 ? '#ff4d4f' : v >= 40 ? '#ff8a3d' : '#ffc53d'
const outColor = o => o.dryFlow ? '#ff4d4f' : o.kind === 'plant' ? '#b37feb' : '#3ff2ff'

export default function Outfall() {
  const m = useMap3D({ zoom: 11 })
  const { map, ml, ready } = m
  const stats = useApi(() => dapi.outfallStats(), [])
  const all = useApi(() => api.outfalls({ size: 500 }), [])
  const [f, setF] = useState({ kind: '', dry_flow: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const list = useApi(() => api.outfalls({ ...f, page, size: SIZE }), [f.kind, f.dry_flow, page])
  const pts = useApi(() => sel ? dapi.pointsByTarget('outfall', sel.id) : Promise.resolve([]), [sel?.id])
  const [ltab, setLtab] = useState('out')
  const rivers = useApi(() => dapi.riverSections(), [])
  const [sec, setSec] = useState(null)
  const secSer = useApi(() => sec ? dapi.riverSeries(sec.id) : Promise.resolve(null), [sec?.id])
  const [tr, setTr] = useState(null) // 溯源结果 { loading, data, err }
  const [sus, setSus] = useState(null)
  const allRef = useRef([]), riversRef = useRef([]), trRef = useRef(null), selRef = useRef(null), trIdRef = useRef(null)
  allRef.current = all.data?.list || []; riversRef.current = rivers.data?.list || []; trRef.current = tr; selRef.current = sel; trIdRef.current = tr?.id

  // 图层只建一次（数据为空），之后只 setData；交互统一 bindInteraction
  useEffect(() => {
    if (!ready || !map || !ml) return
    // 溯源管网（按追溯深度插值颜色，近→远 青→橙）
    addPlainLine(map, 'tr-lines', {
      color: ['interpolate', ['linear'], ['get', 'a'], 0, '#3ff2ff', 1, '#ff7a37'],
      width: ['interpolate', ['linear'], ['get', 'dia'], 0, 2, 600, 3.5, 1500, 6], opacity: 0.95, dash: [2, 1.6],
    })
    addPointLayer(map, 'secs', { data: EMPTY_FC, color: ['get', 'c'], radius: 6, strokeColor: '#ffffff', strokeWidth: 1.2, opacity: 0.95 })
    addPointLayer(map, 'outs', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: 1.2, opacity: 0.95 })
    addPointLayer(map, 'sus', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#ffffff', strokeWidth: 1.5, opacity: 0.95 })
    // 选中环（空心）
    addPointLayer(map, 'sel-ring', { data: EMPTY_FC, color: '#ffffff', radius: 16, strokeColor: '#ffffff', strokeWidth: 2, opacity: 0 })
    const offs = [
      bindInteraction(map, ml, ['outs'], {
        tip: f => { const o = f.properties; return `${escapeHtml(o.code)} · ${escapeHtml(OUT_KIND[o.kind] || o.kind)}<br/>受纳水体：${escapeHtml(o.river)} · DN${escapeHtml(o.diameter)}${o.dryFlow === true || o.dryFlow === 'true' ? '<br/><b style="color:#ff4d4f">晴天出流 · 疑似混接</b>' : ''}` },
        onClick: f => { const o = allRef.current.find(x => x.id === f.properties.id); if (o) setSel(o) },
      }),
      bindInteraction(map, ml, ['secs'], {
        tip: f => { const p = f.properties; return `<b>${escapeHtml(p.name)}</b><br/>当前 ${escapeHtml(p.class)}（目标 ${escapeHtml(p.target)}）${p.reach === true || p.reach === 'true' ? '' : ' <b style="color:#ff4d4f">未达标</b>'}<br/>COD ${escapeHtml(p.cod)} · 氨氮 ${escapeHtml(p.nh3)} · 总磷 ${escapeHtml(p.tp)} mg/L` },
        onClick: f => { const x = riversRef.current.find(v => v.id === f.properties.id); if (x) { setSec(x); setLtab('river') } },
      }),
      bindInteraction(map, ml, ['sus'], {
        tip: f => { const p = f.properties; return `<b>${escapeHtml(p.rank)}. ${escapeHtml(p.name)}</b><br/>${escapeHtml(p.industry)} · 可疑度 ${escapeHtml(p.score)}<br/>${escapeHtml(p.reasons)}` },
        onClick: f => { const x = trRef.current?.data?.suspects?.find(s => s.h.id === f.properties.hid); if (x) setSus(x) },
      }),
    ]
    return () => { offs.forEach(o => o()) }
  }, [ready, map, ml])

  // 排口：疑似混接红色突出（半径更大）
  useEffect(() => {
    if (!ready || !map || !all.data) return
    setData(map, 'outs', fc(all.data.list.filter(o => o.lng && o.lat).map(o => pointFeature(o.lng, o.lat, {
      id: o.id, code: o.code, kind: o.kind, river: o.river, diameter: o.diameter, dryFlow: !!o.dryFlow,
      c: outColor(o), sc: o.dryFlow ? '#ffffff' : '#021028', r: o.dryFlow ? 7 : 5,
    }))))
    m.fitPoints(all.data.list.filter(o => o.lng && o.lat).map(o => [o.lng, o.lat]))
    // eslint-disable-next-line
  }, [ready, map, all.data])

  // 河道断面（颜色 = 当前水质类别）
  useEffect(() => {
    if (!ready || !map || !rivers.data) return
    setData(map, 'secs', fc(rivers.data.list.filter(x => x.lng && x.lat).map(x => pointFeature(x.lng, x.lat, {
      id: x.id, name: x.name, class: x.class, target: x.target, reach: !!x.reach, cod: x.cod, nh3: x.nh3, tp: x.tp, c: CLS_C[x.cls] || '#8aa',
    }))))
  }, [ready, map, rivers.data])

  const runTrace = o => {
    setTr({ loading: true, id: o.id }); setSus(null)
    dapi.outfallTrace(o.id).then(d => setTr(t => t?.id === o.id ? { data: d, id: o.id } : t)).catch(e => setTr(t => t?.id === o.id ? { err: e.message, id: o.id } : t))
  }

  // 溯源图层：反向上游管网（按追溯深度渐变）+ 可疑排水户（原 d.lines = [,,dia,dep,c]，c = [x1,y1,x2,y2]）
  useEffect(() => {
    if (!ready || !map) return
    const d = tr?.data
    if (!d) { setData(map, 'tr-lines', EMPTY_FC); setData(map, 'sus', EMPTY_FC); return }
    const maxD = Math.max(1, ...d.lines.map(x => x[3]))
    setData(map, 'tr-lines', fc(d.lines.map(([, , dia, dep, c]) => lineFeature([[c[0], c[1]], [c[2], c[3]]], { dia, a: dep / maxD }))))
    setData(map, 'sus', fc(d.suspects.filter(x => x.h.lng && x.h.lat).map((x, i) => pointFeature(x.h.lng, x.h.lat, {
      hid: x.h.id, rank: i + 1, name: x.h.name, industry: x.h.industry, score: Math.round(x.score), reasons: x.reasons.join('；'),
      c: scoreC(x.score), r: i < 3 ? 8 : 5,
    }))))
    const ps = d.lines.flatMap(([, , , , c]) => [[c[0], c[1]], [c[2], c[3]]]).concat(d.suspects.filter(x => x.h.lng && x.h.lat).map(x => [x.h.lng, x.h.lat]), [[d.outfall.lng, d.outfall.lat]])
    m.fitPoints(ps)
    // eslint-disable-next-line
  }, [ready, map, tr?.data])

  useEffect(() => { if (map && sus) m.flyTo([sus.h.lng, sus.h.lat], Math.max(map.getZoom(), 16)) /* eslint-disable-next-line */ }, [sus, map])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }

  // 选中环 + 定位
  useEffect(() => {
    if (!ready || !map) return
    if (!sel) { setData(map, 'sel-ring', EMPTY_FC); return }
    setData(map, 'sel-ring', fc([pointFeature(sel.lng, sel.lat, {})]))
    if (!trIdRef.current || trIdRef.current !== sel.id) m.flyTo([sel.lng, sel.lat], Math.max(map.getZoom(), 14))
    // eslint-disable-next-line
  }, [sel, ready, map])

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
      legend: { top: 0, left: 'center', itemWidth: 12, itemHeight: 8 },
      xAxis: { type: 'time', axisLabel: { fontSize: 10, formatter: '{MM}-{dd}' } },
      yAxis: [{ type: 'value', name: 'COD' }, { type: 'value', name: '氨氮/总磷', splitLine: { show: false } }],
      series: [
        { name: 'COD', type: 'line', showSymbol: false, smooth: true, data: d.series.map(x => [x.ts, x.cod]), lineStyle: { color: '#3ff2ff' },
          markLine: { silent: true, symbol: 'none', lineStyle: { color: '#ffc53d', type: 'dashed' }, label: { color: '#ffc53d', formatter: 'Ⅳ类 30' }, data: [{ yAxis: 30 }] } },
        { name: '氨氮', type: 'line', yAxisIndex: 1, showSymbol: false, smooth: true, data: d.series.map(x => [x.ts, x.nh3]), lineStyle: { color: '#2ee6a6' } },
        { name: '总磷', type: 'line', yAxisIndex: 1, showSymbol: false, smooth: true, data: d.series.map(x => [x.ts, x.tp]), lineStyle: { color: '#b37feb' } },
      ],
    }
  }, [secSer.data])

  const outItems = list.data ? list.data.list.map(r => ({
    id: r.id, r, lv: r.dryFlow ? 1 : r.status !== 'normal' ? 3 : 4,
    tag: r.dryFlow ? <HudTag c="red">疑似混接</HudTag> : r.status === 'normal' ? <HudTag c="green">正常</HudTag> : <HudTag c="yellow">{OUT_STATUS[r.status] || r.status}</HudTag>,
    title: `${r.code} · ${OUT_KIND[r.kind] || r.kind} · ${r.river} · DN${r.diameter}`,
    time: r.dryFlow ? '晴天出流' : '',
  })) : null
  const secItems = rivers.data ? rivers.data.list.map(x => ({
    id: x.id, x, lv: x.reach ? 4 : x.cls >= 5 ? 1 : 2,
    tag: <HudTag c={x.reach ? 'green' : 'red'}>{x.class}</HudTag>,
    title: `${x.name} · 目标 ${x.target} · COD ${x.cod} · 氨氮 ${x.nh3} · 总磷 ${x.tp}`,
    time: x.reach ? '达标' : '超标',
  })) : null
  const backToList = () => { setTr(null); setSus(null); all.data && m.fitPoints(all.data.list.filter(o => o.lng && o.lat).map(o => [o.lng, o.lat])) }

  const left = <>
    <HudPanel title="河道排口分布" icon="chart" ext={<span className="num">{s?.river?.length ?? '--'} 条河道</span>} style={{ flex: 'none', height: 250 }}>
      {riverO ? <HudChart option={riverO} /> : s ? <div className="hud-empty">暂无排口数据</div> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
    <HudPanel title="河道断面水质" icon="wave" ext={rivers.data && <span className="num">达标 {rivers.data.reach}/{rivers.data.total}</span>} flex={1}>
      <div className="drh-scroll">
        {rivers.error ? <div className="hud-empty">{rivers.error}</div>
          : <HudAlertList items={secItems} onItem={a => { setSec(a.x); setLtab('river'); map && m.flyTo([a.x.lng, a.x.lat], Math.max(map.getZoom(), 13)) }} empty="暂无河道断面" />}
      </div>
    </HudPanel>
    <HudPanel title={sec ? `${sec.name} · 近 7 天水质` : '断面水质趋势'} icon="flask" style={{ flex: 'none', height: 230 }}>
      {!sec ? <div className="hud-empty">选择断面查看近 7 天水质</div> : secO ? <HudChart option={secO} />
        : secSer.error ? <div className="hud-empty">{secSer.error}</div> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
  </>

  const right = tr ? <>
    <HudPanel title={`污染溯源 · ${tr.data?.outfall?.code || sel?.code || ''}`} icon="route"
      ext={<button className="hud-btn ghost sm" onClick={backToList}><Icon n="chevLeft" s={13} />返回清单</button>} flex={1}>
      {tr.loading && <><div className="drh-hint" style={{ flex: 'none' }}>沿管网反向追溯上游中…</div><div className="hud-skel" style={{ height: 140 }} /></>}
      {tr.err && <div className="hud-empty">{tr.err}</div>}
      {tr.data && <>
        <HudAiCard {...aiProps(tr.data.ai)} style={{ flex: 'none' }}>
          <div className="drh-hint">溯源结论供排查参考，现场核实后再采取执法/整改措施</div>
        </HudAiCard>
        <div style={{ flex: 'none', margin: '10px 0' }}>
          <HudKv cols={4} items={[
            { k: '上游管段', v: tr.data.segments, unit: '段', n: 0 },
            { k: '上游管长', v: tr.data.lengthKm, unit: 'km', n: 2 },
            { k: '上游检查井', v: tr.data.manholes, unit: '座', n: 0 },
            { k: '关联排水户', v: tr.data.households, unit: '户', n: 0, color: 'var(--hud-warn)' },
            { k: '周边疑似混接', v: tr.data.nearHouseholds, unit: '户', n: 0 },
            { k: '排口水质', v: tr.data.qualityOver ? '超限' : '正常', color: tr.data.qualityOver ? 'var(--hud-danger)' : 'var(--hud-ok)' },
            { k: '晴天出流', v: tr.data.outfall.dryFlow ? '有' : '无', color: tr.data.outfall.dryFlow ? 'var(--hud-danger)' : undefined },
          ]} />
        </div>
        <div className="drh-bar" style={{ marginBottom: 6 }}><b style={{ color: 'var(--hud-t1)', fontSize: 13 }}>可疑排水户排序</b><span className="drh-sp" /><span className="drh-hint">点击定位 · 地图颜色越暖=追溯越远</span></div>
        <div className="drh-scroll">
          <HudAlertList items={tr.data.suspects.map((x, i) => ({
            id: x.h.id, x, lv: x.score >= 60 ? 1 : x.score >= 40 ? 2 : 3,
            tag: <HudTag c={x.score >= 60 ? 'red' : x.score >= 40 ? 'orange' : 'yellow'}>No.{i + 1}</HudTag>,
            title: `${x.h.name} · ${x.h.industry} · ${x.reasons.join('；')}`,
            time: `可疑度 ${Math.round(x.score)}`,
          }))} onItem={a => setSus(a.x)} empty="上游未发现登记排水户，建议排查私接混接点" />
        </div>
      </>}
    </HudPanel>
  </> : <>
    <HudPanel title="排口清单" icon="list" ext={list.data && <span className="num">{fmt(list.data.total, 0)} 个</span>} flex={1}>
      <div className="drh-bar">
        <HudDropdown value={f.kind} onChange={v => set('kind', v)} items={[{ k: '', t: '全部类型' }, ...Object.entries(OUT_KIND).map(([k, t]) => ({ k, t }))]} />
        <HudSeg items={[{ k: '', t: '全部' }, { k: '1', t: '仅看疑似混接' }]} value={f.dry_flow} onChange={v => set('dry_flow', v)} />
      </div>
      <div className="drh-scroll">
        {list.error ? <div className="hud-empty">{list.error}</div>
          : <HudAlertList items={outItems} onItem={a => setSel(a.r)} empty="无符合条件的排口" />}
      </div>
      {list.data && <MiniPager page={page} size={SIZE} total={list.data.total} onChange={setPage} />}
    </HudPanel>
    <HudPanel title={sel ? `${sel.code} 水质监测（近72小时）` : '排口水质监测'} icon="drop"
      ext={sel && <><span>{sel.river} · {OUT_KIND[sel.kind]}</span><button className="hud-btn sm" onClick={() => runTrace(sel)}><Icon n="route" s={13} />溯源分析</button></>} style={{ flex: 'none', height: 330 }}>
      {!sel ? <div className="hud-empty">点击地图或清单中的排口查看</div> : <>
        {sel.dryFlow && <div className="drh-hint" style={{ flex: 'none', color: 'var(--hud-danger)', display: 'flex', gap: 6, alignItems: 'flex-start', marginBottom: 6 }}>
          <Icon n="alert" s={14} />晴天有出流，疑似存在雨污混接，建议点击右上角「溯源分析」沿上游管网排查</div>}
        <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}><PointSeries points={pts.data} empty="该排口未安装水质在线监测" /></div>
      </>}
    </HudPanel>
  </>

  return <HudStage bg={<Map3D m={m} />}>
    <HudCols left={left} right={right} />
    <div className="drh-mid">
      <HudKpis>
        <HudKpi k="排口总数" icon="drop" v={s?.total} n={0} unit="个" sub={`雨水 ${k('rain')} · 溢流 ${k('cso')} · 厂区 ${k('plant')}`} />
        <HudKpi k="晴天出流（疑似混接）" icon="alert" v={s?.dryFlow} n={0} unit="个" color="var(--hud-danger)" glow={s?.dryFlow ? 'danger' : undefined} sub={s && s.total ? `占比 ${fmt(s.dryFlow / s.total * 100, 1)}%` : ''} />
        <HudKpi k="水质超限排口" icon="flask" v={s?.qualityOver} n={0} unit="个" color="var(--hud-orange)" />
        <HudKpi k="淤堵 / 破损" icon="wrench" v={s ? (s.status?.find(x => x.k === 'silted')?.n || 0) : null} n={0} unit="个" sub={`破损 ${s?.status?.find(x => x.k === 'damaged')?.n || 0} 个`} />
        <HudKpi k="断面达标率" kind="gauge" v={rivers.data?.total ? rivers.data.reach / rivers.data.total * 100 : null} pct={rivers.data?.total ? rivers.data.reach / rivers.data.total * 100 : null} unit="%" ringColor="var(--hud-ok)" sub={rivers.data ? `${rivers.data.reach}/${rivers.data.total} 个断面` : ''} />
      </HudKpis>
    </div>
    <div className="drh-bl drh-float"><div className="row">
      <span className="drh-lg"><i className="dot" style={{ background: '#3ff2ff', borderRadius: 1 }} />雨水/溢流排口</span>
      <span className="drh-lg"><i className="dot" style={{ background: '#b37feb', borderRadius: 1 }} />厂区排口</span>
      <span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f', borderRadius: 1 }} />晴天出流·疑似混接</span>
      <span className="drh-lg"><i className="dot" style={{ background: '#ffc53d' }} />河道断面（颜色=水质类别）</span>
      {tr?.data && <span className="drh-lg"><i style={{ background: 'linear-gradient(90deg,#3ff2ff,#ff7a37)' }} />溯源管网（近→远）</span>}</div></div>
    {sus && <div className="hud-map-popup drh-pop">
      <div className="drh-pop-h"><span>{sus.h.name}</span>
        <span className="drh-x" onClick={() => setSus(null)} title="关闭"><Icon n="x" s={14} /></span></div>
      <div className="drh-bar" style={{ marginBottom: 0 }}><span className="t-muted">{sus.h.industry} · {sus.h.level}</span>{hhRiskTag(sus.h.risk)}{permitTag(sus.h.permit)}
        <span className="drh-sp" /><b className="num" style={{ color: scoreC(sus.score), fontSize: 18 }}>{Math.round(sus.score)}</b></div>
      <div className="drh-bar" style={{ marginBottom: 0 }}>{sus.reasons.map(r => <HudTag key={r} c="orange">{r}</HudTag>)}</div>
      <HudDeepLink to="/biz/archive/household" params={{ id: sus.h.id }}>排水户档案 · 去业务系统办理</HudDeepLink>
    </div>}
  </HudStage>
}
