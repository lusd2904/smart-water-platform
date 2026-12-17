// 管网一张图辅助面板与弹窗组件（N01-N08、X35、X38、X39）
import React, { useMemo } from 'react'
import { fmt } from '../../../components/ui'
import { HudKv, HudTag, HudAlertList, HudChart, HudRankBar, Icon } from '../../../components/hud'
import { CaliberNote, KIND_NET } from '../common'

const RI_TAG = { IV: 'red', III: 'orange', II: 'yellow', I: 'green' }
const CC_TAG = { 待整改: 'red', 整改中: 'orange', 已销号: 'green' }
const RANK_COLORS = ['#38bdf8', '#2ee6a6', '#fbbf24', '#fb923c', '#f87171']
const chartBase = { animation: false, grid: { left: 42, right: 14, top: 18, bottom: 30, containLabel: true }, tooltip: { trigger: 'axis' } }
const gradeOrder = ['A', 'B', 'C', 'D']
const diameterBands = [
  { label: 'DN300–400', min: 300, max: 400 }, { label: 'DN500–800', min: 500, max: 800 },
  { label: 'DN900–1200', min: 900, max: 1200 }, { label: 'DN1400–1800', min: 1400, max: 1800 },
  { label: 'DN2000–2400', min: 2000, max: 2400 },
]
const axisLabel = { color: '#8ba4be', fontSize: 9, hideOverlap: true }

export function NetHealthChart({ health }) {
  const zones = health?.zones || []
  if (!zones.length) return null
  const counts = gradeOrder.map(grade => zones.filter(zone => zone.grade === grade).length)
  const option = { ...chartBase, grid: { ...chartBase.grid, left: 30, right: 10, top: 12, bottom: 22 },
    xAxis: { type: 'category', data: gradeOrder, axisLabel, axisLine: { lineStyle: { color: '#52677f' } } },
    yAxis: { type: 'value', minInterval: 1, axisLabel, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } },
    series: [{ name: '片区数', type: 'bar', barMaxWidth: 24, data: counts.map((value, i) => ({ value, itemStyle: { color: ['#2ee6a6', '#38bdf8', '#fbbf24', '#f87171'][i] } })) }] }
  return <div style={{ height: 94, flex: 'none', marginBottom: 6 }}><HudChart option={option} /></div>
}

