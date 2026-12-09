// 水质保障（T23 C4：E 范式，保留地图面板）：筛选条 + 5 KPI + 2×3 面板网格（地图跨两行）
// 出厂/管网/末梢三级监测点（GB 5749-2022 余氯·浊度·pH）、分类与近 24h 合格率、下级单位末梢余氯、监测点判定、单点 48h 曲线
// 超标处置深链业务系统（/biz/work/alarms），驾驶舱只读
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Chart, DataTable, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudTag, HudBar, HudDeepLink } from '../../components/hud'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  useSupMap, SupMap, supIcon, supTip, useSupLayer, useSupFit, SupKpi, SupSeg, SupRole, usePerm, supRateColor, SUP_C,
  SUP_LEGEND, supGrad, supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit,
} from './common'

const KIND = { factory: ['blue', '出厂水'], network: ['green', '管网水'], tap: ['gray', '末梢水'] }
const KIND_SIZE = { factory: 13, network: 10, tap: 8 }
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
  const [ref, map] = useSupMap({ zoom: 10 })

  useSupLayer(map, g => {
    all.forEach(p => {
      if (kind && p.kind !== kind) return
      if (!p.lat || !p.lng) return
      const on = cur?.id === p.id
      const bad = p.issues?.length
      const m = L.marker([p.lat, p.lng], { icon: supIcon((bad ? 'bad' : 'ok') + (on ? ' sel' : ''), on ? 14 : KIND_SIZE[p.kind] || 9), zIndexOffset: on ? 1000 : bad ? 500 : 0 })
      supTip(m, `<b>${p.name}</b>（${KIND[p.kind]?.[1] || p.kind}）<br/>余氯 ${fmt(p.cl, 2)} · 浊度 ${fmt(p.turb, 2)} NTU · pH ${fmt(p.ph, 2)}`
        + (bad ? `<br/><span style="color:${SUP_C.danger}">${p.issues.join('、')}</span>` : ''))
      m.on('click', () => setSel(p.id)).addTo(g)
    })
  }, [d, cur?.id, kind])
  useSupFit(map, all.map(p => [p.lat, p.lng]), d && 'ok')

  const passO = useMemo(() => d && {
    grid: { left: 40, right: 14, top: 22, bottom: 22 }, tooltip: { trigger: 'axis', valueFormatter: v => fmt(v, 1) + '%' }, legend: { show: false },
    xAxis: supTimeAxis(), yAxis: supValAxis('%', { max: 100 }),
    series: [supLine('综合合格率', (d.pass || []).map(r => [r.ts, r.rate]), SUP_C.ok, { areaStyle: { color: supGrad('52,211,153', 0.25) } })],
  }, [d])

  const unitO = useMemo(() => d && {
    grid: { left: 76, right: 46, top: 8, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supValAxis('', { scale: false }),
    yAxis: { ...supCatAxis((d.byUnit || []).map(x => x.name)), inverse: true },
    series: [supBar('末梢平均余氯', (d.byUnit || []).map(x => ({ value: x.tapCl, itemStyle: { borderRadius: [0, 3, 3, 0], color: x.tapCl < lim.clTap ? SUP_C.danger : x.tapCl < lim.clTap * 2 ? SUP_C.warn : SUP_C.ok } })), SUP_C.ok,
      { barMaxWidth: 12, label: { show: true, position: 'right', color: SUP_C.t2, fontSize: 11, formatter: p => fmt(p.value, 2) }, markLine: supLimit(lim.clTap, '下限 ' + lim.clTap) })],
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
        <SupMap mref={ref}>
          <div className="sup-ovl bl"><div className="row">
            <span className="sup-lg"><i style={{ background: SUP_C.ok }} />合格</span>
            <span className="sup-lg"><i style={{ background: SUP_C.danger }} />超标</span>
            <span className="sup-mute">点位大小：出厂 &gt; 管网 &gt; 末梢</span>
          </div></div>
        </SupMap>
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
