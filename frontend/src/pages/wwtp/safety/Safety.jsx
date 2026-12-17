import { PlantDetail } from '../shared/P5Plant'
import React, { useEffect, useMemo, useState } from 'react'
import { DataTable, Drawer, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudTag, HudDeepLink, Icon } from '../../../components/hud'
import { usePlants, NoPlant, LEG } from '../shared/common'
import { HudPlantPicker, WwTop, WwCap, Loading, Empty } from '../shared/hud'
import { wapi } from '../shared/wapi'
import { w2api, tfmt, dfmt } from '../control/api'
import '../shared/wwtp.css'
import './safety.css'

// 安全应急 /wwtp/safety（E 范式，驾驶舱只读）：顶部厂站条 + 5 张 KPI + 2 行 × 3 列卡片
// 隐患流转、作业票审批、预案台账在业务系统（安全应急）办理，驾驶舱只提供带 plantId / from 的深链
const LV = { normal: ['#34d399', '正常'], warn: ['#fbbf24', '预警'], alarm: ['#f87171', '报警'], offline: ['#7f9bb8', '离线/检修'] }
const HZ_TAG = { 待整改: 'red', 整改中: 'orange', 已整改: 'blue', 已验收: 'green' }
const PM_TAG = { 作业中: 'orange', 待审批: 'amber', 已关闭: 'gray' }
const PLAN_TAG = { 综合预案: 'blue', 专项预案: 'orange' }
const SRC = { video: '视频AI', rule: '规则', ai: 'AI' }
const DEV_ST = { running: ['green', '运行'], stopped: ['gray', '停机'], standby: ['gray', '待机'], fault: ['red', '故障'], maintain: ['amber', '检修'], offline: ['gray', '离线'] }
const AL_ST = { open: ['red', '未处理'], ack: ['amber', '已确认'], processing: ['blue', '处理中'], closed: ['gray', '已关闭'] }
const AL_LV = { 1: ['red', '紧急'], 2: ['orange', '重要'], 3: ['amber', '一般'] }
const tagOf = (m, k) => <HudTag c={m[k]?.[0] || 'gray'}>{m[k]?.[1] || k}</HudTag>
const GAS_C = { h2s: '#fb923c', ch4: '#38bdf8', nh3: '#a78bfa' }
const PERMIT_GASES = [
  { key: 'h2s', name: '硫化氢 H₂S', unit: 'ppm', min: 0, max: 20, warn: 5, alarm: 10, limit: '预警 5 · 报警 10 ppm' },
  { key: 'ch4', name: '甲烷 CH₄', unit: '%LEL', min: 0, max: 50, alarm: 10, limit: '作业限值 <10 %LEL' },
  { key: 'o2', name: '氧气 O₂', unit: '%', min: 15, max: 25, safe: [19.5, 23.5], limit: '允许 19.5–23.5%' },
  { key: 'co', name: '一氧化碳 CO', unit: 'ppm', min: 0, max: 50, alarm: 25, limit: '参考报警 25 ppm' },
]
const HZ_SEG = [{ k: 'open', t: '未验收' }, { k: '待整改', t: '待整改' }, { k: '整改中', t: '整改中' }, { k: 'all', t: '全部' }]

