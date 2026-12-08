// 公众诉求：12345 / 服务热线 / 网上投诉受理，分类热力，转工单（真实写入工单中心，按 woFlow 流转），处置反馈与回访时效
// 诉求人姓名与手机号由后端打码后返回（如 138****1234），前端直接展示
import React, { useEffect, useMemo, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, DataTable, Pager, Tag, fmt, statusTag, baseOption } from '../../components/ui'
import { useApi } from '../../api'
import { papi } from './api'
import { Kpi, Seg, Field, FormRow, Modal, useToast, usePrompt, Bars, STag, APPEAL_ST, PRIORITY, PHONE_RE, NAME_RE, len, tsFmt, CAT_C, usePubMap, PubMap, Stars, hoursFmt } from './common'
import './public.css'

const SIZE = 9
const FILTERS = [['', '全部'], ['accepted', '待转办'], ['dispatched', '处置中'], ['handled', '待回访'], ['visited', '已办结'], ['overdue', '超时']]
const SRC_C = { '12345热线': '#2fb4ff', '服务热线': '#3ff2ff', '网上投诉': '#ffc53d' }

export default function Appeal() {
  const [days, setDays] = useState(30)
  const [ver, setVer] = useState(0)
  const meta = useApi(() => papi.meta(), [])
  const stats = useApi(() => papi.appealStats(days), [days, ver])
  const [f, setF] = useState({ status: '', category: '', q: '' })
  const [qIn, setQIn] = useState('')
  const [page, setPage] = useState(1)
  const list = useApi(() => papi.appeals({ ...f, page, size: SIZE }), [f.status, f.category, f.q, page, ver])
  const [sel, setSel] = useState(null)
  const [dlg, setDlg] = useState(null)
  const [toast, say] = useToast()
  const [prompt, ask] = usePrompt()
  const s = stats.data, k = s?.kpi
  const cats = meta.data?.categories || []
  const catIdx = name => Math.max(0, cats.findIndex(c => c.name === name))
  const set = (key, v) => { setF(x => x[key] === v ? x : { ...x, [key]: v }); setPage(1) }
  const done = (a, msg) => { setSel(a); setDlg(null); setVer(v => v + 1); say(msg) }

  useEffect(() => { const t = setTimeout(() => set('q', qIn.trim()), 400); return () => clearTimeout(t) }, [qIn]) // eslint-disable-line
  useEffect(() => { if (!sel && list.data?.list?.length) setSel(list.data.list[0]) }, [list.data]) // eslint-disable-line

  // 热力：同色半透明大圆叠加形成热区 + 中心小点
  const [mref, map] = usePubMap({ zoom: 10 })
  const [hide, setHide] = useState({})
  useEffect(() => {
    if (!map || !s) return
    const r = L.canvas({ padding: 0.2 }), g = L.layerGroup().addTo(map)
    s.heat.forEach(([lat, lng, ci]) => {
      if (hide[ci]) return
      const c = CAT_C[ci] || CAT_C[7]
      L.circleMarker([lat, lng], { renderer: r, radius: 11, stroke: false, fillColor: c, fillOpacity: 0.14, interactive: false }).addTo(g)
      L.circleMarker([lat, lng], { renderer: r, radius: 2.5, stroke: false, fillColor: c, fillOpacity: 0.95, interactive: false }).addTo(g)
    })
    return () => g.remove()
  }, [map, s, hide])
  useEffect(() => {
    if (!map || !s) return
    if (s.heat.length) map.fitBounds(s.heat.map(p => [p[0], p[1]]), { padding: [30, 30], maxZoom: 13 })
    else if (s.center?.[0]) map.setView(s.center, 11)
  }, [map, s?.days]) // eslint-disable-line
  useEffect(() => {
    if (!map || !sel?.lat) return
    const m = L.circleMarker([sel.lat, sel.lng], { radius: 12, color: '#fff', weight: 2, fill: false })
      .bindTooltip(`${sel.code} · ${sel.category}`, { className: 'pub-tt', direction: 'top', permanent: true }).addTo(map)
    map.panTo([sel.lat, sel.lng])
    return () => m.remove()
  }, [map, sel?.id, sel?.lat]) // eslint-disable-line

  const catRows = s && s.byCategory.map((x, i) => ({ name: x.name, n: x.n, color: CAT_C[i],
    label: `${x.n} 件 · 按时 ${x.handled ? x.onTimeRate + '%' : '--'}`, title: `已处置 ${x.handled} 件，平均办结 ${hoursFmt(x.avgHours)}，时限 ${x.limitHours} 小时` }))
  const plantRows = s && s.byPlant.map(x => ({ name: x.name || '--', n: x.n, title: x.name }))
  const srcO = useMemo(() => s && ({
    tooltip: { ...baseOption.tooltip, trigger: 'item', formatter: '{b}：{c} 件（{d}%）' },
    legend: { ...baseOption.legend, orient: 'vertical', left: 0, bottom: 0, top: 'auto', right: 'auto', formatter: n => `${n}  ${s.bySource.find(x => x.name === n)?.n ?? 0}` },
    series: [{ type: 'pie', radius: ['46%', '70%'], center: ['50%', '40%'], label: { show: false },
      itemStyle: { borderColor: '#021028', borderWidth: 2 },
      data: s.bySource.map(x => ({ name: x.name, value: x.n, itemStyle: { color: SRC_C[x.name] } })) }],
  }), [s])
  const trendO = useMemo(() => s && ({
    legend: { ...baseOption.legend, data: ['受理', '办结'] }, grid: { left: 36, right: 14, top: 28, bottom: 24 },
    xAxis: { type: 'category', data: s.trend.map(x => x.d) },
    yAxis: { type: 'value', minInterval: 1 },
    series: [{ name: '受理', type: 'bar', barMaxWidth: 12, data: s.trend.map(x => x.n), itemStyle: { color: '#2fb4ff' } },
      { name: '办结', type: 'line', smooth: true, symbol: 'none', data: s.trend.map(x => x.done), itemStyle: { color: '#2ee6a6' }, areaStyle: { color: 'rgba(46,230,166,.12)' } }],
  }), [s])

  const cols = [
    { k: 'code', t: '受理编号', w: 120, r: x => <span className="num">{x.code}</span> },
    { k: 'category', t: '分类', w: 68, r: x => <span style={{ color: CAT_C[catIdx(x.category)] }}>{x.category}</span> },
    { k: 'location', t: '问题位置', r: x => <span className="pub-ell" style={{ maxWidth: 168 }} title={x.location}>{x.urgent && <Tag c="red">急</Tag>} {x.location}</span> },
    { k: 'plantName', t: '处置厂站', w: 88, r: x => <span className="pub-ell" style={{ maxWidth: 84 }} title={x.plantName}>{x.plantName || <span className="muted">待分派</span>}</span> },
    { k: 'status', t: '状态', w: 100, r: x => <><STag map={APPEAL_ST} s={x.status} />{x.overdue && x.status !== 'visited' && x.status !== 'handled' && <> <Tag c="red">超时</Tag></>}</> },
    { k: 'acceptedAt', t: '受理时间', w: 82, r: x => <span className="num">{tsFmt(x.acceptedAt)}</span> },
  ]

  const hours = sel && cats.find(c => c.name === sel.category)?.hours
  const steps = sel && [['受理', sel.acceptedAt], ['转工单', sel.dispatchedAt], ['处置', sel.handledAt], ['回访', sel.visitedAt]]
  const acts = sel && <>
    {sel.status === 'accepted' && <button className="btn sm" onClick={() => setDlg('dispatch')}>转工单</button>}
    {sel.status === 'dispatched' && <button className="btn sm" onClick={() => ask({
      title: `处置反馈 · ${sel.code}`, label: '处置结果', min: 2, max: 300, placeholder: '到场时间、处置措施、现场复核情况',
      text: sel.woCode ? `关联工单 ${sel.woCode}：处理中的工单将推进到“待验收”。` : null,
      onOk: v => papi.appealHandle(sel.id, v).then(a => done(a, '已登记处置结果，等待回访')),
    })}>处置反馈</button>}
    {sel.status === 'handled' && <button className="btn sm" onClick={() => setDlg('visit')}>回访</button>}
  </>

  return <div className="pub-grid" style={{ gridTemplateColumns: '440px 1fr 680px' }}>
    {toast}{prompt}
    {dlg === 'create' && <CreateDlg meta={meta.data} onClose={() => setDlg(null)} onDone={a => done(a, `已受理，编号 ${a.code}`)} />}
    {dlg === 'dispatch' && sel && <DispatchDlg a={sel} meta={meta.data} onClose={() => setDlg(null)} onDone={a => done(a, `已转工单 ${a.woCode}，进入工单中心待派发`)} />}
    {dlg === 'visit' && sel && <VisitDlg a={sel} onClose={() => setDlg(null)} onDone={a => done(a, '回访已登记，诉求办结')} />}

    <div className="pub-col">
      <div className="pub-kpis" style={{ gridTemplateColumns: 'repeat(4,1fr)' }}>
        <Kpi k={`近${days}天受理`} v={fmt(k?.total, 0)} unit="件" sub={`今日 ${k?.today ?? '--'} 件`} />
        <Kpi k="在办积压" v={k ? k.accepted + k.dispatched + k.handled : null} unit="件" c="#ffc53d" sub={k ? `待转办 ${k.accepted} · 处置 ${k.dispatched}` : ''} />
        <Kpi k="超时未处置" v={k?.overdue} unit="件" c="#ff4d4f" sub={k ? `待回访 ${k.handled} 件` : ''} />
        <Kpi k="处置率" v={k?.doneRate} unit="%" c="#2ee6a6" sub="已处置 / 受理" />
      </div>
      <div className="pub-kpis" style={{ gridTemplateColumns: 'repeat(4,1fr)' }}>
        <Kpi k="按时处置率" v={k?.onTimeRate} unit="%" c="#3ff2ff" sub="时限内处置" />
        <Kpi k="平均转办" v={k?.avgDispatchHours} unit="小时" sub="受理 → 转工单" />
        <Kpi k="平均处置" v={k?.avgHandleHours} unit="小时" sub="受理 → 处置" />
        <Kpi k="回访满意率" v={k?.satisfiedRate} unit="%" c="#2ee6a6" sub={`平均 ${k?.avgScore || '--'} 分`} />
      </div>
      <Panel title="分类统计与处置时效" style={{ height: 290, flex: 'none' }} bodyStyle={{ overflow: 'hidden' }}>
        {stats.error ? <div className="empty">{stats.error}</div> : <Bars rows={catRows} />}
      </Panel>
      <Panel title="受理来源 · 厂站分布" style={{ flex: 1 }} bodyStyle={{ overflow: 'hidden' }}>
        <div className="pub-split pub-sm">
          <div>{srcO ? <Chart option={srcO} /> : <div className="loading">加载中…</div>}</div>
          <div><div className="pub-sub" style={{ marginTop: 0 }}>诉求量前 8 厂站</div><Bars rows={plantRows} /></div>
        </div>
      </Panel>
    </div>

    <div className="pub-col">
      <Panel title="诉求分布热力" ext={<Seg value={days} options={[[7, '近7天'], [30, '近30天'], [90, '近90天']]} onChange={setDays} />} style={{ flex: 1 }} bodyStyle={{ padding: 0, overflow: 'hidden' }}>
        <PubMap mref={mref}>
          {s && <div className="pub-lg">{s.byCategory.map((x, i) => <button key={x.name} className={hide[i] ? 'off' : ''} onClick={() => setHide(h => ({ ...h, [i]: !h[i] }))}>
            <i style={{ background: CAT_C[i], color: CAT_C[i] }} />{x.name}<b>{x.n}</b></button>)}</div>}
          <div className="pub-map-tip">{s ? `点位 ${s.heat.length} 个 · 点击图例按分类筛选` : '加载中…'}</div>
        </PubMap>
      </Panel>
      <Panel title={`受理与处置趋势（近${days}天）`} style={{ height: 260, flex: 'none' }} bodyStyle={{ overflow: 'hidden' }}>
        {trendO ? <Chart option={trendO} /> : <div className="loading">加载中…</div>}
      </Panel>
    </div>

    <div className="pub-col">
      <Panel title="诉求工单" ext={<button className="btn sm" onClick={() => setDlg('create')}>受理登记</button>} style={{ height: 460, flex: 'none' }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
        <div className="pub-tools">
          <Seg value={f.status} options={FILTERS} onChange={v => set('status', v)} />
          <select className="pub-sel" value={f.category} onChange={e => set('category', e.target.value)}>
            <option value="">全部分类</option>{cats.map(c => <option key={c.name} value={c.name}>{c.name}</option>)}</select>
          <input className="ipt" style={{ flex: 1, minWidth: 0 }} maxLength={40} placeholder="编号 / 位置 / 内容" value={qIn} onChange={e => setQIn(e.target.value)} />
        </div>
        <div className="pub-tb">{list.error ? <div className="empty">{list.error}</div> : <DataTable columns={cols} rows={list.data?.list} onRow={setSel} selected={sel?.id} />}</div>
        {list.data && <Pager page={page} size={SIZE} total={list.data.total} onChange={setPage} />}
      </Panel>
      <Panel title={sel ? `诉求详情 · ${sel.code}` : '诉求详情'} ext={acts} style={{ flex: 1 }} bodyStyle={{ overflow: 'hidden' }}>
        {!sel ? <div className="empty">点击列表查看诉求详情</div> : <>
          <div className="pub-head"><STag map={APPEAL_ST} s={sel.status} />{sel.urgent && <Tag c="red">紧急</Tag>}
            {sel.overdue && <Tag c="red">{sel.handledAt ? '超时处置' : '已超时'}</Tag>}
            <span className="muted" style={{ marginLeft: 'auto', fontSize: 12 }}>受理人：{sel.operator || '--'}</span></div>
          <div className="pub-fields">
            <Field label="受理来源">{sel.sourceName}</Field>
            <Field label="诉求分类">{sel.category}{hours ? `（时限 ${hours} 小时）` : ''}</Field>
            <Field label="诉求人">{sel.name} · <span className="num">{sel.phone}</span></Field>
            <Field label="处置厂站" title={sel.plantName}>{sel.plantName || '待分派'}{sel.area ? ` · ${sel.area}` : ''}</Field>
            <Field label="受理时间"><span className="num">{tsFmt(sel.acceptedAt, 'full')}</span></Field>
            <Field label="办理时限"><span className="num">{tsFmt(sel.deadlineAt, 'full')}</span></Field>
            <Field label="问题位置" title={sel.location}>{sel.location}</Field>
            <Field label="关联工单">{sel.woCode ? <><span className="num">{sel.woCode}</span> {statusTag(sel.woStatus)} {sel.woAssignee}</> : '--'}</Field>
          </div>
          <div className="pub-sub">诉求内容</div>
          <div className="pub-text pub-clamp l2" title={sel.content}>{sel.content}</div>
          <div className="pub-steps">{steps.map(([n, t]) => <div key={n} className={'pub-step' + (tsFmt(t) !== '--' ? ' on' : '')}><i />{n}<b>{tsFmt(t)}</b></div>)}</div>
          {sel.feedback && <><div className="pub-sub">处置结果{sel.status === 'visited' && <span style={{ marginLeft: 14 }}>回访 <Stars v={sel.satisfaction} ro /> {sel.visitNote}</span>}</div>
            <div className="pub-text pub-clamp l2" title={sel.feedback}>{sel.feedback}</div></>}
        </>}
      </Panel>
    </div>
  </div>
}

// 受理登记：12345 转办 / 服务热线来电
function CreateDlg({ meta, onClose, onDone }) {
  const [v, setV] = useState({ source: '12345', category: '', plantId: '', urgent: false, location: '', name: '', phone: '', content: '' })
  const [err, setErr] = useState(''), [busy, setBusy] = useState(false)
  const set = (key, x) => setV(o => ({ ...o, [key]: x }))
  const ok = () => {
    const loc = v.location.trim(), ct = v.content.trim(), nm = v.name.trim(), ph = v.phone.trim()
    const msg = !v.category ? '请选择诉求分类' : len(loc) < 2 || len(loc) > 100 ? '问题位置需 2–100 字' : len(ct) < 5 || len(ct) > 500 ? '诉求内容需 5–500 字'
      : nm && !NAME_RE.test(nm) ? '姓名需为 1–20 个汉字或字母' : !PHONE_RE.test(ph) ? '手机号格式不正确' : ''
    if (msg) return setErr(msg)
    setBusy(true); setErr('')
    papi.appealCreate({ ...v, location: loc, content: ct, name: nm, phone: ph, plantId: Number(v.plantId) || 0 }).then(onDone).catch(e => { setErr(e.message); setBusy(false) })
  }
  return <Modal title="受理登记" onClose={busy ? undefined : onClose} width={680} footer={<>
    {err && <span className="pub-err">{err}</span>}
    <button className="btn ghost" disabled={busy} onClick={onClose}>取消</button>
    <button className="btn" disabled={busy} onClick={ok}>{busy ? '提交中…' : '受理'}</button></>}>
    <div className="pub-form">
      <FormRow label="受理来源" req><select className="ipt" value={v.source} onChange={e => set('source', e.target.value)}>
        <option value="12345">12345 热线转办</option><option value="hotline">服务热线来电</option></select></FormRow>
      <FormRow label="诉求分类" req><select className="ipt" value={v.category} onChange={e => set('category', e.target.value)}>
        <option value="">请选择</option>{(meta?.categories || []).map(c => <option key={c.name} value={c.name}>{c.name}（{c.hours} 小时）</option>)}</select></FormRow>
      <FormRow label="处置厂站" hint="可暂不分派，转工单时再选"><select className="ipt" value={v.plantId} onChange={e => set('plantId', e.target.value)}>
        <option value="">暂不分派</option>{(meta?.plants || []).map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></FormRow>
      <FormRow label="紧急程度"><label className="pub-chk" style={{ height: 31 }}><input type="checkbox" checked={v.urgent} onChange={e => set('urgent', e.target.checked)} />紧急（涉及人身安全或严重冒溢）</label></FormRow>
      <FormRow label="问题位置" req full><input className="ipt" maxLength={120} value={v.location} placeholder="道路门牌 / 小区 / 路口" onChange={e => set('location', e.target.value)} /></FormRow>
      <FormRow label="诉求人"><input className="ipt" maxLength={20} value={v.name} placeholder="可空，默认“市民”" onChange={e => set('name', e.target.value)} /></FormRow>
      <FormRow label="联系电话" req><input className="ipt" maxLength={11} value={v.phone} placeholder="11 位手机号" onChange={e => set('phone', e.target.value.replace(/\D/g, ''))} /></FormRow>
      <FormRow label="诉求内容" req full hint={`${len(v.content.trim())} / 500 字`}><textarea className="ipt" maxLength={520} value={v.content} onChange={e => set('content', e.target.value)} /></FormRow>
    </div>
  </Modal>
}

// 转工单：写入工单中心（status=pending），后端校验厂站权限
function DispatchDlg({ a, meta, onClose, onDone }) {
  const cat = (meta?.categories || []).find(c => c.name === a.category)
  const [v, setV] = useState({ plantId: a.plantId || '', type: cat?.woType || '维修', priority: a.urgent ? 1 : 2, assignee: '', note: '' })
  const [err, setErr] = useState(''), [busy, setBusy] = useState(false)
  const set = (key, x) => setV(o => ({ ...o, [key]: x }))
  const ok = () => {
    const msg = !v.plantId ? '请选择处置厂站' : len(v.assignee.trim()) > 32 ? '处置班组不超过 32 字' : len(v.note.trim()) > 200 ? '转办说明不超过 200 字' : ''
    if (msg) return setErr(msg)
    setBusy(true); setErr('')
    papi.appealDispatch(a.id, { plantId: Number(v.plantId), type: v.type, priority: Number(v.priority), assignee: v.assignee.trim(), note: v.note.trim() })
      .then(onDone).catch(e => { setErr(e.message); setBusy(false) })
  }
  return <Modal title={`转工单 · ${a.code}`} onClose={busy ? undefined : onClose} width={640} footer={<>
    {err && <span className="pub-err">{err}</span>}
    <button className="btn ghost" disabled={busy} onClick={onClose}>取消</button>
    <button className="btn" disabled={busy} onClick={ok}>{busy ? '建单中…' : '确认转工单'}</button></>}>
    <div className="pub-text pub-clamp l2" style={{ marginBottom: 10 }}>【{a.category}】{a.location}：{a.content}</div>
    <div className="pub-form">
      <FormRow label="处置厂站" req><select className="ipt" value={v.plantId} onChange={e => set('plantId', e.target.value)}>
        <option value="">请选择</option>{(meta?.plants || []).map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></FormRow>
      <FormRow label="工单类型" req><select className="ipt" value={v.type} onChange={e => set('type', e.target.value)}>
        {(meta?.woTypes || []).map(t => <option key={t} value={t}>{t}</option>)}</select></FormRow>
      <FormRow label="优先级"><select className="ipt" value={v.priority} onChange={e => set('priority', e.target.value)}>
        {PRIORITY.map(([p, n]) => <option key={p} value={p}>{n}</option>)}</select></FormRow>
      <FormRow label="处置班组" hint="可空，由厂站派单"><input className="ipt" maxLength={32} value={v.assignee} onChange={e => set('assignee', e.target.value)} /></FormRow>
      <FormRow label="转办说明" full hint={`${len(v.note.trim())} / 200 字`}><textarea className="ipt" style={{ height: 60 }} maxLength={220} value={v.note} onChange={e => set('note', e.target.value)} /></FormRow>
    </div>
    <div className="pub-tip" style={{ marginTop: 8 }}>工单写入工单中心（待派发），截止时间为诉求办理时限 {tsFmt(a.deadlineAt, 'full')}；工单正文不含诉求人姓名与手机号。</div>
  </Modal>
}

function VisitDlg({ a, onClose, onDone }) {
  const [score, setScore] = useState(5), [note, setNote] = useState('')
  const [err, setErr] = useState(''), [busy, setBusy] = useState(false)
  const ok = () => {
    if (len(note.trim()) > 200) return setErr('回访记录不超过 200 字')
    setBusy(true); setErr('')
    papi.appealVisit(a.id, score, note.trim()).then(onDone).catch(e => { setErr(e.message); setBusy(false) })
  }
  return <Modal title={`回访 · ${a.code}`} onClose={busy ? undefined : onClose} width={520} footer={<>
    {err && <span className="pub-err">{err}</span>}
    <button className="btn ghost" disabled={busy} onClick={onClose}>取消</button>
    <button className="btn" disabled={busy} onClick={ok}>{busy ? '提交中…' : '登记回访'}</button></>}>
    <div className="pub-text pub-clamp l2" style={{ marginBottom: 10 }}>处置结果：{a.feedback}</div>
    <div className="pub-form">
      <FormRow label="满意度" req full><Stars v={score} onChange={setScore} /></FormRow>
      <FormRow label="回访记录" full hint={`${len(note.trim())} / 200 字`}><textarea className="ipt" style={{ height: 60 }} maxLength={220} value={note} placeholder={`电话回访 ${a.phone}`} onChange={e => setNote(e.target.value)} /></FormRow>
    </div>
  </Modal>
}