// 左上：CCTV RI/MI(N05) / 结构诊断(N01+X35) / 管网压力(X38)
export function NetTopDetail({ tab, analysis, diagnose, onFocusSeg, onFocusPoint }) {
  if (tab === 'cctv') {
    const cc = analysis?.cctv
    if (!cc) return <div className="hud-skel" style={{ height: 150 }} />
    return <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <HudKv cols={4} items={[
        { k: '缺陷段', v: cc.defectTotal, unit: '段', n: 0 },
        { k: '结构性缺陷', v: cc.categories?.['结构性'], unit: '段', n: 0, color: 'var(--hud-orange)' },
        { k: '功能性缺陷', v: cc.categories?.['功能性'], unit: '段', n: 0, color: 'var(--hud-primary)' },
        { k: '结构缺陷 IV 级', v: cc.riGrades?.IV, unit: '段', n: 0, color: 'var(--hud-danger)' },
      ]} />
      <div className="drh-hint">结构性缺陷等级分布（RI · I–IV）</div>
      <div className="drh-bar" style={{ marginBottom: 2 }}>
        {['IV', 'III', 'II', 'I'].map(g => <HudTag key={g} c={RI_TAG[g]}>RI {g}: {cc.riGrades?.[g] ?? '--'}</HudTag>)}
      </div>
      <div className="drh-hint">功能性缺陷等级分布（MI · I–IV）</div>
      <div className="drh-bar" style={{ marginBottom: 2 }}>
        {['IV', 'III', 'II', 'I'].map(g => <HudTag key={g} c={RI_TAG[g]}>MI {g}: {cc.miGrades?.[g] ?? '--'}</HudTag>)}
      </div>
      <HudAlertList items={(cc.topItems || []).slice(0, 12).map(s => ({
        id: s.id, s, lv: s.riGrade === 'IV' ? 1 : s.riGrade === 'III' ? 2 : 3,
        tag: <HudTag c={RI_TAG[s.riGrade] || 'gray'}>RI {s.ri}</HudTag>,
        title: `${s.code} · ${s.road} · ${s.defectCode || ''}${s.defect || ''} · MI ${s.mi}(${s.miGrade})`,
        time: `DN${s.diameter}`,
      }))} onItem={a => onFocusSeg?.(a.s)} empty="暂无缺陷管段" />
    </div>
  }
  if (tab === 'diag') {
    if (!diagnose) return <div className="hud-skel" style={{ height: 150 }} />
    return <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <div className="drh-bar" style={{ marginBottom: 2 }}>
        {(diagnose.byType || []).map(x => <HudTag key={x.type} c={x.count > 0 ? 'orange' : 'gray'} style={{ fontVariantNumeric: 'tabular-nums' }}>{x.label} {x.count}</HudTag>)}
      </div>
      <HudAlertList items={(diagnose.items || []).slice(0, 20).map((it, idx) => ({
        id: `${it.segmentId}-${it.type}-${idx}`, it, lv: it.type === 'flow_anomaly' || it.type === 'reverse_slope' ? 1 : 2,
        tag: <HudTag c={it.type === 'loop_ring' ? 'cyan' : 'orange'}>{it.typeLabel}</HudTag>,
        title: `${it.code} · ${it.road} · ${it.detail}`,
        time: `DN${it.diameter}`,
      }))} onItem={a => onFocusSeg?.(a.it)} empty="暂无结构诊断异常" />
    </div>
  }
  if (tab === 'press') {
    const pr = diagnose?.pressure
    if (!pr) return <div className="hud-skel" style={{ height: 150 }} />
    return <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <HudKv cols={3} items={[
        { k: '压力/倒虹节点', v: pr.total, unit: '处', n: 0 },
        { k: '超压告警', v: pr.alarmCount, unit: '处', n: 0, color: pr.alarmCount ? 'var(--hud-danger)' : 'var(--hud-ok)' },
        { k: '单位', v: 'MPa / m/s' },
      ]} />
      <HudAlertList items={(pr.items || []).map(p => ({
        id: p.id, p, lv: p.alarm ? 1 : 4,
        tag: <HudTag c={p.alarm ? 'red' : 'cyan'}>{p.subKind}</HudTag>,
        title: `${p.name} · 压力 ${fmt(p.metrics?.pressureMpa, 2)}/${fmt(p.metrics?.limitMpa, 2)} MPa · 流速 ${fmt(p.metrics?.flowVelMs, 2)} m/s`,
        time: p.alarm ? '超限' : '正常',
      }))} onItem={a => onFocusPoint?.(a.p.lng, a.p.lat)} empty="暂无压力管段监测" />
    </div>
  }
  return null
}

