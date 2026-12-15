// T22-1 我的工作 › 预警处置：预警列表（状态/来源/级别/厂站/关键字筛选、分页）+ 研判详情（证据链、指标近 24h 曲线与限值）
// + 确认 / 关闭（原因选填）/ 生成工单（预填建单默认值，可直接派发）。接口 /api/biz/work/alarms*（ext_biz_work.go）。
// 深链：?status=open|ack|active|closed|all &source=ai|rule|video &level=1|2|3 &plantId= &kw= &id=<预警ID>
import React, { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Chart } from '../../../components/ui'
import { biz, useLoad, useQS, useAct, useBiz, Card, Stat, Tag, Btn, Loading, Empty, Pager, Select, PlantSelect, Search, Modal, Field, Input, Area, Steps,
  askText, fmtT, fmtN, prioName, woStatusColor, light, BizIcon } from '../kit'
import AgentSign from './AgentSign'
import F4Linkage, { f4WoDraft } from './F4Linkage'
import './work.css'

const SRC = { ai: ['AI', 'blue'], rule: ['规则', 'orange'], video: ['视频', 'green'] }
const LVL = { 1: ['紧急', 'red'], 2: ['重要', 'orange'], 3: ['一般', 'gray'] }
const AST = { open: ['未处理', 'red'], ack: ['已确认', 'orange'], closed: ['已关闭', 'gray'] }
const EV = { metric: ['指标数据', 'chart'], model: ['AI 模型', 'bot'], doc: ['规程知识', 'book'], rule: ['规则引擎', 'settings'], video: ['视觉算法', 'video'] }
const STATUS_OPTS = [['open', '未处理'], ['ack', '已确认跟踪中'], ['active', '未关闭（全部）'], ['closed', '已关闭'], ['all', '全部状态']]
const WO_TYPES = ['维修', '巡检', '保养', '工艺调整', '安全', '养护', '溯源排查']

const SrcTag = ({ s }) => <Tag c={SRC[s]?.[1] || 'gray'}>{SRC[s]?.[0] || s}</Tag>
const LvTag = ({ l }) => <Tag c={LVL[l]?.[1] || 'gray'}>{LVL[l]?.[0] || l}</Tag>
const AlarmSt = ({ s }) => <Tag c={AST[s]?.[1] || 'gray'}>{AST[s]?.[0] || s}</Tag>
const kv = (arr, k) => (arr || []).find(x => x.k === String(k))?.n || 0

export default function Alarms() {
  const [qs, setQs] = useQS()
  const status = qs('status') || 'open', source = qs('source'), level = qs('level'), plantId = qs('plantId'), kw = qs('kw'), id = qs('id')
  const page = +qs('page') || 1, size = 15
  const st = useLoad(() => biz.get('/work/alarms-enriched', { status: status === 'all' ? '' : status, source, level, plantId, kw, page, size }),
    [status, source, level, plantId, kw, page])
  const [ver, setVer] = useState(0)
  const d = st.data, list = d?.list || []
  const sel = id || (list[0] ? String(list[0].id) : '')
  const f = patch => setQs({ ...patch, page: '', id: '' })
  const changed = () => { st.reload(); setVer(v => v + 1) }
  return <>
    <div className="biz-stats">
      <Stat k="未处理预警" v={d ? kv(d.alarmByStatus, 'open') : null} unit="条" color="#dc2626" onClick={() => f({ status: 'open', source: '', level: '' })} />
      <Stat k="其中 紧急 / 重要" v={d ? `${kv(d.openByLevel, 1)} / ${kv(d.openByLevel, 2)}` : null} color="#d46b08" onClick={() => f({ status: 'open', source: '', level: '1' })} />
      <Stat k="已确认跟踪中" v={d ? kv(d.alarmByStatus, 'ack') : null} unit="条" onClick={() => f({ status: 'ack', source: '', level: '' })} />
      <Stat k="AI 研判预警（未关闭）" v={d ? kv(d.activeBySource, 'ai') : null} unit="条" color="#722ed1" onClick={() => f({ status: 'active', source: 'ai', level: '' })} />
    </div>
    <div className="bw-split">
      <Card flush title="预警列表" ext={<Btn sm onClick={st.reload}>刷新</Btn>}>
        <div className="bw-bar">
          <Select value={status} onChange={v => f({ status: v })} options={STATUS_OPTS.map(([v, n]) => ({ v, n }))} />
          <Select value={source} onChange={v => f({ source: v })} all="全部来源" options={Object.entries(SRC).map(([v, [n]]) => ({ v, n }))} />
          <Select value={level} onChange={v => f({ level: v })} all="全部级别" options={Object.entries(LVL).map(([v, [n]]) => ({ v, n }))} />
          <PlantSelect value={plantId} onChange={v => f({ plantId: v })} />
          <Search value={kw} onChange={v => f({ kw: v })} placeholder="标题/内容/类别" />
        </div>
        {!d ? <Loading st={st} /> : <>
          {!list.length && <Empty text="暂无预警" />}
          {list.map(a => <div key={a.id} className={'biz-list-item bw-al' + (String(a.id) === sel ? ' bw-on' : '')} onClick={() => setQs({ id: a.id })}>
            <span className={'bw-lv bw-lv' + a.level} />
            <div className="biz-li-main">
              <div className="biz-li-title">{a.title}</div>
              <div className="biz-li-sub">
                <LvTag l={a.level} /> <SrcTag s={a.source} /> {a.category} · {a.plantName}
                {a.woCode && <> · 已建单 {a.woCode}{a.woStatus === 'done' ? '（已结案）' : ''}</>}
                {a.ackBy && a.status === 'ack' && <> · 确认人 {a.ackBy}</>}
                {a.status === 'closed' && a.closer && <> · 关闭人 {a.closer}{a.autoClosed ? '（自动消警）' : ''}</>}
              </div>
            </div>
            <div className="biz-li-side"><AlarmSt s={a.status} /><span>{fmtT(a.createdAt)}</span></div>
          </div>)}
          <Pager page={page} size={size} total={d.total} onChange={p => setQs({ page: p > 1 ? p : '' })} />
        </>}
      </Card>
      {sel ? <AlarmDetail key={sel + '-' + ver} id={sel} onChanged={changed} />
        : <Card title="预警研判与处置"><Empty text="请选择左侧预警" /></Card>}
    </div>
  </>
}

