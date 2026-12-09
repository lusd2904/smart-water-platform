// 防汛排涝（T23 C 范式）：顶部 KPI + 面板网格。降雨监测 → 易涝点积水（实时 / 过程回放 / 情景推演）→ 预案启动、应急资源、积水预警
// T24：面板内嵌地图由 Leaflet 迁到 MapLibre 三维底座（components/map3d，Map3D 嵌入 drh-mapwrap）。
// 图层在 ready 后只建一次，之后只 setData；易涝点 = circle（交互 / 2D）+ extrusion 柱（3D，高度 = 积水深度）。
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudRankBar, HudAiCard, HudChart, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { dapi } from './api'
import { grad, aiProps, useToast, tsLabel, DEPTH_COLOR, depthLevel, LEVEL_NAME, LEVEL_COLOR } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addPointLayer, addExtrusionLayer, bindInteraction, setData, fc, pointFeature, circlePolygon, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import './drainage.css'
import './drainage-hud.css'

const RES_COLOR = '#7dd3fc'
const SCEN = [[30, 2], [50, 2], [80, 3], [120, 3]]
const LV_TAG = { 1: 'red', 2: 'orange', 3: 'amber', 4: 'cyan' }
const LAUNCH_ST = { draft: ['gray', '待确认'], confirmed: ['red', '已启动'], cancelled: ['gray', '已撤销'], closed: ['green', '已解除'] }
const PUMP_ST = { running: '运行', standby: '待机', fault: '故障', maintain: '检修', stopped: '停机' }
// 3D 柱：每 1cm 积水 = 25m 柱高，半径 160m（z≈10.5 下可见）
const COL_SCALE = 25, COL_RADIUS_M = 160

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
  const m = useMap3D({ zoom: 10.5 })
  const { map, ml, ready } = m
  const ptsRef = useRef([]), depthRef = useRef({})

  const o = ov.data, r = rp.data
  ptsRef.current = o?.points || []
  // 回放默认定位到 7 日内雨强峰值时刻
  useEffect(() => {
    if (!r || idx != null) return
    let mx = 0
    r.rain.forEach((v, i) => { if (v > r.rain[mx]) mx = i })
    setIdx(mx)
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
    const dm = {}
    if (!o) return dm
    if (mode === 'now') o.points.forEach(p => dm[p.id] = p.depth)
    else if (mode === 'replay' && r && idx != null) o.points.forEach(p => dm[p.id] = r.depth[p.id]?.[idx] ?? 0)
    else if (mode === 'predict' && pred?.data) pred.data.points.forEach(p => dm[p.id] = p.depth)
    return dm
  }, [o, r, idx, mode, pred])
  depthRef.current = depthOf

  // 图层只建一次（数据为空），之后只 setData；hover / 点击统一 bindInteraction
  useEffect(() => {
    if (!ready || !map || !ml) return
    addPointLayer(map, 'zone-risk', { data: EMPTY_FC, color: ['get', 'c'], radius: 28, opacity: 0.16, strokeColor: ['get', 'c'], strokeWidth: 1 })
    addExtrusionLayer(map, 'flood-col', { data: EMPTY_FC, heightProp: 'h', scale: COL_SCALE, color: ['get', 'c'], opacity: 0.8 })
    addPointLayer(map, 'flood-pts', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#ffffff', strokeWidth: ['get', 'sw'], opacity: 0.92 })
    addPointLayer(map, 'res', { data: EMPTY_FC, color: RES_COLOR, radius: 5, strokeColor: '#ffffff', strokeWidth: 1.5, opacity: 1 })
    const offs = [
      bindInteraction(map, ml, ['flood-pts'], {
        tip: f => {
          const p = ptsRef.current.find(x => x.id === f.properties.id); if (!p) return null
          const d = depthRef.current[p.id] || 0, lv = depthLevel(d)
          return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.plant)}）<br/>积水 <b style='color:${DEPTH_COLOR[lv]}'>${fmt(d, 1)} cm</b> · 历史最大 ${escapeHtml(p.histMax)} cm<br/>关联泵站：${escapeHtml(p.pumpName || '--')}`
        },
        onClick: f => { const p = ptsRef.current.find(x => x.id === f.properties.id); if (p) setSelPt(p) },
      }),
      bindInteraction(map, ml, ['res'], {
        tip: f => { const x = f.properties; return `${escapeHtml(x.name)}<br/>${escapeHtml(x.kind)} · ${escapeHtml(fmt(+x.qty, 0))}${escapeHtml(x.unit)} · ${escapeHtml(x.status)}` },
      }),
    ]
    return () => offs.forEach(f => f())
  }, [ready, map, ml])

  // 应急资源（防汛物资不上图）+ 初始定位
  useEffect(() => {
    if (!ready || !map || !o) return
    setData(map, 'res', fc(o.resources.filter(x => x.kind !== '防汛物资' && x.lng && x.lat).map(x => pointFeature(x.lng, x.lat, { name: x.name, kind: x.kind, qty: x.qty, unit: x.unit, status: x.status }))))
    const fit = () => { map.resize(); m.fitPoints(o.points.filter(p => p.lng && p.lat).map(p => [p.lng, p.lat]), { pad: [40, 40, 40, 40], maxZoom: 14 }) }
    fit(); const t = setTimeout(fit, 400)
    return () => clearTimeout(t)
    // eslint-disable-next-line
  }, [ready, map, o])

  // 易涝点（深度着色 + 柱高 = 积水深度）+ 推演片区风险圈
  useEffect(() => {
    if (!ready || !map || !o) return
    const ps = o.points.filter(p => p.lng && p.lat)
    setData(map, 'flood-pts', fc(ps.map(p => {
      const d = depthOf[p.id] || 0, lv = depthLevel(d)
      return pointFeature(p.lng, p.lat, { id: p.id, c: DEPTH_COLOR[lv], r: 4 + Math.min(12, d / 4), sw: selPt?.id === p.id ? 2.5 : 1 })
    })))
    setData(map, 'flood-col', fc(ps.filter(p => (depthOf[p.id] || 0) > 0.5).map(p => circlePolygon(p.lng, p.lat, COL_RADIUS_M, { id: p.id, h: depthOf[p.id] || 0, c: DEPTH_COLOR[depthLevel(depthOf[p.id] || 0)] }))))
    setData(map, 'zone-risk', mode === 'predict' && pred?.data
      ? fc(pred.data.zones.filter(z => z.level !== '低' && z.lng && z.lat).map(z => pointFeature(z.lng, z.lat, { c: z.level === '高' ? '#ff4d4f' : '#ff8a3d' })))
      : EMPTY_FC)
  }, [ready, map, o, depthOf, selPt?.id, mode, pred])

  const curTs = r && idx != null ? r.ts[idx] : null
  const rainO = useMemo(() => r && {
    grid: { left: 36, right: 40, top: 34, bottom: 24 }, tooltip: { trigger: 'axis' },
    legend: { top: 0, left: 'center', itemWidth: 12, itemHeight: 8 },
    xAxis: { type: 'category', data: r.ts.map(tsLabel), axisLabel: { fontSize: 10, interval: 23, formatter: v => v.slice(0, 5) } },
    yAxis: [{ type: 'value', name: 'mm/h' }, { type: 'value', name: 'cm', splitLine: { show: false } }],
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
  const modeTxt = { now: '实时', replay: curTs ? '回放 ' + tsLabel(curTs) : '回放', predict: '推演' }[mode]
  // 写操作①：启动防汛预案（生成启动单草稿）
  const launch = lv => {
    if (!window.confirm(`确认生成${LEVEL_NAME[lv]}防汛预案启动单？（草稿，需防汛指挥人工确认）`)) return
    const reason = mode === 'predict' && pred?.data ? pred.data.ai.conclusion : `${modeTxt}：面雨量 ${fmt(curRain, 1)} mm/h，积水>27cm ${cntL('red')} 处、15–27cm ${cntL('yellow')} 处`
    dapi.floodLaunch(lv, reason).then(x => { say(`已生成${LEVEL_NAME[lv]}预案启动单 ${x.batch}（覆盖 ${x.plants} 个厂站片区），待人工确认`); setLver(v => v + 1) })
      .catch(e => say('启动失败：' + e.message, true))
  }
  // 写操作②：确认启动 / 撤销 / 解除
  const setLaunch = (batch, st) => dapi.floodLaunchUpdate(batch, st).then(() => { say({ confirmed: '预案已确认启动', cancelled: '启动单已撤销', closed: '预案已解除' }[st]); setLver(v => v + 1) }).catch(e => say(e.message, true))

  const planItems = o ? [...o.plans].reverse().map(p => ({
    id: p.level, p, lv: p.level, tag: <HudTag c={LV_TAG[p.level]}>{LEVEL_NAME[p.level]}</HudTag>,
    title: `${p.name} · 雨强≥${p.rain}mm/h 或 ≥${p.points}处积水>${p.depth}cm${p.action ? ' · ' + p.action : ''}`,
    time: sugLevel === p.level ? '建议' : '',
  })) : null
  const launchItems = launches.data ? launches.data.slice(0, 4).map(x => {
    const [c, t] = LAUNCH_ST[x.status] || ['gray', x.status]
    return { id: x.batch, x, lv: x.status === 'confirmed' ? 1 : x.status === 'draft' ? 2 : 4, tag: <HudTag c={c}>{t}</HudTag>, title: `${LEVEL_NAME[x.level]} · ${x.batch} · ${x.issuer}` }
  }) : null
  const alertItems = o ? alerts.map(p => ({
    id: p.id, p, lv: p.d > 27 ? 1 : 2, tag: <HudTag c={p.d > 27 ? 'red' : 'yellow'}>{p.d > 27 ? '红色' : '黄色'}</HudTag>,
    title: `${p.name} · ${p.plant} · 关联泵站 ${p.pumpName || '--'}`, time: `${fmt(p.d, 1)} cm`,
  })) : null
  const res = o?.resSum || {}

  return <div className='drh-c'>
    {toast}
    <HudKpis>
      <HudKpi k='近 1h 面雨量' icon='cloudRain' v={o?.rain.last1h} n={1} unit='mm' sub={`雨量站 ${o?.rain.stations ?? '--'} 座`} />
      <HudKpi k='累计雨量' icon='drop' kind='dual' sv={[{ k: '24h 累计', v: o?.rain.cum24h, unit: 'mm' }, { k: '72h 累计', v: o?.rain.cum72h, unit: 'mm' }]} />
      <HudKpi k='7 日最大雨强' icon='trendUp' v={o?.rain.peak} n={1} unit='mm/h' color='var(--hud-warn)' />
      <HudKpi k={`积水 >27cm（${modeTxt}）`} icon='alert' v={o ? cntL('red') : null} n={0} unit='处' color='var(--hud-danger)' glow={o && cntL('red') ? 'danger' : undefined}
        sub={`15–27cm ${o ? cntL('yellow') : '--'} 处 · 共 ${pts.length} 个易涝点`} />
      <HudKpi k='建议预案' icon='shield' v={o ? (sugLevel ? LEVEL_NAME[sugLevel] : '未达条件') : null} color={sugLevel ? LEVEL_COLOR[sugLevel] : 'var(--hud-ok)'}
        glow={sugLevel && sugLevel <= 2 ? 'danger' : sugLevel ? 'warn' : undefined} sub={modeTxt} />
    </HudKpis>
    <div className='drh-grid' style={{ gridTemplateColumns: '420px minmax(0,1fr) 440px' }}>
      <div className='drh-col'>
        <HudPanel title='降雨过程（近 7 日）' icon='cloudRain' ext={<span>点击柱条跳转回放时刻</span>} flex={1}>
          {ov.error ? <div className='hud-empty'>{ov.error}</div> : rainO ? <HudChart option={rainO} onClick={onChartClick} />
            : rp.error ? <div className='hud-empty'>{rp.error}</div> : <div className='hud-skel' style={{ flex: 1 }} />}
        </HudPanel>
        <HudPanel title='降雨雷达' icon='target' ext={<HudTag c='gray'>接入预留</HudTag>} style={{ flex: 'none' }}>
          <div className='drh-hint'>雷达回波 / 短临预报：0–2h 分区雨量（二期接入气象雷达）。当前以雨量站实测驱动推演。</div>
        </HudPanel>
        <HudPanel title='内涝风险推演' icon='layers' ext={<span>降雨情景</span>} flex={1.3}>
          <div className='drh-bar'>
            <HudSeg items={SCEN.map(([a, b], i) => ({ k: i, t: `${a}mm/${b}h` }))} value={mode === 'predict' ? scen : -1} onChange={k => { setMode('predict'); setPlay(false); runPred(k) }} />
          </div>
          {mode !== 'predict' && <div className='hud-empty'>选择降雨情景，推演各片区内涝风险与易涝点积水</div>}
          {mode === 'predict' && pred?.loading && <div className='hud-skel' style={{ height: 120 }} />}
          {mode === 'predict' && pred?.err && <div className='hud-empty'>{pred.err}</div>}
          {mode === 'predict' && pred?.data && <div className='drh-scroll' style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <HudAiCard {...aiProps(pred.data.ai)} style={{ flex: 'none' }} />
            <HudRankBar items={pred.data.zones.map(z => ({ id: z.zoneId, name: z.zone, v: z.score, c: z.level === '高' ? 'danger' : z.level === '中' ? 'warn' : 'ok' }))} n={0} limit={6} empty='无片区推演结果' />
          </div>}
        </HudPanel>
      </div>

      <HudPanel title='易涝点积水一张图' icon='map' noPad flex={1}
        ext={<span>{modeTxt} · &gt;27cm <b className='num t-danger'>{cntL('red')}</b> · 15–27cm <b className='num' style={{ color: 'var(--hud-warn)' }}>{cntL('yellow')}</b> · 共 {pts.length} 个易涝点</span>}>
        <div className='drh-mapwrap'>
          <Map3D m={m} right={12} bottom={-40}>
            <div className='drh-ovl tl drh-float'><div className='row'><span className='t-muted'>视图</span>
              <HudSeg items={[{ k: 'now', t: '实时' }, { k: 'replay', t: '过程回放' }, { k: 'predict', t: '情景推演' }]} value={mode} onChange={v => { setMode(v); setPlay(false) }} /></div></div>
            <div className='drh-ovl tr drh-float'><div className='row'>
              {['red', 'yellow', 'blue', 'none'].map(k => <span key={k} className='drh-lg'><i className='dot' style={{ background: DEPTH_COLOR[k] }} />{{ red: '>27cm', yellow: '15–27cm', blue: '0.5–15cm', none: '无积水' }[k]}</span>)}
              <span className='drh-lg'><i className='dot' style={{ background: RES_COLOR }} />应急资源</span>
              <span className='t-muted'>柱高=积水深度</span></div></div>
            {mode === 'replay' && r && <div className='drh-ovl bc drh-float'><div className='row' style={{ flexWrap: 'nowrap' }}>
              <button className='hud-btn sm' onClick={() => setPlay(p => !p)}><Icon n={play ? 'pause' : 'play'} s={13} />{play ? '暂停' : '播放'}</button>
              <input className='drh-range' type='range' min={0} max={r.ts.length - 1} value={idx ?? 0} onChange={e => { setPlay(false); setIdx(+e.target.value) }} />
              <span className='num t-cyan' style={{ minWidth: 86 }}>{curTs && tsLabel(curTs)}</span>
              <span className='t-muted' style={{ whiteSpace: 'nowrap' }}>面雨量 <b className='num t-cyan'>{fmt(r.rain[idx], 1)}</b> mm/h</span>
            </div></div>}
          </Map3D>
        </div>
      </HudPanel>

      <div className='drh-col'>
        <HudPanel title='防汛预案' icon='shield' ext={sugLevel ? <span style={{ color: LEVEL_COLOR[sugLevel] }}>{modeTxt} · 建议启动 {LEVEL_NAME[sugLevel]}</span> : <span>{modeTxt} · 未达启动条件</span>} flex={1.25}>
          <div className='drh-scroll'>
            {ov.error ? <div className='hud-empty'>{ov.error}</div>
              : <HudAlertList items={planItems} empty='暂无预案配置'
                act={a => <button className={'hud-btn sm' + (sugLevel === a.p.level ? ' danger' : ' ghost')} onClick={() => launch(a.p.level)}>生成启动单</button>} />}
            <div className='drh-hint' style={{ margin: '8px 0 6px' }}>启动单为草稿，需防汛指挥人工确认；近期启动记录：</div>
            {launches.error ? <div className='hud-empty'>{launches.error}</div>
              : <HudAlertList items={launchItems} empty='暂无启动记录，在上方预案点「生成启动单」后于此确认' act={a => a.x.status === 'draft'
                ? <><button className='hud-btn sm' onClick={() => setLaunch(a.x.batch, 'confirmed')}>确认启动</button> <button className='hud-btn ghost sm' onClick={() => setLaunch(a.x.batch, 'cancelled')}>撤销</button></>
                : a.x.status === 'confirmed' ? <button className='hud-btn ghost sm' onClick={() => setLaunch(a.x.batch, 'closed')}>解除</button> : null} />}
          </div>
        </HudPanel>
        <HudPanel title='应急资源' icon='box' ext={<span>待命</span>} style={{ flex: 'none' }}>
          {!o ? <div className='hud-skel' style={{ height: 90 }} /> : <HudKv cols={4} items={[
            { k: '移动泵车', v: res['移动泵车'] || 0, unit: '台', n: 0 },
            { k: '抢险队伍', v: res['抢险队伍'] || 0, unit: '支', n: 0 },
            { k: '抢险人员', v: res['抢险人员'] || 0, unit: '人', n: 0 },
            { k: '发电车', v: res['发电车'] || 0, unit: '台', n: 0 },
            { k: '防汛沙袋', v: (res['防汛物资'] || 0) / 1000, unit: '千袋', n: 1 },
            ...(o.rainPumps || []).map(x => ({ k: `雨水泵站·${PUMP_ST[x.k] || x.k}`, v: x.n, unit: `座 / ${fmt(x.v, 0)}m³/h`, n: 0, color: x.k === 'fault' ? 'var(--hud-danger)' : undefined })),
          ]} />}
        </HudPanel>
        <HudPanel title='积水预警' icon='alert' ext={<span>{modeTxt}</span>} flex={1}>
          {selPt && <div style={{ flex: 'none', marginBottom: 8 }}>
            <div className='drh-pop-h' style={{ marginBottom: 6 }}><span>{selPt.name}</span><span className='drh-x' onClick={() => setSelPt(null)} title='关闭'><Icon n='x' s={14} /></span></div>
            <HudKv cols={3} items={[
              { k: '当前积水', v: depthOf[selPt.id], unit: 'cm', n: 1, color: DEPTH_COLOR[depthLevel(depthOf[selPt.id] || 0)] },
              { k: '7日最大', v: selPt.max7d, unit: 'cm', n: 1 }, { k: '历史最大', v: selPt.histMax, unit: 'cm', n: 0 },
              { k: '关联泵站', v: selPt.pumpName || '--' }, { k: '不透水率', v: selPt.imperv != null ? selPt.imperv * 100 : null, unit: '%', n: 0 },
            ]} />
          </div>}
          <div className='drh-scroll'>
            <HudAlertList items={alertItems} onItem={a => { setSelPt(a.p); map && m.flyTo([a.p.lng, a.p.lat], 14) }} empty='当前视图无积水超 15cm 的易涝点' />
            {o?.levelOver?.length > 0 && <div className='drh-hint' style={{ marginTop: 6 }}>另有 {o.levelOver.length} 个检查井液位超限（实时）</div>}
          </div>
          <HudDeepLink to='/biz/work/alarms'>预警处置 · 去业务系统办理</HudDeepLink>
        </HudPanel>
      </div>
    </div>
  </div>
}
