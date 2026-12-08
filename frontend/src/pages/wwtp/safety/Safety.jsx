import React, { useEffect, useMemo, useState } from 'react'
import { Panel, Stat, Chart, DataTable, Drawer, Tag, statusTag, fmt } from '../../../components/ui'
import { usePlants, PlantPicker, NoPlant, LEG } from '../shared/common'
import { wapi } from '../shared/wapi'
import { w2api, tfmt, dfmt } from '../control/api'
import '../shared/wwtp.css'
import './safety.css'

// 安全应急 /wwtp/safety：有毒气体监测、隐患排查治理、有限空间作业票、应急预案库、演练记录、视频 AI 事件（按当前厂）
const LV = { normal: ['#2ee6a6', '正常'], warn: ['#ffc53d', '预警'], alarm: ['#ff4d4f', '报警'], offline: ['#6f8fae', '离线/检修'] }
const HZ_TAG = { 待整改: 'red', 整改中: 'orange', 已整改: 'blue', 已验收: 'green' }
const HZ_NEXT = { 待整改: '整改中', 整改中: '已整改', 已整改: '已验收' }
const HZ_BTN = { 待整改: '开始整改', 整改中: '整改完成', 已整改: '验收' }
const PM_TAG = { 作业中: 'orange', 待审批: 'yellow', 已关闭: 'gray' }
const SRC = { video: '视频AI', rule: '规则', ai: 'AI' }

