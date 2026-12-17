import React, { useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { api } from '../../../api'
import { DataTable, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudTag, HudAlertList, Icon, deepLink } from '../../../components/hud'
import { LEG } from '../shared/common'
import { wapi } from '../shared/wapi'
import { HudRange, WwTop, WwCap, WwToast, Loading, Empty } from '../shared/hud'
import T25Quality from './T25Block'
import QualityPro from './pro/QualityPro'
import '../shared/wwtp.css'

const ITEMS = [['cod_out', 'COD'], ['nh3_out', '氨氮'], ['tn_out', '总氮'], ['tp_out', '总磷']]
const RANGES = [{ k: '7d', t: '近7天', days: 7, preset: 'last_7d' }, { k: '30d', t: '近30天', days: 30, preset: 'last_30d' }]
const LV = { 1: ['red', '紧急'], 2: ['orange', '重要'], 3: ['amber', '一般'] }
const rateCls = r => r >= 99.9 ? 'ok' : r >= 95 ? 'warn' : 'bad'
const ago = t => {
  if (!t) return ''
  const m = Math.round((Date.now() - new Date(t)) / 60000)
  return m < 60 ? `${m}分钟前` : m < 1440 ? `${Math.floor(m / 60)}小时前` : `${Math.floor(m / 1440)}天前`
}
const IN_CODES = { cod_out: 'cod_in', nh3_out: 'nh3_in', tn_out: 'tn_in', tp_out: 'tp_in' }
const STD_LABEL = '苏州特别排放限值 / GB 18918 一级A'
const num = v => v == null || v === '' || !Number.isFinite(Number(v)) ? null : Number(v)
// 限值余量 % = (日均限值 − 实测均值) / 日均限值；任一缺失返回 null（显示 --，不补零），负值表示已超限值
const marginOf = (avg, lim) => { const a = num(avg), l = num(lim); return a != null && l != null && l > 0 ? (l - a) / l * 100 : null }
// 去除率 % = (进水 − 出水) / 进水；进水缺失或 ≤0 时无意义，返回 null
const removalOf = (inV, outV) => { const i = num(inV), o = num(outV); return i != null && o != null && i > 0 ? (i - o) / i * 100 : null }
const pct = (v, n = 1) => v == null ? '--' : (+v).toFixed(n) + '%'
const marginColor = m => m == null ? undefined : m < 0 ? 'var(--hud-danger)' : m < 20 ? 'var(--hud-warn)' : 'var(--hud-ok)'
const csvNum = (v, n) => num(v) == null ? '--' : num(v).toFixed(n)
// 水质合规 CSV：UTF-8 BOM 便于 Excel 识别中文；缺值严格输出 --
function downloadCsv(name, rows) {
  const esc = v => { const t = v == null ? '' : String(v); return /[",\r\n]/.test(t) ? '"' + t.replace(/"/g, '""') + '"' : t }
  const text = '\uFEFF' + rows.map(r => r.map(esc).join(',')).join('\r\n')
  const url = URL.createObjectURL(new Blob([text], { type: 'text/csv;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url; a.download = name; document.body.appendChild(a); a.click(); a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
const heatVM = { dimension: 2, min: 0, max: 110, calculable: false, orient: 'horizontal', left: 'center', bottom: 2, itemWidth: 10, itemHeight: 200, textStyle: { color: '#9ec5ea', fontSize: 11 },
  inRange: { color: ['#0c2a52', '#1e6fb8', '#2dd4bf', '#fbbf24', '#fb923c', '#f87171'] }, text: ['占限值110%', '0%'] }

// 水质合规 /wwtp/quality（E 范式）：顶部范围条 + 5 张 KPI + 页内三视图切换（合规总览 / 厂级合规研判 / 质控与许可），锁在 1080 舞台内
const VIEWS = [{ k: 'overview', t: '合规总览' }, { k: 'pro', t: '厂级合规研判' }, { k: 'qc', t: '质控与许可' }]

export default function Quality() {
  const go = useNavigate(), { pathname, search } = useLocation()
  const [view, setView] = useState(() => {
    const tab = new URLSearchParams(search).get('tab')
    return VIEWS.some(v => v.k === tab) ? tab : 'overview'
  })
  const [rk, setRk] = useState('30d')
  const [hk, setHk] = useState('all')
  const [cp, setCp] = useState(null)
  const [byPlant, setByPlant] = useState(null)
  const [byIn, setByIn] = useState(null)   // 各厂进水四项期间均值（去除率口径）
  const [alarms, setAlarms] = useState(null)
  const [ackA, setAckA] = useState(null)
  const [qPid, setQPid] = useState(null)   // 预警确认气泡（白名单第 1 类）
  const [busy, setBusy] = useState(false)
  const [toast, setToast] = useState(null)
  const r = RANGES.find(x => x.k === rk)

  useEffect(() => {
    let active = true
    setCp(null); setByPlant(null); setByIn(null)
    wapi.compliance({ days: r.days }).then(d => active && setCp(d)).catch(() => active && setCp({ plants: [], summary: [], periods: [], days: [], heat: {}, hourDist: {} }))
    // 限值占比（厂×指标）走指标语义层 DSL：各厂出水四项期间均值
    api.metricQuery({ metrics: ITEMS.map(i => i[0]), groupBy: 'plant', timeRange: { preset: r.preset } }).then(d => active && setByPlant(d)).catch(() => active && setByPlant({ rows: [] }))
    api.metricQuery({ metrics: Object.values(IN_CODES), groupBy: 'plant', timeRange: { preset: r.preset } }).then(d => active && setByIn(d)).catch(() => active && setByIn({ rows: [] }))
    return () => { active = false }
  }, [rk])
  const loadAlarms = () => wapi.alarms({ category: '水质', status: 'active' }).then(d => setAlarms(d.list)).catch(() => setAlarms([]))
  useEffect(() => { loadAlarms() }, [])
  useEffect(() => { if (toast) { const t = setTimeout(() => setToast(null), 5000); return () => clearTimeout(t) } }, [toast])

  const single = cp?.plants?.length === 1
  const limit = Object.fromEntries((cp?.summary || []).map(s => [s.code, s.limit]))
  const heatOpt = useMemo(() => {
    if (!cp || !byPlant) return null
    const base = { animation: false, tooltip: { trigger: 'item', confine: true }, visualMap: heatVM, grid: { left: 10, right: 16, top: 10, bottom: 56, containLabel: true } }
    if (hk === 'all' && !single) {
      const plants = byPlant.rows.map(x => x.dim)
      const data = []
      byPlant.rows.forEach((row, y) => ITEMS.forEach(([k], x) => { if (row[k] != null && limit[k]) data.push([x, y, +(row[k] / limit[k] * 100).toFixed(1), row[k]]) }))
      return { ...base,
        tooltip: { trigger: 'item', confine: true, formatter: p => `${plants[p.value[1]]} · 出水${ITEMS[p.value[0]][1]}<br/>期间均值 ${p.value[3]} mg/L（限值 ${limit[ITEMS[p.value[0]][0]]}）<br/>占限值 <b>${p.value[2]}%</b>` },
        xAxis: { type: 'category', data: ITEMS.map(i => '出水' + i[1]), splitArea: { show: true }, axisLabel: { color: '#9ec5ea', interval: 0 } },
        yAxis: { type: 'category', data: plants, axisLabel: { color: '#cbd5e1' } },
        series: [{ type: 'heatmap', data, label: { show: true, color: '#fff', formatter: p => p.value[2] + '%' }, itemStyle: { borderColor: '#071426', borderWidth: 2, borderRadius: 3 } }] }
    }
    // 厂×日（单项）或 单厂时 指标×日：日最大值占限值
    const days = cp.days
    let rows, cell
    if (hk === 'all') { // 单厂
      const pid = cp.plants[0]?.plantId
      rows = ITEMS.map(i => '出水' + i[1]); cell = (y, d) => cp.heat[pid]?.[ITEMS[y][0]]?.[d]
    } else {
      rows = cp.plants.map(p => p.name); cell = (y, d) => cp.heat[cp.plants[y].plantId]?.[hk]?.[d]
    }
    const data = []
    rows.forEach((_, y) => days.forEach((d, x) => { const v = cell(y, d); if (v != null) data.push([x, y, +(v * 100).toFixed(1)]) }))
    return { ...base,
      tooltip: { trigger: 'item', confine: true, formatter: p => `${rows[p.value[1]]} · ${days[p.value[0]]}<br/>日最大值占限值 <b>${p.value[2]}%</b>` },
      xAxis: { type: 'category', data: days, splitArea: { show: true }, axisLabel: { color: '#7f9bb8', hideOverlap: true, formatter: v => String(v).length === 10 ? String(v).slice(5) : v } },
      yAxis: { type: 'category', data: rows, axisLabel: { color: '#cbd5e1' } },
      series: [{ type: 'heatmap', data, itemStyle: { borderColor: '#071426', borderWidth: 1 } }] }
  }, [cp, byPlant, hk])

  const hourOpt = useMemo(() => cp && {
    animation: false,
    grid: { left: 10, right: 14, top: 42, bottom: 10, containLabel: true },
    legend: { ...LEG, top: 0, left: 'center', type: 'scroll', itemGap: 10 },
    tooltip: { trigger: 'axis', confine: true },
    xAxis: { type: 'category', data: Array.from({ length: 24 }, (_, i) => i + '时'), axisLabel: { color: '#7f9bb8', interval: 2, hideOverlap: true, margin: 8 } },
    yAxis: { type: 'value', name: '小时数', minInterval: 1, nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', margin: 8 } },
    series: ITEMS.map(([k, n], i) => ({ name: n, type: 'bar', stack: 'h', data: cp.hourDist[k] || [], barMaxWidth: 16, itemStyle: { color: ['#38bdf8', '#2dd4bf', '#fbbf24', '#fb923c'][i] } })),
  }, [cp])

  const sumOf = k => cp?.summary?.find(s => s.code === k)
  const totalOver = (cp?.summary || []).reduce((a, s) => a + s.over, 0)
  const totalNear = (cp?.summary || []).reduce((a, s) => a + s.near, 0)
  const measuredDays = (cp?.summary || []).reduce((a, s) => a + (s.measuredDays || 0), 0)
  const passDays = (cp?.summary || []).reduce((a, s) => a + (s.passDays || 0), 0)
  // 进出水污染物逐厂汇总：出水均值/限值取合规接口（许可日均限值），进水均值取指标语义层，同厂按名称对齐
  const inRows = Object.fromEntries((byIn?.rows || []).map(x => [x.dim, x]))
  const qRows = (cp?.plants || []).flatMap(p => ITEMS.map(([k, n]) => {
    const it = p.items?.[k], inV = num(inRows[p.name]?.[IN_CODES[k]]), outV = num(it?.avg)
    return { plant: p.name, code: k, name: n, inV, outV, limit: num(it?.limit), max: num(it?.max), rate: num(it?.rate), removal: removalOf(inV, outV), margin: marginOf(outV, it?.limit) }
  }))
  const removalSum = Object.fromEntries(ITEMS.map(([k]) => {
    const vs = qRows.filter(x => x.code === k && x.removal != null).map(x => x.removal)
    return [k, vs.length ? vs.reduce((a, b) => a + b, 0) / vs.length : null]
  }))
  const marginSum = Object.fromEntries(ITEMS.map(([k]) => { const s = sumOf(k); return [k, marginOf(s?.avg, s?.limit)] }))
  const exportCsv = () => {
    if (!cp) return
    const head = ['厂站', '指标', '进水均值(mg/L)', '出水均值(mg/L)', '综合去除率(%)', '日均限值(mg/L)', '限值余量(%)', '出水最大值(mg/L)', '日均达标率(%)', '达标判定', '执行限值']
    const body = qRows.map(x => [x.plant, x.code === 'tp_out' ? '总磷(TP)' : x.name, csvNum(x.inV, 3), csvNum(x.outV, 3), csvNum(x.removal, 1), csvNum(x.limit, 3), csvNum(x.margin, 1), csvNum(x.max, 3), csvNum(x.rate, 2),
      x.outV == null || x.limit == null ? '--' : x.outV <= x.limit ? '达标' : '超标', STD_LABEL])
    const stamp = new Date().toISOString().slice(0, 10).replace(/-/g, '')
    downloadCsv(`水质合规_${r.t}_${stamp}.csv`, [head, ...body, [], [`统计周期 ${r.t}；均值为期间均值；限值余量=(日均限值-出水均值)/日均限值，负值为超限；去除率=(进水-出水)/进水；缺值显示 --`]])
  }
  const hourEmpty = cp && !ITEMS.some(([k]) => (cp.hourDist[k] || []).some(v => v > 0))

  const doAck = () => {
    const a = ackA
    setBusy(true)
    api.alarmUpdate(a.id, 'ack').then(() => { setToast({ ok: true, msg: `已确认预警：${a.plantName} · ${a.title}` }); setAckA(null); loadAlarms() })
      .catch(e => setToast({ ok: false, msg: '确认失败：' + e.message }))
      .finally(() => setBusy(false))
  }
  const alarmItems = alarms?.map(a => ({
    id: a.id, lv: a.level, raw: a, time: ago(a.createdAt),
    tag: <HudTag c={LV[a.level]?.[0] || 'cyan'}>{LV[a.level]?.[1] || '提示'}</HudTag>,
    title: `${a.source === 'ai' ? 'AI 预测 · ' : ''}${a.plantName} · ${a.title}`,
  }))
  const rateKpi = (a, b) => [a, b].map(([k, n]) => { const s = sumOf(k); return { k: `${n}达标率`, v: s?.rate, n: 2, unit: '%', color: s && s.rate < 99.9 ? 'var(--hud-warn)' : undefined } })

  const qPlant = cp?.plants?.some(p => p.plantId === qPid) ? qPid : cp?.plants?.[0]?.plantId
  return <div className="ww-e ww-quality-page" style={{ position: 'relative', overflow: 'hidden', gap: 12, gridTemplateColumns: 'repeat(3,minmax(0,1fr))',
    gridTemplateRows: view === 'overview' ? '40px minmax(96px,auto) minmax(0,1fr) minmax(0,1fr)' : '40px minmax(96px,auto) minmax(0,1fr)' }}>
    <div style={{ position: 'absolute', left: 0, right: 0, top: 48, height: 0, zIndex: 80 }}><WwToast t={toast} /></div>
    <WwTop style={{ gridColumn: '1/-1' }} left={<>
      <WwCap k="统计范围" v={cp?.plants?.length ?? '--'} unit="座污水厂" />
      <HudSeg value={view} onChange={setView} items={VIEWS} />
      <span className="t-muted" style={{ fontSize: 12 }}>对标 苏州特别排放限值 / GB 18918 一级A：达标率按日均判定；小时预警线为日均限值{(cp?.warn ?? .8) * 100}%，瞬时限值另行判定</span>
      {cp?.plants?.length > 1 && <select aria-label="选择污水厂" value={qPlant || ''} onChange={e => setQPid(+e.target.value)} style={{ marginLeft: 8, height: 30, padding: '0 8px', borderRadius: 6, background: '#0d1e38', color: '#dbeafe', border: '1px solid rgba(148,195,240,.3)' }}>
        {cp.plants.map(p => <option key={p.plantId} value={p.plantId}>{p.name}</option>)}
      </select>}
    </>} right={<>
      <HudRange value={rk} onChange={setRk} ranges={RANGES} />
      <button className="hud-btn ghost sm" disabled={!cp} onClick={exportCsv} title="导出各厂 COD / 氨氮 / 总氮 / 总磷(TP) 进出水均值、去除率与达标判定（UTF-8 BOM，缺值显示 --）">导出水质合规 CSV</button>
    </>} />

    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k="出水综合达标率（四项日均）" icon="checkSq" v={measuredDays ? passDays / measuredDays * 100 : null} n={2} unit="%" color="var(--hud-ok)"
        sub={cp?.rateBasis || ('达标 ' + passDays + ' / 实测 ' + measuredDays + ' 项日')} />
      <HudKpi k="COD / 氨氮" icon="drop" kind="dual" sv={rateKpi(ITEMS[0], ITEMS[1])} />
      <HudKpi k="总氮 / 总磷" icon="flask" kind="dual" sv={rateKpi(ITEMS[2], ITEMS[3])} />
      <HudKpi k="超限 / 预警小时" icon="alert" kind="dual" sv={[
        { k: '超限', v: cp ? totalOver : null, n: 0, unit: 'h', color: totalOver ? 'var(--hud-danger)' : 'var(--hud-ok)' },
        { k: '预警', v: cp ? totalNear : null, n: 0, unit: 'h', color: 'var(--hud-warn)' },
      ]} />
      <HudKpi k="预警时段" icon="clock" v={cp?.periodsTotal} n={0} unit="段" sub={`未关闭水质预警 ${alarms?.length ?? '--'} 条`} />
    </HudKpis>

    {view === 'pro' ? (qPlant ? <QualityPro key={qPlant + '/' + rk} pid={qPlant} days={r.days} plantName={cp?.plants?.find(p => p.plantId === qPlant)?.name} /> : <Loading />)
      : view === 'qc' ? (qPlant ? <T25Quality pid={qPlant} /> : <Loading />)
      : <>
    <HudPanel title="限值占比热力图" icon="grid" style={{ gridColumn: '1/3' }}
      ext={<HudSeg items={[{ k: 'all', t: single ? '四项×日' : '厂×四项' }, ...ITEMS.map(([k, n]) => ({ k, t: n + (single ? '×日' : ' 厂×日') }))]} value={hk} onChange={setHk} />}>
      {heatOpt ? <HudChart key={hk + rk} option={heatOpt} /> : <Loading />}
    </HudPanel>
    <HudPanel title={single ? `${cp.plants[0].name} · 出水四项合规明细` : '各厂出水四项达标率'} icon="list" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}>
      {!cp ? <Loading /> : !(single ? cp.summary : cp.plants).length ? <Empty /> : <div className="ww-scroll">{single ? <DataTable rows={cp.summary} rowKey="code" columns={[
        { k: 'name', t: '指标', r: x => <span style={{ color: '#f1f5f9' }}>{x.name}</span> },
        { k: 'rate', t: '达标率', r: x => <b className={'ww-rate ' + rateCls(x.rate)}>{fmt(x.rate, 2)}%</b> },
        { k: 'near', t: '预警/超限h', r: x => <span className="num"><span style={{ color: 'var(--hud-warn)' }}>{x.near}</span> / <span style={{ color: x.over ? 'var(--hud-danger)' : 'var(--hud-ok)' }}>{x.over}</span></span> },
        { k: 'avg', t: '均值', r: x => <span className="num">{fmt(x.avg, 3)}</span> },
        { k: 'max', t: '最大值', r: x => <span className="num">{fmt(x.max, 3)} <small className="t-muted">({fmt(x.max / x.limit * 100, 0)}%)</small></span> },
        { k: 'limit', t: '限值', r: x => <span className="num t-muted">{x.limit}</span> },
        { k: 'margin', t: '限值余量', r: x => { const m = marginOf(x.avg, x.limit); return <b className="num" style={{ color: marginColor(m) }}>{m == null ? '--' : m < 0 ? '超限 ' + pct(-m) : '余 ' + pct(m)}</b> } },
        { k: 'removal', t: '去除率', r: x => <span className="num">{pct(qRows.find(y => y.code === x.code)?.removal)}</span> },
      ]} /> : <DataTable rows={cp.plants} rowKey="plantId" columns={[
        { k: 'name', t: '厂站', r: p => <span style={{ color: '#f1f5f9' }}>{p.name}</span> },
        ...ITEMS.map(([k, n]) => ({ k, t: n, r: p => { const it = p.items[k]; return it ? <span title={`预警 ${it.near} h · 最大 ${it.max}`}>
          <span className={'ww-rate ' + rateCls(it.rate)}>{fmt(it.rate, 1)}%</span>{it.near > 0 && <small style={{ color: 'var(--hud-warn)' }}> 警{it.near}h</small>}</span> : '--' } })),
        { k: 'rate', t: '综合', r: p => <b className={'ww-rate ' + rateCls(p.rate)}>{fmt(p.rate, 2)}%</b> },
      ]} />}</div>}
      {cp?.plants?.length > 0 && <div className="t-muted" style={{ fontSize: 12, marginTop: 6, flex: 'none' }} title={STD_LABEL}>
        限值余量（{STD_LABEL}）：{ITEMS.map(([k, n]) => <span key={k} style={{ marginRight: 8 }}>{n} <b className="num" style={{ color: marginColor(marginSum[k]) }}>{marginSum[k] == null ? '--' : marginSum[k] < 0 ? '超' + pct(-marginSum[k]) : pct(marginSum[k])}</b></span>)}
        <br />进出水综合去除率：{ITEMS.map(([k, n]) => <span key={k} style={{ marginRight: 8 }}>{n} <b className="num">{pct(removalSum[k])}</b></span>)}
        {!single && <><br />警 n h：期间达到预警线（限值 80%）的小时数</>}
      </div>}
    </HudPanel>

    <HudPanel title="超限/预警时段 · 按小时分布" icon="chart">
      {!cp ? <div className="hud-skel" style={{ flex: 1 }} /> : hourEmpty ? <Empty text="期间无超限/预警时段" /> : <HudChart key={'h' + rk} option={hourOpt} />}
    </HudPanel>
    <HudPanel title="超限/预警时段明细" icon="clock" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
      ext={<span>共 {cp?.periodsTotal ?? 0} 段{cp?.periodsTotal > (cp?.periods?.length || 0) ? `，显示最新 ${cp.periods.length} 段` : '，最新在前'}</span>}>
      {!cp ? <Loading /> : !cp.periods?.length ? <Empty text="期间无超限/预警时段" /> : <div className="ww-scroll"><DataTable rows={cp.periods.map((p, i) => ({ ...p, id: i }))} columns={[
        { k: 'plantName', t: '厂站', w: 64 },
        { k: 'name', t: '指标', w: 72 },
        { k: 'start', t: '开始时间', r: p => <span className="num">{p.start.slice(5)}</span> },
        { k: 'hours', t: '时长', w: 44, r: p => <span className="num">{p.hours}h</span> },
        { k: 'peak', t: '峰值/占比', r: p => <span className="num">{p.peak} <small style={{ color: p.level === 'over' ? 'var(--hud-danger)' : 'var(--hud-warn)' }}>({fmt(p.ratio * 100, 0)}%)</small></span> },
        { k: 'level', t: '级别', w: 54, r: p => p.level === 'over' ? <HudTag c="red">超限</HudTag> : <HudTag c="amber">预警</HudTag> },
      ]} /></div>}
    </HudPanel>
    <HudPanel title="超标风险预警" icon="bell" style={{ position: 'relative' }} ext={<span>水质类 · 未关闭 <b className="num" style={{ color: 'var(--hud-warn)' }}>{alarms?.length ?? '--'}</b> 条</span>}
      bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      <div className="ww-scroll">
        <HudAlertList items={alarmItems} empty="暂无水质预警"
          onItem={a => go(deepLink('/biz/work/alarms', { id: a.id, plantId: a.raw.plantId }, pathname))}
          act={a => a.raw.status === 'open'
            ? <button className="hud-btn ghost sm" disabled={!!ackA} onClick={() => setAckA(a.raw)}>确认</button>
            : <HudTag c="green">已确认</HudTag>}
          deep={{ to: '/biz/work/alarms', params: {}, text: '去业务系统「预警中心」处置' }} />
      </div>
      {ackA && <div className="ww-confirm" style={{ left: 12, right: 12, bottom: 12, width: 'auto' }}>
        <div className="t">确认预警 · {LV[ackA.level]?.[1] || '提示'}</div>
        <div className="m">{ackA.plantName} · {ackA.title}<br />确认后该预警进入「已确认」状态，后续处置与关闭请到业务系统预警中心办理。</div>
        <div className="acts"><button className="hud-btn ghost sm" disabled={busy} onClick={() => setAckA(null)}>取消</button>
          <button className="hud-btn sm" disabled={busy} onClick={doAck}><Icon n="check" s={13} />{busy ? '提交中…' : '确认预警'}</button></div>
      </div>}
    </HudPanel>
    </>}
  </div>
}
