import React, { useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../../api'
import { useApp } from '../../ctx'
import { Panel, Stat, Chart, Tag, statusTag, fmt } from '../../components/ui'
import { wbApi } from './api'
import './workbench.css'

// 统一工作台：我的待办 / 预警列表 + 证据链 / 预警处置（确认、关闭、生成工单）/ 工单看板（状态机流转、指派）
const SRC = { ai: { t: 'AI', c: 'blue' }, rule: { t: '规则', c: 'orange' }, video: { t: '视频', c: 'green' } }
const LVL = { 1: { t: '紧急', c: 'red' }, 2: { t: '重要', c: 'orange' }, 3: { t: '一般', c: 'yellow' } }
const COLS = [
  { k: 'draft', t: '草稿 · 待确认', color: '#8aa' },
  { k: 'pending', t: '待派发', color: '#ffc53d' },
  { k: 'processing', t: '处理中', color: '#2fb4ff' },
  { k: 'review', t: '待验收', color: '#ff8a3d' },
  { k: 'done', t: '已完成', color: '#2ee6a6' },
]
// 与后端 woFlow 一致的状态机
const FLOW = {
  draft: [{ to: 'pending', t: '确认派发' }],
  pending: [{ to: 'processing', t: '开始处理' }],
  processing: [{ to: 'review', t: '提交验收' }],
  review: [{ to: 'processing', t: '退回', ghost: true }, { to: 'done', t: '验收通过' }],
}
const TYPE_BY_CAT = { 设备: '维修', 水质: '工艺调整', 工艺: '工艺调整', 能耗: '工艺调整', 安全: '安全', 管网: '养护', 排水户: '溯源排查', 排口: '溯源排查' }
const EV = {
  metric: { t: '指标数据', i: '📈', color: '#3ff2ff' }, model: { t: 'AI 模型', i: '🧠', color: '#b37feb' }, doc: { t: '规程知识', i: '📘', color: '#ffc53d' },
  rule: { t: '规则引擎', i: '⚙', color: '#ff8a3d' }, video: { t: '视觉算法', i: '🎥', color: '#2ee6a6' },
}
const ago = s => {
  const m = (Date.now() - new Date(s).getTime()) / 60000
  if (m < 1) return '刚刚'; if (m < 60) return `${Math.floor(m)} 分钟前`; if (m < 1440) return `${Math.floor(m / 60)} 小时前`
  return new Date(s).toLocaleDateString('zh-CN', { timeZone: 'Asia/Shanghai' })
}
const tfmt = s => s ? new Date(s).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }) : '--'
const parseEv = s => { if (!s) return []; try { const v = JSON.parse(s); return Array.isArray(v) ? v : [v] } catch { return [{ type: 'doc', ref: '原始证据', desc: s }] } }

