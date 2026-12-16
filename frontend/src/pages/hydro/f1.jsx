// 水利监测与安全辅助面板：三道防线、库容纳雨、闸门泄流只读、安全监测与大坝鉴定。
import React, { useMemo, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { CaliberPopover, CompactEmpty, HudPanel, HudAlertList, HudTag, HudDeepLink } from '../../components/hud'
import { SUP_C, SUP_LEGEND, SupSeg, supTimeAxis, supValAxis, supLine, supPie } from '../supply/common'
import { HYD_SAFE, hydMarks, hydLoading } from './common'
import { HydroDataQuality } from './hydro_quality'
import './f1.css'

export const f1Time = ts => {
  if (ts == null) return '--'
  const d = new Date(ts)
  if (Number.isNaN(d.getTime())) return '--'
  const p = n => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

const rateC = v => v == null ? undefined : v >= 95 ? SUP_C.ok : v >= 80 ? SUP_C.warn : SUP_C.danger

function F1Report({ title, block, empty, expanded }) {
  const misses = (block?.misses || []).slice(0, 4)
  return <section className="hyd-f1-def-card">
    <div className="hyd-f1-def-head">
      <h4>{title}</h4>
      <span className="hyd-f1-def-stat">
        <span>{block?.arrived ?? 0}/{block?.total ?? 0} · 缺报 {block?.miss ?? 0}</span>
        <b className="hyd-f1-k" style={{ color: rateC(block?.rate) }}>{block?.rate == null ? '--' : `${fmt(block.rate, 1)}%`}</b>
      </span>
    </div>
    <HydroDataQuality value={block} compact />
    {expanded && <div className="hyd-f1-layer-b">
      <p>心跳 {block?.heartbeat || '--'} · 时限 {block?.limitHours ?? '--'} 小时</p>
      {block?.total ? (misses.length ? misses.map(s => <div key={s.id} className="hyd-f1-miss"><span>{s.name}{s.kind ? ` · ${s.kind}` : ''} · 最近 {f1Time(s.lastTs)} · 滞后 {s.lagMin} 分钟</span><HydroDataQuality value={s} compact /></div>)
        : <div className="hyd-f1-miss">当前范围全部到报</div>) : <div className="hyd-f1-miss">{empty}</div>}
      {block?.rule && <div className="hyd-f1-cal">{block.rule}</div>}
    </div>}
  </section>
}

export function F1Defense({ q }) {
  const [detailOpen, setDetailOpen] = useState(false)
  const d = q?.data
  const fc = d?.meteo?.forecast || []
  const hasForecast = fc.some(x => x.mm != null)
  const totalMiss = (d?.hydro?.miss || 0) + (d?.eng?.miss || 0)
  return <HudPanel title="雨水情三道防线" icon="layers" flex={detailOpen ? 1.08 : 'none'} bodyStyle={{ padding: '8px 10px', overflow: 'hidden' }}
    ext={d && <>
      {(d.note || d.meteo?.rule || d.hydro?.rule || d.eng?.rule) && (
        <CaliberPopover label="口径" title="三道防线雨水情监测口径" align="left" width={340}>
          {d.note && <div>{d.note}</div>}
          {d.meteo?.rule && <div><b>气象防线：</b>{d.meteo.rule}</div>}
          {d.hydro?.rule && <div><b>水文防线：</b>{d.hydro.rule}</div>}
          {d.eng?.rule && <div><b>工程防线：</b>{d.eng.rule}</div>}
        </CaliberPopover>
      )}
      <button type="button" className={'hyd-f1-toggle' + (detailOpen ? ' on' : '')} aria-expanded={detailOpen} onClick={() => setDetailOpen(v => !v)}>
        {detailOpen ? '收起明细' : `展开明细${totalMiss ? ` (${totalMiss})` : ''}`}
      </button>
    </>}>
    {!d ? hydLoading(q) : <div className="hyd-f1-def-wrap">
      <div className="hyd-f1-def-list">
        <section className="hyd-f1-def-card">
          <div className="hyd-f1-def-head">
            <h4>气象 · 雷达与预报</h4>
            {hasForecast
              ? <div className="hyd-f1-forecast-line">{fc.map(x => <span key={x.hours}><b>{x.hours}h</b>{fmt(x.mm, 1)}mm</span>)}</div>
              : <span className="hyd-f1-def-muted">暂无预报报文</span>}
          </div>
          <HydroDataQuality value={d.meteo} compact />
          {detailOpen && <div className="hyd-f1-layer-b">
            <p>{d.meteo?.radar}</p>
            {d.meteo?.rule && <div className="hyd-f1-cal">{d.meteo.rule}</div>}
          </div>}
        </section>
        <F1Report title="水文 · 雨量水位站到报率" block={d.hydro} empty="当前范围没有雨量站或水文站" expanded={detailOpen} />
        <F1Report title="工程 · 安全监测到报率" block={d.eng} empty="当前范围没有工程安全监测点" expanded={detailOpen} />
      </div>
    </div>}
  </HudPanel>
}

function storageOption(feat) {
  const curve = feat.curve || []
  return {
    grid: { left: 46, right: 16, top: 26, bottom: 24 },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis' },
    xAxis: { ...supValAxis('水位 m'), type: 'value' },
    yAxis: supValAxis('万m³', { scale: false }),
    series: [
      supLine('库容曲线', curve.map(p => [p.level, p.storageWan]), SUP_C.aqua, {
        showSymbol: true, symbolSize: 5,
        markLine: hydMarks([['xAxis', feat.level, '当前 ' + fmt(feat.level, 2), SUP_C.warn]]),
      }),
      { name: '当前库容', type: 'scatter', data: [[feat.level, feat.storageWan]], symbolSize: 10, itemStyle: { color: SUP_C.orange } },
    ],
  }
}

export function F1Storage({ feat, loading, error, rule }) {
  const opt = useMemo(() => feat?.curve?.length ? storageOption(feat) : null, [feat])
  const lv = feat?.levels || {}
  return <HudPanel title={feat ? `${feat.name} · 库容与纳雨` : '库容曲线与纳雨'} icon="drop" flex={1.15} bodyStyle={{ padding: '6px 10px' }}
    ext={rule && <CaliberPopover label="口径" title="库容曲线与纳雨能力口径" align="left">
      <div>可纳雨能力 = (防洪高库容 − 当前库容) × 10 / 集雨面积</div>
      <div>{rule}</div>
    </CaliberPopover>}>
    {error ? <div className="hud-empty">{error}</div>
      : !feat ? (loading ? <div className="loading">加载中…</div> : <CompactEmpty title="暂无特征水位台账" hint="选择水库后显示特征水位与库容曲线" />)
        : <div className="hyd-f1-scroll">
          <div className="hyd-f1-levels">汛限 {fmt(lv.floodLimit, 2)} · 正常蓄 {fmt(lv.normal, 2)} · 设计 {fmt(lv.design, 2)} · 校核 {fmt(lv.check, 2)} · 防洪高 {fmt(lv.floodHigh, 2)} m</div>
          <div className="hyd-f1-row"><span>水位 / 入库 / 出库</span><b>{fmt(feat.level, 2)} m · {fmt(feat.inflow, 1)} / {fmt(feat.outflow, 1)} m³/s</b></div>
          <div className="hyd-f1-row"><span>当前库容 · 至汛限 / 防洪高剩余</span><b>{fmt(feat.storageWan, 1)} · {fmt(feat.remainToLimitWan, 1)} / {fmt(feat.remainToHighWan, 1)} 万m³</b></div>
          <div className="hyd-f1-row"><span>可纳雨能力</span><b style={{ color: feat.rainCapMm < 0 ? SUP_C.danger : SUP_C.aqua }}>{fmt(feat.rainCapAvailMm, 1)} mm</b></div>
          <div className="hyd-f1-quality-strip">
            <span className="hyd-f1-qitem"><span className="hyd-f1-qlabel">水情</span><HydroDataQuality value={feat} compact /></span>
            <span className="hyd-f1-qitem"><span className="hyd-f1-qlabel">曲线</span><HydroDataQuality value={{ source: feat.curveSource, quality: feat.curveQuality, collectedAt: feat.curveCollectedAt }} compact /></span>
            <span className="hyd-f1-qitem"><span className="hyd-f1-qlabel">库容</span><HydroDataQuality value={feat.storageMeta} compact /></span>
            <span className="hyd-f1-qitem"><span className="hyd-f1-qlabel">纳雨</span><HydroDataQuality value={feat.rainCapMeta} compact /></span>
          </div>
          {opt ? <div style={{ flex: 1, minHeight: 118 }}><Chart option={opt} /></div> : <CompactEmpty title="暂无库容曲线点位" hint="接入水位-库容关系表后自动绘制" />}
        </div>}
  </HudPanel>
}

function gateCurveOption(g) {
  const by = new Map()
  ;(g.curves || []).forEach(p => {
    const k = String(p.upLevel)
    if (!by.has(k)) by.set(k, [])
    by.get(k).push(p)
  })
  const colors = [SUP_C.primary, SUP_C.aqua, SUP_C.ai, SUP_C.warn]
  const series = []
  let i = 0
  for (const [k, pts] of by) {
    pts.sort((a, b) => a.opening - b.opening)
    series.push(supLine(`上游 ${k} m`, pts.map(p => [p.opening, p.flow]), colors[i % colors.length], {}))
    i++
  }
  series.push({ name: '当前工况', type: 'scatter', data: [[g.actualPct, g.flow]], symbolSize: 11, itemStyle: { color: SUP_C.orange } })
  return {
    grid: { left: 42, right: 12, top: 26, bottom: 22 },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'value', name: '开度 %', min: 0, max: 100, nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', fontSize: 11 } },
    yAxis: supValAxis('m³/s', { scale: false }),
    series,
  }
}

export function F1GatePanel({ rows, cur, onPick, error, rule }) {
  const g = cur?.f1
  const opt = useMemo(() => g?.curves?.length ? gateCurveOption(g) : null, [g])
  return <HudPanel title="闸门泄流 · 远控只读" icon="pump" flex={1.15} bodyStyle={{ padding: '6px 10px' }}
    ext={<>
      <span className="sup-ext">不下发</span>
      <CaliberPopover label="口径" title="闸站泄流与只读权限说明" align="right">
        <div>操作记录只读，驾驶舱不提供开闸、关闸或控制指令下发。</div>
        <div>泵站按开机流量计泄量，不绘制孔流曲线。</div>
        {(rule || g?.caliber) && <div>{rule || g.caliber}</div>}
      </CaliberPopover>
    </>}>
    {error ? <div className="hud-empty">{error}</div> : <div className="hyd-f1-scroll">
      <div className="hyd-f1-ro">远控只读，不下发</div>
      {!rows ? <div className="loading">加载中…</div> : rows.length === 0 ? <CompactEmpty title="暂无闸站泵站" hint="当前管辖范围未配置闸站或泵站" /> : rows.map(x => <div key={x.id} className={'hyd-f1-pick' + (x.id === cur?.id ? ' on' : '')} onClick={() => onPick?.(x)}>
        <div className="hyd-f1-pick-top">
          <b>{x.name} · {x.state || x.f1?.state || ''}</b>
          <span>{x.f1 ? `开度 ${fmt(x.f1.actualPct, 1)}% · 泄量 ${fmt(x.f1.flow, 1)} m³/s` : `开${x.kind === '节制闸' ? '孔' : '机'} ${x.on}/${x.units}`}</span>
        </div>
        <HydroDataQuality value={x.f1 || x} compact />
      </div>)}
      {g && <>
        <div className="hyd-f1-row"><span>状态</span><b>{g.state}</b></div>
        <div className="hyd-f1-row"><span>实际开度 / 指令开度 / 差</span><b>{fmt(g.actualPct, 1)}% / {fmt(g.cmdPct, 1)}% / {fmt(g.diffPct, 1)}</b></div>
        <div className="hyd-f1-row"><span>{g.flowSource || '泄量'}</span><b>{fmt(g.flow, 1)} m³/s</b></div>
        <HydroDataQuality value={g.flowMeta} compact />
        <div className="hyd-f1-row"><span>上游水位</span><b>{fmt(g.upLevel, 2)} m</b></div>
        {opt ? <div style={{ height: 140 }}><Chart option={opt} /></div> : <CompactEmpty title="泵站按开机流量计泄量" hint="无孔流开度-泄量关系曲线" />}
        {(g.ops || []).map((o, i) => <div key={i} className="hyd-f1-miss">{f1Time(o.ts)} {o.action} · 指令 {fmt(o.cmdPct, 1)}% → 实际 {fmt(o.actualPct, 1)}% · {o.by} · {o.result}</div>)}
      </>}
      <HudDeepLink to="/biz/equip/ledger" params={{ kind: 'gate' }}>去业务系统查看闸站泵站台账</HudDeepLink>
    </div>}
  </HudPanel>
}

function safetyOption(series, point, histMax, histMin) {
  const pad = Math.max(0.05, Math.abs((histMax || 0) - (histMin || 0)) * 0.12)
  const marks = hydMarks([
    ['yAxis', histMax, '历史极大 ' + fmt(histMax, 2), SUP_C.danger],
    ['yAxis', histMin, '历史极小 ' + fmt(histMin, 2), SUP_C.primary],
  ])
  marks.data = marks.data.map(d => ({
    ...d,
    label: { ...d.label, position: 'insideStartTop', distance: 2 },
  }))
  return {
    grid: { left: 42, right: 12, top: 22, bottom: 20 },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: supValAxis(point?.unit || '', {
      splitNumber: 3,
      min: v => Math.min(v.min, histMin ?? v.min) - pad,
      max: v => Math.max(v.max, histMax ?? v.max) + pad,
    }),
    series: [supLine(point?.kind || '测值', series.map(x => [x.ts, x.value]), SUP_C.aqua, {
      markLine: marks,
    })],
  }
}

const KINDS = [['', '全部'], ['渗压', '渗压'], ['位移', '位移'], ['扬压力', '扬压力']]

export function F1SafetyChart({ point, q, kind, onKind, flex = 1 }) {
  const series = q?.data?.series
  const meta = q?.data?.point || point
  const hasSeries = Boolean(series?.some(x => x.value != null))
  const opt = useMemo(() => hasSeries ? safetyOption(series, meta, meta?.histMax, meta?.histMin) : null, [hasSeries, series, meta])
  const over = meta?.exceeded
  return <HudPanel title={meta ? `${meta.name} · 过程线` : '安全监测过程线'} icon="activity" flex={flex} bodyStyle={{ padding: '6px 10px' }}
    ext={<>
      <SupSeg value={kind} onChange={onKind} options={KINDS} />
      {q?.data?.rule && <CaliberPopover label="口径" title="安全监测极值判定口径" align="right">{q.data.rule}</CaliberPopover>}
    </>}>
    {!point && !meta ? (q?.error ? <div className="hud-empty">{q.error}</div> : <CompactEmpty title="暂无监测点" hint="选择工程或监测点查看过程线" />)
      : !series ? hydLoading(q) : <div className="hyd-f1-scroll">
        <HydroDataQuality value={meta} compact />
        <div className="hyd-f1-levels">当前 {fmt(meta.value, 3)} {meta.unit} · 历史极大 {fmt(meta.histMax, 3)}（{meta.histYear || '--'} 年）· 历史极小 {fmt(meta.histMin, 3)}{over ? ` · 近 72h 峰值 ${fmt(meta.peak, 3)} 已超历史极大` : ' · 近 72h 未超历史极大'}</div>
        {opt ? <div style={{ flex: 1, minHeight: 120 }}><Chart option={opt} /></div> : <CompactEmpty title="暂无实测安全监测过程" hint="传感器上报监测序列后自动绘制过程线" />}
      </div>}
  </HudPanel>
}

export function F1Exceed({ items, onPick, flex = 1 }) {
  const rows = items && items.map(p => ({
    id: p.id, lv: 1, tag: <HudTag c="red">超极值</HudTag>,
    title: `${p.objectName} · ${p.kind} · 峰值 ${fmt(p.peak, 2)} > 历史 ${fmt(p.histMax, 2)} ${p.unit || ''}`,
    time: f1Time(p.peakTs),
  }))
  return <HudPanel title="超历史极值" icon="alert" flex={flex} bodyStyle={{ padding: '6px 10px' }} ext={<span className="sup-ext">{items ? `${items.length} 点` : ''}</span>}>
    <HudAlertList items={rows} empty="近 72 小时没有测点超过历史极大值" onItem={a => onPick?.(a.id)} />
  </HudPanel>
}

export function F1DamPie({ appraisal, loading, error }) {
  const hasDams = Boolean((appraisal?.classes || []).some(x => x.n))
  const opt = useMemo(() => hasDams ? supPie((appraisal.classes || []).map((x, i) => ({ name: x.k, value: x.n, itemStyle: { color: HYD_SAFE[i + 1]?.[1] } })),
    { center: ['30%', '48%'], radius: ['40%', '66%'] }) : null, [hasDams, appraisal])
  return <HudPanel title="大坝鉴定类别" icon="shield" flex={hasDams ? 0.85 : 'none'} bodyStyle={{ padding: '6px 10px' }}
    ext={appraisal && <CaliberPopover label="口径" title="大坝安全鉴定分类口径" align="right">
      <div>一类坝 {appraisal.class1 ?? 0} · 二类坝 {appraisal.class2 ?? 0} · 三类坝 {appraisal.class3 ?? 0}</div>
      {appraisal.standardName && <div>依据：《{appraisal.standardName}》</div>}
    </CaliberPopover>}>
    {error ? <div className="hud-empty">{error}</div>
      : !appraisal ? (loading ? <div className="loading">加载中…</div> : <CompactEmpty title="暂无鉴定台账" hint="录入大坝安全鉴定记录后展示分类占比" />)
        : <>
          <HydroDataQuality value={appraisal} compact />
          {opt ? <div style={{ flex: 1, minHeight: 150 }}><Chart option={opt} /></div> : <CompactEmpty title="当前范围暂无水库大坝" hint="仅统计水库大坝安全鉴定类别" />}
        </>}
  </HudPanel>
}

export function F1DamList({ appraisal, loading, error, legacyDue }) {
  const items = appraisal && (appraisal.list || []).map(x => ({
    id: x.id, lv: x.class === 3 ? 1 : x.due ? 2 : 4,
    tag: <HudTag c={HYD_SAFE[x.class]?.[2] || 'gray'}>{x.className}</HudTag>,
    title: `${x.name} · ${x.appraisalYear} 年鉴定`,
    time: !x.due ? `距期满 ${x.yearsToDue} 年` : x.overdueYears > 0 ? `超期 ${x.overdueYears} 年` : '本年到期',
  }))
  return <HudPanel title="一类坝至三类坝 · 超期年数" icon="calendar" flex={1.15} bodyStyle={{ padding: '6px 10px' }}
    ext={<>
      <span className="sup-ext">{appraisal ? `超期 ${appraisal.overdue} · 期满 ${appraisal.due}` : ''}</span>
      {appraisal && <CaliberPopover label="口径" title="大坝安全分类与鉴定周期" align="right">
        {(appraisal.classes || []).map(x => <div key={x.k}><b>{x.k}（{x.n} 座）：</b>{x.meaning}</div>)}
        {appraisal.standard && <div>{appraisal.standard}</div>}
        <div>运行台账另记到期 {legacyDue ?? '--'} 处（含水闸、泵站、堤防，周期与大坝办法不同）。本卡只统计水库大坝。</div>
      </CaliberPopover>}
    </>}>
    {error ? <div className="hud-empty">{error}</div> : !appraisal ? (loading ? <div className="loading">加载中…</div> : <CompactEmpty title="暂无鉴定台账" hint="暂未检索到水库大坝鉴定档案" />) : <div className="hyd-f1-scroll">
      <HudAlertList items={items} empty="当前范围没有水库大坝" />
    </div>}
  </HudPanel>
}
