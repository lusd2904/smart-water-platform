// 水质保障（T23 C4：E 范式，保留地图面板）：筛选条 + 5 KPI + 2×3 面板网格（地图跨两行）
// 出厂/管网/末梢三级监测点（GB 5749-2022 余氯·浊度·pH）、分类与近 24h 合格率、下级单位末梢余氯、监测点判定、单点 48h 曲线
// 超标处置深链业务系统（/biz/work/alarms），驾驶舱只读
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D，嵌入面板）；水质点为圆点图层（按合格 / 超标着色，超标置顶），选中另起描边环图层
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { Chart, DataTable, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudTag, HudBar, HudDeepLink } from '../../components/hud'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  SupKpi, SupSeg, SupRole, usePerm, supRateColor, SUP_C,
  SUP_LEGEND, supGrad, supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit,
} from './common'
import { SupPanelMap3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD_PANEL } from './stage3d'

const KIND = { factory: ['blue', '出厂水'], network: ['green', '管网水'], tap: ['gray', '末梢水'] }
// 圆点半径（对应 Leaflet 版 13 / 10 / 8 的图标直径）
const KIND_R = { factory: 6.5, network: 5, tap: 4 }
const rateCls = v => v >= 99 ? 'ok' : v >= 95 ? 'warn' : 'danger'
const rateGlow = v => v == null || v >= 99 ? undefined : v >= 95 ? 'warn' : 'danger'