export default function Safety() {
  const { plants, pid, setPid } = usePlants()
  const [d, setD] = useState(null)
  const [err, setErr] = useState(null)
  const [tick, setTick] = useState(0)
  const [gasSel, setGasSel] = useState(null)
  const [gs, setGs] = useState(null)
  const [hzF, setHzF] = useState('open')
  const [plan, setPlan] = useState(null)
  const [rtab, setRtab] = useState('drill')
  const [ev, setEv] = useState(null)
  const [toast, setToast] = useState(null)

  useEffect(() => {
    if (!pid) return
    setErr(null); if (!tick) setD(null)
    w2api.safety(pid).then(x => { setD(x); setGasSel(s => x.gas.find(g => g.deviceId === s) ? s : x.gas[0]?.deviceId ?? null) }).catch(e => setErr(e.message))
  }, [pid, tick])
  useEffect(() => { setTick(0) }, [pid])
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
  useEffect(() => { if (toast) { const t = setTimeout(() => setToast(null), 4000); return () => clearTimeout(t) } }, [toast])

  const gasOpt = useMemo(() => {
    if (!gs?.series) return null
    const keys = Object.keys(gs.series).sort()
    if (!keys.length) return null
    const cols = { h2s: '#ff8a3d', ch4: '#3ff2ff', nh3: '#b37feb' }
    const t = gs.series[keys[0]].map(p => p[0].slice(6))
    return {
      grid: { left: 40, right: 40, top: 34, bottom: 22 }, legend: { ...LEG, top: 0, left: 'center' },
      xAxis: { type: 'category', data: t, axisLabel: { color: '#7fb0dd', interval: 3 } },
      yAxis: [{ type: 'value', name: 'ppm', nameTextStyle: { color: '#6f9cc8' } }, { type: 'value', name: keys.includes('ch4') ? '%LEL' : '', splitLine: { show: false }, nameTextStyle: { color: '#6f9cc8' } }],
      series: keys.map(k => {
        const lim = gs.limits[k]
        return {
          name: `${lim[0]}（${gs.units[k]}）`, type: 'line', smooth: true, symbol: 'none', yAxisIndex: k === 'ch4' ? 1 : 0, data: gs.series[k].map(p => p[1]),
          lineStyle: { color: cols[k], width: 2 }, itemStyle: { color: cols[k] },
          markLine: k === 'ch4' ? undefined : { symbol: 'none', silent: true, data: [
            { yAxis: lim[1], lineStyle: { color: '#ffc53d', type: 'dashed' }, label: { formatter: `${lim[0]}预警 ${lim[1]}`, color: '#ffc53d', position: 'insideEndTop' } },
            { yAxis: lim[2], lineStyle: { color: '#ff4d4f', type: 'dashed' }, label: { formatter: `${lim[0]}报警 ${lim[2]}`, color: '#ff4d4f', position: 'insideEndTop' } }] },
        }
      }),
    }
  }, [gs])

  if (plants && !plants.length) return <NoPlant />
  const st = d?.stats || {}
  const hz = (d?.hazards || []).filter(x => hzF === 'all' ? true : hzF === 'open' ? x.status !== '已验收' : x.status === hzF)
  const now = Date.now()
  const flowHz = x => w2api.hazardUpdate(x.id, HZ_NEXT[x.status]).then(() => { setToast({ ok: true, msg: `${x.code} → ${HZ_NEXT[x.status]}` }); setTick(t => t + 1) })
    .catch(e => setToast({ ok: false, msg: e.message }))
  const selGas = d?.gas.find(g => g.deviceId === gasSel)

  return <div className="grid sf" style={{ gridTemplateColumns: '500px 1fr 470px', gridTemplateRows: '50px 96px 1fr 1fr' }}>
    {toast && <div className={'sf-toast' + (toast.ok ? '' : ' err')}>{toast.msg}</div>}
    <div className="ww-top" style={{ gridColumn: '1/4' }}>
      <span className="lbl">厂站</span><PlantPicker plants={plants} pid={pid} setPid={setPid} />
      {d && <div className="ww-chips">
        {['alarm', 'warn', 'normal', 'offline'].map(k => <span key={k} className="ww-chip"><i className="sf-dot" style={{ background: LV[k][0] }} />{LV[k][1]}<b className="num">{d.gasStat[k] || 0}</b></span>)}
        <span className="ww-chip">安全管理人员<b className="num">{st.safetyStaff}</b> 人</span>
      </div>}
    </div>
    <div className="ww-kpis" style={{ gridColumn: '1/4', gridTemplateColumns: 'repeat(8,1fr)' }}>
      <Stat k="气体检测仪" v={d ? d.gas.length : null} unit="台" d={d && <span className="muted">预警/报警 <b style={{ color: '#ffc53d' }}>{(d.gasStat.warn || 0) + (d.gasStat.alarm || 0)}</b></span>} />
      <Stat k="有限空间 · 作业中" v={st.permitActive} unit="张" color="#ff8a3d" d={<span className="muted">待审批 {st.permitPending ?? '--'}</span>} />
      <Stat k="近30天作业票" v={st.permit30d} unit="张" />
      <Stat k="未闭环隐患" v={st.hazardOpen} unit="项" color="#ff4d4f" d={<span className="muted">超期 <b style={{ color: '#ff4d4f' }}>{st.hazardOverdue ?? '--'}</b></span>} />
      <Stat k="隐患整改率" v={fmt(st.hazardRate, 1)} unit="%" color="#2ee6a6" d={<span className="muted">累计 {st.hazardTotal ?? '--'} 项</span>} />
      <Stat k="应急预案" v={st.planCount} unit="项" />
      <Stat k="近一年演练" v={st.drillDone} unit="次" d={<span className="muted">计划中 {st.drillPlan ?? '--'}</span>} />
      <Stat k="安全类预警(未关闭)" v={st.safetyAlarmOpen} unit="条" color="#ffc53d" />
    </div>

    {err && <div className="empty" style={{ gridColumn: '1/4' }}>加载失败：{err}</div>}

    <Panel title="有毒有害气体监测" ext={<span>H₂S 预警 5 / 报警 10 ppm · CH₄ 10 / 25 %LEL</span>}>
      {!d ? <div className="loading">加载中…</div> : !d.gas.length ? <div className="empty">本厂未配置气体检测仪</div> :
        <div className="sf-gas">{d.gas.map(g => <div key={g.deviceId} className={'it' + (g.deviceId === gasSel ? ' sel' : '')} onClick={() => setGasSel(g.deviceId)}>
          <i className="sf-dot" style={{ background: LV[g.level][0], boxShadow: `0 0 8px ${LV[g.level][0]}` }} />
          <div className="nm"><div title={g.name}>{g.name.replace(g.unit, '')}</div><small>{g.unit} · {g.code}</small></div>
          {g.level === 'offline' ? <div className="vals muted">{statusTag(g.status)}</div> :
            <div className="vals">{g.gases.map(x => <span key={x.gas} style={{ color: LV[x.level][0] }}>{x.name}<b className="num">{fmt(x.value, 1)}</b><small>{x.unit}</small></span>)}</div>}
        </div>)}</div>}
    </Panel>

    <Panel title="隐患排查治理" ext={<span className="sf-seg">{[['open', '未验收'], ['待整改', '待整改'], ['整改中', '整改中'], ['all', '全部']].map(([k, t]) =>
      <button key={k} className={hzF === k ? 'on' : ''} onClick={() => setHzF(k)}>{t}</button>)}</span>} bodyStyle={{ padding: '6px 10px' }}>
      <DataTable rows={d ? hz : null} columns={[
        { k: 'code', t: '编号', w: 76, r: x => <span className="num">{x.code}</span> },
        { k: 'level', t: '等级', w: 46, r: x => <Tag c={x.level === '一般' ? 'yellow' : 'red'}>{x.level}</Tag> },
        { k: 'category', t: '类别', w: 66 },
        { k: 'desc', t: '隐患描述', r: x => <span title={x.desc}><span className="muted">{x.location}：</span>{x.desc}</span> },
        { k: 'deadline', t: '整改期限', w: 92, r: x => <span className="num" style={{ color: x.status !== '已验收' && x.status !== '已整改' && new Date(x.deadline).getTime() < now ? '#ff4d4f' : undefined }}>{dfmt(x.deadline).slice(5)}</span> },
        { k: 'rectifier', t: '责任人', w: 58 },
        { k: 'status', t: '状态', w: 60, r: x => <Tag c={HZ_TAG[x.status]}>{x.status}</Tag> },
        { k: 'op', t: '操作', w: 76, r: x => HZ_NEXT[x.status] ? <button className="btn ghost sm" onClick={e => { e.stopPropagation(); flowHz(x) }}>{HZ_BTN[x.status]}</button> : <span className="muted">—</span> },
      ]} />
    </Panel>

    <Panel title="应急预案库" ext={<span>点击查看处置流程</span>}>
      {!d ? <div className="loading">加载中…</div> : <div className="sf-plans">{d.plans.map(p => <div key={p.id} className="it" onClick={() => setPlan(p)}>
        <div className="hd"><Tag c={p.kind === '综合预案' ? 'blue' : p.kind === '专项预案' ? 'orange' : 'green'}>{p.kind}</Tag><span className="lvl">{p.level}级响应</span></div>
        <div className="nm" title={p.name}>{p.name}</div>
        <div className="sub">修订 {dfmt(p.revisedAt)} · {p.owner}</div>
      </div>)}</div>}
    </Panel>

    <Panel title={<>气体 24h 曲线 · <span style={{ color: '#3ff2ff' }}>{selGas?.name || '--'}</span></>} ext={selGas && <span>{selGas.unit}</span>}>
      {!gasSel ? <div className="empty">请选择检测仪</div> : !gs ? <div className="loading">加载中…</div> : gasOpt ? <Chart option={gasOpt} /> : <div className="empty">无在线数据</div>}
    </Panel>

    <Panel title="有限空间作业票" ext={<span>作业前气体检测：O₂ 19.5–23.5% · H₂S &lt; 10ppm · CH₄ &lt; 10%LEL</span>} bodyStyle={{ padding: '6px 10px' }}>
      <DataTable rows={d?.permits} columns={[
        { k: 'code', t: '票号', w: 112, r: x => <span className="num">{x.code}</span> },
        { k: 'place', t: '作业地点', r: x => <span>{x.place} <span className="muted">· {x.workType}</span></span> },
        { k: 'people', t: '作业/监护', w: 120, r: x => <span>{x.applicant}<span className="muted"> 等{x.workers}人 / </span>{x.guardian}</span> },
        { k: 'gas', t: 'O₂% / H₂S / CH₄', w: 130, r: x => x.status === '待审批' ? <span className="muted">待检测</span> : <span className="num"><span style={{ color: x.o2 < 19.5 ? '#ff4d4f' : '#2ee6a6' }}>{x.o2}</span> / {x.h2s} / {x.ch4}</span> },
        { k: 'startAt', t: '开始时间', w: 100, r: x => <span className="num">{tfmt(x.startAt)}</span> },
        { k: 'status', t: '状态', w: 60, r: x => <Tag c={PM_TAG[x.status]}>{x.status}</Tag> },
      ]} />
    </Panel>

    <Panel title={rtab === 'drill' ? '应急演练记录' : '视频 AI / 安全类事件'} ext={<span className="sf-seg">
      <button className={rtab === 'drill' ? 'on' : ''} onClick={() => setRtab('drill')}>演练记录</button>
      <button className={rtab === 'ev' ? 'on' : ''} onClick={() => setRtab('ev')}>安全事件{ev ? `(${ev.total})` : ''}</button></span>} bodyStyle={{ padding: '6px 10px' }}>
      {rtab === 'drill' ? <DataTable rows={d?.drills} columns={[
        { k: 'date', t: '日期', w: 86, r: x => <span className="num">{dfmt(x.date)}</span> },
        { k: 'name', t: '演练', r: x => <span title={x.issues}>{x.name}<span className="muted"> · {x.kind}</span></span> },
        { k: 'participants', t: '人数', w: 44, r: x => <span className="num">{x.participants}</span> },
        { k: 'score', t: '评分', w: 46, r: x => x.status === '计划中' ? <Tag c="blue">计划中</Tag> : <span className="num" style={{ color: x.score >= 90 ? '#2ee6a6' : x.score >= 80 ? '#ffc53d' : '#ff8a3d' }}>{fmt(x.score, 1)}</span> },
      ]} /> : !ev ? <div className="loading">加载中…</div> : !ev.list.length ? <div className="empty">近期无安全类事件</div> :
        <div className="sf-ev">{ev.list.map(a => <div key={a.id} className="it">
          <div className="shot">{a.source === 'video' ? <svg viewBox="0 0 120 68"><rect width="120" height="68" fill="#06203f" /><path d="M0 52 L40 30 L70 44 L120 20 L120 68 L0 68Z" fill="#0b3463" />
            <rect x="46" y="14" width="26" height="44" fill="none" stroke="#ff4d4f" strokeWidth="1.5" /><circle cx="59" cy="22" r="5" fill="#9cc9f0" /><rect x="53" y="28" width="12" height="20" fill="#5b8ff9" />
            <text x="47" y="11" fill="#ff4d4f" fontSize="7">未戴安全帽 0.93</text></svg> : <div className="noimg">{SRC[a.source] || a.source}</div>}</div>
          <div className="t"><div><Tag c={a.level === 1 ? 'red' : a.level === 2 ? 'orange' : 'yellow'}>{['', '紧急', '重要', '一般'][a.level]}</Tag> {a.title}</div>
            <div className="c" title={a.content}>{a.content}</div>
            <div className="c">{SRC[a.source] || a.source} · {tfmt(a.createdAt)} · {statusTag(a.status)}</div></div>
        </div>)}</div>}
    </Panel>

    {plan && <Drawer title={<>{plan.name} <Tag c="blue">{plan.kind}</Tag></>} onClose={() => setPlan(null)} width={620}>
      <div className="sf-plan">
        <div className="kv"><span>编号</span><b className="num">{plan.code}</b><span>响应级别</span><b>{plan.level} 级</b><span>责任人</span><b>{plan.owner}</b><span>修订日期</span><b className="num">{dfmt(plan.revisedAt)}</b></div>
        <h4>适用范围</h4><p>{plan.summary}</p>
        <h4>处置流程</h4>
        <ol>{plan.steps.split('；').map((s, i) => <li key={i}><i>{i + 1}</i>{s}</li>)}</ol>
        <h4>应急资源</h4><p>{plan.resources}</p>
        <h4>演练情况</h4>
        {(d?.drills || []).filter(x => x.planId === plan.id).length ? <ul>{d.drills.filter(x => x.planId === plan.id).map(x =>
          <li key={x.id}>{dfmt(x.date)} {x.kind}，{x.participants} 人参加，评分 {fmt(x.score, 1)}；发现问题：{x.issues}</li>)}</ul> : <p className="muted">近一年未组织该预案演练</p>}
      </div>
    </Drawer>}
  </div>
}
