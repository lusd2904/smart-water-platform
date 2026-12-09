// 二次供水（T23 C4：A 范式）：全屏泵房运行状态一张图（点击看气泡）+ 顶部 5 KPI
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；泵房为圆点图层（按状态着色，故障点更大），选中另起描边环图层
// 左栏：下级单位运行分布 / 加压模式构成；右栏：泵房异常清单（故障/离线/门禁/余氯/清洗逾期，点击定位）/ 单泵房 24h 压力·液位·余氯
// 泵房台账与处置一律深链业务系统（/biz/equip/ledger、/biz/work/alarms）
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudAlertList, HudDeepLink } from '../../components/hud'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupRole, usePerm, supStatusTag, supRateColor, SUP_C,
  SUP_LEGEND, supGrad, supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit, supPie,
} from './common'
import { SupStage3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'

export const SUP_PH_ST = { running: ['green', '运行'], standby: ['gray', '备用'], fault: ['red', '故障'], offline: ['yellow', '离线'] }
const ST_COLOR = { running: SUP_C.ok, standby: SUP_C.muted, fault: SUP_C.danger, offline: SUP_C.warn }
const FILTERS = [['all', '全部'], ['issue', '有异常'], ['fault', '故障'], ['offline', '离线']]
const ST_LV = { fault: 1, offline: 2 }

export default function Secondary() {
  const ov = useApi(() => supApi.secondary(), [])
  const perm = usePerm(supApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const all = d?.list || []
  const [flt, setFlt] = useState('issue')
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [metric, setMetric] = useState('press')
  const list = useMemo(() => all.filter(p => flt === 'all' ? true : flt === 'issue' ? p.issues?.length : p.status === flt), [all, flt])
  const cur = all.find(p => p.id === sel) || list[0] || all[0]
  const ser = useApi(() => cur ? supApi.phSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const pick = id => { setSel(id); setPop(true) }
  const pickRef = useRef(pick); pickRef.current = pick
  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m

  // 图层只建一次（数据为空），之后只 setData；tip 的 HTML 先 escapeHtml；点击沿用原 pick（选中 + 气泡）
  useEffect(() => {
    if (!ready || !map || !ml) return
    // 选中高亮：圆点图层无选中态，另起一层只放选中泵房的白色描边环（填充透明），置于圆点之下
    addPointLayer(map, 'sec-sel', { data: EMPTY_FC, color: '#ffffff', radius: ['get', 'r'], opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addPointLayer(map, 'sec-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.5, opacity: 1 })
    const off = bindInteraction(map, ml, ['sec-pt'], {
      tip: f => {
        const p = f.properties || {}
        const issues = p.issues ? String(p.issues) : ''
        return `<b>${escapeHtml(p.name)}</b><br/>${escapeHtml(p.stText)} · ${escapeHtml(p.mode)} · ${escapeHtml(fmt(+p.households, 0))} 户<br/>出水 ${escapeHtml(fmt(+p.outP, 3))} MPa · 液位 ${escapeHtml(fmt(+p.tank, 0))}% · 余氯 ${escapeHtml(fmt(+p.cl, 2))}`
          + (issues ? `<br/><span style="color:${SUP_C.warn}">${escapeHtml(issues)}</span>` : '')
      },
      onClick: f => { const id = f.properties?.id; if (id != null) pickRef.current(typeof id === 'string' && /^\d+$/.test(id) ? Number(id) : id) },
    })
    return () => off()
  }, [ready, map, ml])

  // 数据变化 → 只 setData；故障点排在最后绘制（置顶），半径 故障 6.5 / 其余 5
  useEffect(() => {
    if (!ready || !map) return
    const ok = all.filter(p => p.lat && p.lng)
    const rank = p => p.status === 'fault' ? 2 : p.issues?.length ? 1 : 0
    setData(map, 'sec-pt', fc([...ok].sort((a, b) => rank(a) - rank(b)).map(p => pointFeature(p.lng, p.lat, {
      id: p.id, name: p.name, status: p.status, stText: SUP_PH_ST[p.status]?.[1] || p.status, mode: p.mode || '--',
      households: p.households, outP: p.outP, tank: p.tank, cl: p.cl, issues: (p.issues || []).join('、'),
      color: ST_COLOR[p.status] || SUP_C.primary, r: p.status === 'fault' ? 6.5 : 5,
    }))))
  }, [ready, map, d])

  useEffect(() => {
    if (!ready || !map) return
    const c = cur && cur.lat && cur.lng ? cur : null
    setData(map, 'sec-sel', fc(c ? [pointFeature(c.lng, c.lat, { r: 11 })] : []))
  }, [ready, map, d, cur?.id])

  useSupFit3D(m, all.map(p => [p.lng, p.lat]), d && 'ok', { pad: SUP_FIT_PAD })

  const modeO = useMemo(() => d && supPie(d.modes || [], { colors: [SUP_C.aqua, SUP_C.primary, SUP_C.ai], center: ['30%', '52%'], radius: ['46%', '70%'] }), [d])

  const unitO = useMemo(() => d && {
    grid: { left: 76, right: 14, top: 28, bottom: 20 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supValAxis('', { scale: false, minInterval: 1 }),
    yAxis: { ...supCatAxis((d.byUnit || []).map(x => x.name)), inverse: true },
    series: ['running', 'standby', 'offline', 'fault'].map(s => supBar(SUP_PH_ST[s][1], (d.byUnit || []).map(x => x[s]), ST_COLOR[s], { stack: 'a', barMaxWidth: 12, itemStyle: { color: ST_COLOR[s] } })),
  }, [d])

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const x = s.series
    const base = { grid: { left: 48, right: 46, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis() }
    if (metric === 'press') return { ...base,
      yAxis: supValAxis('MPa'),
      series: [
        supLine('出水压力', x.map(r => [r.ts, r.outP]), SUP_C.aqua, { areaStyle: { color: supGrad('45,212,191', 0.25) }, markLine: supLimit(s.pumphouse.setP, '设定 ' + fmt(s.pumphouse.setP, 2), SUP_C.ok) }),
        supLine('进水压力', x.map(r => [r.ts, r.inP]), SUP_C.primary, { lineStyle: { color: SUP_C.primary, width: 1.5, type: 'dashed' } }),
      ] }
    return { ...base,
      yAxis: [supValAxis('液位 %', { min: 0, max: 100, scale: false }), supValAxis('余氯 mg/L', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('水箱液位', x.map(r => [r.ts, r.tank]), SUP_C.ai, { areaStyle: { color: supGrad('167,139,250', 0.25) } }),
        supLine('余氯', x.map(r => [r.ts, r.cl]), SUP_C.ok, { yAxisIndex: 1, markLine: supLimit(0.05, '末梢下限 0.05') }),
      ] }
  }, [ser.data, metric])

  const loading = (q, t = '加载中…') => <div className={q.error ? 'hud-empty' : 'loading'}>{q.error || t}</div>
  const items = d && list.map(p => ({
    id: p.id, lv: ST_LV[p.status] || (p.issues?.length ? 3 : 4), tag: supStatusTag(SUP_PH_ST, p.status),
    title: `${p.name} · ${p.issues?.length ? p.issues.join('、') : p.status === 'offline' ? '通讯中断' : `出水 ${fmt(p.outP, 3)} MPa`}`, time: p.unit,
  }))
  const grp = d?.groupBy || '下级单位'
  const oc = k.online != null ? supRateColor(k.online) : undefined
  const off = cur?.status === 'offline'

  const kpis = <HudKpis>
    <SupKpi k="泵房总数" icon="building" v={k.total} unit="座" sub={`运行 ${k.running ?? '--'} · 备用 ${k.standby ?? '--'} · 服务 ${k.households != null ? fmt(k.households / 1e4, 2) : '--'} 万户`} />
    <HudKpi kind="gauge" k="在线率" icon="activity" v={k.online} unit="%" n={1} pct={k.online} ringColor={oc} color={oc} sub="通讯在线 / 总数"
      glow={k.online == null || k.online >= 99 ? undefined : k.online >= 95 ? 'warn' : 'danger'} />
    <SupKpi k="泵组故障" icon="pump" v={k.fault} unit="座" c={k.fault ? SUP_C.danger : SUP_C.ok} glow={k.fault ? 'danger' : undefined} />
    <SupKpi k="通讯离线" icon="zap" v={k.offline} unit="座" c={k.offline ? SUP_C.warn : SUP_C.ok} glow={k.offline ? 'warn' : undefined} />
    <HudKpi kind="dual" k="运维关注" icon="alert" n={0} sv={[
      { k: '门禁开启', v: k.door, unit: '处', color: k.door ? SUP_C.orange : SUP_C.ok },
      { k: '余氯<0.05', v: k.lowCl, unit: '座', color: k.lowCl ? SUP_C.warn : SUP_C.ok },
      { k: '清洗逾期', v: k.overdue, unit: '座', color: k.overdue ? SUP_C.warn : SUP_C.ok },
    ]} />
  </HudKpis>

  const left = <>
    <HudPanel title={`按${grp}运行状态`} icon="chart" ext={<SupRole perm={perm} />} flex={1.3} bodyStyle={{ padding: '6px 8px' }}>
      {unitO ? <Chart option={unitO} /> : loading(ov)}
    </HudPanel>
    <HudPanel title="加压模式构成" icon="layers" flex={0.8} bodyStyle={{ padding: 4 }}>
      {modeO ? (d.modes?.length ? <Chart option={modeO} /> : <div className="hud-empty">暂无数据</div>) : loading(ov)}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title="泵房运行清单" icon="list" flex={1.1} ext={<SupSeg value={flt} onChange={setFlt} options={FILTERS} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div>
        : <HudAlertList items={items} empty={flt === 'issue' ? '泵房运行正常，暂无异常' : '暂无泵房'} onItem={a => { pick(a.id); const p = all.find(x => x.id === a.id); if (p?.lng && p?.lat) m.flyTo([p.lng, p.lat]) }}
          deep={{ to: '/biz/work/alarms', params: { kind: 'pumphouse' }, text: '去业务系统处置泵房预警' }} />}
    </HudPanel>
    <HudPanel title={cur ? `${cur.name} · 近 24h` : '泵房运行曲线'} icon="activity" flex={1} bodyStyle={{ padding: '6px 8px' }}
      ext={<SupSeg value={metric} onChange={setMetric} options={[['press', '进出水压力'], ['tank', '液位 / 余氯']]} />}>
      {!cur ? (d ? <div className="hud-empty">暂无泵房</div> : loading(ov)) : serO ? <Chart option={serO} /> : loading(ser)}
    </HudPanel>
  </>

  return <SupStage3D m={m} kpis={kpis} left={left} right={right}>
    <SupFloat pos="tl">
      <div className="row">{Object.keys(SUP_PH_ST).map(s => <span key={s} className="sup-lg"><i style={{ background: ST_COLOR[s] }} />{SUP_PH_ST[s][1]} {k[s] ?? ''}</span>)}</div>
      <div className="row sup-mute">点击点位查看泵房运行 · 故障点更大</div>
    </SupFloat>
    {pop && cur && <SupPop icon="pump" title={cur.name} sub={`${cur.code || ''} · ${cur.unit || ''}`} color={ST_COLOR[cur.status] || SUP_C.primary}
      onClose={() => setPop(false)} rows={[
        ['状态', SUP_PH_ST[cur.status]?.[1] || cur.status, ST_COLOR[cur.status]],
        ['加压模式 · 户数', `${cur.mode || '--'} · ${fmt(cur.households, 0)} 户`],
        ['出水 / 设定压力', off ? '--' : `${fmt(cur.outP, 3)} / ${fmt(cur.setP, 2)} MPa`, !off && cur.outP < cur.setP - 0.03 ? SUP_C.warn : undefined],
        ['水箱液位 · 余氯', off ? '--' : `${fmt(cur.tank, 0)}% · ${fmt(cur.cl, 2)} mg/L`, !off && cur.cl < 0.05 ? SUP_C.danger : undefined],
        ['门禁', cur.door === 'open' ? '开启' : '关闭', cur.door === 'open' ? SUP_C.orange : undefined],
        ['水箱清洗', cur.lastClean ? `${cur.lastClean}（${cur.cleanDays} 天）` : '--'],
      ]}
      foot={<HudDeepLink to="/biz/equip/ledger" params={{ id: cur.id }}>去业务系统查看泵房台账</HudDeepLink>} />}
  </SupStage3D>
}
