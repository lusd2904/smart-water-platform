import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../../../api'
import { useApp } from '../../../ctx'
import { Panel, Stat, Chart, DataTable, Pager, Tag, fmt } from '../../../components/ui'
import { eqApi, tfmt } from './api'
import { PlantSelect } from './Spares'

// 巡检管理：巡检计划（路线/周期/启停）、巡检记录（完成/异常/漏检）、异常转维修工单
const RS = { done: ['green', '已完成'], abnormal: ['red', '发现异常'], missed: ['gray', '漏检'], doing: ['blue', '进行中'] }
const CY = { 每班: 'orange', 每日: 'blue', 每周: 'green', 每月: 'gray' }

export default function Inspect() {
  const { ver } = useApp()
  const go = useNavigate()
  const [plants, setPlants] = useState(null)
  const [pf, setPf] = useState('')
  const [stats, setStats] = useState(null)
  const [plans, setPlans] = useState(null)
  const [planSel, setPlanSel] = useState(null)
  const [rf, setRf] = useState('')
  const [page, setPage] = useState(1)
  const [recs, setRecs] = useState({ list: null, total: 0 })
  const [tick, setTick] = useState(0)
  const [msg, setMsg] = useState(null)
  const size = 8

  useEffect(() => { api.plants().then(ps => setPlants(ps.sort((a, b) => a.id - b.id))).catch(() => setPlants([])) }, [ver])
  const pname = useMemo(() => Object.fromEntries((plants || []).map(p => [p.id, p.shortName])), [plants])
  const sp = pf ? { plantId: pf } : {}
  useEffect(() => { setStats(null); eqApi.inspectStats({ ...sp, days: 14 }).then(setStats).catch(() => setStats(null)) }, [pf, tick, ver])
  useEffect(() => { setPlans(null); eqApi.inspectPlans(sp).then(l => setPlans(l.map(p => ({ ...p, key: p.plan.id })))).catch(() => setPlans([])) }, [pf, tick, ver])
  useEffect(() => {
    setRecs(r => ({ ...r, list: null }))
    const p = { ...sp, page, size }; if (rf) p.status = rf; if (planSel) p.planId = planSel.id
    eqApi.inspectRecords(p).then(setRecs).catch(() => setRecs({ list: [], total: 0 }))
  }, [pf, rf, planSel, page, tick, ver])
  useEffect(() => { if (msg) { const t = setTimeout(() => setMsg(null), 6000); return () => clearTimeout(t) } }, [msg])

  const trendOpt = useMemo(() => stats && {
    grid: { left: 36, right: 12, top: 34, bottom: 22 }, legend: { top: 0, left: 'center', textStyle: { color: '#9cc9f0' }, itemWidth: 12, itemHeight: 8 },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'category', data: stats.byDay.map(d => d.date), axisLabel: { color: '#7fb0dd', interval: 1 } }, yAxis: { type: 'value', minInterval: 1 },
    series: [['done', '已完成', '#2ee6a6'], ['abnormal', '发现异常', '#ff8a3d'], ['missed', '漏检', '#6f8fae'], ['doing', '进行中', '#2fb4ff']].map(([k, n, c]) =>
      ({ name: n, type: 'bar', stack: 'a', barWidth: 14, data: stats.byDay.map(d => d[k]), itemStyle: { color: c } })),
  }, [stats])
  const single = stats && stats.byPlant.length <= 1
  const planOpt = useMemo(() => plans && {
    grid: { left: 150, right: 50, top: 6, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'value', min: v => Math.max(0, Math.floor(v.min - 5)), max: 100 }, yAxis: { type: 'category', data: plans.map(p => p.plan.name.replace('日常巡检', '')).reverse(), axisLabel: { color: '#7fb0dd', width: 140, overflow: 'truncate' } },
    series: [{ type: 'bar', barWidth: 10, data: plans.map(p => ({ value: p.rate14, itemStyle: { color: p.rate14 >= 98 ? '#2ee6a6' : p.rate14 >= 90 ? '#ffc53d' : '#ff8a3d' } })).reverse(),
      label: { show: true, position: 'right', color: '#cfe8ff', formatter: '{c}%' } }],
  }, [plans])
  const plantOpt = useMemo(() => stats && {
    grid: { left: 64, right: 50, top: 6, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'value', min: v => Math.max(0, Math.floor(v.min - 5)), max: 100 }, yAxis: { type: 'category', data: stats.byPlant.map(p => p.name).reverse() },
    series: [{ type: 'bar', barWidth: 12, data: stats.byPlant.map(p => ({ value: p.rate, itemStyle: { color: p.rate >= 98 ? '#2ee6a6' : p.rate >= 95 ? '#ffc53d' : '#ff8a3d' } })).reverse(),
      label: { show: true, position: 'right', color: '#cfe8ff', formatter: '{c}%' } }],
  }, [stats])

  const toggle = p => eqApi.inspectPlanSet(p.plan.id, p.plan.status === 'enabled' ? 'paused' : 'enabled')
    .then(() => { setMsg({ ok: true, t: `${p.plan.name} 已${p.plan.status === 'enabled' ? '暂停' : '启用'}` }); setTick(x => x + 1) }).catch(e => setMsg({ ok: false, t: e.message }))
  const toWO = r => eqApi.inspectToWO(r.id).then(w => { setMsg({ ok: true, t: `已生成维修工单 ${w.code}（待派发）`, wo: true }); setTick(x => x + 1) }).catch(e => setMsg({ ok: false, t: e.message }))

  return <div className="eq-ins">
    {msg && <div className={'eq-toast' + (msg.ok ? '' : ' err')}>{msg.t}{msg.wo && <button className="btn ghost" onClick={() => go('/biz/work/home')}>去业务系统</button>}</div>}
    <div className="sp-stats" style={{ gridTemplateColumns: 'repeat(8,1fr)' }}>
      <Stat k="巡检计划（启用/总数）" v={stats ? `${stats.enabled}/${stats.plans}` : null} unit="项" />
      <Stat k="近14天巡检" v={fmt(stats?.total, 0)} unit="次" />
      <Stat k="完成率" v={fmt(stats?.rate, 1)} unit="%" color="#2ee6a6" />
      <Stat k="漏检" v={fmt(stats?.missed, 0)} unit="次" color="#8aa" />
      <Stat k="发现异常" v={fmt(stats?.abnormal, 0)} unit="次" color="#ff8a3d" />
      <Stat k="发现问题" v={fmt(stats?.issues, 0)} unit="项" color="#ffc53d" />
      <Stat k="异常未转工单" v={fmt(stats?.unhandled, 0)} unit="条" color="#ff4d4f" />
      <Stat k="进行中" v={fmt(stats?.doing, 0)} unit="次" color="#2fb4ff" />
    </div>
    <Panel className="ins-l1" title="近14天巡检执行"><Chart option={trendOpt} /></Panel>
    <Panel className="ins-l2" title={single ? '各计划巡检完成率（近14天）' : '各厂巡检完成率'} ext={<span>完成 /（完成 + 漏检）</span>}><Chart option={single ? planOpt : plantOpt} /></Panel>
    <Panel className="ins-r1" title="巡检计划" ext={<><PlantSelect plants={plants} value={pf} onChange={v => { setPf(v); setPlanSel(null); setPage(1) }} />
      {planSel && <button className="btn ghost" onClick={() => { setPlanSel(null); setPage(1) }}>取消计划筛选</button>}</>} bodyStyle={{ padding: '6px 10px' }}>
      <DataTable rows={plans} rowKey="key" onRow={p => { setPlanSel(p.plan); setPage(1) }} selected={planSel?.id}
        columns={[
          { k: 'code', t: '编号', w: 70, r: p => <span className="num" style={{ color: '#8fd0ff' }}>{p.plan.code}</span> },
          { k: 'name', t: '计划名称', r: p => <span title={p.plan.items}>{p.plan.name}</span> },
          ...(plants?.length > 1 && !pf ? [{ k: 'plant', t: '厂站', w: 64, r: p => pname[p.plan.plantId] }] : []),
          { k: 'kind', t: '类型', w: 66, r: p => <span className="muted">{p.plan.kind}</span> },
          { k: 'cycle', t: '周期', w: 50, r: p => <Tag c={CY[p.plan.cycle]}>{p.plan.cycle}</Tag> },
          { k: 'points', t: '巡检点', w: 50, r: p => <span className="num">{p.plan.points}</span> },
          { k: 'team', t: '班组/负责人', w: 96, r: p => <span>{p.plan.team} · {p.plan.owner}</span> },
          { k: 'rate', t: '14天完成率', w: 76, r: p => <span className="num" style={{ color: p.rate14 >= 98 ? '#2ee6a6' : p.rate14 >= 90 ? '#ffc53d' : '#ff8a3d' }}>{fmt(p.rate14, 1)}%</span> },
          { k: 'ab', t: '异常', w: 40, r: p => <span className="num" style={{ color: p.abnormal14 ? '#ff8a3d' : undefined }}>{p.abnormal14}</span> },
          { k: 'next', t: '下次', w: 92, r: p => <span className="num">{p.plan.status === 'enabled' ? tfmt(p.plan.nextAt) : '—'}</span> },
          { k: 'op', t: '状态', w: 64, r: p => <button className={'btn ghost ins-sw' + (p.plan.status === 'enabled' ? ' on' : '')} onClick={e => { e.stopPropagation(); toggle(p) }}>{p.plan.status === 'enabled' ? '启用中' : '已暂停'}</button> },
        ]} />
    </Panel>
    <Panel className="ins-r2" title={<>巡检记录{planSel && <span className="muted" style={{ fontWeight: 400, fontSize: 13, marginLeft: 8 }}>· {planSel.name}</span>}</>}
      ext={<span className="seg-eq">{[['', '全部'], ['abnormal', '异常'], ['missed', '漏检'], ['done', '已完成'], ['doing', '进行中']].map(([k, t]) =>
        <button key={k} className={rf === k ? 'on' : ''} onClick={() => { setRf(k); setPage(1) }}>{t}</button>)}</span>}
      bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}>
      <div style={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
        <DataTable rows={recs.list} columns={[
          { k: 'startAt', t: '开始时间', w: 100, r: r => <span className="num">{tfmt(r.startAt)}</span> },
          { k: 'planName', t: '巡检计划', w: 210, r: r => <span title={r.planName}>{r.planName}</span> },
          ...(plants?.length > 1 && !pf ? [{ k: 'plant', t: '厂站', w: 64, r: r => pname[r.plantId] }] : []),
          { k: 'executor', t: '巡检人', w: 60, r: r => r.executor || <span className="muted">—</span> },
          { k: 'pts', t: '点位', w: 64, r: r => <span className="num">{r.checked}/{r.points}</span> },
          { k: 'status', t: '结果', w: 72, r: r => <Tag c={RS[r.status][0]}>{RS[r.status][1]}</Tag> },
          { k: 'findings', t: '发现问题', r: r => r.findings ? <span title={r.findings} style={{ color: '#ffc53d' }}>{r.findings}</span> : <span className="muted">—</span> },
          { k: 'op', t: '处置', w: 92, r: r => r.status !== 'abnormal' ? <span className="muted">—</span> : r.workOrderId ? <Tag c="green">已转工单</Tag>
            : <button className="btn ghost ins-wo" onClick={() => toWO(r)}>转维修工单</button> },
        ]} />
      </div>
      <Pager page={page} size={size} total={recs.total} onChange={setPage} />
    </Panel>
  </div>
}