// 左下：充满度(N01) / 晴雨比入渗(N02) / 混错接(N03) / 淤积(N04)
export function NetBottomAnalysis({ tab, analysis, onFocusZone, onFocusPoint, onFocusSeg }) {
  if (!analysis) return <div className="hud-skel" style={{ height: 140 }} />
  if (tab === 'full') {
    const f = analysis.fullness
    const zones = f?.zones || []
    const highZones = zones.filter(z => z.high || Number(z.fullness) >= 0.8)
    return <>
      <HudKv cols={3} items={[
        { k: '平均充满度', v: f?.avg == null ? null : f.avg * 100, unit: '%', n: 0 },
        { k: '超0.8片区', v: f?.over80Zones ?? highZones.length, unit: '个', n: 0, color: 'var(--hud-danger)' },
        { k: '口径', v: '水深/管径' },
      ]} />
      {diameterBands.some(b => zones.some(z => Number(z.diameter) >= b.min && Number(z.diameter) <= b.max)) && <div style={{ height: 102, flex: 'none', marginTop: 4 }}><HudChart option={{ ...chartBase, grid: { left: 56, right: 14, top: 12, bottom: 30, containLabel: true }, xAxis: { type: 'category', data: diameterBands.map(b => b.label), axisLabel: { ...axisLabel, rotate: 15 } }, yAxis: { type: 'value', min: 0, max: 1, axisLabel: { ...axisLabel, formatter: v => `${Math.round(v * 100)}%` }, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } }, tooltip: { trigger: 'axis', valueFormatter: v => `${Math.round(v * 100)}%` }, series: [{ name: '平均充满度', type: 'bar', barMaxWidth: 22, data: diameterBands.map((b, i) => { const group = zones.filter(z => Number(z.diameter) >= b.min && Number(z.diameter) <= b.max && z.fullness != null && Number.isFinite(Number(z.fullness))); return { value: group.length ? group.reduce((sum, z) => sum + Number(z.fullness), 0) / group.length : null, itemStyle: { color: RANK_COLORS[i] } } }) }] }} /></div>}
      <div className="drh-scroll" style={{ marginTop: 6 }}>
        <HudRankBar items={(f?.zones || []).map(z => ({ id: z.zoneId, name: z.zone, v: +(z.fullness * 100).toFixed(0), c: z.high ? 'danger' : 'ok', z }))}
          unit="%" n={0} limit={10} onItem={x => onFocusZone?.(x.z)} empty="暂无充满度数据" />
      </div>
    </>
  }
  if (tab === 'infil') {
    const inf = analysis.infiltration
    return <>
      <HudKv cols={3} items={[
        { k: '估算外水入渗', v: inf?.totalInfilM3d, unit: 'm³/d', n: 0, color: 'var(--hud-warn)' },
        { k: '高入渗片区', v: (inf?.zones || []).filter(z => z.highInfil).length, unit: '个', n: 0, color: 'var(--hud-danger)' },
        { k: '判据', v: '晴雨比≥1.5' },
      ]} />
      <div className="drh-scroll" style={{ marginTop: 6 }}>
        <HudAlertList items={(inf?.zones || []).map(z => ({
          id: z.zoneId, z, lv: z.highInfil ? 1 : 3,
          tag: <HudTag c={z.highInfil ? 'red' : 'green'}>晴雨比 {z.dryWetRatio}</HudTag>,
          title: `${z.zone} · 外水占 ${z.foreignPct}% · 入渗 ${fmt(z.infiltrationM3d, 0)} m³/d`,
          time: `旱 ${fmt(z.dryFlowM3d, 0)}`,
        }))} onItem={a => onFocusZone?.(a.z)} empty="暂无入流入渗数据" />
      </div>
    </>
  }
  if (tab === 'cc') {
    const cc = analysis.crossConnect
    const statusCounts = [cc?.pending || 0, cc?.fixing || 0, cc?.closed || 0]
    return <>
      <HudKv cols={4} items={[
        { k: '总点数', v: cc?.total, unit: '处', n: 0 },
        { k: '已销号', v: cc?.closed, unit: '处', n: 0, color: 'var(--hud-ok)' },
        { k: '待/整改', v: (cc?.pending || 0) + (cc?.fixing || 0), unit: '处', n: 0, color: 'var(--hud-warn)' },
        { k: '销号率', v: cc?.closeRate, unit: '%', n: 1, color: 'var(--hud-primary)' },
      ]} />
      {statusCounts.some(Boolean) && <div style={{ height: 92, flex: 'none', marginTop: 4 }}><HudChart option={{ animation: false, grid: { left: 48, right: 14, top: 8, bottom: 25, containLabel: true }, tooltip: { trigger: 'axis' }, xAxis: { type: 'category', data: ['待整改', '整改中', '已销号'], axisLabel }, yAxis: { type: 'value', minInterval: 1, axisLabel, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } }, series: [{ name: '混错接点', type: 'bar', barMaxWidth: 24, data: statusCounts.map((value, i) => ({ value, itemStyle: { color: ['#f87171', '#fb923c', '#2ee6a6'][i] } })) }] }} /></div>}
      <div className="drh-scroll" style={{ marginTop: 6 }}>
        <HudAlertList items={(cc?.items || []).slice(0, 20).map(x => ({
          id: x.id, x, lv: x.status === '待整改' ? 1 : x.status === '整改中' ? 2 : 4,
          tag: <HudTag c={CC_TAG[x.status] || 'gray'}>{x.status}</HudTag>,
          title: `${x.code} · ${x.road} · ${x.kind}（${x.trigger}）`,
        }))} onItem={a => onFocusPoint?.(a.x.lng, a.x.lat)} empty="暂无混错接记录" />
      </div>
    </>
  }
  if (tab === 'silt') {
    const si = analysis.siltation
    const siltItems = si?.items || []
    const bands = diameterBands.map((b, i) => { const group = siltItems.filter(s => Number(s.diameter) >= b.min && Number(s.diameter) <= b.max); return { value: group.length ? group.reduce((sum, s) => sum + Number(s.siltRatio || 0), 0) / group.length : 0, itemStyle: { color: RANK_COLORS[i] } } })
    return <>
      <div className="drh-hint" style={{ marginBottom: 4 }}>低流速（&lt;0.6 m/s）且淤积占比≥20% 的管段优先清疏</div>
      {siltItems.some(s => Number(s.diameter) > 0) && <div style={{ height: 102, flex: 'none', marginBottom: 4 }}><HudChart option={{ ...chartBase, grid: { left: 44, right: 12, top: 12, bottom: 30, containLabel: true }, xAxis: { type: 'category', data: diameterBands.map(b => b.label), axisLabel: { ...axisLabel, rotate: 15 } }, yAxis: { type: 'value', axisLabel: { ...axisLabel, formatter: v => `${v}%` }, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } }, tooltip: { trigger: 'axis', valueFormatter: v => `${fmt(v, 0)}%` }, series: [{ name: '平均淤积率', type: 'bar', barMaxWidth: 22, data: bands }] }} /></div>}
      <div className="drh-scroll">
        <HudAlertList items={siltItems.map(s => ({
          id: s.id, s, lv: s.siltRatio >= 35 ? 1 : 2,
          tag: <HudTag c={s.siltRatio >= 35 ? 'red' : 'orange'} style={{ fontVariantNumeric: 'tabular-nums' }}>淤积 {fmt(s.siltRatio, 0)}%</HudTag>,
          title: `${s.code} · ${s.road} · ${KIND_NET[s.kind] || s.kind} DN${s.diameter} · 淤厚 ${fmt(s.siltMm, 0)}mm`,
          time: `${s.flowVelMs}m/s`,
        }))} onItem={a => onFocusSeg?.(a.s)} empty="暂无高淤积管段" />
      </div>
    </>
  }
  return null
}

