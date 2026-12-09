// 泵站调蓄（T23 A 范式）：全屏泵站点位地图 + HUD 浮层。泵站列表（类型/状态筛选、分页）→ 详情、前池液位曲线、能效/电耗排行/H2S、泵组设备
// T24：地图由 Leaflet 迁到 MapLibre 三维底座（components/map3d）。图层在 ready 后只建一次，之后只 setData；交互统一 bindInteraction。
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudRankBar, HudAiCard, HudChart, HudDropdown, HudDeepLink } from '../../components/hud'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { MiniPager, aiProps, PUMP_KIND, PUMP_STATUS, pumpTag, pieOpt, PointSeries, grad, tsLabel } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import './drainage.css'
import './drainage-hud.css'

const SIZE = 14
const DEV_TAG = { running: ['green', '运行'], stopped: ['gray', '备用/停机'], standby: ['gray', '待机'], fault: ['red', '故障'], maintain: ['yellow', '检修'], offline: ['gray', '离线'] }
const devTag = s => { const [c, t] = DEV_TAG[s] || ['gray', s]; return <HudTag c={c}>{t}</HudTag> }
const pumpColor = s => s === 'fault' ? '#ff4d4f' : s === 'standby' ? '#7a9ab8' : '#2ee6a6'

export default function Pump() {
  const [f, setF] = useState({ kind: '', status: '', keyword: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const stats = useApi(() => dapi.pumpStats(), [])
  const list = useApi(() => api.pumpStations({ ...f, page, size: SIZE }), [f.kind, f.status, f.keyword, page])
  const all = useApi(() => api.pumpStations({ size: 500 }), []) // 地图点位：复用泵站列表接口，取全部
  useEffect(() => { if (!sel && list.data?.list?.length) setSel(list.data.list[0]) }, [list.data])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }

  const devs = useApi(() => sel ? api.devices({ station_type: 'pump', station_id: sel.id, size: 50 }) : Promise.resolve(null), [sel?.id])
  const pts = useApi(() => sel ? dapi.pointsByTarget('pump', sel.id) : Promise.resolve([]), [sel?.id])
  const levelPts = (pts.data || []).filter(p => p.kind === 'level')
  const gasPts = (pts.data || []).filter(p => p.kind === 'gas')
  const [tab, setTab] = useState('ops')
  const [pieTab, setPieTab] = useState('kind')
  const ops = useApi(() => sel ? dapi.pumpOps(sel.id) : Promise.resolve(null), [sel?.id])
  const rank = useApi(() => dapi.pumpEnergyRank(), [])
  const od = ops.data
  const opsO = useMemo(() => od && od.series.length ? {
    grid: { left: 44, right: 46, top: 30, bottom: 24 }, tooltip: { trigger: 'axis' },
    legend: { top: 0, left: 'center' },
    xAxis: { type: 'category', data: od.series.map(x => tsLabel(x.ts)), axisLabel: { fontSize: 10, interval: 11 } },
    yAxis: [{ type: 'value', name: od.station.kind === 'storage' ? '蓄水%' : 'kWh' }, { type: 'value', name: 'm', splitLine: { show: false } }],
    series: [
      od.station.kind === 'storage'
        ? { name: '蓄水率', type: 'line', smooth: true, showSymbol: false, data: od.series.map(x => x.fill), lineStyle: { color: '#a78bfa' }, areaStyle: { color: grad('rgba(167,139,250,.4)', 'rgba(167,139,250,0)') } }
        : { name: '逐时电耗', type: 'bar', barMaxWidth: 5, data: od.series.map(x => ({ value: x.kwh, itemStyle: { color: x.tariff === '峰' ? '#fb923c' : x.tariff === '谷' ? '#34d399' : '#38bdf8' } })) },
      { name: '前池液位', type: 'line', yAxisIndex: 1, smooth: true, showSymbol: false, data: od.series.map(x => x.level), lineStyle: { color: '#2dd4bf', width: 1.5 } },
    ],
  } : null, [od])

  // 地图：泵站点位（状态着色），点击选中；选中环 + 定位
  const m = useMap3D({ zoom: 11 })
  const { map, ml, ready } = m
  const allRef = useRef([])
  allRef.current = all.data?.list || []

  // 图层只建一次（数据为空），之后只 setData；hover / 点击统一 bindInteraction
  useEffect(() => {
    if (!ready || !map || !ml) return
    addPointLayer(map, 'pumps', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: 1.2, opacity: 1 })
    // 选中环（空心）
    addPointLayer(map, 'sel-ring', { data: EMPTY_FC, color: '#ffffff', radius: 16, strokeColor: '#ffffff', strokeWidth: 2, opacity: 0 })
    const off = bindInteraction(map, ml, ['pumps'], {
      tip: f => { const p = f.properties; return `<b>${escapeHtml(p.code)} · ${escapeHtml(p.name)}</b><br/>${escapeHtml(PUMP_KIND[p.kind] || p.kind)} · ${escapeHtml(PUMP_STATUS[p.status] || p.status)} · 前池 ${escapeHtml(p.level)} m` },
      onClick: f => { const p = allRef.current.find(x => x.id === f.properties.id); if (p) setSel(p) },
    })
    return () => off()
  }, [ready, map, ml])

  // 泵站点位：故障红色且更大，待机灰蓝，运行绿
  useEffect(() => {
    if (!ready || !map || !all.data) return
    const ps = all.data.list.filter(p => p.lng && p.lat)
    setData(map, 'pumps', fc(ps.map(p => pointFeature(p.lng, p.lat, {
      id: p.id, code: p.code, name: p.name, kind: p.kind, status: p.status, level: p.level,
      c: pumpColor(p.status), sc: p.status === 'fault' ? '#ffffff' : '#021028', r: p.status === 'fault' ? 9 : 7,
    }))))
    if (ps.length) m.fitPoints(ps.map(p => [p.lng, p.lat]))
    // eslint-disable-next-line
  }, [ready, map, all.data])

  // 选中环 + 定位
  useEffect(() => {
    if (!ready || !map) return
    if (!sel || !sel.lat || !sel.lng) { setData(map, 'sel-ring', EMPTY_FC); return }
    setData(map, 'sel-ring', fc([pointFeature(sel.lng, sel.lat, {})]))
    m.flyTo([sel.lng, sel.lat], Math.max(map.getZoom(), 13))
    // eslint-disable-next-line
  }, [sel, ready, map])

  const s = stats.data
  const n = k => s?.status?.find(x => x.k === k)?.n || 0
  const total = (s?.status || []).reduce((a, b) => a + b.n, 0)
  const kindO = useMemo(() => s && pieOpt(s.kind.map(x => ({ name: PUMP_KIND[x.k] || x.k, value: x.n })), { center: ['30%', '52%'] }), [s])
  const devO = useMemo(() => s && pieOpt(s.devices.map(x => ({ name: ({ running: '运行', stopped: '备用/停机', fault: '故障', maintain: '检修' })[x.k] || x.k, value: x.n })),
    { center: ['30%', '52%'], colors: s.devices.map(x => ({ running: '#34d399', stopped: '#60a5fa', fault: '#f87171', maintain: '#fbbf24' })[x.k] || '#8aa') }), [s])

  const listItems = list.data ? list.data.list.map(r => ({
    id: r.id, r, lv: r.status === 'fault' ? 1 : r.level >= 3.5 ? 2 : r.status === 'standby' ? 4 : 4,
    tag: pumpTag(r.status),
    title: `${r.code} · ${r.name} · ${PUMP_KIND[r.kind] || r.kind} · ${fmt(r.capacity, 0)}${r.kind === 'storage' ? 'm³' : 'm³/h'} · ${r.pumpCount}台${r.unmanned ? ' · 无人' : ''}`,
    time: `前池 ${r.level}m`,
  })) : null

  const left = <>
    <HudPanel title="泵站构成" icon="pump" ext={<HudSeg items={[{ k: 'kind', t: '类型' }, { k: 'dev', t: '泵组状态' }]} value={pieTab} onChange={setPieTab} />} style={{ flex: 'none', height: 210 }}>
      {(pieTab === 'kind' ? kindO : devO) ? <HudChart option={pieTab === 'kind' ? kindO : devO} /> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
    <HudPanel title="泵站列表" icon="list" ext={list.data && <span className="num">{fmt(list.data.total, 0)} 座</span>} flex={1}>
      <div className="drh-bar">
        <HudDropdown value={f.kind} onChange={v => set('kind', v)} items={[{ k: '', t: '全部类型' }, ...Object.entries(PUMP_KIND).map(([k, t]) => ({ k, t }))]} />
        <HudDropdown value={f.status} onChange={v => set('status', v)} items={[{ k: '', t: '全部状态' }, ...['running', 'standby', 'fault'].map(k => ({ k, t: PUMP_STATUS[k] }))]} />
        <input className="drh-ipt" style={{ width: 130 }} placeholder="编号，如 P03" onKeyDown={e => e.key === 'Enter' && set('keyword', e.target.value.trim())} />
      </div>
      <div className="drh-scroll">
        {list.error ? <div className="hud-empty">{list.error}</div>
          : <HudAlertList items={listItems} onItem={a => setSel(a.r)} empty="无符合条件的泵站" />}
      </div>
      {list.data && <MiniPager page={page} size={SIZE} total={list.data.total} onChange={setPage} />}
    </HudPanel>
  </>

  const tabTitle = { ops: od?.station?.kind === 'storage' ? '蓄放过程与建议' : '能效与启停建议', gas: 'H₂S 有毒气体', rank: '单位电耗排行（估算）', dev: '泵组设备' }[tab]
  const right = <>
    <HudPanel title={sel ? sel.name : '泵站详情'} icon="pump" ext={sel && <>{pumpTag(sel.status)}<span className="num">{sel.code}</span></>} style={{ flex: 'none' }}>
      {sel ? <>
        <HudKv cols={3} items={[
          { k: '类型', v: PUMP_KIND[sel.kind] || sel.kind },
          { k: '设计能力', v: sel.capacity, unit: sel.kind === 'storage' ? 'm³' : 'm³/h', n: 0 },
          { k: '泵组', v: sel.pumpCount, unit: '台', n: 0 },
          { k: '前池液位', v: sel.level, unit: 'm', n: 2, color: sel.level >= 3.5 ? 'var(--hud-orange)' : undefined },
          { k: '值守方式', v: sel.unmanned ? '无人值守' : '有人值守' },
        ]} />
        {sel.lng != null && <div className="t-muted" style={{ fontSize: 12, margin: '8px 0 2px' }}>坐标 <span className="num">{sel.lng.toFixed(3)}, {sel.lat.toFixed(3)}</span></div>}
        <HudDeepLink to="/biz/equip/ledger" params={{ id: sel.id }}>设备台账 · 去业务系统办理</HudDeepLink>
      </> : <div className="hud-empty">请在地图或列表中选择泵站</div>}
    </HudPanel>
    <HudPanel title="前池液位（近72小时）" icon="wave" ext={levelPts[0] && <span className="num">警戒 {levelPts[0].limit} m · 当前 {levelPts[0].last} m</span>} flex={0.8}>
      <PointSeries points={levelPts} empty="该泵站未接入液位监测" />
    </HudPanel>
    <HudPanel title={tabTitle} icon={tab === 'gas' ? 'flask' : tab === 'rank' ? 'chart' : tab === 'dev' ? 'cpu' : 'zap'}
      ext={<HudSeg items={[{ k: 'ops', t: sel?.kind === 'storage' ? '蓄放' : '能效' }, { k: 'rank', t: '电耗' }, { k: 'gas', t: 'H₂S' }, { k: 'dev', t: '泵组' }]} value={tab} onChange={setTab} />} flex={1.45}>
      {tab === 'gas' && <>
        {gasPts[0] && <div className="drh-hint" style={{ flex: 'none' }}>限值 <span className="num">{gasPts[0].limit}</span> ppm · 当前 <b className={'num ' + (gasPts[0].last > gasPts[0].limit ? 't-danger' : 't-ok')}>{gasPts[0].last}</b> ppm</div>}
        <div style={{ flex: 1, minHeight: 0 }}><PointSeries points={gasPts} empty="该泵站未接入气体监测" /></div>
      </>}
      {tab === 'ops' && <>
        {ops.loading && !od && <div className="hud-skel" style={{ height: 160 }} />}
        {ops.error && <div className="hud-empty">{ops.error}</div>}
        {!sel && <div className="hud-empty">请选择泵站</div>}
        {od && <>
          <HudAiCard {...aiProps(od.ai)} style={{ flex: 'none' }} />
          <div style={{ flex: 'none', margin: '10px 0 4px' }}>
            {od.station.kind === 'storage'
              ? <HudKv cols={3} items={[{ k: '库容', v: od.station.capacity, unit: 'm³', n: 0 }, { k: '当前蓄水', v: Math.min(100, od.station.level / 4.5 * 100), unit: '%', n: 0 }]} />
              : <HudKv cols={3} items={[
                { k: '单位电耗', v: od.intensity, unit: 'kWh/千m³', n: 1, color: od.intensity > od.bench * 1.15 ? 'var(--hud-orange)' : 'var(--hud-ok)' },
                { k: '基准', v: od.bench, n: 1 }, { k: '泵组效率', v: od.eta, unit: '%', n: 0 },
                { k: '峰时电量', v: od.peakShare, unit: '%', n: 0 }, { k: '72h电费', v: od.cost, unit: '元', n: 0 },
              ]} />}
          </div>
          {opsO ? <HudChart option={opsO} height={150} /> : <div className="hud-empty">无液位数据</div>}
          {od.station.kind !== 'storage' && <div className="drh-hint">柱色：<span className="t-orange">峰</span> / <span className="t-cyan">平</span> / <span className="t-ok">谷</span> 电价时段</div>}
        </>}
      </>}
      {tab === 'rank' && <>
        {rank.error ? <div className="hud-empty">{rank.error}</div>
          : <HudRankBar items={rank.data ? rank.data.map(x => ({ id: x.id, name: x.name, v: x.intensity, c: x.over > 15 ? 'warn' : 'ok' })) : null} unit="kWh/千m³" avg limit={12}
            onItem={x => setSel((all.data?.list || []).find(p => p.id === x.id) || (list.data?.list || []).find(p => p.id === x.id) || sel)} empty="暂无电耗数据" />}
        <div className="drh-hint" style={{ marginTop: 10 }}>单位电耗 = 2.725 × 扬程 / 效率（效率按泵组健康度折算），对比同类基准排序；白色刻度为均值</div>
      </>}
      {tab === 'dev' && <HudAlertList items={devs.data ? devs.data.list.map(d => ({
        id: d.id, lv: d.status === 'fault' ? 1 : d.health < 75 ? 2 : d.health < 85 ? 3 : 4, tag: devTag(d.status),
        title: `${d.name} · ${d.category} · ${d.powerKw}kW · 累计 ${fmt(d.runHours, 0)}h`, time: `健康 ${fmt(d.health, 1)}`,
      })) : sel ? null : []} empty={sel ? '暂无泵组设备' : '请选择泵站'} />}
    </HudPanel>
  </>

  return <HudStage bg={<Map3D m={m} />}>
    <HudCols left={left} right={right} />
    <div className="drh-mid">
      <HudKpis>
        <HudKpi k="泵站总数" icon="pump" v={s ? total : null} n={0} unit="座" />
        <HudKpi k="运行" icon="play" v={s ? n('running') : null} n={0} unit="座" color="var(--hud-ok)" />
        <HudKpi k="待机" icon="pause" v={s ? n('standby') : null} n={0} unit="座" color="var(--hud-t2)" />
        <HudKpi k="故障" icon="alert" v={s ? n('fault') : null} n={0} unit="座" color="var(--hud-danger)" glow={n('fault') ? 'danger' : undefined} />
        <HudKpi k="无人值守" icon="bot" v={s?.unmanned} n={0} unit="座" />
      </HudKpis>
    </div>
    <div className="drh-bl drh-float"><div className="row">
      <span className="drh-lg"><i className="dot" style={{ background: '#2ee6a6' }} />运行</span>
      <span className="drh-lg"><i className="dot" style={{ background: '#7a9ab8' }} />待机</span>
      <span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f' }} />故障</span>
      <span className="t-muted">点击点位查看泵组与液位</span></div></div>
  </HudStage>
}