export default function Safety() {
  const { plants, pid, setPid } = usePlants()
  const [d, setD] = useState(null)
  const [err, setErr] = useState(null)
  const [gasSel, setGasSel] = useState(null)
  const [gs, setGs] = useState(null)
  const [hzF, setHzF] = useState('open')
  const [plan, setPlan] = useState(null)
  const [rtab, setRtab] = useState('drill')
  const [ev, setEv] = useState(null)

  useEffect(() => {
    if (!pid) return
    setErr(null); setD(null)
    w2api.safety(pid).then(x => { setD(x); setGasSel(s => x.gas.find(g => g.deviceId === s) ? s : x.gas[0]?.deviceId ?? null) }).catch(e => setErr(e.message))
  }, [pid])
  useEffect(() => {
    if (!pid) return
    setEv(null)
    wapi.alarms({ category: '安全', plantId: pid }).then(setEv).catch(() => setEv({ list: [], total: 0 }))
  }, [pid])
  useEffect(() => {
    if (!gasSel) { setGs(null); return }
    setGs(null)
    w2api.gasSeries(gasSel, 24).then(setGs).catch(() => setGs({ series: {} }))
  }, [gasSel])

  const gasOpt = useMemo(() => {
    if (!gs?.series) return null
    const keys = Object.keys(gs.series).sort()
    if (!keys.length) return null
    const t = gs.series[keys[0]].map(p => p[0].slice(6))
    const axN = { color: '#7f9bb8', fontSize: 11 }
    return {
      animation: false,
      grid: { left: 12, right: 14, top: 44, bottom: 10, containLabel: true },
      legend: { ...LEG, top: 0, left: 'center', type: 'scroll', itemGap: 10 },
      tooltip: { trigger: 'axis', confine: true },
      xAxis: { type: 'category', data: t, axisLabel: { color: '#7f9bb8', hideOverlap: true, margin: 8 } },
      yAxis: [
        { type: 'value', name: 'ppm', nameTextStyle: axN, axisLabel: { color: '#7f9bb8', margin: 8 } },
        { type: 'value', name: keys.includes('ch4') ? '%LEL' : '', nameTextStyle: axN, splitLine: { show: false }, axisLabel: { color: '#7f9bb8', margin: 8 } },
      ],
      series: keys.map(k => {
        const lim = gs.limits[k]
        const pos = k === 'h2s' ? 'insideEndTop' : 'insideStartTop'
        return {
          name: `${lim[0]}（${gs.units[k]}）`, type: 'line', smooth: true, symbol: 'none', yAxisIndex: k === 'ch4' ? 1 : 0, data: gs.series[k].map(p => p[1]),
          lineStyle: { color: GAS_C[k], width: 2 }, itemStyle: { color: GAS_C[k] },
          markLine: { symbol: 'none', silent: true, data: [
            { yAxis: lim[1], lineStyle: { color: '#fbbf24', type: 'dashed' }, label: { formatter: `${lim[0]}预警 ${lim[1]}`, color: '#fbbf24', position: pos } },
            { yAxis: lim[2], lineStyle: { color: '#f87171', type: 'dashed' }, label: { formatter: `${lim[0]}报警 ${lim[2]}`, color: '#f87171', position: pos } }] },
        }
      }),
    }
  }, [gs])

  if (plants && !plants.length) return <NoPlant />
  const st = d?.stats || {}
  const gst = d?.gasStat || {}
  const hz = (d?.hazards || []).filter(x => hzF === 'all' ? true : hzF === 'open' ? x.status !== '已验收' : x.status === hzF)
  const now = Date.now()
  const selGas = d?.gas.find(g => g.deviceId === gasSel)
  const hasPermitReading = p => p.o2 != null && Number.isFinite(Number(p.o2))
  const permitSample = d?.permits?.find(p => p.status === '作业中' && hasPermitReading(p)) || d?.permits?.find(p => p.status !== '待审批' && hasPermitReading(p))
  const drillsOf = p => (d?.drills || []).filter(x => x.planId === p.id)

  return <div className="ww-e sf">
    <WwTop style={{ gridColumn: '1/-1' }} left={<>
      <HudPlantPicker plants={plants} pid={pid} setPid={setPid} />
      <PlantDetail kind="safety" pid={pid} />
      {d && <>{['alarm', 'warn', 'normal', 'offline'].map(k => <WwCap key={k} k={<><i className="sf-dot" style={{ background: LV[k][0] }} />{LV[k][1]}</>} v={gst[k] || 0} unit="台" color={k === 'alarm' && gst[k] ? LV.alarm[0] : undefined} />)}
        <WwCap k="安全管理人员" v={st.safetyStaff ?? '--'} unit="人" />
        <WwCap k="安全类预警（未关闭）" v={st.safetyAlarmOpen ?? '--'} unit="条" color={st.safetyAlarmOpen ? 'var(--hud-warn)' : undefined} /></>}
    </>} right={<HudDeepLink inline to="/biz/safety/hazards" params={{ plantId: pid, src: 'plant' }}>隐患 / 作业票 / 预案：去业务系统办理</HudDeepLink>} />

    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k="有毒有害气体监测" icon="wind" kind="dual" sv={[
        { k: '检测仪', v: d ? d.gas.length : null, n: 0, unit: '台' },
        { k: '预警 / 报警', v: d ? (gst.warn || 0) + (gst.alarm || 0) : null, n: 0, unit: '台', color: (gst.warn || 0) + (gst.alarm || 0) ? 'var(--hud-warn)' : 'var(--hud-ok)' },
      ]} />
      <HudKpi k="有限空间作业票" icon="clipboard" kind="dual" sv={[
        { k: '作业中', v: st.permitActive, n: 0, unit: '张', color: 'var(--hud-orange)' },
        { k: '待审批', v: st.permitPending, n: 0, unit: '张', color: 'var(--hud-warn)' },
      ]} />
      <HudKpi k="未闭环隐患" icon="alert" v={st.hazardOpen} n={0} unit="项" color="var(--hud-danger)" sub={d ? `超期 ${st.hazardOverdue ?? '--'} 项` : null} />
      <HudKpi k="隐患整改率" icon="checkSq" kind="gauge" v={st.hazardRate} pct={st.hazardRate || 0} n={1} unit="%" ringColor="var(--hud-ok)" color="var(--hud-ok)"
        sub={d ? `累计 ${st.hazardTotal ?? '--'} 项` : null} />
      <HudKpi k="应急准备" icon="shield" kind="dual" sv={[
        { k: '应急预案', v: st.planCount, n: 0, unit: '项' },
        { k: '近一年演练', v: st.drillDone, n: 0, unit: '次', color: 'var(--hud-primary)' },
      ]} />
    </HudKpis>

    {err ? <div className="sf-err"><Empty text={`加载失败：${err}`} /></div> : <>
      <HudPanel title="有限空间四气体安全阈值" icon="wind" ext={<HudDeepLink inline to="/biz/safety/permits" params={{ plantId: pid, src: 'plant' }}>作业票闭环</HudDeepLink>} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        {!d ? <Loading /> : <div style={{ display: 'flex', flexDirection: 'column', gap: 8, flex: 1, minHeight: 0 }}>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 8, flex: 'none' }}>
            {PERMIT_GASES.map(g => <PermitGasGauge key={g.key} gas={g} permit={permitSample} />)}
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, fontSize: 11, color: '#7f9bb8' }}>
            <span>{permitSample ? '检测来源：作业票 ' + permitSample.code + ' · ' + permitSample.status : '暂无已检测作业票读数'}</span>
            <span>作业票采样值 · 参考阈值 · 审批以业务系统校验为准</span>
          </div>
          {!d.gas.length ? <Empty text="本厂未配置气体检测仪" /> :
            <div className="ww-scroll sf-gas">{d.gas.map(g => <div key={g.deviceId} className={'it' + (g.deviceId === gasSel ? ' sel' : '')} onClick={() => setGasSel(g.deviceId)}>
              <i className="sf-dot" style={{ background: LV[g.level][0] }} />
              <div className="nm"><div title={g.name}>{g.name.replace(g.unit, '')}</div><small>{g.unit} · <span className="num">{g.code}</span></small></div>
              {g.level === 'offline' ? <div className="vals">{tagOf(DEV_ST, g.status)}</div> : <>
                <div className="vals">{g.gases.map(x => <span key={x.gas} style={{ color: LV[x.level][0] }}>{x.name}<b className="num">{fmt(x.value, 1)}</b><small>{x.unit}</small></span>)}</div>
                <HudTag c={g.level === 'alarm' ? 'red' : g.level === 'warn' ? 'amber' : 'green'}>{LV[g.level][1]}</HudTag>
              </>}
            </div>)}</div>}
        </div>}
      </HudPanel>

      <HudPanel title={<>隐患排查治理{d && <span className="t-muted sf-ttl"> · 闭环 {(st.hazardTotal || 0) - (st.hazardOpen || 0)}/{st.hazardTotal || 0}</span>}</>} icon="shield" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
        ext={<span className="ww-row"><HudSeg items={HZ_SEG} value={hzF} onChange={setHzF} />
          <HudDeepLink inline to="/biz/safety/hazards" params={{ plantId: pid, src: 'plant' }}>办理</HudDeepLink></span>}>
        {!d ? <Loading /> : !hz.length ? <Empty text="暂无符合条件的隐患" /> : <div className="ww-scroll"><DataTable rows={hz} columns={[
          { k: 'code', t: '编号', w: 76, r: x => <span className="num">{x.code}</span> },
          { k: 'level', t: '等级', w: 50, r: x => <HudTag c={x.level === '一般' ? 'amber' : 'red'}>{x.level}</HudTag> },
          { k: 'category', t: '类别', w: 66 },
          { k: 'desc', t: '隐患描述', r: x => <span title={x.desc}><span className="t-muted">{x.location}：</span>{x.desc}</span> },
          { k: 'deadline', t: '整改期限', w: 92, r: x => { const late = x.status !== '已验收' && x.status !== '已整改' && new Date(x.deadline).getTime() < now; return <span className="num" style={{ color: late ? 'var(--hud-danger)' : undefined }}>{dfmt(x.deadline).slice(5)}{late && <small style={{ marginLeft: 4, color: 'var(--hud-danger)' }}>超期</small>}</span> } },
          { k: 'rectifier', t: '责任人', w: 58 },
          { k: 'status', t: '状态', w: 66, r: x => <HudTag c={HZ_TAG[x.status] || 'gray'}>{x.status}</HudTag> },
          { k: 'op', t: '办理', w: 60, r: x => x.status !== '已验收' ? <HudDeepLink inline to="/biz/safety/hazards" params={{ plantId: pid, src: 'plant', id: x.id }}>办理</HudDeepLink> : <span className="t-muted">闭环</span> },
        ]} /></div>}
      </HudPanel>

      <HudPanel title="应急预案库" icon="book" bodyStyle={{ display: 'flex', flexDirection: 'column' }}
        ext={<HudDeepLink inline to="/biz/safety/plans" params={{ plantId: pid }}>预案台账</HudDeepLink>}>
        {!d ? <Loading /> : !d.plans?.length ? <Empty text="暂无应急预案" /> :
          <div className="ww-scroll"><div className="sf-plans">{d.plans.map(p => <div key={p.id} className="it" onClick={() => setPlan(p)} title="点击查看处置流程">
            <div className="hd"><HudTag c={PLAN_TAG[p.kind] || 'green'}>{p.kind}</HudTag><span className="lvl">{p.level} 级响应</span></div>
            <div className="nm" title={p.name}>{p.name}</div>
            <div className="sub">修订 <span className="num">{dfmt(p.revisedAt)}</span> · {p.owner}</div>
          </div>)}</div></div>}
      </HudPanel>

      <HudPanel title={<>气体 24h 曲线 · <span style={{ color: 'var(--hud-aqua)' }}>{selGas?.name || '--'}</span></>} icon="chart" ext={selGas && <span>{selGas.unit}</span>}>
        {!d ? <div className="hud-skel" style={{ flex: 1 }} /> : !gasSel ? <Empty text="请选择检测仪" /> : !gs ? <div className="hud-skel" style={{ flex: 1 }} /> : gasOpt ? <HudChart option={gasOpt} /> : <Empty text="无在线数据" />}
      </HudPanel>

      <HudPanel title={<>有限空间作业票{st.permit30d != null && <span className="t-muted sf-ttl"> · 近 30 天 <span className="num">{st.permit30d}</span> 张</span>}</>} icon="clipboard"
        bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
        ext={<span className="ww-row"><span>作业前检测：O₂ 19.5–23.5% · H₂S &lt; 10ppm · CH₄ &lt; 10%LEL</span>
          <HudDeepLink inline to="/biz/safety/permits" params={{ plantId: pid, src: 'plant' }}>审批办理</HudDeepLink></span>}>
        {!d ? <Loading /> : !d.permits?.length ? <Empty text="暂无作业票" /> : <div className="ww-scroll"><DataTable rows={d.permits} columns={[
          { k: 'code', t: '票号', w: 112, r: x => <span className="num">{x.code}</span> },
          { k: 'place', t: '作业地点', r: x => <span>{x.place} <span className="t-muted">· {x.workType}</span></span> },
          { k: 'people', t: '作业/监护', w: 120, r: x => <span>{x.applicant}<span className="t-muted"> 等{x.workers}人 / </span>{x.guardian}</span> },
          { k: 'gas', t: 'O₂% / H₂S / CH₄ / CO', w: 162, r: x => x.status === '待审批' ? <span className="t-muted">待检测</span> : <span className="num">
            <span style={{ color: x.o2 < 19.5 || x.o2 > 23.5 ? 'var(--hud-danger)' : 'var(--hud-ok)' }}>{x.o2}</span>
            {' / '}
            <span style={{ color: x.h2s >= 10 ? 'var(--hud-danger)' : x.h2s >= 5 ? 'var(--hud-warn)' : 'var(--hud-ok)' }}>{x.h2s}</span>
            {' / '}
            <span style={{ color: x.ch4 >= 10 ? 'var(--hud-danger)' : 'var(--hud-ok)' }}>{x.ch4}</span>
            {' / '}
            <span>{x.co}</span>
          </span> },
          { k: 'startAt', t: '开始时间', w: 96, r: x => <span className="num">{tfmt(x.startAt)}</span> },
          { k: 'status', t: '状态', w: 64, r: x => <HudTag c={PM_TAG[x.status] || 'gray'}>{x.status}</HudTag> },
        ]} /></div>}
      </HudPanel>

      <HudPanel title={rtab === 'drill' ? <>应急演练记录{st.drillPlan != null && <span className="t-muted sf-ttl"> · 计划中 <span className="num">{st.drillPlan}</span> 次</span>}</> : '视频 AI / 安全类事件'}
        icon={rtab === 'drill' ? 'flag' : 'camera'} bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
        ext={<HudSeg items={[{ k: 'drill', t: '演练记录' }, { k: 'ev', t: `安全事件${ev ? `（${ev.total}）` : ''}` }]} value={rtab} onChange={setRtab} />}>
        {rtab === 'drill' ? (!d ? <Loading /> : !d.drills?.length ? <Empty text="近一年无演练记录" /> : <div className="ww-scroll sf-drill"><DataTable rows={d.drills} columns={[
          { k: 'date', t: '日期', w: 86, r: x => <span className="num">{dfmt(x.date)}</span> },
          { k: 'name', t: '演练', r: x => <span title={x.issues}>{x.name}<span className="t-muted"> · {x.kind}</span></span> },
          { k: 'participants', t: '人数', w: 44, r: x => <span className="num">{x.participants}</span> },
          { k: 'score', t: '评分', w: 56, r: x => x.status === '计划中' ? <HudTag c="blue">计划中</HudTag> : <span className="num" style={{ color: x.score >= 90 ? 'var(--hud-ok)' : x.score >= 80 ? 'var(--hud-warn)' : 'var(--hud-orange)' }}>{fmt(x.score, 1)}</span> },
        ]} /></div>)
        : !ev ? <Loading /> : !ev.list.length ? <Empty text="近期无安全类事件" /> :
          <div className="ww-scroll sf-ev">{ev.list.map(a => <div key={a.id} className="it">
            <div className="shot"><Icon n={a.source === 'video' ? 'camera' : a.source === 'ai' ? 'bot' : 'sliders'} s={18} /><span>{SRC[a.source] || a.source}</span></div>
            <div className="t"><div>{tagOf(AL_LV, a.level)} {a.title}</div>
              <div className="c" title={a.content}>{a.content}</div>
              <div className="c"><span className="num">{tfmt(a.createdAt)}</span> · {tagOf(AL_ST, a.status)}
                <HudDeepLink inline to="/biz/work/alarms" params={{ id: a.id, plantId: pid }} style={{ marginLeft: 8 }}>去业务系统处置</HudDeepLink></div></div>
          </div>)}</div>}
      </HudPanel>
    </>}

    {plan && <Drawer title={<>{plan.name} <HudTag c={PLAN_TAG[plan.kind] || 'green'}>{plan.kind}</HudTag></>} onClose={() => setPlan(null)} width={620}>
      <div className="sf-plan">
        <div className="kv"><span>编号</span><b className="num">{plan.code}</b><span>响应级别</span><b>{plan.level} 级</b><span>责任人</span><b>{plan.owner}</b><span>修订日期</span><b className="num">{dfmt(plan.revisedAt)}</b></div>
        <h4><Icon n="target" s={14} />适用范围</h4><p>{plan.summary}</p>
        <h4><Icon n="route" s={14} />处置流程</h4>
        <ol>{plan.steps.split('；').map((s, i) => <li key={i}><i className="num">{i + 1}</i>{s}</li>)}</ol>
        <h4><Icon n="box" s={14} />应急资源</h4><p>{plan.resources}</p>
        <h4><Icon n="flag" s={14} />演练情况</h4>
        {drillsOf(plan).length ? <ul>{drillsOf(plan).map(x =>
          <li key={x.id}><span className="num">{dfmt(x.date)}</span> {x.kind}，{x.participants} 人参加，评分 {fmt(x.score, 1)}；发现问题：{x.issues}</li>)}</ul> : <p className="t-muted">近一年未组织该预案演练</p>}
        <div className="ft"><HudDeepLink inline to="/biz/safety/plans" params={{ id: plan.id, plantId: pid }}>预案修订：去业务系统办理</HudDeepLink></div>
      </div>
    </Drawer>}
  </div>
}