export default function Workbench() {
  const { ver } = useApp()
  const [sum, setSum] = useState(null)
  const [alarms, setAlarms] = useState(null)
  const [af, setAf] = useState({ status: 'open', source: '' })
  const [sel, setSel] = useState(null)
  const [wos, setWos] = useState(null)
  const [people, setPeople] = useState([])
  const [models, setModels] = useState({})
  const [metrics, setMetrics] = useState({})
  const [toast, setToast] = useState(null)
  const [form, setForm] = useState(null)
  const [hl, setHl] = useState(null)
  const [openList, setOpenList] = useState(null)
  const [tick, setTick] = useState(0)
  const refresh = () => setTick(t => t + 1)
  const say = (msg, ok = true) => setToast({ msg, ok })
  useEffect(() => { if (toast) { const t = setTimeout(() => setToast(null), 4000); return () => clearTimeout(t) } }, [toast])

  useEffect(() => {
    wbApi.assignees().then(setPeople).catch(() => {})
    api.aiModels().then(l => setModels(Object.fromEntries((l || []).map(m => [m.code, m])))).catch(() => {})
    api.metricDefs().then(l => setMetrics(Object.fromEntries((l || []).map(m => [m.code, m])))).catch(() => {})
  }, [ver])
  useEffect(() => { api.alarms({ status: 'open' }).then(r => setOpenList(r.list)).catch(() => setOpenList([])) }, [ver, tick])
  useEffect(() => { wbApi.summary().then(setSum).catch(() => {}); api.workorders().then(r => setWos(r.list)).catch(() => setWos([])) }, [ver, tick])
  useEffect(() => {
    const p = {}; if (af.status) p.status = af.status; if (af.source) p.source = af.source
    api.alarms(p).then(r => {
      setAlarms(r)
      setSel(s => r.list.find(a => a.id === s?.id) || r.list[0] || null)
    }).catch(() => setAlarms({ list: [], total: 0 }))
  }, [af, ver, tick])

  const kv = (arr, k) => arr?.find(x => x.k === String(k))?.n || 0
  const byStatus = useMemo(() => {
    const m = Object.fromEntries(COLS.map(c => [c.k, []]))
    wos?.forEach(w => (m[w.status] ||= []).push(w))
    m.draft.sort((a, b) => a.priority - b.priority)
    return m
  }, [wos])
  const woOfAlarm = useMemo(() => Object.fromEntries((wos || []).filter(w => w.alarmId).map(w => [w.alarmId, w])), [wos])

  // ---- 操作 ----
  const setAlarm = (a, status) => api.alarmUpdate(a.id, status).then(() => { say(`预警「${a.title}」已${status === 'ack' ? '确认' : '关闭'}`); refresh() }).catch(e => say(e.message, false))
  const flow = (w, to) => {
    if (to === 'processing' && w.status === 'pending' && !w.assignee) return say('请先为工单指派处理人', false)
    api.workorderUpdate(w.id, { status: to }).then(() => { say(`${w.code} → ${COLS.find(c => c.k === to).t}`); setHl(w.id); refresh() }).catch(e => say(e.message, false))
  }
  const assign = (w, who) => api.workorderUpdate(w.id, { assignee: who }).then(() => { say(`${w.code} 已指派给 ${who}`); refresh() }).catch(e => say(e.message, false))
  const openForm = a => {
    const ai = a.source === 'ai'
    setForm({ alarm: a, plantId: a.plantId, alarmId: a.id, type: TYPE_BY_CAT[a.category] || '维修', priority: a.level, title: `处置：${a.title}`,
      content: `${a.content}\n来源：${a.plantName} · ${SRC[a.source]?.t}预警 · ${LVL[a.level]?.t}`, fromAi: ai, status: ai ? 'draft' : 'pending', assignee: '' })
  }
  const submit = () => {
    const { alarm, ...w } = form
    api.workorderCreate(w).then(r => {
      setForm(null); say(`已生成工单 ${r.code}${w.status === 'draft' ? '（AI 草稿，待人工确认）' : ''}`); setHl(r.id)
      return alarm.status === 'open' ? api.alarmUpdate(alarm.id, 'ack') : null
    }).then(refresh).catch(e => say(e.message, false))
  }
  const focusWo = w => { setHl(w.id); document.getElementById('wo-' + w.id)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }) }

  return <div className="wb" style={{ position: 'relative' }}>
    {toast && <div className={'wb-toast' + (toast.ok ? '' : ' err')}>{toast.msg}</div>}
    <div className="wb-stats">
      <div onClick={() => setAf({ status: 'open', source: '' })}><Stat k="未处理预警" v={sum ? kv(sum.alarmByStatus, 'open') : null} unit="条" color="#ff4d4f" /></div>
      <div onClick={() => setAf({ status: 'open', source: '' })}><Stat k="其中 紧急/重要" v={sum ? `${kv(sum.openByLevel, 1)} / ${kv(sum.openByLevel, 2)}` : null} color="#ff8a3d" /></div>
      <div onClick={() => setAf({ status: 'ack', source: '' })}><Stat k="已确认跟踪中" v={sum ? kv(sum.alarmByStatus, 'ack') : null} unit="条" color="#ffc53d" /></div>
      <div onClick={() => setAf({ status: '', source: 'ai' })}><Stat k="AI 研判预警（未关闭）" v={sum ? kv(sum.activeBySource, 'ai') : null} unit="条" color="#b37feb" /></div>
      {COLS.slice(0, 4).map(c => <div key={c.k}><Stat k={c.k === 'draft' ? 'AI草稿待确认' : '工单 · ' + c.t} v={sum ? kv(sum.woByStatus, c.k) : null} unit="单" color={c.color} /></div>)}
    </div>

    <Panel className="c-al" title="预警列表" ext={<>
      <span className="seg">{[['open', '未处理'], ['ack', '已确认'], ['closed', '已关闭'], ['', '全部']].map(([k, t]) =>
        <button key={k} className={af.status === k ? 'on' : ''} onClick={() => setAf(o => ({ ...o, status: k }))}>{t}</button>)}</span>
      <span className="seg">{[['', '全部来源'], ['ai', 'AI'], ['rule', '规则'], ['video', '视频']].map(([k, t]) =>
        <button key={k} className={af.source === k ? 'on' : ''} onClick={() => setAf(o => ({ ...o, source: k }))}>{t}</button>)}</span></>}>
      {!alarms ? <div className="loading">加载中…</div> : !alarms.list.length ? <div className="empty">暂无预警</div> :
        <div className="al-list">{alarms.list.map(a => <div key={a.id} className={'al-it' + (sel?.id === a.id ? ' sel' : '')} onClick={() => setSel(a)}>
          <div className={'bar lv' + a.level} />
          <div style={{ minWidth: 0 }}>
            <div className="t">{a.title}</div>
            <div className="s"><Tag c={LVL[a.level]?.c}>{LVL[a.level]?.t}</Tag><Tag c={SRC[a.source]?.c}>{SRC[a.source]?.t}</Tag>
              <span>{a.category}</span><span>·</span><span>{a.plantName}</span>{woOfAlarm[a.id] && <span style={{ color: '#3ff2ff' }}>· 已建单</span>}</div>
          </div>
          <div className="r">{statusTag(a.status)}<span className="muted">{ago(a.createdAt)}</span></div>
        </div>)}</div>}
    </Panel>

    <Panel className="c-det" title="预警研判与处置" ext={sel && <AlarmOps a={sel} wo={woOfAlarm[sel.id]}
      onAck={() => setAlarm(sel, 'ack')} onClose={() => setAlarm(sel, 'closed')} onWo={() => openForm(sel)} onFocusWo={focusWo} />}>
      {!sel ? <div className="empty">请选择左侧预警</div> : <AlarmDetail a={sel} models={models} metrics={metrics} />}
    </Panel>

    <Panel className="c-todo" title="我的待办" ext={sum && <span>共 <b className="num" style={{ color: '#fff' }}>{kv(sum.alarmByStatus, 'open') + kv(sum.woByStatus, 'draft') + kv(sum.woByStatus, 'pending') + kv(sum.woByStatus, 'review')}</b> 项</span>}>
      <div className="todo">
        <div className="grp"><span>● 未处理预警</span><span className="num">{sum ? kv(sum.alarmByStatus, 'open') : ''}</span></div>
        {(openList || []).slice(0, 4).map(a => <div key={'a' + a.id} className="ti" onClick={() => setSel(a)}><Tag c={LVL[a.level]?.c}>{LVL[a.level]?.t}</Tag><span className="x">{a.title}</span><span className="muted">{a.plantName}</span></div>)}
        {[['draft', 'AI 草稿待人工确认'], ['pending', '工单待派发'], ['review', '工单待验收']].map(([k, t]) => <React.Fragment key={k}>
          <div className="grp"><span>● {t}</span><span className="num">{byStatus[k]?.length || 0}</span></div>
          {(byStatus[k] || []).slice(0, k === 'draft' ? 3 : 2).map(w => <div key={w.id} className="ti" onClick={() => focusWo(w)}>
            {w.fromAi && <Tag c="blue">AI</Tag>}<span className="x">{w.title}</span><span className="muted">{w.plantName}</span></div>)}
        </React.Fragment>)}
      </div>
    </Panel>

    <Panel className="c-kb" title="工单看板" ext="按状态机流转：草稿 → 待派发 → 处理中 → 待验收 → 已完成（验收可退回）">
      <div className="kb">{COLS.map(c => <div key={c.k} className="kb-col">
        <div className="hd" style={{ borderColor: c.color }}>{statusTag(c.k)}<span>{c.t}</span><span className="n" style={{ color: c.color }}>{byStatus[c.k]?.length || 0}</span></div>
        <div className="bd">{!wos ? <div className="loading">加载中…</div> : !byStatus[c.k]?.length ? <div className="empty">无</div> :
          byStatus[c.k].map(w => <div key={w.id} id={'wo-' + w.id} className={'wo' + (hl === w.id ? ' hl' : '')} onClick={() => setHl(w.id)}>
            <div className="l1"><span className="cd">{w.code}</span><Tag c={LVL[w.priority]?.c || 'gray'}>P{w.priority}</Tag><Tag c="gray">{w.type}</Tag>
              {w.fromAi && <Tag c="blue">AI</Tag>}<span className="muted" style={{ marginLeft: 'auto' }}>{w.plantName}</span></div>
            <div className="tt" title={w.content}>{w.title}</div>
            <div className="l3">
              <span>处理人</span>
              {c.k === 'done' ? <span style={{ color: '#cfe8ff' }}>{w.assignee || '—'}</span> :
                <select value={w.assignee || ''} onChange={e => e.target.value && assign(w, e.target.value)} onClick={e => e.stopPropagation()}>
                  <option value="">未指派</option>{[...new Set([...(w.assignee ? [w.assignee] : []), ...people])].map(p => <option key={p}>{p}</option>)}</select>}
              <span className="muted">{tfmt(w.createdAt)}</span>
              <span className="mv">{FLOW[w.status]?.map(f => <button key={f.to} className={'btn' + (f.ghost ? ' ghost' : '')} onClick={e => { e.stopPropagation(); flow(w, f.to) }}>{f.t}</button>)}</span>
            </div>
          </div>)}</div>
      </div>)}</div>
    </Panel>

    {form && <div className="wb-mask"><div className="wb-modal">
      <div className="panel-h">由预警生成工单 {form.fromAi && <Tag c="blue">AI 预警</Tag>}</div>
      <div className="bd">
        {form.fromAi ? <div className="warn">⚠ 该工单来自 AI 研判预警，将以「草稿」提交，需人工确认后方可派发（写操作人工确认原则）。</div>
          : <div className="muted">规则/视频预警生成的工单直接进入「待派发」。生成后预警自动置为「已确认」。</div>}
        <div className="row"><span>标题</span><input className="ipt" value={form.title} onChange={e => setForm({ ...form, title: e.target.value })} /></div>
        <div className="row"><span>类型</span><select className="ipt" value={form.type} onChange={e => setForm({ ...form, type: e.target.value })}>
          {['维修', '巡检', '保养', '工艺调整', '安全', '养护', '溯源排查'].map(x => <option key={x}>{x}</option>)}</select></div>
        <div className="row"><span>优先级</span><select className="ipt" value={form.priority} onChange={e => setForm({ ...form, priority: +e.target.value })}>
          <option value={1}>1 紧急</option><option value={2}>2 重要</option><option value={3}>3 一般</option></select></div>
        <div className="row"><span>处理人</span><select className="ipt" value={form.assignee} onChange={e => setForm({ ...form, assignee: e.target.value })}>
          <option value="">暂不指派</option>{people.map(p => <option key={p}>{p}</option>)}</select></div>
        <div className="row"><span>内容</span><textarea className="ipt" rows={5} value={form.content} onChange={e => setForm({ ...form, content: e.target.value })} /></div>
      </div>
      <div className="ops"><button className="btn ghost" onClick={() => setForm(null)}>取消</button><button className="btn" onClick={submit}>确认生成</button></div>
    </div></div>}
  </div>
}