function AlarmDetail({ id, onChanged }) {
  const go = useNavigate()
  const st = useLoad(() => biz.get(`/work/alarm-traces/${id}`), [id])
  const [run, busy] = useAct()
  const { can } = useBiz()
  const [toWo, setToWo] = useState(false)
  const [seed, setSeed] = useState(null)
  const d = st.data
  if (!d) return <Card title="预警研判与处置"><Loading st={st} /></Card>
  const a = d.alarm, tr = d.trace || {}, ev = d.evidence || [], acts = d.actions || [], w = d.workorder
  const ackBy = a.ackBy || tr.ackBy || '', ackAt = a.ackAt || tr.ackAt
  const closer = a.closer || tr.closer || '', closeReason = a.closeReason || tr.closeReason || '', autoClosed = !!(a.autoClosed || tr.autoClosed)
  const closedAt = a.closedAt || tr.closedAt
  const has = x => acts.includes(x)
  const syncDone = () => run(() => biz.post('/work/workorders/' + w.id + '/sync-alarm'), '已同步工单消警').then(r => r && onChanged())
  const ack = () => run(() => biz.post(`/work/alarm-traces/${a.id}/ack`), '预警已确认').then(r => r && onChanged())
  const close = async () => {
    const r = await askText(`关闭预警：${a.title}`, { placeholder: '关闭原因（选填）', okText: '关闭预警', danger: true })
    if (r === null) return
    run(() => biz.post(`/work/alarm-traces/${a.id}/close`, { reason: r }), '预警已关闭').then(x => x && onChanged())
  }
  const stepCur = a.status === 'closed' ? 3 : w ? 2 : a.status === 'ack' ? 1 : 0
  return <Card title="预警研判与处置" ext={<>
    {w?.status === 'done' && a.status !== 'closed' && can('work.alarm') && <Btn sm disabled={busy} onClick={syncDone}>同步工单消警</Btn>}
    {has('ack') && <Btn sm kind="pri" disabled={busy} onClick={ack}>确认预警</Btn>}
    {has('towo') && <Btn sm kind="pri" disabled={busy} onClick={() => { setSeed(null); setToWo(true) }}>生成工单</Btn>}
    {has('close') && <Btn sm disabled={busy} onClick={close}>关闭预警</Btn>}
  </>}>
    <div className="bw-det-h"><LvTag l={a.level} />{a.title}{autoClosed && <Tag c="green">工单结案自动消警</Tag>}</div>
    <Steps
      cur={stepCur}
      finished={a.status === 'closed'}
      items={[
        { n: '预警触发', sub: fmtT(a.createdAt) },
        { n: '人工确认', sub: ackAt ? `${ackBy || '--'} · ${fmtT(ackAt)}` : '待确认' },
        { n: '工单处置', sub: w ? `${w.code}（${w.statusName || w.status}）` : d.hasWorkorder ? '已建单' : '未建单' },
        { n: '消警闭环', sub: closedAt ? `${closer || '--'} · ${fmtT(closedAt)}` : '处置中' },
      ]}
    />
    {autoClosed && <div className="biz-alert" style={{ margin: '10px 0' }}>关联工单 {w?.code || tr.woCode || ''} 已审核结案，系统已同步自动消警并保留关闭留痕。</div>}
    <div className="biz-desc">
      <div><dt>厂站</dt><dd>{a.plantName}</dd></div><div><dt>类别</dt><dd>{a.category}</dd></div>
      <div><dt>来源</dt><dd><SrcTag s={a.source} /></dd></div><div><dt>状态</dt><dd><AlarmSt s={a.status} /></dd></div>
      <div><dt>发生时间</dt><dd>{fmtT(a.createdAt)}</dd></div><div><dt>确认人 / 时间</dt><dd>{ackAt ? `${ackBy || '--'} · ${fmtT(ackAt)}` : '--'}</dd></div>
      <div><dt>关闭人</dt><dd>{closer ? `${closer}${autoClosed ? '（自动消警）' : ''}` : '--'}</dd></div><div><dt>关闭时间</dt><dd>{closedAt ? fmtT(closedAt) : '--'}</dd></div>
      {(closeReason || a.status === 'closed') && <div className="biz-full"><dt>关闭原因</dt><dd style={{ whiteSpace: 'pre-wrap' }}>{closeReason || '--'}</dd></div>}
      <div className="biz-full"><dt>预警内容</dt><dd style={{ whiteSpace: 'pre-wrap' }}>{a.content}</dd></div>
    </div>

    <h4 className="bw-h4">证据链 <span className="biz-muted">{d.derived ? '（无结构化证据，按触发来源展示）' : `（${ev.length} 项，AI 研判引用）`}</span></h4>
    {!d.derived && <div className="bw-chain">{ev.map((e, i) => <React.Fragment key={i}>{i > 0 && <span>→</span>}<b>{EV[e.type]?.[0] || e.type}</b></React.Fragment>)}<span>→</span><b>研判结论</b></div>}
    <div className="bw-ev">{ev.map((e, i) => <EvCard key={i} i={i + 1} e={e} />)}</div>

    <F4Linkage id={a.id} canCreate={has('towo')} onCreate={draft => { setSeed(f4WoDraft(d.woDraft, draft)); setToWo(true) }} />

    <h4 className="bw-h4">关联工单</h4>
    {w ? <div className="biz-list-item" style={{ padding: '8px 0' }}>
      <div className="biz-li-main">
        <div className="biz-li-title" onClick={() => go(`/biz/order/workorders?id=${w.id}`)}>{w.code} {w.title}</div>
        <div className="biz-li-sub">{w.type} · 处理人 {w.assignee || '未指派'} · 时限 {w.dueAt ? fmtT(w.dueAt) : '--'}</div>
      </div>
      <div className="biz-li-side"><Tag c={woStatusColor[w.status] || 'gray'}>{w.statusName || w.status}</Tag>{w.overdue && <Tag c="red">超时</Tag>}
        <Btn sm onClick={() => go(`/biz/order/workorders?id=${w.id}`)}>查看工单</Btn></div>
    </div>
      : <div className="biz-muted">{d.hasWorkorder ? '已生成工单（不在你的数据范围内）' : has('towo') ? '尚未生成工单，可点右上角「生成工单」并直接派发' : '尚未生成工单'}</div>}

    {a.source === 'ai' && <AgentSign alarmId={a.id} woCode={w?.code || a.woCode || ''} canSign={can('work.alarm') && a.status !== 'closed'} onSigned={onChanged} />}

    {toWo && <ToWoDlg key={seed ? 'link' : 'base'} a={a} draft={seed || d.woDraft || {}} onClose={() => { setToWo(false); setSeed(null) }} onDone={() => { setToWo(false); setSeed(null); onChanged() }} />}
  </Card>
}