function PermitGasGauge({ gas, permit }) {
  const reading = permit?.[gas.key]
  const value = Number(reading)
  const valid = reading != null && Number.isFinite(value)
  const pct = valid ? Math.max(0, Math.min(100, (value - gas.min) / (gas.max - gas.min) * 100)) : 0
  const inSafeRange = gas.safe ? valid && value >= gas.safe[0] && value <= gas.safe[1] : valid && value < gas.alarm
  const alarm = valid && (gas.safe ? !inSafeRange : value >= gas.alarm)
  const warn = valid && !alarm && gas.warn != null && value >= gas.warn
  const color = !valid ? '#7f9bb8' : alarm ? '#f87171' : warn ? '#fbbf24' : '#34d399'
  const at = n => Math.max(0, Math.min(100, (n - gas.min) / (gas.max - gas.min) * 100))
  const band = gas.safe
    ? `linear-gradient(90deg, rgba(248,113,113,.4) 0 ${at(gas.safe[0])}%, rgba(52,211,153,.35) ${at(gas.safe[0])}% ${at(gas.safe[1])}%, rgba(248,113,113,.4) ${at(gas.safe[1])}% 100%)`
    : gas.warn != null
      ? `linear-gradient(90deg, rgba(52,211,153,.35) 0 ${at(gas.warn)}%, rgba(251,191,36,.45) ${at(gas.warn)}% ${at(gas.alarm)}%, rgba(248,113,113,.45) ${at(gas.alarm)}% 100%)`
      : `linear-gradient(90deg, rgba(52,211,153,.35) 0 ${at(gas.alarm)}%, rgba(248,113,113,.45) ${at(gas.alarm)}% 100%)`
  return <div style={{ minWidth: 0, padding: '7px 10px 6px', border: '1px solid rgba(148,195,240,.16)', borderRadius: 8, background: 'rgba(8,20,40,.55)' }}>
    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
      <span style={{ color: '#cbd5e1', fontSize: 12, whiteSpace: 'nowrap' }}>{gas.name}</span>
      <HudTag c={!valid ? 'gray' : alarm ? 'red' : warn ? 'amber' : 'green'}>{!valid ? '待检测' : alarm ? '超限' : warn ? '预警' : '正常'}</HudTag>
    </div>
    <div className="num" style={{ marginTop: 3, color, fontSize: 21, lineHeight: 1.2 }}>{valid ? fmt(value, 1) : '--'}<small style={{ marginLeft: 4, color: '#7f9bb8', fontSize: 11 }}>{gas.unit}</small></div>
    <div style={{ position: 'relative', height: 8, margin: '8px 0 5px', borderRadius: 99, background: band }}>
      {gas.warn != null && <i style={{ position: 'absolute', left: `${at(gas.warn)}%`, top: -2, height: 12, borderLeft: '1px dashed rgba(251,191,36,.85)' }} />}
      {gas.safe ? gas.safe.map(v => <i key={v} style={{ position: 'absolute', left: `${at(v)}%`, top: -2, height: 12, borderLeft: '1px dashed rgba(226,232,240,.8)' }} />) : <i style={{ position: 'absolute', left: `${at(gas.alarm)}%`, top: -2, height: 12, borderLeft: '1px dashed rgba(248,113,113,.9)' }} />}
      {valid && <i style={{ position: 'absolute', left: `${pct}%`, top: -3, width: 3, height: 14, borderRadius: 2, background: '#f8fafc', boxShadow: `0 0 8px ${color}`, transform: 'translateX(-50%)' }} />}
    </div>
    <div style={{ color: '#8ea5c2', fontSize: 10, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>{gas.limit}</div>
  </div>
}