function AlarmOps({ a, wo, onAck, onClose, onWo, onFocusWo }) {
  return <span className="det-ops">
    {wo && <span>已关联工单 <a onClick={() => onFocusWo(wo)} style={{ cursor: 'pointer' }} className="num">{wo.code}</a> {statusTag(wo.status)}</span>}
    {a.status === 'open' && <button className="btn" onClick={onAck}>确认预警</button>}
    {!wo && a.status !== 'closed' && <button className="btn" onClick={onWo}>生成工单</button>}
    {a.status !== 'closed' && <button className="btn ghost" onClick={onClose}>关闭预警</button>}
  </span>
}

function AlarmDetail({ a, models, metrics }) {
  let ev = parseEv(a.evidence), derived = false
  if (!ev.length) {
    derived = true
    ev = [{ type: a.source === 'video' ? 'video' : 'rule', ref: a.source === 'video' ? '视觉识别告警' : `${a.category}类阈值规则`, desc: a.content }]
  }
  return <div className="det">
    <h3><Tag c={LVL[a.level]?.c}>{LVL[a.level]?.t}</Tag>{a.title}</h3>
    <div className="meta"><span>厂站：{a.plantName}</span><span>类别：{a.category}</span><span>来源：{SRC[a.source]?.t}</span>
      <span>时间：{tfmt(a.createdAt)}</span><span>状态：{statusTag(a.status)}</span></div>
    <div className="content">{a.content}</div>
    <h4>证据链 {derived ? <span className="muted">（无结构化证据，按触发来源展示）</span> : <span className="muted">（{ev.length} 项，AI 研判引用）</span>}</h4>
    {!derived && <div className="ev-chain">{ev.map((e, i) => <React.Fragment key={i}>{i > 0 && <span>→</span>}<b>{EV[e.type]?.t || e.type}</b></React.Fragment>)}<span>→</span><b>研判结论</b></div>}
    <div className="ev">{ev.map((e, i) => <EvCard key={i} i={i + 1} e={e} plantId={a.plantId} models={models} metrics={metrics} />)}</div>
  </div>
}