const sparkOpt = e => light({
  grid: { left: 44, right: 14, top: 12, bottom: 22 }, legend: { show: false },
  xAxis: { type: 'category', boundaryGap: false, data: e.series.map(p => p[0]), axisLabel: { color: '#5b6b80', fontSize: 10 } },
  yAxis: { type: 'value', scale: true, axisLabel: { color: '#5b6b80', fontSize: 10 },
    ...(e.limit ? { max: v => Math.max(v.max, e.limit), min: v => Math.min(v.min, e.limit) } : {}) },
  series: [{ type: 'line', name: e.name || e.ref, showSymbol: false, data: e.series.map(p => p[1]), areaStyle: { opacity: 0.12 },
    markLine: e.limit ? { symbol: 'none', silent: true, lineStyle: { color: '#f5222d', type: 'dashed' },
      label: { formatter: `限值 ${e.limit}`, color: '#f5222d', fontSize: 10 }, data: [{ yAxis: e.limit }] } : undefined }],
})

function EvCard({ e, i }) {
  const [t, ic] = EV[e.type] || [e.type, 'file']
  const title = (e.type === 'metric' || e.type === 'model') && e.name ? `${e.name}（${e.ref}）` : e.ref
  return <div className="bw-ev-c">
    <div className="bw-ev-ty"><span className="bw-ev-i">{String(i).padStart(2, '0')}</span><BizIcon n={ic} s={14} style={{ verticalAlign: '-2px', marginRight: 4 }} />{t}</div>
    <div className="bw-ev-rf">{title}</div>
    {e.detail && <div className="biz-muted" style={{ fontSize: 12 }}>{e.detail}</div>}
    {e.desc && <div className="bw-ev-ds">{e.desc}</div>}
    {e.type === 'metric' && (e.series?.length
      ? <div className="biz-chart" style={{ height: 120 }}><Chart option={sparkOpt(e)} /></div>
      : <div className="biz-muted" style={{ fontSize: 12, marginTop: 6 }}>无近 24h 数据</div>)}
    {e.latest != null && <div className="bw-ev-ds">近 24h 末值 <b>{fmtN(e.latest)}</b> {e.unit}{e.limit ? <> · 限值 {fmtN(e.limit)} {e.unit}</> : null}</div>}
  </div>
}