// 右上：井盖、管网气体(N06)、水质节点(N07) 列表
export function NetSensorPanel({ sensors, sensorKind, setSensorKind, onSelectSensor, onFocusPoint }) {
  if (!sensors) return <div className="hud-skel" style={{ height: 140 }} />
  const sum = sensors.summary || {}
  const list = (sensors.items || []).filter(x => sensorKind === 'all' || x.kind === sensorKind)
  const kindName = { cover: '井盖', gas: '气体', quality: '水质', pressure: '压力' }
  return <>
    <div className="dr2-tabs">
      {[['all', '全部'], ['cover', `井盖 ${sum.cover?.alarm || 0}/${sum.cover?.total || 0}`],
        ['gas', `气体 ${sum.gas?.alarm || 0}/${sum.gas?.total || 0}`], ['quality', `水质 ${sum.quality?.alarm || 0}/${sum.quality?.total || 0}`]].map(([k, t]) =>
        <span key={k} className={'dr2-tab num' + (sensorKind === k ? ' on' : '')} onClick={() => setSensorKind(k)}>{t}</span>)}
    </div>
    {sensorKind === 'gas' && <CaliberNote text={sensors.gasThresholdNote} style={{ marginBottom: 6 }} />}
    <div className="drh-scroll">
      <HudAlertList items={list.slice(0, 24).map(s => {
        const m = s.metrics || {}
        let desc = s.alarmReason || s.subKind
        if (!s.alarm) {
          if (s.kind === 'cover') desc = `倾角 ${m.tiltDeg ?? '--'}° · 电池 ${m.batteryV ?? '--'}V`
          if (s.kind === 'gas') desc = `H2S ${m.h2s ?? '--'} ppm · CH4 ${m.ch4 ?? '--'}%LEL · CO ${m.co ?? '--'} ppm · O2 ${m.o2 ?? '--'}% · TVOC ${m.tvoc ?? '--'}`
          if (s.kind === 'quality') desc = `COD ${m.cod ?? '--'} · NH3 ${m.nh3 ?? '--'} · 电导 ${m.conductivity ?? '--'} · pH ${m.ph ?? '--'}`
          if (s.kind === 'pressure') desc = `压力 ${m.pressureMpa ?? '--'} MPa（限 ${m.limitMpa ?? '--'}）`
        }
        return {
          id: s.id, s, lv: s.alarm ? 1 : 4,
          tag: <HudTag c={s.alarm ? 'red' : 'cyan'}>{kindName[s.kind] || s.kind}</HudTag>,
          title: `${s.name} · ${desc}`,
          time: s.alarm ? '告警' : s.online ? '在线' : '离线',
        }
      })} onItem={a => { onFocusPoint?.(a.s.lng, a.s.lat); onSelectSensor?.(a.s) }} empty="暂无管网感知节点" />
    </div>
  </>
}

