// 开放日：场次发布与名额管理、公众预约审核（预约人姓名/手机号由后端打码）、月度参观统计、科普内容管理
import React, { useEffect, useMemo, useState } from 'react'
import { Panel, Chart, DataTable, Pager, Tag, fmt, baseOption } from '../../components/ui'
import { useApi } from '../../api'
import { papi } from './api'
import { Kpi, Seg, Field, FormRow, Modal, useToast, usePrompt, STag, BOOK_ST, SESS_ST, SCI_ST, slicePage, tsFmt, len } from './common'
import './public.css'

const S_SIZE = 16, B_SIZE = 9, C_SIZE = 11
const S_FILTERS = [['', '全部'], ['open', '报名中'], ['closed', '已截止'], ['done', '已结束'], ['cancelled', '已取消']]
const B_FILTERS = [['pending', '待审核'], ['approved', '已通过'], ['rejected', '未通过'], ['', '全部']]
const C_FILTERS = [['', '全部'], ['published', '已发布'], ['draft', '草稿']]
const sessMatch = (s, f) => !f || (f === 'done' ? s.finished && s.status !== 'cancelled' : s.status === f && (f === 'cancelled' || !s.finished))
const p2 = n => String(n).padStart(2, '0')
const localInput = d => `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())}T${p2(d.getHours())}:${p2(d.getMinutes())}`