function ToWoDlg({ a, draft, onClose, onDone }) {
  const ns = useLoad(() => biz.get('/work/assignees', { plantId: a.plantId }), [a.plantId])
  const [f, setF] = useState({ type: draft.type || '维修', title: draft.title || '', content: draft.content || '', priority: String(draft.priority || a.level || 2),
    dueHours: draft.dueHours ? String(draft.dueHours) : '', assignee: '' })
  const set = k => v => setF(o => ({ ...o, [k]: v }))
  const [run, busy] = useAct()
  const names = (ns.data || []).map(x => typeof x === 'string' ? x : x.name)
  const types = WO_TYPES.includes(f.type) ? WO_TYPES : [f.type, ...WO_TYPES]
  const submit = () => run(() => biz.post(`/work/alarm-traces/${a.id}/towo`, { ...f, priority: +f.priority, dueHours: +f.dueHours || 0 }),
    f.assignee ? `已生成工单并派发给 ${f.assignee}` : '已生成工单').then(r => r && onDone(r))
  return <Modal title="由预警生成工单" width={620} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" disabled={busy || !f.title.trim()} onClick={submit}>{f.assignee ? '生成并派发' : '生成工单'}</Btn></>}>
    <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
      生成后工单进入「待接单」，选了处理人即派发给他并发站内消息；未处理的预警自动置为「已确认」。{a.source === 'ai' && ' 该预警来自 AI 研判，请人工核实证据链后再派发。'}
    </div>
    <div className="biz-form">
      <Field label="标题" req full><Input value={f.title} onChange={set('title')} /></Field>
      <Field label="类型"><Select value={f.type} onChange={set('type')} options={types} /></Field>
      <Field label="优先级"><Select value={f.priority} onChange={set('priority')} options={[1, 2, 3].map(v => ({ v: String(v), n: `${v} ${prioName[v]}` }))} /></Field>
      <Field label="处理人" hint="不选则待接单，由接单人承接"><Select value={f.assignee} onChange={set('assignee')} all="暂不指派" options={names} /></Field>
      <Field label="时限（小时）" hint="默认按流程配置"><Input type="number" min="0" value={f.dueHours} onChange={set('dueHours')} /></Field>
      <Field label="内容" full><Area rows={5} value={f.content} onChange={set('content')} /></Field>
    </div>
  </Modal>
}