// 地图弹窗：管网水质节点 24h 曲线 + 10项全指标 + X39 指纹匹配
export function QualityNodePopup({ sensor, onClose }) {
  const opt = useMemo(() => {
    const ser = sensor?.metrics?.series
    if (!ser?.length) return null
    return {
      animation: false,
      grid: { left: 48, right: 48, top: 30, bottom: 36, containLabel: true }, tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', itemWidth: 10, itemHeight: 7, textStyle: { fontSize: 10 } },
      xAxis: { type: 'category', data: ser.map(x => x.ts), axisLabel: { fontSize: 9 } },
      yAxis: [{ type: 'value', name: 'mg/L' }, { type: 'value', name: 'μS/cm', splitLine: { show: false } }],
      series: [
        { name: 'COD', type: 'line', showSymbol: false, data: ser.map(x => x.cod), lineStyle: { color: '#3ff2ff' } },
        { name: '氨氮', type: 'line', showSymbol: false, data: ser.map(x => x.nh3), lineStyle: { color: '#2ee6a6' } },
        { name: '电导率', type: 'line', yAxisIndex: 1, showSymbol: false, data: ser.map(x => x.cond), lineStyle: { color: '#ffc53d' } },
      ],
    }
  }, [sensor])
  if (!sensor) return null
  const m = sensor.metrics || {}
  return <div className="hud-map-popup drh-pop drh-net-pop" role="dialog" aria-label="管网感知节点详情">
    <div className="drh-pop-h">
      <span>{sensor.name} <span className="t-muted" style={{ fontSize: 11 }}>{sensor.code}</span></span>
      <button type="button" className="drh-x" onClick={onClose} aria-label="关闭节点详情" title="关闭"><Icon n="x" s={14} /></button>
    </div>
    {sensor.kind === 'quality' ? <>
      <HudKv cols={4} items={[
        { k: 'COD', v: m.cod, unit: 'mg/L', n: 0 }, { k: '氨氮', v: m.nh3, unit: 'mg/L', n: 1 },
        { k: '电导率', v: m.conductivity, unit: 'μS', n: 0 }, { k: 'pH', v: m.ph, n: 1 },
        { k: 'DO', v: m.do, unit: 'mg/L', n: 1 }, { k: '浊度', v: m.turbidity, unit: 'NTU', n: 0 },
        { k: 'ORP', v: m.orp, unit: 'mV', n: 0 }, { k: 'TP/TN', v: `${m.tp ?? '--'}/${m.tn ?? '--'}` },
      ]} />
      {opt && <HudChart option={opt} height={135} />}
      {sensor.fingerprintTop?.length > 0 && <div style={{ fontSize: 11, color: 'var(--hud-t2)' }}>
        <b>水质指纹匹配：</b>
        {sensor.fingerprintTop.map(fp => <HudTag key={fp.code} c={fp.similarity >= 80 ? 'orange' : 'cyan'} style={{ marginLeft: 4 }}>
          {fp.industry}·{fp.name} {fmt(fp.similarity, 0)}%
        </HudTag>)}
      </div>}
    </> : <div className="drh-hint" style={{ color: 'var(--hud-t1)' }}>{sensor.alarmReason || JSON.stringify(m)}</div>}
  </div>
}