export default function Openday() {
  const [ver, setVer] = useState(0)
  const meta = useApi(() => papi.meta(), [])
  const stats = useApi(() => papi.opendayStats(), [ver])
  const sessions = useApi(() => papi.sessions(), [ver])
  const [sf, setSf] = useState(''), [spage, setSpage] = useState(1)
  const [bsid, setBsid] = useState(''), [bst, setBst] = useState('pending'), [bpage, setBpage] = useState(1)
  const bookings = useApi(() => papi.bookings({ sessionId: bsid || undefined, status: bst || undefined, page: bpage, size: B_SIZE }), [bsid, bst, bpage, ver])
  const [cver, setCver] = useState(0)
  const science = useApi(() => papi.science(), [cver])
  const [cf, setCf] = useState(''), [ccat, setCcat] = useState(''), [cpage, setCpage] = useState(1)
  const [dlg, setDlg] = useState(null)
  const [toast, say] = useToast()
  const [prompt, ask] = usePrompt()
  const k = stats.data?.kpi
  const sList = (sessions.data || []).filter(s => sessMatch(s, sf))
  const cList = (science.data || []).filter(x => (!cf || x.item.status === cf) && (!ccat || x.item.category === ccat)).map(x => ({ ...x, id: x.item.id }))
  const refresh = msg => { setVer(v => v + 1); if (msg) say(msg) }

  useEffect(() => setSpage(1), [sf])
  useEffect(() => setBpage(1), [bsid, bst])
  useEffect(() => setCpage(1), [cf, ccat])

  const setStatus = (s, st) => {
    const act = { open: '重新开放报名', closed: '截止报名', cancelled: '取消场次' }[st]
    ask({
      title: `${act} · ${s.title}`, input: false, danger: st === 'cancelled', okText: act,
      text: st === 'cancelled' ? `取消后公众端不再展示该场次，已有 ${s.approved + s.pending} 条预约需另行电话告知。` : st === 'closed' ? '截止后公众端不再接受该场次的新预约，已提交的预约仍可审核。' : '重新开放后公众端可继续预约剩余名额。',
      onOk: () => papi.sessionUpdate(s.id, st).then(() => refresh(`已${act}`)),
    })
  }
  const review = (b, approve) => ask({
    title: `${approve ? '通过' : '驳回'}预约 · ${b.code}`, label: '审核意见', max: 100, danger: !approve, okText: approve ? '通过' : '驳回',
    placeholder: approve ? '可空' : '可空，默认“名额已满或预约信息不完整”',
    text: `${b.name}（${b.phone}）预约「${b.sessionTitle}」${b.people} 人${b.unit ? ` · ${b.unit}` : ''}`,
    onOk: v => papi.bookingReview(b.id, approve, v).then(() => refresh(approve ? '已通过预约' : '已驳回预约')),
  })

  const sCols = [
    { k: 'startAt', t: '开始时间', w: 86, r: s => <span className="num">{tsFmt(s.startAt)}</span> },
    { k: 'title', t: '场次', r: s => <span className="pub-ell" style={{ maxWidth: 150 }} title={`${s.title}\n${s.address}`}>{s.title}</span> },
    { k: 'plantName', t: '厂站', w: 92, r: s => <span className="pub-ell" style={{ maxWidth: 88 }} title={s.plantName}>{s.plantName}</span> },
    { k: 'cap', t: '名额（通过/待审/总）', w: 170, r: s => <span title={`已通过 ${s.approvedPeople} 人，待审核 ${s.pendingPeople} 人，剩余 ${s.remain} 人`}>
      <span className="pub-cap"><i className="a" style={{ width: Math.min(100, s.approvedPeople / s.capacity * 100) + '%' }} /><i className="p" style={{ width: Math.min(100, s.pendingPeople / s.capacity * 100) + '%' }} /></span>
      <span className="num">{s.approvedPeople}/{s.pendingPeople}/{s.capacity}</span></span> },
    { k: 'status', t: '状态', w: 86, r: s => s.finished && s.status !== 'cancelled' ? <Tag c="gray">已结束</Tag> : <STag map={SESS_ST} s={s.status} /> },
    { k: 'op', t: '操作', w: 92, r: s => s.finished || s.status === 'cancelled' ? <span className="muted">--</span> : <span className="pub-ops" onClick={e => e.stopPropagation()}>
      {s.status === 'open' ? <button className="btn sm ghost" onClick={() => setStatus(s, 'closed')}>截止</button> : <button className="btn sm ghost" onClick={() => setStatus(s, 'open')}>开放</button>}
      <button className="btn sm danger" onClick={() => setStatus(s, 'cancelled')}>取消</button></span> },
  ]
  const bCols = [
    { k: 'code', t: '预约号', w: 124, r: b => <span className="num">{b.code}</span> },
    { k: 'name', t: '预约人', w: 64 },
    { k: 'phone', t: '手机号', w: 100, r: b => <span className="num">{b.phone}</span> },
    { k: 'people', t: '人数', w: 40, r: b => <span className="num" title={b.unit || '个人'}>{b.people}</span> },
    { k: 'sessionTitle', t: '场次', r: b => <span className="pub-ell" style={{ maxWidth: 120 }} title={`${b.sessionTitle} ${tsFmt(b.sessionStart, 'full')}${b.unit ? '\n' + b.unit : ''}`}>{b.sessionTitle}</span> },
    { k: 'status', t: '状态', w: 76, r: b => <span title={b.reviewNote}><STag map={BOOK_ST} s={b.status} /></span> },
    { k: 'op', t: '审核', w: 92, r: b => b.status === 'pending' ? <span className="pub-ops">
      <button className="btn sm" onClick={() => review(b, true)}>通过</button><button className="btn sm danger" onClick={() => review(b, false)}>驳回</button></span>
      : <span className="muted pub-ell" style={{ maxWidth: 88, fontSize: 12 }} title={b.reviewNote}>{b.reviewer || '--'}</span> },
  ]

  const monO = useMemo(() => stats.data && ({
    legend: { ...baseOption.legend, data: ['参观人数', '场次'] }, grid: { left: 40, right: 36, top: 30, bottom: 24 },
    xAxis: { type: 'category', data: stats.data.monthly.map(x => x.m.slice(2).replace('-', '/')) },
    yAxis: [{ type: 'value', minInterval: 1, name: '人', nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', minInterval: 1, splitLine: { show: false } }],
    series: [{ name: '参观人数', type: 'bar', barMaxWidth: 22, data: stats.data.monthly.map(x => x.people), itemStyle: { color: '#2fb4ff' },
      label: { show: true, position: 'top', color: '#9cc9f0', fontSize: 11 } },
      { name: '场次', type: 'line', yAxisIndex: 1, smooth: true, data: stats.data.monthly.map(x => x.sessions), itemStyle: { color: '#ffc53d' } }],
  }), [stats.data])

  const selSess = bsid && (sessions.data || []).find(s => s.id === Number(bsid))

  return <div className="pub-grid" style={{ gridTemplateColumns: '700px 1fr 480px' }}>
    {toast}{prompt}
    {dlg === 'session' && <SessionDlg plants={meta.data?.plants} onClose={() => setDlg(null)} onDone={s => { setDlg(null); setSf(''); refresh(`已发布场次「${s.title}」`) }} />}
    {dlg?.sci !== undefined && <ScienceDlg x={dlg.sci} cats={meta.data?.scienceCats || []} onClose={() => setDlg(null)}
      onDone={x => { setDlg(null); setCver(v => v + 1); refresh(x.item.status === 'published' ? '科普内容已发布' : '草稿已保存') }} />}

    <div className="pub-col">
      <div className="pub-kpis" style={{ gridTemplateColumns: 'repeat(5,1fr)' }}>
        <Kpi k="待开展场次" v={k?.upcoming} unit="场" c="#3ff2ff" sub="报名中" />
        <Kpi k="待审核预约" v={k?.pending} unit="条" c="#ffc53d" sub="需人工审核" />
        <Kpi k="近半年参观" v={fmt(k?.visitors, 0)} unit="人次" c="#2ee6a6" sub="已结束场次通过人数" />
        <Kpi k="已开展场次" v={k?.sessionsDone} unit="场" sub="近 6 个月" />
        <Kpi k="已发布科普" v={k?.science} unit="篇" sub="本级及上级发布" />
      </div>
      <Panel title="开放日场次" style={{ flex: 1 }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}
        ext={<button className="btn sm" onClick={() => setDlg('session')}>新建场次</button>}>
        <div className="pub-tools"><Seg value={sf} options={S_FILTERS} onChange={setSf} /><span className="sp" /><span className="pub-tip">点击场次查看其预约</span></div>
        <div className="pub-tb">{sessions.error ? <div className="empty">{sessions.error}</div>
          : <DataTable columns={sCols} rows={sessions.data && slicePage(sList, spage, S_SIZE)} selected={Number(bsid)} onRow={s => setBsid(String(s.id) === bsid ? '' : String(s.id))} />}</div>
        {sessions.data && <Pager page={spage} size={S_SIZE} total={sList.length} onChange={setSpage} />}
      </Panel>
    </div>

    <div className="pub-col">
      <Panel title="预约审核" style={{ height: 520, flex: 'none' }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}
        ext={<select className="pub-sel" style={{ maxWidth: 260 }} value={bsid} onChange={e => setBsid(e.target.value)}>
          <option value="">全部场次</option>{(sessions.data || []).map(s => <option key={s.id} value={s.id}>{tsFmt(s.startAt, 'date')} {s.title}</option>)}</select>}>
        <div className="pub-tools"><Seg value={bst} options={B_FILTERS} onChange={setBst} /><span className="sp" />
          {selSess && <span className="pub-tip pub-ell" style={{ maxWidth: 300 }}>剩余名额 <b className="num" style={{ color: '#2ee6a6' }}>{selSess.remain}</b> · {selSess.address}</span>}</div>
        <div className="pub-tb">{bookings.error ? <div className="empty">{bookings.error}</div> : <DataTable columns={bCols} rows={bookings.data?.list} />}</div>
        {bookings.data && <Pager page={bpage} size={B_SIZE} total={bookings.data.total} onChange={setBpage} />}
      </Panel>
      <Panel title="近 6 个月开放日参观" style={{ flex: 1 }} bodyStyle={{ overflow: 'hidden' }}>
        {stats.error ? <div className="empty">{stats.error}</div> : monO ? <Chart option={monO} /> : <div className="loading">加载中…</div>}
      </Panel>
    </div>

    <div className="pub-col">
      <Panel title="科普内容" style={{ flex: 1 }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}
        ext={<button className="btn sm" onClick={() => setDlg({ sci: null })}>新建</button>}>
        <div className="pub-tools"><Seg value={cf} options={C_FILTERS} onChange={setCf} />
          <select className="pub-sel" value={ccat} onChange={e => setCcat(e.target.value)}><option value="">全部栏目</option>
            {(meta.data?.scienceCats || []).map(c => <option key={c} value={c}>{c}</option>)}</select></div>
        <div className="pub-tb">{science.error ? <div className="empty">{science.error}</div> : !science.data ? <div className="loading">加载中…</div>
          : !cList.length ? <div className="empty">暂无内容</div> : <div className="pub-list">{slicePage(cList, cpage, C_SIZE).map(({ item: s, editable }) =>
            <div key={s.id} className="pub-li">
              <Tag c="blue">{s.category}</Tag>
              <div className="m"><b title={s.title}>{s.title}</b>
                <span title={s.summary}>{s.author || '--'} · {s.publishedAt ? tsFmt(s.publishedAt, 'date') : '未发布'} · 阅读 {fmt(s.views, 0)}{s.summary ? ` · ${s.summary}` : ''}</span></div>
              <STag map={SCI_ST} s={s.status} />
              <button className="btn sm ghost" title={editable ? '' : '上级发布的内容只读'} onClick={() => setDlg({ sci: { item: s, editable } })}>{editable ? '编辑' : '查看'}</button>
            </div>)}</div>}</div>
        {science.data && <Pager page={cpage} size={C_SIZE} total={cList.length} onChange={setCpage} />}
      </Panel>
    </div>
  </div>
}

function SessionDlg({ plants, onClose, onDone }) {
  const tmr = new Date(); tmr.setDate(tmr.getDate() + 1); tmr.setHours(9, 30, 0, 0)
  const [v, setV] = useState({ plantId: '', title: '', startAt: localInput(tmr), hours: 2, capacity: 30, address: '', note: '' })
  const [err, setErr] = useState(''), [busy, setBusy] = useState(false)
  const set = (key, x) => setV(o => ({ ...o, [key]: x }))
  const ok = () => {
    const t = new Date(v.startAt), now = new Date(), max = new Date(); max.setMonth(max.getMonth() + 6)
    const h = Number(v.hours), cap = Number(v.capacity), title = v.title.trim(), addr = v.address.trim(), note = v.note.trim()
    const msg = !v.plantId ? '请选择厂站' : len(title) < 4 || len(title) > 40 ? '场次名称需 4–40 字' : isNaN(t) || t <= now || t > max ? '开始时间需为未来 6 个月内'
      : !(h >= 0.5 && h <= 8) ? '时长需 0.5–8 小时' : !(Number.isInteger(cap) && cap >= 5 && cap <= 200) ? '名额需为 5–200 的整数'
      : len(addr) > 60 ? '集合地点不超过 60 字' : len(note) > 300 ? '参观须知不超过 300 字' : ''
    if (msg) return setErr(msg)
    setBusy(true); setErr('')
    papi.sessionCreate({ plantId: Number(v.plantId), title, startAt: v.startAt, hours: h, capacity: cap, address: addr, note }).then(onDone).catch(e => { setErr(e.message); setBusy(false) })
  }
  return <Modal title="新建开放日场次" onClose={busy ? undefined : onClose} width={680} footer={<>
    {err && <span className="pub-err">{err}</span>}
    <button className="btn ghost" disabled={busy} onClick={onClose}>取消</button>
    <button className="btn" disabled={busy} onClick={ok}>{busy ? '提交中…' : '发布场次'}</button></>}>
    <div className="pub-form">
      <FormRow label="厂站" req><select className="ipt" value={v.plantId} onChange={e => set('plantId', e.target.value)}>
        <option value="">请选择</option>{(plants || []).map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></FormRow>
      <FormRow label="场次名称" req hint={`${len(v.title.trim())} / 40 字`}><input className="ipt" maxLength={44} value={v.title} placeholder="如：走进污水厂 · 周末亲子场" onChange={e => set('title', e.target.value)} /></FormRow>
      <FormRow label="开始时间" req><input className="ipt" type="datetime-local" value={v.startAt} min={localInput(new Date())} onChange={e => set('startAt', e.target.value)} /></FormRow>
      <FormRow label="时长（小时）" req><input className="ipt" type="number" min={0.5} max={8} step={0.5} value={v.hours} onChange={e => set('hours', e.target.value)} /></FormRow>
      <FormRow label="名额（人）" req><input className="ipt" type="number" min={5} max={200} step={1} value={v.capacity} onChange={e => set('capacity', e.target.value)} /></FormRow>
      <FormRow label="集合地点" hint="可空，默认厂站所在区与厂名"><input className="ipt" maxLength={64} value={v.address} onChange={e => set('address', e.target.value)} /></FormRow>
      <FormRow label="参观须知" full hint={`${len(v.note.trim())} / 300 字`}><textarea className="ipt" maxLength={320} value={v.note} placeholder="携带证件、着装要求、儿童年龄限制等" onChange={e => set('note', e.target.value)} /></FormRow>
    </div>
  </Modal>
}

function ScienceDlg({ x, cats, onClose, onDone }) {
  const s = x?.item, ro = x && !x.editable
  const [v, setV] = useState({ title: s?.title || '', category: s?.category || cats[0] || '', summary: s?.summary || '', content: s?.content || '', status: s?.status || 'draft' })
  const [err, setErr] = useState(''), [busy, setBusy] = useState(false)
  const set = (key, val) => setV(o => ({ ...o, [key]: val }))
  const save = status => {
    const body = { title: v.title.trim(), category: v.category, summary: v.summary.trim(), content: v.content.trim(), status }
    const msg = len(body.title) < 4 || len(body.title) > 60 ? '标题需 4–60 字' : !cats.includes(body.category) ? '请选择栏目'
      : len(body.summary) > 120 ? '摘要不超过 120 字' : len(body.content) < 10 || len(body.content) > 5000 ? '正文需 10–5000 字' : ''
    if (msg) return setErr(msg)
    setBusy(true); setErr('')
    papi.scienceSave(s?.id, body).then(onDone).catch(e => { setErr(e.message); setBusy(false) })
  }
  if (ro) return <Modal title={`科普内容 · ${s.title}`} onClose={onClose} width={760}>
    <div className="pub-fields" style={{ marginBottom: 8 }}>
      <Field label="栏目">{s.category}</Field><Field label="作者">{s.author || '--'}</Field>
      <Field label="发布时间"><span className="num">{tsFmt(s.publishedAt, 'full')}</span></Field><Field label="阅读">{fmt(s.views, 0)}</Field>
    </div>
    {s.summary && <div className="pub-tip" style={{ marginBottom: 8 }}>{s.summary}</div>}
    <div className="pub-text" style={{ whiteSpace: 'pre-wrap', maxHeight: 520, overflow: 'auto' }}>{s.content}</div>
    <div className="pub-tip" style={{ marginTop: 8 }}>该内容由上级单位发布，本级只读。</div>
  </Modal>
  return <Modal title={s ? `编辑科普内容 · ${s.title}` : '新建科普内容'} onClose={busy ? undefined : onClose} width={820} footer={<>
    {err && <span className="pub-err">{err}</span>}
    <button className="btn ghost" disabled={busy} onClick={onClose}>取消</button>
    <button className="btn ghost" disabled={busy} onClick={() => save('draft')}>{s?.status === 'published' ? '撤为草稿' : '存草稿'}</button>
    <button className="btn" disabled={busy} onClick={() => save('published')}>{busy ? '保存中…' : s?.status === 'published' ? '更新发布' : '发布'}</button></>}>
    <div className="pub-form">
      <FormRow label="标题" req hint={`${len(v.title.trim())} / 60 字`}><input className="ipt" maxLength={64} value={v.title} onChange={e => set('title', e.target.value)} /></FormRow>
      <FormRow label="栏目" req><select className="ipt" value={v.category} onChange={e => set('category', e.target.value)}>{cats.map(c => <option key={c} value={c}>{c}</option>)}</select></FormRow>
      <FormRow label="摘要" full hint={`${len(v.summary.trim())} / 120 字`}><input className="ipt" maxLength={130} value={v.summary} placeholder="可空，显示在公众门户列表" onChange={e => set('summary', e.target.value)} /></FormRow>
      <FormRow label="正文" req full hint={`${len(v.content.trim())} / 5000 字`}><textarea className="ipt" style={{ height: 380 }} maxLength={5200} value={v.content} onChange={e => set('content', e.target.value)} /></FormRow>
    </div>
  </Modal>
}
