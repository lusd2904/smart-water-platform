import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { useApp } from '../../../ctx'
import { DataTable, Pager, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudTag, HudDeepLink, Icon } from '../../../components/hud'
import { LEG } from '../shared/common'
import { Loading, Empty } from '../shared/hud'
import { eqApi, tfmt } from './api'
import { PlantSelect } from './Spares'

// 巡检管理（E 范式，驾驶舱只读）：5 张 KPI + 2 行卡片（执行趋势 / 完成率 / 巡检计划 / 巡检记录）
// 异常记录「转维修工单」为白名单第 2 类（一键派单），带确认气泡；计划启停深链业务系统（设备资产 / 巡检计划）办理
const RS = { done: ['green', '已完成'], abnormal: ['red', '发现异常'], missed: ['gray', '漏检'], doing: ['blue', '进行中'] }
const CY = { 每班: 'orange', 每日: 'blue', 每周: 'green', 每月: 'gray' }
const rc = (v, hi, mid) => v >= hi ? '#34d399' : v >= mid ? '#fbbf24' : '#fb923c'

export default function Inspect() {
  const { ver } = useApp()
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
  const [cfm, setCfm] = useState(null)     // 转工单确认气泡
  const [busy, setBusy] = useState(false)
  const size = 8

  useEffect(() => { api.plants().then(ps => setPlants(ps.sort((a, b) => a.id - b.id))).catch(() => setPlants([])) }, [ver])
  const pname = useMemo(() => Object.fromEntries((plants || []).map(p => [p.id, p.shortName])), [plants])
  const sp = pf ? { plantId: pf } : {}
  useEffect(() => { setStats(null); eqApi.inspectStats({ ...sp, days: 14 }).then(setStats).catch(() => setStats({ byDay: [], byPlant: [] })) }, [pf, tick, ver])
  useEffect(() => { setPlans(null); eqApi.inspectPlans(sp).then(l => setPlans(l.map(p => ({ ...p, key: p.plan.id })))).catch(() => setPlans([])) }, [pf, tick, ver])
  useEffect(() => {
    setRecs(r => ({ ...r, list: null }))
    const p = { ...sp, page, size }; if (rf) p.status = rf; if (planSel) p.planId = planSel.id
    eqApi.inspectRecords(p).then(setRecs).catch(() => setRecs({ list: [], total: 0 }))
  }, [pf, rf, planSel, page, tick, ver])
  useEffect(() => { if (msg) { const t = setTimeout(() => setMsg(null), 6000); return () => clearTimeout(t) } }, [msg])

  const trendOpt = useMemo(() => stats?.byDay?.length ? {
    grid: { left: 36, right: 12, top: 34, bottom: 22 }, legend: { ...LEG, top: 0, left: 'center' },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'category', data: stats.byDay.map(d => d.date), axisLabel: { color: '#7f9bb8', interval: 1 } }, yAxis: { type: 'value', minInterval: 1 },
    series: [['done', '已完成', '#34d399'], ['abnormal', '发现异常', '#fb923c'], ['missed', '漏检', '#7f9bb8'], ['doing', '进行中', '#38bdf8']].map(([k, n, c]) =>
      ({ name: n, type: 'bar', stack: 'a', barWidth: 14, data: stats.byDay.map(d => d[k]), itemStyle: { color: c } })),
  } : null, [stats])
  const single = stats && (stats.byPlant || []).length <= 1
  const planOpt = useMemo(() => plans?.length ? {
    grid: { left: 150, right: 50, top: 6, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'value', min: v => Math.max(0, Math.floor(v.min - 5)), max: 100 }, yAxis: { type: 'category', data: plans.map(p => p.plan.name.replace('日常巡检', '')).reverse(), axisLabel: { color: '#7f9bb8', width: 140, overflow: 'truncate' } },
    series: [{ type: 'bar', barWidth: 10, data: plans.map(p => ({ value: p.rate14, itemStyle: { borderRadius: [0, 3, 3, 0], color: rc(p.rate14, 98, 90) } })).reverse(),
      label: { show: true, position: 'right', color: '#cbd5e1', fontFamily: 'var(--font-num)', formatter: '{c}%' } }],
  } : null, [plans])
  const plantOpt = useMemo(() => stats?.byPlant?.length ? {
    grid: { left: 64, right: 50, top: 6, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'value', min: v => Math.max(0, Math.floor(v.min - 5)), max: 100 }, yAxis: { type: 'category', data: stats.byPlant.map(p => p.name).reverse() },
    series: [{ type: 'bar', barWidth: 12, data: stats.byPlant.map(p => ({ value: p.rate, itemStyle: { borderRadius: [0, 3, 3, 0], color: rc(p.rate, 98, 95) } })).reverse(),
      label: { show: true, position: 'right', color: '#cbd5e1', fontFamily: 'var(--font-num)', formatter: '{c}%' } }],
  } : null, [stats])
  const rateOpt = single ? planOpt : plantOpt

  const toWO = () => {
    const r = cfm
    setBusy(true)
    eqApi.inspectToWO(r.id).then(w => { setCfm(null); setMsg({ ok: true, t: `已生成维修工单 ${w.code}（待派发）`, rec: r, wo: w }); setTick(x => x + 1) })
      .catch(e => setMsg({ ok: false, t: '转工单失败：' + e.message }))
      .finally(() => setBusy(false))
  }
  const ok = stats && stats.total != null

  return <div className="ww-e eq-ins">
    {msg && <div className="eq-toastwrap"><div className={'ww-hudtoast' + (msg.ok ? '' : ' err')}><Icon n={msg.ok ? 'check' : 'alert'} s={15} />{msg.t}
      {msg.wo?.id && <HudDeepLink inline to="/biz/order/workorders" params={{ id: msg.wo.id, plantId: msg.wo.plantId || msg.rec?.plantId }}>去业务系统派发</HudDeepLink>}</div></div>}
    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k="巡检计划（启用 / 总数）" icon="clipboard" v={ok ? `${stats.enabled}/${stats.plans}` : null} unit="项" sub={ok ? `近 14 天巡检 ${fmt(stats.total, 0)} 次` : null} />
      <HudKpi k="完成率" icon="checkSq" kind="gauge" v={stats?.rate} pct={stats?.rate || 0} n={1} unit="%" ringColor="var(--hud-ok)" color="var(--hud-ok)"
        sub={ok ? `进行中 ${fmt(stats.doing, 0)} 次` : null} />
      <HudKpi k="漏检 / 发现异常" icon="eye" kind="dual" sv={[
        { k: '漏检', v: stats?.missed, n: 0, unit: '次', color: 'var(--hud-t3)' },
        { k: '发现异常', v: stats?.abnormal, n: 0, unit: '次', color: 'var(--hud-orange)' },
      ]} />
      <HudKpi k="发现问题" icon="alert" v={stats?.issues} n={0} unit="项" color="var(--hud-warn)" sub="巡检记录登记的问题项" />
      <HudKpi k="异常未转工单" icon="dispatch" v={stats?.unhandled} n={0} unit="条" color={stats?.unhandled ? 'var(--hud-danger)' : 'var(--hud-ok)'} sub="可在巡检记录中一键转维修工单" />
    </HudKpis>

    <HudPanel className="eq-l1" title="近 14 天巡检执行" icon="chart">
      {!stats ? <div className="hud-skel" style={{ flex: 1 }} /> : trendOpt ? <HudChart option={trendOpt} /> : <Empty text="近 14 天暂无巡检记录" />}
    </HudPanel>
    <HudPanel className="eq-l2" title={single ? '各计划巡检完成率（近 14 天）' : '各厂巡检完成率'} icon="target" ext={<span>完成 /（完成 + 漏检）</span>}>
      {!stats || (single && !plans) ? <div className="hud-skel" style={{ flex: 1 }} /> : rateOpt ? <HudChart key={single ? 'p' : 'f'} option={rateOpt} /> : <Empty text="暂无完成率数据" />}
    </HudPanel>

    <HudPanel className="eq-r1" title="巡检计划" icon="route" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
      ext={<span className="ww-row"><PlantSelect plants={plants} value={pf} onChange={v => { setPf(v); setPlanSel(null); setPage(1); setCfm(null) }} />
        {planSel && <button className="hud-btn ghost sm" onClick={() => { setPlanSel(null); setPage(1) }}><Icon n="x" s={13} />取消计划筛选</button>}
        <HudDeepLink inline to="/biz/equip/inspect" params={{ plantId: pf }}>计划启停：去业务系统办理</HudDeepLink></span>}>
      {!plans ? <Loading /> : !plans.length ? <Empty text="暂无巡检计划" /> : <div className="ww-scroll"><DataTable rows={plans} rowKey="key" onRow={p => { setPlanSel(p.plan); setPage(1) }} selected={planSel?.id}
        columns={[
          { k: 'code', t: '编号', w: 70, r: p => <span className="num" style={{ color: 'var(--hud-primary)' }}>{p.plan.code}</span> },
          { k: 'name', t: '计划名称', r: p => <span title={p.plan.items}>{p.plan.name}</span> },
          ...(plants?.length > 1 && !pf ? [{ k: 'plant', t: '厂站', w: 64, r: p => pname[p.plan.plantId] }] : []),
          { k: 'kind', t: '类型', w: 66, r: p => <span className="t-muted">{p.plan.kind}</span> },
          { k: 'cycle', t: '周期', w: 50, r: p => <HudTag c={CY[p.plan.cycle] || 'gray'}>{p.plan.cycle}</HudTag> },
          { k: 'points', t: '巡检点', w: 50, r: p => <span className="num">{p.plan.points}</span> },
          { k: 'team', t: '班组/负责人', w: 96, r: p => <span>{p.plan.team} · {p.plan.owner}</span> },
          { k: 'rate', t: '14天完成率', w: 76, r: p => <span className="num" style={{ color: rc(p.rate14, 98, 90) }}>{fmt(p.rate14, 1)}%</span> },
          { k: 'ab', t: '异常', w: 40, r: p => <span className="num" style={{ color: p.abnormal14 ? 'var(--hud-orange)' : undefined }}>{p.abnormal14}</span> },
          { k: 'next', t: '下次', w: 92, r: p => <span className="num">{p.plan.status === 'enabled' ? tfmt(p.plan.nextAt) : '--'}</span> },
          { k: 'op', t: '状态', w: 64, r: p => <HudTag c={p.plan.status === 'enabled' ? 'green' : 'gray'}>{p.plan.status === 'enabled' ? '启用中' : '已暂停'}</HudTag> },
        ]} /></div>}
    </HudPanel>
    <HudPanel className="eq-r2" title={planSel ? `巡检记录 · ${planSel.name}` : '巡检记录'} icon="clock" style={{ position: 'relative' }}
      ext={<HudSeg items={[{ k: '', t: '全部' }, { k: 'abnormal', t: '异常' }, { k: 'missed', t: '漏检' }, { k: 'done', t: '已完成' }, { k: 'doing', t: '进行中' }]}
        value={rf} onChange={k => { setRf(k); setPage(1) }} />}
      bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}>
      <div className="ww-scroll">
        <DataTable rows={recs.list} columns={[
          { k: 'startAt', t: '开始时间', w: 100, r: r => <span className="num">{tfmt(r.startAt)}</span> },
          { k: 'planName', t: '巡检计划', w: 210, r: r => <span title={r.planName}>{r.planName}</span> },
          ...(plants?.length > 1 && !pf ? [{ k: 'plant', t: '厂站', w: 64, r: r => pname[r.plantId] }] : []),
          { k: 'executor', t: '巡检人', w: 60, r: r => r.executor || <span className="t-muted">--</span> },
          { k: 'pts', t: '点位', w: 64, r: r => <span className="num">{r.checked}/{r.points}</span> },
          { k: 'status', t: '结果', w: 72, r: r => <HudTag c={RS[r.status]?.[0] || 'gray'}>{RS[r.status]?.[1] || r.status}</HudTag> },
          { k: 'findings', t: '发现问题', r: r => r.findings ? <span title={r.findings} style={{ color: 'var(--hud-warn)' }}>{r.findings}</span> : <span className="t-muted">--</span> },
          { k: 'op', t: '处置', w: 100, r: r => r.status !== 'abnormal' ? <span className="t-muted">--</span> : r.workOrderId ? <HudTag c="green">已转工单</HudTag>
            : <button className="hud-btn ghost sm" disabled={!!cfm} onClick={e => { e.stopPropagation(); setCfm(r) }}><Icon n="dispatch" s={13} />转维修工单</button> },
        ]} />
        {recs.list && !recs.list.length && <Empty text="暂无巡检记录" />}
      </div>
      <Pager page={page} size={size} total={recs.total} onChange={setPage} />
      {cfm && <div className="ww-confirm" style={{ right: 12, bottom: 48 }}>
        <div className="t">转维修工单 · 一键派单</div>
        <div className="m">{pname[cfm.plantId] ? `${pname[cfm.plantId]} · ` : ''}{cfm.planName}<br />
          发现问题：{cfm.findings || '--'}<br />确认后生成「待派发」维修工单，派发与关闭请到业务系统办理。</div>
        <div className="acts"><button className="hud-btn ghost sm" disabled={busy} onClick={() => setCfm(null)}>取消</button>
          <button className="hud-btn sm" disabled={busy} onClick={toWO}><Icon n="check" s={13} />{busy ? '提交中…' : '确认转工单'}</button></div>
      </div>}
    </HudPanel>
  </div>
}