function EvCard({ e, i, plantId, models, metrics }) {
  const meta = EV[e.type] || { t: e.type, i: '◆', color: '#2fb4ff' }
  const [sp, setSp] = useState(null)
  useEffect(() => {
    setSp(null)
    if (e.type === 'metric' && e.ref) api.plantSeries(plantId, [e.ref], 24).then(r => setSp(r[e.ref] || [])).catch(() => setSp([]))
  }, [e.ref, plantId])
  const m = e.type === 'model' ? models[e.ref] : null
  const md = e.type === 'metric' ? metrics[e.ref] : null
  const opt = useMemo(() => sp?.length ? {
    grid: { left: 2, right: 2, top: 4, bottom: 2 }, legend: { show: false }, tooltip: { trigger: 'axis', confine: true },
    xAxis: { type: 'category', show: false, data: sp.map(p => p[0]) }, yAxis: { type: 'value', show: false, scale: true },
    series: [{ type: 'line', showSymbol: false, data: sp.map(p => p[1]), lineStyle: { color: meta.color, width: 1.5 }, areaStyle: { color: meta.color + '22' } }],
  } : null, [sp])
  return <div className="ev-c" data-i={String(i).padStart(2, '0')}>
    <div className="ty" style={{ color: meta.color }}><i>{meta.i}</i>{meta.t}</div>
    <div className="rf">{md ? `${md.name}（${e.ref}）` : m ? `${m.name}` : e.ref}</div>
    <div className="ds">{e.desc}{m && <> · <span className="num">{m.code}</span> {m.algorithm}</>}</div>
    {e.type === 'metric' && <div className="sp">{opt ? <Chart option={opt} /> : <span className="muted" style={{ fontSize: 12 }}>{sp ? '无近24h数据' : '加载中…'}</span>}</div>}
    {sp?.length > 0 && <div className="ds">近24h 末值 <b className="num" style={{ color: '#fff' }}>{fmt(sp[sp.length - 1][1], 2)}</b> {md?.unit}</div>}
  </div>
}