export default function Quality() {
  const ov = useApi(() => supApi.quality(), [])
  const perm = usePerm(supApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const lim = d?.limits || {}
  const all = d?.list || []
  const [kind, setKind] = useState('')
  const [onlyBad, setOnlyBad] = useState(false)
  const [sel, setSel] = useState(null)
  const [metric, setMetric] = useState('cl')
  const list = useMemo(() => all.filter(p => (!kind || p.kind === kind) && (!onlyBad || p.issues?.length)), [all, kind, onlyBad])
  const cur = all.find(p => p.id === sel) || list[0] || all[0]
  const ser = useApi(() => cur ? supApi.qpSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const allRef = useRef([]); allRef.current = all

  // 图层只建一次（数据为空），之后只 setData；tip 的 HTML 先 escapeHtml；点击沿用原 setSel
  useEffect(() => {
    if (!ready || !map || !ml) return
    // 选中高亮：圆点图层无选中态，另起一层只放选中点位的白色描边环（填充透明），置于圆点之下
    addPointLayer(map, 'q-sel', { data: EMPTY_FC, color: '#ffffff', radius: ['get', 'r'], opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addPointLayer(map, 'q-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.2, opacity: 1 })
    const off = bindInteraction(map, ml, ['q-pt'], {
      tip: f => {
        const p = f.properties || {}
        const issues = p.issues ? String(p.issues) : ''
        return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.kindText)}）<br/>余氯 ${escapeHtml(fmt(+p.cl, 2))} · 浊度 ${escapeHtml(fmt(+p.turb, 2))} NTU · pH ${escapeHtml(fmt(+p.ph, 2))}`
          + (issues ? `<br/><span style="color:${SUP_C.danger}">${escapeHtml(issues)}</span>` : '')
      },
      onClick: f => {
        const id = f.properties?.id
        if (id == null) return
        const p = allRef.current.find(x => String(x.id) === String(id))
        if (p) setSel(p.id)
      },
    })
    return () => off()
  }, [ready, map, ml])

  // 数据 / 类型筛选变化 → 只 setData；超标点排在最后绘制（置顶）
  useEffect(() => {
    if (!ready || !map) return
    const ok = all.filter(p => p.lat && p.lng && (!kind || p.kind === kind))
    const rank = p => p.issues?.length ? 1 : 0
    setData(map, 'q-pt', fc([...ok].sort((a, b) => rank(a) - rank(b)).map(p => pointFeature(p.lng, p.lat, {
      id: p.id, name: p.name, kindText: KIND[p.kind]?.[1] || p.kind, cl: p.cl, turb: p.turb, ph: p.ph,
      issues: (p.issues || []).join('、'), color: p.issues?.length ? SUP_C.danger : SUP_C.ok, r: KIND_R[p.kind] || 4.5,
    }))))
  }, [ready, map, d, kind])

  useEffect(() => {
    if (!ready || !map) return
    const c = cur && cur.lat && cur.lng && (!kind || cur.kind === kind) ? cur : null
    setData(map, 'q-sel', fc(c ? [pointFeature(c.lng, c.lat, { r: (KIND_R[c.kind] || 4.5) + 4 })] : []))
  }, [ready, map, d, cur?.id, kind])

  // 首次数据到达按全部点位适配视野（地图只占一块面板，留小边距）
  useSupFit3D(m, all.map(p => [p.lng, p.lat]), d && 'ok', { pad: SUP_FIT_PAD_PANEL })

  const passO = useMemo(() => d && {
    grid: { left: 40, right: 14, top: 22, bottom: 22 }, tooltip: { trigger: 'axis', valueFormatter: v => fmt(v, 1) + '%' }, legend: { show: false },
    xAxis: supTimeAxis(), yAxis: supValAxis('%', { max: 100 }),
    series: [supLine('综合合格率', (d.pass || []).map(r => [r.ts, r.rate]), SUP_C.ok, { areaStyle: { color: supGrad('52,211,153', 0.25) } })],
  }, [d])

  const unitO = useMemo(() => d && {
    grid: { left: 76, right: 46, top: 22, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supValAxis('', { scale: false }),
    yAxis: { ...supCatAxis((d.byUnit || []).map(x => x.name)), inverse: true },
    series: [supBar('末梢平均余氯', (d.byUnit || []).map(x => ({ value: x.tapCl, itemStyle: { borderRadius: [0, 3, 3, 0], color: x.tapCl < lim.clTap ? SUP_C.danger : x.tapCl < lim.clTap * 2 ? SUP_C.warn : SUP_C.ok } })), SUP_C.ok,
      { barMaxWidth: 12, label: { show: true, position: 'right', color: SUP_C.t2, fontSize: 11, formatter: p => fmt(p.value, 2) }, markLine: { ...supLimit(lim.clTap, '下限 ' + lim.clTap), data: [{ xAxis: lim.clTap }],
        label: { color: SUP_C.danger, formatter: '下限 ' + lim.clTap, position: 'start', fontSize: 11 } } })],  // Y 轴 inverse，start 在图顶，避开底部 X 轴刻度
  }, [d])

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const x = s.series
    const base = { grid: { left: 48, right: 50, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis('{dd}日{HH}时') }
    if (metric === 'ph') return { ...base,
      yAxis: supValAxis('pH', { min: 6, max: 9, scale: false }),
      series: [supLine('pH', x.map(r => [r.ts, r.ph]), SUP_C.ai, { markLine: { ...supLimit(6.5, '6.5'), data: [{ yAxis: 6.5 }, { yAxis: 8.5 }], label: { color: SUP_C.danger, fontSize: 11, position: 'insideEndTop' } } })] }
    return { ...base,
      yAxis: [supValAxis('余氯 mg/L'), supValAxis('浊度 NTU', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('余氯', x.map(r => [r.ts, r.cl]), SUP_C.ok, { areaStyle: { color: supGrad('52,211,153', 0.2) }, markLine: supLimit(s.clMin, '余氯下限 ' + s.clMin) }),
        supLine('浊度', x.map(r => [r.ts, r.turb]), SUP_C.warn, { yAxisIndex: 1, markLine: supLimit(s.turbMax, '浊度上限 ' + s.turbMax, SUP_C.orange) }),
      ] }
  }, [ser.data, metric])

  const cols = [
    { k: 'name', t: '监测点', r: r => <span className="sup-ell" style={{ maxWidth: 150 }} title={`${r.code} · ${r.unit}`}>{r.name}</span> },
    { k: 'kind', t: '类型', w: 62, r: r => <HudTag c={KIND[r.kind]?.[0]}>{KIND[r.kind]?.[1] || r.kind}</HudTag> },
    { k: 'cl', t: '余氯', w: 48, r: r => <span className="num" style={{ color: r.cl < r.clMin ? SUP_C.danger : undefined }}>{fmt(r.cl, 2)}</span> },
    { k: 'turb', t: '浊度', w: 48, r: r => <span className="num" style={{ color: r.turb > lim.turb ? SUP_C.danger : undefined }}>{fmt(r.turb, 2)}</span> },
    { k: 'ph', t: 'pH', w: 44, r: r => <span className="num" style={{ color: r.ph < lim.phMin || r.ph > lim.phMax ? SUP_C.danger : undefined }}>{fmt(r.ph, 2)}</span> },
    { k: 'issues', t: '判定', r: r => r.issues?.length ? <span className="sup-tags">{r.issues.map(x => <HudTag key={x} c="red">{x}</HudTag>)}</span> : <HudTag c="green">合格</HudTag> },
  ]

  const loading = (q, t = '加载中…') => <div className={q.error ? 'hud-empty' : 'loading'}>{q.error || t}</div>
  const grp = d?.groupBy || '下级单位'
  const rc = k.rate != null ? supRateColor(k.rate) : undefined
  const rk = (key, name, sub) => <SupKpi k={name} icon="check" v={k[key] != null ? fmt(k[key], 1) : null} unit="%" c={k[key] != null ? supRateColor(k[key]) : undefined} sub={sub} glow={rateGlow(k[key])} />

  return <div className="sup-ce">
    <div className="sup-fbar">
      <span className="sup-mute">点位类型</span>
      <SupSeg value={kind} onChange={setKind} options={[['', '全部'], ['factory', '出厂'], ['network', '管网'], ['tap', '末梢']]} />
      <span className="sup-mute" style={{ marginLeft: 10 }}>判定</span>
      <SupSeg value={onlyBad ? 'bad' : 'all'} onChange={v => setOnlyBad(v === 'bad')} options={[['all', '全部'], ['bad', `仅超标${k.over ? ' ' + k.over : ''}`]]} />
      <span className="sup-ext" style={{ marginLeft: 'auto' }}><SupRole perm={perm} /></span>
    </div>

    <HudKpis>
      <HudKpi kind="dual" k="监测点 / 当前超标" icon="pin" n={0} sv={[
        { k: '出厂 / 管网 / 末梢', v: k.points, unit: '个' },
        { k: '当前超标', v: k.over, unit: '点', color: k.over ? SUP_C.danger : SUP_C.ok },
      ]} />
      <HudKpi kind="gauge" k="综合合格率" icon="shield" v={k.rate} unit="%" n={1} pct={k.rate} ringColor={rc} color={rc} sub="GB 5749-2022" glow={rateGlow(k.rate)} />
      {rk('clRate', '余氯合格率', `出厂≥${lim.clFactory ?? '--'} · 末梢≥${lim.clTap ?? '--'}`)}
      {rk('turbRate', '浊度合格率', `≤ ${lim.turb ?? '--'} NTU`)}
      {rk('phRate', 'pH 合格率', `${lim.phMin ?? '--'} ~ ${lim.phMax ?? '--'}`)}
    </HudKpis>

    <div className="sup-grid" style={{ gridTemplateColumns: '1.25fr 1fr 1fr', gridTemplateRows: 'minmax(0,1fr) minmax(0,1fr)' }}>
      <HudPanel title="水质监测点分布" icon="map" ext={<span className="sup-ext">点击点位查看曲线</span>} noPad style={{ gridRow: 'span 2' }}>
        <SupPanelMap3D m={m}>
          <div className="sup-ovl bl"><div className="row">
            <span className="sup-lg"><i style={{ background: SUP_C.ok }} />合格</span>
            <span className="sup-lg"><i style={{ background: SUP_C.danger }} />超标</span>
            <span className="sup-mute">点位大小：出厂 &gt; 管网 &gt; 末梢</span>
          </div></div>
        </SupPanelMap3D>
      </HudPanel>

      <HudPanel title="监测点判定" icon="list" ext={<span className="sup-ext">{d ? `${list.length} 个` : ''}</span>}>
        {ov.error ? <div className="hud-empty">{ov.error}</div> : <>
          <div className="sup-tb"><DataTable columns={cols} rows={d ? list : undefined} onRow={r => setSel(r.id)} selected={cur?.id} /></div>
          {d && !list.length && <div className="hud-empty">{onlyBad ? '暂无超标点位' : '暂无监测点'}</div>}
          {cur?.issues?.length > 0 && <HudDeepLink to="/biz/work/alarms" params={{ id: cur.id }}>去业务系统处置水质超标</HudDeepLink>}
        </>}
      </HudPanel>
      <HudPanel title="分类合格率 · 近 24h 综合合格率" icon="chart" bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        {!d ? loading(ov) : <>
          <div style={{ flex: 'none' }}>{(d.byKind || []).map(x => <HudBar key={x.kind} name={x.name} v={x.rate} max={100} unit="%" c={rateCls(x.rate)} />)}</div>
          <div style={{ flex: 1, minHeight: 0 }}>{d.pass?.length ? <Chart option={passO} /> : <div className="hud-empty">暂无数据</div>}</div>
        </>}
      </HudPanel>

      <HudPanel title={cur ? `${cur.name} · 近 48h` : '监测曲线'} icon="activity" bodyStyle={{ padding: '6px 8px' }}
        ext={<SupSeg value={metric} onChange={setMetric} options={[['cl', '余氯 / 浊度'], ['ph', 'pH']]} />}>
        {!cur ? (d ? <div className="hud-empty">暂无监测点</div> : loading(ov)) : serO ? <Chart option={serO} /> : loading(ser)}
      </HudPanel>
      <HudPanel title={`按${grp}末梢平均余氯`} icon="drop" ext={<span className="sup-ext">mg/L</span>} bodyStyle={{ padding: '6px 8px' }}>
        {unitO ? (d.byUnit?.length ? <Chart option={unitO} /> : <div className="hud-empty">暂无数据</div>) : loading(ov)}
      </HudPanel>
    </div>
  </div>
}
