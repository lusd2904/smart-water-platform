import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { Panel, Stat, Chart, DataTable, Tag, statusTag, fmt } from '../../../components/ui'
import { RangeTabs, LEG } from '../shared/common'
import { wapi } from '../shared/wapi'
import '../shared/wwtp.css'

const ITEMS = [['cod_out', 'COD'], ['nh3_out', '氨氮'], ['tn_out', '总氮'], ['tp_out', '总磷']]
const RANGES = [{ k: '7d', t: '近7天', days: 7, preset: 'last_7d' }, { k: '30d', t: '近30天', days: 30, preset: 'last_30d' }]
const rateCls = r => r >= 99.9 ? 'ok' : r >= 95 ? 'warn' : 'bad'
const heatVM = { dimension: 2, min: 0, max: 110, calculable: false, orient: 'horizontal', left: 'center', bottom: 0, itemWidth: 10, itemHeight: 220, textStyle: { color: '#9cc9f0' },
  inRange: { color: ['#0b3a7a', '#1677d2', '#2ee6a6', '#ffc53d', '#ff8a3d', '#ff4d4f'] }, text: ['占限值110%', '0%'] }

// 水质合规：达标率、超限/预警时段、限值占比热力、水质预警
export default function Quality() {
  const [rk, setRk] = useState('30d')
  const [hk, setHk] = useState('all')
  const [cp, setCp] = useState(null)
  const [byPlant, setByPlant] = useState(null)
  const [alarms, setAlarms] = useState(null)
  const r = RANGES.find(x => x.k === rk)

  useEffect(() => {
    setCp(null); setByPlant(null)
    wapi.compliance({ days: r.days }).then(setCp).catch(() => setCp({ plants: [], summary: [], periods: [], days: [], heat: {}, hourDist: {} }))
    // 限值占比（厂×指标）走指标语义层 DSL：各厂出水四项期间均值
    api.metricQuery({ metrics: ITEMS.map(i => i[0]), groupBy: 'plant', timeRange: { preset: r.preset } }).then(setByPlant).catch(() => setByPlant({ rows: [] }))
  }, [rk])
  const loadAlarms = () => wapi.alarms({ category: '水质', status: 'active' }).then(d => setAlarms(d.list)).catch(() => setAlarms([]))
  useEffect(() => { loadAlarms() }, [])

  const single = cp?.plants?.length === 1
  const limit = Object.fromEntries((cp?.summary || []).map(s => [s.code, s.limit]))
  const heatOpt = useMemo(() => {
    if (!cp || !byPlant) return null
    const base = { tooltip: { trigger: 'item', confine: true }, visualMap: heatVM, grid: { left: 70, right: 16, top: 10, bottom: 56 } }
    if (hk === 'all' && !single) {
      const plants = byPlant.rows.map(x => x.dim)
      const data = []
      byPlant.rows.forEach((row, y) => ITEMS.forEach(([k], x) => { if (row[k] != null && limit[k]) data.push([x, y, +(row[k] / limit[k] * 100).toFixed(1), row[k]]) }))
      return { ...base, grid: { left: 70, right: 16, top: 10, bottom: 56 },
        tooltip: { trigger: 'item', formatter: p => `${plants[p.value[1]]} · 出水${ITEMS[p.value[0]][1]}<br/>期间均值 ${p.value[3]} mg/L（限值 ${limit[ITEMS[p.value[0]][0]]}）<br/>占限值 <b>${p.value[2]}%</b>` },
        xAxis: { type: 'category', data: ITEMS.map(i => '出水' + i[1]), splitArea: { show: true } }, yAxis: { type: 'category', data: plants },
        series: [{ type: 'heatmap', data, label: { show: true, color: '#fff', formatter: p => p.value[2] + '%' }, itemStyle: { borderColor: '#031533', borderWidth: 2 } }] }
    }
    // 厂×日（单项）或 单厂时 指标×日：日最大值占限值
    const days = cp.days
    let rows, cell
    if (hk === 'all') { // 单厂
      const pid = cp.plants[0].plantId
      rows = ITEMS.map(i => '出水' + i[1]); cell = (y, d) => cp.heat[pid]?.[ITEMS[y][0]]?.[d]
    } else {
      rows = cp.plants.map(p => p.name); cell = (y, d) => cp.heat[cp.plants[y].plantId]?.[hk]?.[d]
    }
    const data = []
    rows.forEach((_, y) => days.forEach((d, x) => { const v = cell(y, d); if (v != null) data.push([x, y, +(v * 100).toFixed(1)]) }))
    return { ...base,
      tooltip: { trigger: 'item', formatter: p => `${rows[p.value[1]]} · ${days[p.value[0]]}<br/>日最大值占限值 <b>${p.value[2]}%</b>` },
      xAxis: { type: 'category', data: days, splitArea: { show: true }, axisLabel: { color: '#7fb0dd', hideOverlap: true } }, yAxis: { type: 'category', data: rows },
      series: [{ type: 'heatmap', data, itemStyle: { borderColor: '#031533', borderWidth: 1 } }] }
  }, [cp, byPlant, hk])

  const hourOpt = useMemo(() => cp && {
    grid: { left: 36, right: 10, top: 42, bottom: 24 }, legend: { ...LEG, top: 0, left: 'center' },
    xAxis: { type: 'category', data: Array.from({ length: 24 }, (_, i) => i + '时'), axisLabel: { color: '#7fb0dd', interval: 2 } },
    yAxis: { type: 'value', name: '小时数', minInterval: 1 },
    series: ITEMS.map(([k, n], i) => ({ name: n, type: 'bar', stack: 'h', data: cp.hourDist[k] || [], barMaxWidth: 16, itemStyle: { color: ['#2fb4ff', '#3ff2ff', '#ffc53d', '#ff8a3d'][i] } })),
  }, [cp])

  const sumOf = k => cp?.summary?.find(s => s.code === k)
  const totalOver = (cp?.summary || []).reduce((a, s) => a + s.over, 0)
  const totalNear = (cp?.summary || []).reduce((a, s) => a + s.near, 0)
  const tot = (cp?.summary || []).reduce((a, s) => a + s.total, 0)
  const ack = id => api.alarmUpdate(id, 'ack').then(loadAlarms)

  return <div className="grid" style={{ gridTemplateColumns: '1fr 1fr 1fr', gridTemplateRows: '50px 104px 1fr 1fr' }}>
    <div className="ww-top" style={{ gridColumn: '1/4' }}>
      <span className="lbl">统计范围</span><b style={{ color: '#fff' }}>当前组织下 {cp?.plants?.length ?? '--'} 座污水厂</b>
      <span className="muted" style={{ fontSize: 12 }}>按小时在线数据统计：超过限值计为超限，≥限值{(cp?.warn ?? .8) * 100}%计为预警</span>
      <span style={{ marginLeft: 'auto' }} /><RangeTabs value={rk} onChange={setRk} ranges={RANGES} />
    </div>
    <div className="ww-kpis" style={{ gridColumn: '1/4', gridTemplateColumns: '1.2fr repeat(4,1fr) 1fr' }}>
      <Stat k="出水综合达标率（四项）" v={tot ? fmt((tot - totalOver) / tot * 100, 2) : '--'} unit="%" color="#2ee6a6" d={<span className="muted">监测 {fmt(tot, 0)} 个小时值</span>} />
      {ITEMS.map(([k, n]) => { const s = sumOf(k); return <Stat key={k} k={`出水${n} 达标率`} v={s ? fmt(s.rate, 2) : '--'} unit="%"
        color={s && s.rate < 99.9 ? '#ffc53d' : undefined}
        d={s && <span className="muted">均值 {fmt(s.avg, 3)} / 限值 {s.limit} · 最大占 <b style={{ color: s.max / s.limit >= .8 ? '#ffc53d' : '#2ee6a6' }}>{fmt(s.max / s.limit * 100, 0)}%</b></span>} /> })}
      <Stat k="超限 / 预警小时" v={<span><span style={{ color: totalOver ? '#ff4d4f' : '#2ee6a6' }}>{fmt(totalOver, 0)}</span><span className="muted"> / </span><span style={{ color: '#ffc53d' }}>{fmt(totalNear, 0)}</span></span>} unit="h"
        d={<span className="muted">预警时段 {cp?.periodsTotal ?? '--'} 段</span>} />
    </div>

    <Panel title="限值占比热力图" style={{ gridColumn: '1/3' }}
      ext={<div className="ww-seg sm">{[['all', single ? '四项×日' : '厂×四项'], ...ITEMS.map(([k, n]) => [k, n + (single ? '×日' : ' 厂×日')])].map(([k, t]) =>
        <button key={k} className={hk === k ? 'on' : ''} onClick={() => setHk(k)}>{t}</button>)}</div>}>
      {heatOpt ? <Chart option={heatOpt} /> : <div className="loading">加载中…</div>}
    </Panel>
    <Panel title={single ? `${cp.plants[0].name} · 出水四项合规明细` : '各厂出水四项达标率'} bodyStyle={{ padding: '6px 10px' }}>
      {single ? <DataTable rows={cp.summary} rowKey="code" columns={[
        { k: 'name', t: '指标', r: x => <span style={{ color: '#fff' }}>{x.name}</span> },
        { k: 'rate', t: '达标率', r: x => <b className={'ww-rate ' + rateCls(x.rate)}>{fmt(x.rate, 2)}%</b> },
        { k: 'near', t: '预警/超限h', r: x => <span className="num"><span style={{ color: '#ffc53d' }}>{x.near}</span> / <span style={{ color: x.over ? '#ff4d4f' : '#2ee6a6' }}>{x.over}</span></span> },
        { k: 'avg', t: '均值', r: x => <span className="num">{fmt(x.avg, 3)}</span> },
        { k: 'max', t: '最大值', r: x => <span className="num">{fmt(x.max, 3)} <small className="muted">({fmt(x.max / x.limit * 100, 0)}%)</small></span> },
        { k: 'limit', t: '限值', r: x => <span className="num muted">{x.limit}</span> },
      ]} /> : <DataTable rows={cp?.plants} rowKey="plantId" columns={[
        { k: 'name', t: '厂站', r: p => <span style={{ color: '#fff' }}>{p.name}</span> },
        ...ITEMS.map(([k, n]) => ({ k, t: n, r: p => { const it = p.items[k]; return it ? <span title={`预警 ${it.near} h · 最大 ${it.max}`}>
          <span className={'ww-rate ' + rateCls(it.rate)}>{fmt(it.rate, 1)}%</span>{it.near > 0 && <small style={{ color: '#ffc53d' }}> ▲{it.near}</small>}</span> : '--' } })),
        { k: 'rate', t: '综合', r: p => <b className={'ww-rate ' + rateCls(p.rate)}>{fmt(p.rate, 2)}%</b> },
      ]} />}
      <div className="muted" style={{ fontSize: 12, marginTop: 6 }}>▲n：期间达到预警线（限值80%）的小时数</div>
    </Panel>

    <Panel title="超限/预警时段 · 按小时分布"><Chart option={hourOpt} /></Panel>
    <Panel title="超限/预警时段明细" ext={<span>共 {cp?.periodsTotal ?? 0} 段{cp?.periodsTotal > (cp?.periods?.length || 0) ? `，显示最新 ${cp.periods.length} 段` : '，最新在前'}</span>} bodyStyle={{ padding: '6px 10px' }}>
      <DataTable rows={cp?.periods?.map((p, i) => ({ ...p, id: i }))} columns={[
        { k: 'plantName', t: '厂站', w: 64 },
        { k: 'name', t: '指标', w: 72 },
        { k: 'start', t: '开始时间', r: p => <span className="num">{p.start.slice(5)}</span> },
        { k: 'hours', t: '时长', w: 44, r: p => <span className="num">{p.hours}h</span> },
        { k: 'peak', t: '峰值/占比', r: p => <span className="num">{p.peak} <small style={{ color: p.level === 'over' ? '#ff4d4f' : '#ffc53d' }}>({fmt(p.ratio * 100, 0)}%)</small></span> },
        { k: 'level', t: '级别', w: 50, r: p => p.level === 'over' ? <Tag c="red">超限</Tag> : <Tag c="yellow">预警</Tag> },
      ]} />
    </Panel>
    <Panel title="超标风险预警" ext={<span>水质类 · 未关闭 {alarms?.length ?? '--'} 条</span>}>
      {!alarms ? <div className="loading">加载中…</div> : !alarms.length ? <div className="empty">暂无水质预警</div> : alarms.map(a =>
        <div key={a.id} className="ww-alarm">
          <Tag c={a.level === 1 ? 'red' : a.level === 2 ? 'orange' : 'yellow'}>{['', '紧急', '重要', '一般'][a.level]}</Tag>
          <div className="t"><div>{a.source === 'ai' && <Tag c="blue">AI预测</Tag>} <span style={{ color: '#fff' }}>{a.plantName}</span> · {a.title}</div>
            <div className="c" title={a.content}>{a.content}</div></div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4, alignItems: 'flex-end' }}>
            {statusTag(a.status)}
            {a.status === 'open' && <button className="btn ghost" style={{ padding: '0 8px', fontSize: 12 }} onClick={() => ack(a.id)}>确认</button>}
          </div>
        </div>)}
    </Panel>
  </div>
}