export function NetSegmentPopup({ selection, onClose, onOpenProfile }) {
  if (!selection) return null
  const segment = selection.trace?.segment || selection.segment || {}
  const trace = selection.trace
  const kind = KIND_NET[segment.kind] || segment.kind || '管段'
  const code = segment.code || selection.id || '管段详情'
  const field = (label, value) => <div className="drh-selection-cell" key={label}>{label}<b>{value == null || value === '' ? '--' : value}</b></div>
  return <div className="hud-map-popup drh-pop drh-net-pop" role="dialog" aria-label="管段追溯详情">
    <div className="drh-pop-h"><span>{code} · {kind}管 DN{segment.diameter ?? '--'}</span>
      <button type="button" className="drh-x" onClick={onClose} aria-label="关闭管段详情" title="关闭"><Icon n="x" s={14} /></button>
    </div>
    <div className="drh-selection-grid">
      {field('道路 / 管材', [segment.road, segment.material].filter(Boolean).join(' · ') || '--')}
      {field('结构缺陷（RI）', segment.riGrade || (segment.ri == null ? '--' : segment.ri))}
      {field('功能缺陷（MI）', segment.miGrade || (segment.mi == null ? '--' : segment.mi))}
      {field('CCTV 检测等级', segment.cctvGrade == null ? '--' : `${segment.cctvGrade} 级`)}
      {field('坡度 / 淤积', `${segment.slope == null ? '--' : `${fmt(segment.slope, 2)}‰`} / ${segment.siltRatio == null ? '--' : `${fmt(segment.siltRatio, 0)}%`}`)}
      {field('管段风险', segment.risk == null ? '--' : fmt(segment.risk, 0))}
      {field('上游检查井', trace?.upstreamManholes == null ? '--' : `${fmt(trace.upstreamManholes, 0)} 座`)}
      {field('关联排水户', trace?.upstreamHouseholds == null ? '--' : `${fmt(trace.upstreamHouseholds, 0)} 户`)}
      {field('下游追溯', trace?.downstream == null ? '--' : `${trace.downstream.length} 段`)}
    </div>
    <div className="drh-hint">{selection.err ? `追溯暂不可用：${selection.err}` : trace ? `已追溯至${trace.outfall?.id ? `排口 ${trace.outfall.code || ''}（${trace.outfall.river || '受纳水体缺测'}）` : '下游末端'}；纵断面可查看沿程高程、埋深和水位。` : '正在读取上下游管网、检查井与排水户追溯信息…'}</div>
    <div className="drh-bar" style={{ justifyContent: 'flex-end', marginBottom: 0 }}>
      <button type="button" className="hud-btn ghost sm" onClick={onOpenProfile}>查看纵断面</button>
    </div>
  </div>
}
