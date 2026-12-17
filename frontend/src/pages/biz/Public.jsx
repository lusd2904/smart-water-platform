// T22-3 公众服务（业务系统浅色版）：诉求受理 / 转工单 / 处置反馈 / 回访，信息公开配置与发布，开放日场次、预约审核与科普内容
// 接口走 /api/biz/public/*（后端复用 /api/public/* 的处理逻辑，写操作按按钮码 public.* 控制）；
// 诉求人、预约人的姓名与手机号由后端打码后返回，前端直接展示。原驾驶舱大屏版 pages/public 已无入口（/public/* 经 legacyTo 重定向到本组），T22-3 删除；公众端 /open 不受影响。
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { Chart } from '../../components/ui'
import {
  biz, useLoad, useQS, useAct, useBiz, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, Search, Check, SlaBadge, askText, toast, fmtN, fmtT, light, BizIcon, Stars, prevMonth } from './kit'

export default function Public({ sub }) {
  if (sub === 'disclose') return <Disclose />
  if (sub === 'openday') return <Openday />
  return <Appeal />
}

const P = '/public'
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const rateColor = (v, good = 90, warn = 75) => v == null ? undefined : v >= good ? '#047857' : v >= warn ? '#d97706' : '#dc2626'
const len = s => [...(s || '')].length
const PHONE_RE = /^1[3-9]\d{9}$/
const NAME_RE = /^[\p{Script=Han}A-Za-z·]{1,20}$/u
// Go 零值时间（0001-01-01）与空值显示为 --
const ts = t => { if (!t) return '--'; const d = new Date(t); return isNaN(d) || d.getFullYear() < 1971 ? '--' : fmtT(t) }
const hoursFmt = h => h == null ? '--' : h >= 48 ? `${(h / 24).toFixed(1)} 天` : `${Number(h).toFixed(1)} 小时`
const STag = ({ map, s }) => <Tag c={map[s]?.[0] || 'gray'}>{map[s]?.[1] || s || '--'}</Tag>
const grid2 = { display: 'grid', gridTemplateColumns: 'minmax(0,1fr) minmax(0,1fr)', gap: 16, alignItems: 'start' }
const useMeta = () => useLoad(() => biz.get(P + '/meta'), [])

const APPEAL_ST = { accepted: ['orange', '已受理'], dispatched: ['blue', '处置中'], handled: ['purple', '已处置'], visited: ['green', '已办结'] }
const BOOK_ST = { pending: ['orange', '待审核'], approved: ['green', '预约成功'], rejected: ['red', '未通过'] }
const SESS_ST = { open: ['green', '报名中'], closed: ['gray', '已截止报名'], cancelled: ['red', '已取消'] }
const REC_ST = { published: ['green', '生效中'], superseded: ['gray', '已更新'], revoked: ['red', '已撤回'] }
const SCI_ST = { draft: ['gray', '草稿'], published: ['green', '已发布'] }
const PRIORITY = [{ v: '1', n: '高（紧急）' }, { v: '2', n: '中' }, { v: '3', n: '低' }]
const waterIssue = text => {
  const s = String(text || '')
  if (/浑浊|发黄|水质异常/.test(s)) return { tag: '水质浑浊', category: '水质疑问' }
  if (/水压不足|水压低|水压小|没水|停水/.test(s)) return { tag: '水压不足', category: '其他' }
  if (/漏水|冒水|渗水/.test(s)) return { tag: '路面漏水', category: '管网破损' }
  if (/内涝|积水|淹水|雨水倒灌/.test(s)) return { tag: '内涝积水', category: '排水不畅' }
  return null
}

// ================================================================ 诉求受理
const A_FILTERS = [['', '全部'], ['accepted', '待转办'], ['dispatched', '处置中'], ['handled', '待回访'], ['visited', '已办结'], ['overdue', '超时']]

function Appeal() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const status = qs('status'), category = qs('category'), kw = qs('kw'), id = qs('id')
  const days = Number(qs('days')) || 30
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const meta = useMeta()
  const stats = useLoad(() => biz.get(P + '/appeal/stats', { days }), [days])
  const list = useLoad(() => biz.get(P + '/appeals', { status, category, q: kw, page, size: 20 }), [status, category, kw, page])
  const k = stats.data?.kpi, s = stats.data, d = list.data
  const cats = meta.data?.categories || []
  const openLink = <a href="/open" target="_blank" rel="noreferrer">打开公众公示预览 /open ›</a>
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { list.reload(); stats.reload() }
  const trendO = useMemo(() => s?.trend && light({
    animation: false,
    legend: { data: ['受理', '办结'] },
    grid: { left: 42, right: 18, top: 34, bottom: 26 },
    xAxis: { type: 'category', data: s.trend.map(x => x.d) }, yAxis: { type: 'value', minInterval: 1 },
    series: [
      { name: '受理', type: 'bar', barMaxWidth: 12, itemStyle: { color: '#1677ff', borderRadius: [3, 3, 0, 0] }, data: s.trend.map(x => x.n) },
      { name: '办结', type: 'line', smooth: true, symbol: 'none', itemStyle: { color: '#10b981' }, lineStyle: { width: 2.2, color: '#10b981' }, data: s.trend.map(x => x.done) },
    ],
  }), [s])
  const srcTotal = (s?.bySource || []).reduce((a, x) => a + (x.n || 0), 0)

  return <>
    <div className="biz-bar">
      <span className="biz-muted">统计周期</span>
      <Select value={String(days)} onChange={v => setQs({ days: v === '30' ? '' : v })} options={[{ v: '7', n: '近 7 天' }, { v: '30', n: '近 30 天' }, { v: '90', n: '近 90 天' }]} />
      <div className="biz-sp" />
      <span className="biz-muted">诉求分布热力图在驾驶舱「公众服务 › 公众诉求」查看</span>{openLink}
    </div>
    <div className="biz-stats">
      <Stat k={`近${days}天受理`} v={fmtN(k?.total, 0)} unit="件" icon="inbox" tone="blue" sub={k ? `今日新增 ${fmtN(k.today, 0)} 件` : undefined} />
      <Stat k="在办积压" v={k ? k.accepted + k.dispatched + k.handled : null} unit="件" icon="clock" tone="orange" color="#d97706"
        sub={k ? `待转办 ${k.accepted} · 处置中 ${k.dispatched} · 待回访 ${k.handled}` : undefined} onClick={() => pick({ status: '' })} />
      <Stat k="超时未处置" v={k?.overdue} unit="件" icon="alert" tone={k?.overdue ? 'red' : 'green'} color={k?.overdue ? '#dc2626' : '#16a34a'}
        sub={k ? (k.overdue ? '点击筛选超时工单' : '当前无超时工单') : undefined} onClick={() => pick({ status: 'overdue' })} />
      <Stat k="工单办结率" v={k ? fmtN(k.doneRate, 1) : null} unit="%" icon="checkCircle" tone={k?.doneRate >= 90 ? 'green' : 'orange'} color={rateColor(k?.doneRate, 90, 75)}
        sub={k ? `按时处置率 ${fmtN(k.onTimeRate, 1)}%` : undefined} />
      <Stat k="平均响应 / 办结" v={k ? hoursFmt(k.avgDispatchHours) : '--'} icon="activity" tone="aqua"
        sub={k ? `转办响应 · 办结均耗 ${hoursFmt(k.avgHandleHours)}` : undefined} />
      <Stat k="回访满意率" v={k ? fmtN(k.satisfiedRate, 1) : null} unit="%" icon="headset" tone={k?.satisfiedRate >= 95 ? 'green' : 'orange'} color={rateColor(k?.satisfiedRate, 95, 85)}
        sub={k ? `综合评分 ${fmtN(k.avgScore, 1)} / 5.0 分` : undefined} />
    </div>
    {s && <Card title="12345 / 水务热线响应时效与满意度看板" sub={`统计窗口：近 ${days} 天`} ext={k && <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, ...NUM_STYLE }}>
      <Stars n={k.avgScore} /> <b>{fmtN(k.avgScore, 1)}</b><span className="biz-muted">/ 5.0 分</span>
    </span>}>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: 14 }}>
        {(s.bySource || []).map(src => {
          const share = srcTotal > 0 ? Number((src.n * 100 / srcTotal).toFixed(1)) : 0
          return <div key={src.k} style={{ border: '1px solid #e6ecf5', borderRadius: 10, padding: '10px 14px', background: '#f8fafc' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', marginBottom: 6 }}>
              <span style={{ fontWeight: 600, fontSize: 13 }}>{src.name}</span>
              <span style={{ ...NUM_STYLE, fontSize: 15, fontWeight: 700, color: '#0f172a' }}>{fmtN(src.n, 0)} <small style={{ fontWeight: 400, color: '#64748b' }}>件 ({share}%)</small></span>
            </div>
            <div style={{ height: 6, borderRadius: 3, background: '#e2e8f0', overflow: 'hidden' }}>
              <div style={{ width: `${share}%`, height: '100%', background: src.k === '12345' ? '#1677ff' : src.k === 'hotline' ? '#0ea5e9' : '#10b981', borderRadius: 3 }} />
            </div>
          </div>
        })}
        <div style={{ border: '1px solid #e6ecf5', borderRadius: 10, padding: '10px 14px', background: '#f8fafc', display: 'flex', flexDirection: 'column', justifyContent: 'center', gap: 4 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13 }}>
            <span className="biz-muted">按时处置达标率</span>
            <b style={{ ...NUM_STYLE, color: rateColor(k?.onTimeRate, 95, 85) }}>{k ? fmtN(k.onTimeRate, 1) + '%' : '--'}</b>
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13 }}>
            <span className="biz-muted">平均转办 / 办结时长</span>
            <b style={NUM_STYLE}>{k ? `${hoursFmt(k.avgDispatchHours)} / ${hoursFmt(k.avgHandleHours)}` : '--'}</b>
          </div>
        </div>
      </div>
      {s.byPlant?.length > 0 && <div className="biz-chips" style={{ marginTop: 10, alignItems: 'center' }}>
        <span className="biz-muted" style={{ fontSize: 12 }}>厂站受理分布：</span>
        {s.byPlant.map(p => <span key={p.name} className="biz-tag gray" style={NUM_STYLE}>{p.name} {p.n}</span>)}
      </div>}
    </Card>}
    <Tabs value={status} onChange={v => pick({ status: v })} items={A_FILTERS.map(([k2, n]) => ({ k: k2, n, c: k2 === 'overdue' ? k?.overdue : k2 === 'accepted' ? k?.accepted : k2 === 'handled' ? k?.handled : undefined }))} />
    <div className="biz-alert biz-warn">闭环导引：已受理 → 转工单（选择处置厂站、工单类型与班组）→ 工单中心派发处置 → 登记反馈 → 回访办结。转单后可从诉求详情打开关联工单。</div>
    <Card flush title="诉求工单" ext={<>
      <Select value={category} onChange={v => pick({ category: v })} all="全部分类" options={cats.map(c => c.name)} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编号/位置/内容" />
      <Btn sm onClick={reload}>刷新</Btn>
      {can('public.appeal.handle') && <Btn kind="pri" onClick={() => setAdding(true)}>+ 受理登记</Btn>}
    </>}>
      {!d ? <Loading st={list} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={a => setQs({ id: a.id })} rowClass={a => a.overdue && (a.status === 'accepted' || a.status === 'dispatched') && 'biz-row-over'} columns={[
          { k: 'code', t: '受理编号', w: 142, r: a => <span style={NUM_STYLE}>{a.code}</span> },
          { k: 'sourceName', t: '来源', w: 105 }, { k: 'category', t: '分类', w: 92 },
          { k: 'location', t: '问题位置', w: 195, r: a => <>{a.urgent && <Tag c="red">急</Tag>} {a.location}</> },
          { k: 'plantName', t: '处置厂站', w: 130, r: a => a.plantName || <span className="biz-muted">待分派</span> },
          { k: 'status', t: '状态', w: 128, r: a => <><STag map={APPEAL_ST} s={a.status} />{a.overdue && (a.status === 'accepted' || a.status === 'dispatched') && <Tag c="red">超时</Tag>}</> },
          { k: 'acceptedAt', t: '受理时间', w: 142, r: a => <span style={NUM_STYLE}>{ts(a.acceptedAt)}</span> },
          { k: 'deadlineAt', t: '办理时限 / SLA', w: 175, r: a => <div style={{ display: 'flex', flexDirection: 'column', gap: 3, alignItems: 'flex-start' }}>
            <SlaBadge dueAt={a.deadlineAt} overdue={a.overdue} done={a.status === 'handled' || a.status === 'visited'} />
            <span className="biz-muted" style={{ fontSize: 11.5, ...NUM_STYLE }}>{ts(a.deadlineAt)}</span>
          </div> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    <div style={grid2}>
      <Card flush title="分类统计与处置时效">
        {!s ? <Loading st={stats} /> : <Table rowKey="name" rows={s.byCategory} columns={[
          { k: 'name', t: '分类', w: 105 },
          { k: 'n', t: '受理', w: 66, num: true },
          { k: 'handled', t: '已处置', w: 72, num: true },
          { k: 'donePct', t: '办结率', w: 76, num: true, r: x => x.n ? <span style={{ color: rateColor(x.handled * 100 / x.n, 90, 75), fontWeight: 600 }}>{fmtN(x.handled * 100 / x.n, 1)}%</span> : '--' },
          { k: 'onTimeRate', t: '按时率', w: 76, num: true, r: x => x.handled ? <b style={{ color: rateColor(x.onTimeRate, 95, 85) }}>{x.onTimeRate}%</b> : '--' },
          { k: 'avgHours', t: '平均办结', w: 88, num: true, r: x => <span style={{ color: x.handled && x.limitHours ? (x.avgHours <= x.limitHours ? '#047857' : '#dc2626') : undefined, fontWeight: 600 }}>{hoursFmt(x.avgHours)}</span> },
          { k: 'limitHours', t: '承诺时限', w: 84, num: true, r: x => `${x.limitHours} 小时` },
        ]} />}
      </Card>
      <Card title={`受理与办结趋势（近${days}天）`}>
        {trendO ? <div style={{ height: 260 }}><Chart option={trendO} /></div> : <Loading st={stats} />}
      </Card>
    </div>
    {id && <AppealDetail id={id} meta={meta.data} onClose={() => setQs({ id: '' })} onChanged={reload} />}
    {adding && <AppealCreate meta={meta.data} onClose={() => setAdding(false)} onDone={a => { setAdding(false); reload(); setQs({ id: a.id }); toast.ok(`已受理，编号 ${a.code}`) }} />}
  </>
}

function AppealDetail({ id, meta, onClose, onChanged }) {
  const { can } = useBiz()
  const st = useLoad(() => biz.get(`${P}/appeals/${id}`), [id])
  const [photos, setPhotos] = useState([])
  const [previewIdx, setPreviewIdx] = useState(-1)
  const [dlg, setDlg] = useState('')
  const [run, busy] = useAct()
  const a = st.data

  useEffect(() => {
    let alive = true
    setPhotos([])
    setPreviewIdx(-1)
    if (!id) return undefined
    biz.get(`${P}/appeals/${id}/photos`)
      .then(res => {
        if (!alive) return
        const list = Array.isArray(res?.list) ? res.list : Array.isArray(res) ? res : []
        setPhotos(list.filter(p => p?.dataUrl))
      })
      .catch(() => {
        if (alive) setPhotos([])
      })
    return () => { alive = false }
  }, [id])

  const done = () => { setDlg(''); st.reload(); onChanged() }
  const handle = async () => {
    const v = await askText(`处置反馈 · ${a.code}`, { required: true, placeholder: '到场时间、处置措施、现场复核情况（2–300 字）', okText: '提交' })
    if (v == null) return
    if (len(v) < 2 || len(v) > 300) return toast.err('处置结果需 2–300 字')
    run(() => biz.post(`${P}/appeals/${a.id}/handle`, { feedback: v }), '已登记处置结果，等待回访').then(x => x && done())
  }
  const hours = a && (meta?.categories || []).find(c => c.name === a.category)?.hours
  const steps = a ? [['受理', a.acceptedAt], ['转工单', a.dispatchedAt], ['处置', a.handledAt], ['回访', a.visitedAt]] : []
  const cur = steps.findIndex(x => ts(x[1]) === '--')
  const footer = a && <>
    {a.status === 'accepted' && can('public.appeal.handle') && <Btn kind="pri" disabled={busy} onClick={() => setDlg('dispatch')}>转工单</Btn>}
    {a.status === 'dispatched' && can('public.appeal.handle') && <Btn kind="pri" disabled={busy} onClick={handle}>处置反馈</Btn>}
    {a.status === 'handled' && can('public.appeal.visit') && <Btn kind="pri" disabled={busy} onClick={() => setDlg('visit')}>回访</Btn>}
  </>
  const previewPhoto = previewIdx >= 0 ? photos[previewIdx] : null
  return <Drawer title={a ? `诉求 ${a.code}` : '诉求详情'} onClose={onClose} width={720} footer={footer}>
    {!a ? <Loading st={st} /> : <>
      <div className="biz-steps">
        {steps.map(([n, t], i) => <div key={n} className={'biz-step' + (ts(t) !== '--' ? ' biz-done' : i === cur ? ' biz-cur' : '')}>
          <div className="biz-step-dot">{ts(t) !== '--' ? <BizIcon n="check" s={14} w={2.4} /> : i + 1}</div>{n}<div className="biz-muted" style={{ fontSize: 12 }}>{ts(t)}</div></div>)}
      </div>
      <dl className="biz-desc">
        <div><dt>状态</dt><dd><STag map={APPEAL_ST} s={a.status} /> {a.urgent && <Tag c="red">紧急</Tag>} {a.overdue && <Tag c="red">{a.handledAt && ts(a.handledAt) !== '--' ? '超时处置' : '已超时'}</Tag>}</dd></div>
        <div><dt>受理来源</dt><dd>{a.sourceName}</dd></div>
        <div><dt>诉求分类</dt><dd>{a.category}{hours ? `（时限 ${hours} 小时）` : ''}</dd></div>
        <div><dt>诉求人</dt><dd>{a.name} · {a.phone}</dd></div>
        <div><dt>处置厂站</dt><dd>{a.plantName || '待分派'}{a.area ? ` · ${a.area}` : ''}</dd></div>
        <div><dt>受理人</dt><dd>{a.operator || '--'}</dd></div>
        <div><dt>受理时间</dt><dd>{ts(a.acceptedAt)}</dd></div><div><dt>办理时限</dt><dd>{ts(a.deadlineAt)}</dd></div>
        <div className="biz-full"><dt>问题位置</dt><dd>{a.location}</dd></div>
        <div className="biz-full"><dt>诉求内容</dt><dd>{a.content}</dd></div>
        <div className="biz-full"><dt>关联工单</dt><dd>{a.woCode ? <>{a.woCode} {a.woStatus && <Tag c="blue">{a.woStatus}</Tag>} {a.woAssignee}
          {' '}<a href={`/biz/order/workorders?kw=${encodeURIComponent(a.woCode)}`}>在工单中心查看<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a></> : '--'}</dd></div>
        {a.feedback && <div className="biz-full"><dt>处置结果</dt><dd>{a.feedback}</dd></div>}
        {a.status === 'visited' && <div className="biz-full"><dt>回访</dt><dd><Stars n={a.satisfaction || 0} /> {a.visitNote}</dd></div>}
      </dl>
      {photos.length > 0 && <div style={{ marginBottom: 16 }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8 }}>
          <h4 style={{ margin: 0, fontSize: 14 }}>市民随手拍现场照片（{photos.length} 张）</h4>
          <span className="biz-muted" style={{ fontSize: 12 }}>点击缩略图查看大图</span>
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 10 }}>
          {photos.map((p, idx) => <button key={p.id || idx} type="button" onClick={() => setPreviewIdx(idx)}
            style={{ border: '1px solid #e2e8f0', borderRadius: 10, padding: 6, background: '#f8fafc', cursor: 'pointer', textAlign: 'left' }}>
            <img src={p.dataUrl} alt={`现场照片 ${p.seq || idx + 1}`}
              style={{ width: '100%', height: 120, objectFit: 'cover', borderRadius: 6, display: 'block', background: '#fff' }} />
            <div className="biz-muted" style={{ fontSize: 11.5, marginTop: 5, ...NUM_STYLE }}>
              第 {p.seq || idx + 1} 张{p.createdAt ? ` · ${ts(p.createdAt)}` : ''}
            </div>
          </button>)}
        </div>
      </div>}
      {!footer?.props?.children?.some?.(Boolean) && a.status !== 'visited' && <div className="biz-alert">当前状态下你没有可执行的操作。</div>}
    </>}
    {previewPhoto && <Modal title={`现场照片 ${previewPhoto.seq || previewIdx + 1} / ${photos.length} · ${a?.code || ''}`} width={780} onClose={() => setPreviewIdx(-1)}
      footer={<>
        {photos.length > 1 && <Btn disabled={previewIdx <= 0} onClick={() => setPreviewIdx(i => Math.max(0, i - 1))}>上一张</Btn>}
        {photos.length > 1 && <Btn disabled={previewIdx >= photos.length - 1} onClick={() => setPreviewIdx(i => Math.min(photos.length - 1, i + 1))}>下一张</Btn>}
        <Btn kind="pri" onClick={() => setPreviewIdx(-1)}>关闭</Btn>
      </>}>
      <div style={{ textAlign: 'center', background: '#f8fafc', borderRadius: 10, padding: 12, border: '1px solid #e6ecf5' }}>
        <img src={previewPhoto.dataUrl} alt={`现场照片 ${previewPhoto.seq || previewIdx + 1}`}
          style={{ maxWidth: '100%', maxHeight: '62vh', objectFit: 'contain', borderRadius: 6 }} />
      </div>
      {previewPhoto.createdAt && <div className="biz-muted" style={{ marginTop: 8, fontSize: 12, ...NUM_STYLE }}>上传时间：{ts(previewPhoto.createdAt)}</div>}
    </Modal>}
    {dlg === 'dispatch' && a && <AppealDispatch a={a} meta={meta} onClose={() => setDlg('')} onDone={x => { done(); toast.ok(`已转工单 ${x.woCode}，进入工单中心待派发`) }} />}
    {dlg === 'visit' && a && <AppealVisit a={a} onClose={() => setDlg('')} onDone={() => { done(); toast.ok('回访已登记，诉求办结') }} />}
  </Drawer>
}

function AppealCreate({ meta, onClose, onDone }) {
  const [v, setV] = useState({ source: '12345', category: '', plantId: '', urgent: false, location: '', name: '', phone: '', content: '' })
  const [run, busy] = useAct()
  const detected = waterIssue(v.content + ' ' + v.location)
  const lastAutoCategory = useRef('')
  useEffect(() => {
    if (detected) {
      lastAutoCategory.current = detected.category
      if (v.category !== detected.category) setV(o => ({ ...o, category: detected.category }))
    } else if (lastAutoCategory.current && v.category === lastAutoCategory.current) {
      lastAutoCategory.current = ''
      setV(o => ({ ...o, category: '' }))
    }
  }, [detected?.category, v.category])
  const b = k => ({ value: v[k], onChange: x => setV(o => ({ ...o, [k]: x })) })
  const ok = () => {
    const loc = v.location.trim(), ct = v.content.trim(), nm = v.name.trim(), ph = v.phone.trim()
    const msg = !v.category ? '请选择诉求分类' : len(loc) < 2 || len(loc) > 100 ? '问题位置需 2–100 字' : len(ct) < 5 || len(ct) > 500 ? '诉求内容需 5–500 字'
      : nm && !NAME_RE.test(nm) ? '姓名需为 1–20 个汉字或字母' : !PHONE_RE.test(ph) ? '手机号格式不正确' : ''
    if (msg) return toast.err(msg)
    run(() => biz.post(P + '/appeals', { ...v, location: loc, content: ct, name: nm, phone: ph, plantId: Number(v.plantId) || 0 })).then(a => a && onDone(a))
  }
  return <Modal title="受理登记" width={680} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={ok}>受理</Btn></>}>
    <div className="biz-form">
      <Field label="受理来源" req><Select {...b('source')} options={[{ v: '12345', n: '12345 热线转办' }, { v: 'hotline', n: '服务热线来电' }]} /></Field>
      <Field label="诉求分类" req hint={detected ? `自动识别水务标签「${detected.tag}」，按「${detected.category}」流转` : '可输入水质浑浊、水压不足、路面漏水或内涝积水，自动识别分类'}><Select {...b('category')} all="请选择" options={(meta?.categories || []).map(c => ({ v: c.name, n: `${c.name}（${c.hours} 小时）` }))} /></Field>
      <Field label="处置厂站" hint="可暂不分派，转工单时再选"><Select {...b('plantId')} all="暂不分派" options={(meta?.plants || []).map(p => ({ v: String(p.id), n: p.name }))} /></Field>
      <Field label="紧急程度"><Check checked={v.urgent} onChange={x => setV(o => ({ ...o, urgent: x }))}>紧急（涉及人身安全或严重冒溢）</Check></Field>
      <Field label="问题位置" req full><Input {...b('location')} maxLength={120} placeholder="道路门牌 / 小区 / 路口" /></Field>
      <Field label="诉求人"><Input {...b('name')} maxLength={20} placeholder="可空，默认“市民”" /></Field>
      <Field label="联系电话" req><Input value={v.phone} maxLength={11} placeholder="11 位手机号" onChange={x => setV(o => ({ ...o, phone: x.replace(/\D/g, '') }))} /></Field>
      <Field label="诉求内容" req full hint={`${len(v.content.trim())} / 500 字`}><Area {...b('content')} maxLength={520} /></Field>
    </div>
  </Modal>
}

function AppealDispatch({ a, meta, onClose, onDone }) {
  const cat = (meta?.categories || []).find(c => c.name === a.category)
  const [v, setV] = useState({ plantId: a.plantId ? String(a.plantId) : '', type: cat?.woType || '维修', priority: a.urgent ? '1' : '2', assignee: '', note: '' })
  const [run, busy] = useAct()
  const b = k => ({ value: v[k], onChange: x => setV(o => ({ ...o, [k]: x })) })
  const ok = () => {
    const msg = !v.plantId ? '请选择处置厂站' : len(v.assignee.trim()) > 32 ? '处置班组不超过 32 字' : len(v.note.trim()) > 200 ? '转办说明不超过 200 字' : ''
    if (msg) return toast.err(msg)
    run(() => biz.post(`${P}/appeals/${a.id}/dispatch`, { plantId: Number(v.plantId), type: v.type, priority: Number(v.priority), assignee: v.assignee.trim(), note: v.note.trim() }))
      .then(x => x && onDone(x))
  }
  return <Modal title={`转工单 · ${a.code}`} width={640} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={ok}>确认转工单</Btn></>}>
    <div className="biz-alert">【{a.category}】{a.location}：{a.content}</div>
    <div className="biz-form">
      <Field label="处置厂站" req><Select {...b('plantId')} all="请选择" options={(meta?.plants || []).map(p => ({ v: String(p.id), n: p.name }))} /></Field>
      <Field label="工单类型" req><Select {...b('type')} options={meta?.woTypes || ['维修']} /></Field>
      <Field label="优先级"><Select {...b('priority')} options={PRIORITY} /></Field>
      <Field label="处置班组" hint="可空，由厂站派单"><Input {...b('assignee')} maxLength={32} /></Field>
      <Field label="转办说明" full hint={`${len(v.note.trim())} / 200 字`}><Area {...b('note')} maxLength={220} /></Field>
    </div>
    <div className="biz-muted" style={{ marginTop: 8 }}>工单写入工单中心（待派发），截止时间为诉求办理时限 {ts(a.deadlineAt)}；工单正文不含诉求人姓名与手机号。</div>
  </Modal>
}

function AppealVisit({ a, onClose, onDone }) {
  const [score, setScore] = useState('5'), [note, setNote] = useState('')
  const [run, busy] = useAct()
  const ok = () => {
    if (len(note.trim()) > 200) return toast.err('回访记录不超过 200 字')
    run(() => biz.post(`${P}/appeals/${a.id}/visit`, { satisfaction: Number(score), note: note.trim() })).then(x => x && onDone(x))
  }
  return <Modal title={`回访 · ${a.code}`} width={520} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={ok}>登记回访</Btn></>}>
    <div className="biz-alert">处置结果：{a.feedback}</div>
    <div className="biz-form biz-one">
      <Field label="满意度" req><Select value={score} onChange={setScore} options={[5, 4, 3, 2, 1].map(i => ({ v: String(i), n: `${i} 分` }))} /></Field>
      <Field label="回访记录" hint={`${len(note.trim())} / 200 字`}><Area value={note} onChange={setNote} maxLength={220} placeholder={`电话回访 ${a.phone}`} /></Field>
    </div>
  </Modal>
}

// ================================================================ 信息公开
const FREQ = [{ v: 'hourly', n: '每小时' }, { v: 'daily', n: '每日' }]
const FREQ_S = { hourly: '每小时', daily: '每日' }
const over = v => v && v.value != null && v.limit > 0 && v.value > v.limit
const p2 = n => String(n).padStart(2, '0')
const localInput = d => `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())}T${p2(d.getHours())}:${p2(d.getMinutes())}`

const DW_CHECKS = {
  turbidityFactory: v => v <= 1,
  freeClFactory: v => v >= 0.3 && v <= 2,
  turbidityTap: v => v <= 1,
  freeClTap: v => v >= 0.05,
  bacteriaCfu: v => v <= 100,
}

const isNoticeRestored = n => {
  const s = String(n?.status || '').toLowerCase()
  return s === 'restored' || s === 'resolved' || s === 'done' || s === 'completed' || s.includes('恢复')
}
const isNoticeRepair = n => {
  const k = String(n?.kind || '').toLowerCase()
  const s = String(n?.status || '').toLowerCase()
  return k === 'repair' || k === 'emergency' || k === 'urgent' || k.includes('抢修') || s === 'repairing'
}

function Disclose() {
  const { can } = useBiz()
  const editable = can('public.disclose.edit')
  const [qs, setQs] = useQS()
  const tab = qs('tab') || 'ledger'
  const meta = useMeta()

  return <>
    <Tabs value={tab} onChange={v => setQs({ tab: v === 'ledger' ? '' : v })} items={[
      { k: 'ledger', n: '公开台账' },
      { k: 'drinking', n: '饮用水月报发布' },
      { k: 'notices', n: '停水抢修公告管理' },
    ]} />
    {tab === 'ledger' && <DiscloseLedger meta={meta} editable={editable} />}
    {tab === 'drinking' && <DrinkingWaterAdmin meta={meta.data} editable={editable} />}
    {tab === 'notices' && <NoticeAdmin editable={editable} />}
  </>
}

function DiscloseLedger({ meta, editable }) {
  const items = useLoad(() => biz.get(P + '/disclose/items'), [])
  const [recPlant, setRecPlant] = useState('')
  const recs = useLoad(() => biz.get(P + '/disclose/records', recPlant ? { plantId: recPlant } : {}), [recPlant])
  const [q, setQ] = useState('')
  const [page, setPage] = useState(1), [rpage, setRpage] = useState(1)
  const [saving, setSaving] = useState('')
  const [sel, setSel] = useState(null)
  const [run, busy] = useAct()
  const k = items.data?.kpi
  const metrics = meta.data?.metrics || []
  const plants = (items.data?.plants || []).filter(p => !q || p.plant.name.includes(q) || (p.plant.district || '').includes(q)).map(p => ({ ...p, id: p.plant.id }))
  const recList = recs.data?.list
  useEffect(() => setPage(1), [q])
  useEffect(() => setRpage(1), [recPlant])
  const reload = () => { items.reload(); recs.reload() }

  const save = (p, code, patch) => {
    const cur = p.items[code] || { enabled: false, freq: 'daily' }
    setSaving(p.plant.id + code)
    biz.put(P + '/disclose/items', { plantId: p.plant.id, metricCode: code, enabled: cur.enabled, freq: cur.freq, ...patch })
      .then(() => items.reload()).catch(e => toast.err(e.message)).finally(() => setSaving(''))
  }
  const publish = async p => {
    const v = await askText(`发布水质信息 · ${p.plant.name}（按当前启用的 ${p.enabled} 项指标快照发布，上一条生效记录自动标记为“已更新”）`, { placeholder: '发布说明，可空，默认“例行发布”（≤100 字）', okText: '发布' })
    if (v == null) return
    if (len(v) > 100) return toast.err('发布说明不超过 100 字')
    run(() => biz.post(P + '/disclose/records', { plantId: p.plant.id, note: v }), `${p.plant.name} 已发布`).then(x => x && (setRecPlant(''), reload()))
  }
  const revoke = async r => {
    const v = await askText(`撤回发布 · ${r.plantName}（撤回后公众端不再展示该厂水质数据，直至重新发布）`, { required: true, placeholder: '撤回原因（2–100 字）', okText: '撤回', danger: true })
    if (v == null) return
    if (len(v) < 2 || len(v) > 100) return toast.err('撤回原因需 2–100 字')
    run(() => biz.post(`${P}/disclose/records/${r.id}/revoke`, { reason: v }), '已撤回').then(x => x && (setSel(null), reload()))
  }

  const mxCols = [
    { k: 'plant', t: '厂站', w: 200, r: p => <><div>{p.plant.name}</div><div className="biz-muted" style={{ fontSize: 12 }}>{p.plant.district || '--'} · {p.plant.standard || '--'}</div></> },
    ...metrics.map(m => ({ k: m.code, t: `${m.name}（≤${m.limit}）`, r: p => {
      const it = p.items[m.code] || { enabled: false, freq: 'daily' }
      const v = p.values?.find(x => x.code === m.code)
      const dis = !editable || saving === p.plant.id + m.code
      return <div style={{ opacity: it.enabled ? 1 : .6 }}>
        <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
          <Check checked={it.enabled} disabled={dis} onChange={x => save(p, m.code, { enabled: x })} />
          <Select value={it.freq} disabled={dis} onChange={x => save(p, m.code, { freq: x })} options={FREQ} style={{ width: 88 }} />
        </div>
        <div className={over(v) ? 'biz-over' : 'biz-muted'} style={{ fontSize: 12 }}>{v?.value != null ? fmtN(v.value, 2) : '--'} {m.unit}{over(v) ? ' 超限' : ''}</div>
      </div>
    } })),
    { k: 'enabled', t: '启用', w: 60, num: true, r: p => `${p.enabled} / ${metrics.length}` },
    { k: 'last', t: '公开状态', w: 140, r: p => p.last ? <><STag map={REC_ST} s={p.last.status} /><div className="biz-muted" style={{ fontSize: 12 }}>{ts(p.last.publishedAt)}</div></> : <span className="biz-muted">未发布</span> },
    ...(editable ? [{ k: 'op', t: '操作', w: 70, r: p => <Btn sm kind="pri" disabled={!p.enabled || busy} title={p.enabled ? '' : '请先启用公开指标'} onClick={() => publish(p)}>发布</Btn> }] : []),
  ]

  return <>
    <div className="biz-stats">
      <Stat k="管辖厂站" v={k?.plants} unit="座" />
      <Stat k="对外公开厂站" v={k?.publicPlants} unit="座" color="#16a34a" />
      <Stat k="已启用公开项" v={k?.enabledItems} unit="项" />
      <Stat k="近30天发布" v={k?.published30} unit="次" />
      <Stat k="最近发布" v={k?.lastAt ? ts(k.lastAt) : (k ? '尚未发布' : null)} />
    </div>
    <Card flush title="公开项配置" ext={<>
      <span className="biz-muted">“每小时”取最新实时值、“每日”取昨日日均值；配置变更后需重新发布才对公众端 /open 生效</span>
      <a href="/open" target="_blank" rel="noreferrer">预览公众公示 /open ›</a>
      <Search value={q} onChange={setQ} placeholder="厂站/行政区" />
    </>}>
      {!items.data ? <Loading st={items} /> : <>
        <Table rows={plants.slice((page - 1) * 15, page * 15)} columns={mxCols} />
        <Pager page={page} size={15} total={plants.length} onChange={setPage} />
      </>}
    </Card>
    <Card flush title="发布记录" ext={<Select value={recPlant} onChange={setRecPlant} all="全部厂站" options={(items.data?.plants || []).map(p => ({ v: String(p.plant.id), n: p.plant.name }))} />}>
      {!recList ? <Loading st={recs} /> : <>
        <Table rows={recList.slice((rpage - 1) * 15, rpage * 15)} onRow={setSel} selected={sel?.id} columns={[
          { k: 'publishedAt', t: '发布时间', w: 150, r: r => ts(r.publishedAt) }, { k: 'plantName', t: '厂站' },
          { k: 'metrics', t: '公开指标', r: r => (r.metricNames || []).join('、') || '--' }, { k: 'operator', t: '发布人', w: 100 },
          { k: 'note', t: '说明' }, { k: 'status', t: '状态', w: 90, r: r => <STag map={REC_ST} s={r.status} /> },
          ...(editable ? [{ k: 'op', t: '操作', w: 70, r: r => r.status === 'published' && <Btn sm kind="danger" disabled={busy} onClick={e => { e.stopPropagation(); revoke(r) }}>撤回</Btn> }] : []),
        ]} />
        <Pager page={rpage} size={15} total={recList.length} onChange={setRpage} />
      </>}
    </Card>
    {sel && <Drawer title={`发布详情 · ${sel.plantName}`} onClose={() => setSel(null)} width={560}>
      <dl className="biz-desc">
        <div><dt>状态</dt><dd><STag map={REC_ST} s={sel.status} /></dd></div><div><dt>发布人</dt><dd>{sel.operator || '--'}</dd></div>
        <div><dt>发布时间</dt><dd>{ts(sel.publishedAt)}</dd></div><div><dt>发布说明</dt><dd>{sel.note || '--'}</dd></div>
        {sel.status === 'revoked' && <><div><dt>撤回时间</dt><dd>{ts(sel.revokedAt)}</dd></div><div><dt>撤回原因</dt><dd>{sel.revokeReason || '--'}</dd></div></>}
      </dl>
      <h4 style={{ margin: '8px 0' }}>发布时数值快照</h4>
      <Table rowKey="code" rows={sel.values} columns={[
        { k: 'name', t: '指标' }, { k: 'value', t: '数值', num: true, r: v => v.value != null ? <span className={over(v) ? 'biz-over' : ''}>{fmtN(v.value, 2)} {v.unit}</span> : '暂无数据' },
        { k: 'limit', t: '限值', num: true, r: v => `≤ ${v.limit} ${v.unit}` }, { k: 'freq', t: '更新频次', r: v => FREQ_S[v.freq] || '--' },
        { k: 'ok', t: '判定', r: v => v.value == null ? '--' : over(v) ? <Tag c="red">超出限值</Tag> : <Tag c="green">达标</Tag> },
      ]} />
    </Drawer>}
  </>
}

function DrinkingWaterAdmin({ meta, editable }) {
  const st = useLoad(() => biz.get(P + '/drinking-water'), [])
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const rawList = Array.isArray(st.data?.list) ? st.data.list : Array.isArray(st.data) ? st.data : []
  const list = rawList.filter(r => !kw || [r.period, r.plantName, r.labName].some(x => (x || '').includes(kw)))
  useEffect(() => setPage(1), [kw])

  const cellNum = (val, key, unit, digits = 2) => {
    if (val == null || val === '') return '--'
    const n = Number(val)
    if (isNaN(n)) return '--'
    const bad = DW_CHECKS[key] ? !DW_CHECKS[key](n) : false
    return <span className={bad ? 'biz-over' : ''} style={NUM_STYLE}>{fmtN(n, digits)} {unit}</span>
  }

  return <>
    <div className="biz-alert">对照 GB 5749-2022《生活饮用水卫生标准》发布出厂水及管网末梢水月报；发布后同步展示于公众门户 /open 首页。</div>
    {st.error && !st.data && <div className="biz-alert biz-warn">当前未能加载饮用水月报列表（{st.error}），您仍可尝试新增发布。</div>}
    <Card flush title="饮用水水质月报" ext={<>
      <a href="/open" target="_blank" rel="noreferrer">预览公众公示 /open ›</a>
      <Search value={kw} onChange={setKw} placeholder="期次/厂站/检测单位" />
      <Btn sm onClick={st.reload}>刷新</Btn>
      {editable && <Btn kind="pri" onClick={() => setAdding(true)}>+ 发布月报</Btn>}
    </>}>
      {st.loading && !st.data ? <Loading st={st} /> : <>
        <Table rows={list.slice((page - 1) * 15, page * 15)} empty="暂无已发布的饮用水月报" columns={[
          { k: 'period', t: '期次', w: 92, r: r => <Tag c="blue">{r.period || '--'}</Tag> },
          { k: 'plantName', t: '供水厂站', w: 150, r: r => <b>{r.plantName || '--'}</b> },
          { k: 'turbidityFactory', t: '出厂浊度(≤1)', w: 112, num: true, r: r => cellNum(r.turbidityFactory, 'turbidityFactory', 'NTU') },
          { k: 'freeClFactory', t: '出厂余氯(0.3–2)', w: 124, num: true, r: r => cellNum(r.freeClFactory, 'freeClFactory', 'mg/L') },
          { k: 'turbidityTap', t: '末梢浊度(≤1)', w: 112, num: true, r: r => cellNum(r.turbidityTap, 'turbidityTap', 'NTU') },
          { k: 'freeClTap', t: '末梢余氯(≥0.05)', w: 124, num: true, r: r => cellNum(r.freeClTap, 'freeClTap', 'mg/L') },
          { k: 'bacteriaCfu', t: '菌落(≤100)', w: 105, num: true, r: r => cellNum(r.bacteriaCfu, 'bacteriaCfu', 'CFU/mL', 0) },
          { k: 'coliformText', t: '总大肠菌群', w: 100, r: r => r.coliformText || '--' },
          { k: 'sampleCount', t: '样本数', w: 74, num: true, r: r => r.sampleCount ?? '--' },
          { k: 'passRatePct', t: '合格率', w: 84, num: true, r: r => r.passRatePct != null ? <b style={{ color: rateColor(Number(r.passRatePct), 100, 95) }}>{fmtN(r.passRatePct, 1)}%</b> : '--' },
          { k: 'labName', t: '检测单位', w: 150 },
          { k: 'publishedAt', t: '发布时间', w: 144, r: r => <span style={NUM_STYLE}>{ts(r.publishedAt)}</span> },
        ]} />
        <Pager page={page} size={15} total={list.length} onChange={setPage} />
      </>}
    </Card>
    {adding && <DrinkingWaterCreate meta={meta} onClose={() => setAdding(false)} onDone={() => { setAdding(false); st.reload(); toast.ok('饮用水月报已发布') }} />}
  </>
}

function DrinkingWaterCreate({ meta, onClose, onDone }) {
  const [v, setV] = useState({
    period: prevMonth(),
    plantName: '',
    turbidityFactory: '0.18',
    freeClFactory: '0.62',
    turbidityTap: '0.24',
    freeClTap: '0.32',
    bacteriaCfu: '8',
    coliformText: '未检出',
    sampleCount: '30',
    passRatePct: '100',
    labName: '苏水环境水质检测中心',
  })
  const [run, busy] = useAct()
  const b = k => ({ value: v[k], onChange: x => setV(o => ({ ...o, [k]: x })) })
  const plantHints = (meta?.plants || []).map(p => p.name).filter(Boolean).slice(0, 6)

  const ok = () => {
    const period = v.period.trim(), plantName = v.plantName.trim(), labName = v.labName.trim(), coliformText = v.coliformText.trim()
    const tf = Number(v.turbidityFactory), cf = Number(v.freeClFactory), tt = Number(v.turbidityTap), ct = Number(v.freeClTap)
    const bac = Number(v.bacteriaCfu), sc = Number(v.sampleCount), pr = Number(v.passRatePct)
    const numOk = x => Number.isFinite(x) && x >= 0
    const msg = !/^\d{4}-\d{2}$/.test(period) ? '期次格式需为 YYYY-MM'
      : len(plantName) < 2 || len(plantName) > 40 ? '供水厂站名称需 2–40 字'
      : !(numOk(tf) && numOk(cf) && numOk(tt) && numOk(ct) && numOk(bac)) ? '请填写有效的 5 项检测数值（非负数）'
      : !(Number.isInteger(sc) && sc >= 1 && sc <= 10000) ? '样本数需为 1–10000 的整数'
      : !(Number.isFinite(pr) && pr >= 0 && pr <= 100) ? '综合合格率需在 0–100 之间'
      : len(labName) < 2 || len(labName) > 60 ? '检测单位需 2–60 字' : ''
    if (msg) return toast.err(msg)
    run(() => biz.post(P + '/drinking-water', {
      period, plantName,
      turbidityFactory: tf, freeClFactory: cf, turbidityTap: tt, freeClTap: ct, bacteriaCfu: bac,
      coliformText: coliformText || '未检出', sampleCount: sc, passRatePct: pr, labName,
    })).then(x => x && onDone(x))
  }

  return <Modal title="发布 GB 5749-2022 饮用水月报" width={720} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" disabled={busy} onClick={ok}>发布月报</Btn>
  </>}>
    <div className="biz-form">
      <Field label="公示期次" req hint="格式如 2026-11"><Input {...b('period')} maxLength={10} placeholder="YYYY-MM" /></Field>
      <Field label="供水厂站名称" req hint={plantHints.length ? '可直接输入供水厂站名，或点击下方快速填入' : '如：城南自来水厂'}>
        <Input {...b('plantName')} maxLength={40} placeholder="如：城南自来水厂" />
        {plantHints.length > 0 && <div className="biz-chips" style={{ marginTop: 4 }}>
          {plantHints.map(name => <button key={name} type="button" className="biz-btn biz-sm" onClick={() => setV(o => ({ ...o, plantName: name }))}>{name}</button>)}
        </div>}
      </Field>
      <Field label="出厂水浊度 (NTU)" req hint="国标限值 ≤ 1 NTU"><Input type="number" step="0.01" min="0" {...b('turbidityFactory')} /></Field>
      <Field label="出厂水游离氯 (mg/L)" req hint="国标限值 0.3–2 mg/L"><Input type="number" step="0.01" min="0" {...b('freeClFactory')} /></Field>
      <Field label="末梢水浊度 (NTU)" req hint="国标限值 ≤ 1 NTU"><Input type="number" step="0.01" min="0" {...b('turbidityTap')} /></Field>
      <Field label="末梢水游离氯 (mg/L)" req hint="国标限值 ≥ 0.05 mg/L"><Input type="number" step="0.01" min="0" {...b('freeClTap')} /></Field>
      <Field label="菌落总数 (CFU/mL)" req hint="国标限值 ≤ 100 CFU/mL"><Input type="number" step="1" min="0" {...b('bacteriaCfu')} /></Field>
      <Field label="总大肠菌群" hint="如：未检出 / 不得检出"><Input {...b('coliformText')} maxLength={30} /></Field>
      <Field label="检测样本数" req><Input type="number" step="1" min="1" {...b('sampleCount')} /></Field>
      <Field label="综合合格率 (%)" req><Input type="number" step="0.1" min="0" max="100" {...b('passRatePct')} /></Field>
      <Field label="检测单位" req full><Input {...b('labName')} maxLength={60} /></Field>
    </div>
  </Modal>
}

function NoticeAdmin({ editable }) {
  const st = useLoad(() => biz.get(P + '/notices'), [])
  const [sf, setSf] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const [run, busy] = useAct()
  const rawList = Array.isArray(st.data?.list) ? st.data.list : Array.isArray(st.data) ? st.data : []
  const list = rawList.filter(n => {
    const restored = isNoticeRestored(n)
    if (sf === 'ongoing' && restored) return false
    if (sf === 'restored' && !restored) return false
    if (kw && ![n.code, n.title, n.areas, n.waterGuarantee].some(x => (x || '').includes(kw))) return false
    return true
  })
  useEffect(() => setPage(1), [sf, kw])

  const restore = async n => {
    const note = await askText(`切换状态为「已恢复通水」· ${n.title}`, { placeholder: '恢复说明（选填，≤100 字）', okText: '确认已恢复通水' })
    if (note == null) return
    if (len(note) > 100) return toast.err('恢复说明不超过 100 字')
    run(() => biz.post(`${P}/notices/${n.id}/status`, { status: 'restored', ...(note ? { note } : {}) }), '已标记为已恢复通水')
      .then(x => x && st.reload())
  }

  return <>
    <div className="biz-alert">发布停水与管网抢修公告，公众门户 /open 首页实时同步展示；现场抢修完成后可一键切换为「已恢复通水」。</div>
    {st.error && !st.data && <div className="biz-alert biz-warn">当前未能加载停水抢修公告（{st.error}），您仍可尝试新建公告。</div>}
    <Card flush title="停水抢修公告" ext={<>
      <Select value={sf} onChange={setSf} options={[{ v: '', n: '全部状态' }, { v: 'ongoing', n: '进行中 / 抢修中' }, { v: 'restored', n: '已恢复通水' }]} />
      <Search value={kw} onChange={setKw} placeholder="编号/标题/片区" />
      <Btn sm onClick={st.reload}>刷新</Btn>
      {editable && <Btn kind="pri" onClick={() => setAdding(true)}>+ 发布公告</Btn>}
    </>}>
      {st.loading && !st.data ? <Loading st={st} /> : <>
        <Table rows={list.slice((page - 1) * 15, page * 15)} empty="暂无停水或抢修公告" columns={[
          { k: 'code', t: '公告编号', w: 132, r: r => <span style={NUM_STYLE}>{r.code || '--'}</span> },
          { k: 'title', t: '标题 / 类型', w: 230, r: r => {
            const repair = isNoticeRepair(r)
            return <>
              <div style={{ fontWeight: 600 }}>{r.title}</div>
              <div style={{ marginTop: 3 }}><Tag c={repair ? 'red' : 'orange'}>{repair ? '突发抢修' : '计划停水'}</Tag></div>
            </>
          } },
          { k: 'areas', t: '影响片区', w: 190 },
          { k: 'time', t: '起止 / 恢复时间', w: 220, r: r => <div style={{ fontSize: 12.5, ...NUM_STYLE }}>
            <div>开始：{ts(r.startAt)}</div>
            <div className="biz-muted">{isNoticeRestored(r) && r.actualEndAt ? `实复：${ts(r.actualEndAt)}` : `预计：${ts(r.estimatedEndAt)}`}</div>
          </div> },
          { k: 'waterGuarantee', t: '临时供水保障', w: 170, r: r => r.waterGuarantee || '--' },
          { k: 'hotline', t: '服务热线', w: 112, r: r => <span style={NUM_STYLE}>{r.hotline || '--'}</span> },
          { k: 'status', t: '状态', w: 108, r: r => {
            if (isNoticeRestored(r)) return <Tag c="green" dot>已恢复通水</Tag>
            return isNoticeRepair(r) ? <Tag c="red" dot>抢修中</Tag> : <Tag c="orange" dot>计划停水</Tag>
          } },
          ...(editable ? [{ k: 'op', t: '操作', w: 118, r: r => isNoticeRestored(r)
            ? <span className="biz-muted" style={{ fontSize: 12 }}>已办结</span>
            : <Btn sm kind="ok" disabled={busy} onClick={() => restore(r)}>恢复通水</Btn> }] : []),
        ]} />
        <Pager page={page} size={15} total={list.length} onChange={setPage} />
      </>}
    </Card>
    {adding && <NoticeCreate onClose={() => setAdding(false)} onDone={() => { setAdding(false); st.reload(); toast.ok('停水抢修公告已发布') }} />}
  </>
}

function NoticeCreate({ onClose, onDone }) {
  const now = new Date()
  const est = new Date(now.getTime() + 4 * 3600 * 1000)
  const [v, setV] = useState({
    title: '',
    kind: 'repair',
    areas: '',
    startAt: localInput(now),
    estimatedEndAt: localInput(est),
    waterGuarantee: '已调派应急送水车至受影响小区主入口定点保障',
    hotline: '96390',
  })
  const [run, busy] = useAct()
  const b = k => ({ value: v[k], onChange: x => setV(o => ({ ...o, [k]: x })) })

  const ok = () => {
    const title = v.title.trim(), areas = v.areas.trim()
    const waterGuarantee = v.waterGuarantee.trim(), hotline = v.hotline.trim()
    const sAt = new Date(v.startAt), eAt = new Date(v.estimatedEndAt)
    const msg = len(title) < 2 || len(title) > 60 ? '公告标题需 2–60 字'
      : len(areas) < 2 || len(areas) > 120 ? '影响片区需 2–120 字'
      : isNaN(sAt) || isNaN(eAt) ? '请填写有效的开始与预计恢复时间'
      : eAt <= sAt ? '预计恢复时间须晚于开始时间'
      : len(waterGuarantee) > 120 ? '供水保障措施不超过 120 字'
      : len(hotline) > 32 ? '客服热线不超过 32 字' : ''
    if (msg) return toast.err(msg)
    run(() => biz.post(P + '/notices', {
      title, kind: v.kind, areas, startAt: v.startAt, estimatedEndAt: v.estimatedEndAt, waterGuarantee, hotline,
    })).then(x => x && onDone(x))
  }

  return <Modal title="发布停水 / 管网抢修公告" width={680} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" disabled={busy} onClick={ok}>发布公告</Btn>
  </>}>
    <div className="biz-form">
      <Field label="公告标题" req hint={`${len(v.title.trim())} / 60 字`}><Input {...b('title')} maxLength={64} placeholder="如：城南大道 DN400 主管突发爆管抢修停水" /></Field>
      <Field label="公告类型" req><Select {...b('kind')} options={[{ v: 'repair', n: '突发抢修（红色标识）' }, { v: 'planned', n: '计划停水（橙色标识）' }]} /></Field>
      <Field label="影响片区" req full hint={`${len(v.areas.trim())} / 120 字`}><Input {...b('areas')} maxLength={130} placeholder="如：碧水苑一期、二期及周边商铺" /></Field>
      <Field label="开始时间" req><Input type="datetime-local" {...b('startAt')} /></Field>
      <Field label="预计恢复时间" req><Input type="datetime-local" {...b('estimatedEndAt')} /></Field>
      <Field label="临时供水保障措施" full hint={`${len(v.waterGuarantee.trim())} / 120 字`}><Input {...b('waterGuarantee')} maxLength={130} /></Field>
      <Field label="服务热线" hint="如 96390 / 12345"><Input {...b('hotline')} maxLength={32} /></Field>
    </div>
  </Modal>
}

// ================================================================ 开放日
const S_FILTERS = [['', '全部'], ['open', '报名中'], ['closed', '已截止'], ['done', '已结束'], ['cancelled', '已取消']]
const B_FILTERS = [['pending', '待审核'], ['approved', '已通过'], ['rejected', '未通过'], ['', '全部']]
const sessMatch = (s, f) => !f || (f === 'done' ? s.finished && s.status !== 'cancelled' : s.status === f && (f === 'cancelled' || !s.finished))

function Openday() {
  const { can } = useBiz()
  const editable = can('public.openday.edit')
  const [qs, setQs] = useQS()
  const tab = qs('tab') || 'sessions'
  const meta = useMeta()
  const stats = useLoad(() => biz.get(P + '/openday/stats'), [])
  const k = stats.data?.kpi
  const monO = useMemo(() => stats.data?.monthly && light({
    animation: false,
    legend: { data: ['参观人数', '场次'] }, grid: { left: 44, right: 40, top: 34, bottom: 28 },
    xAxis: { type: 'category', data: stats.data.monthly.map(x => x.m.slice(2).replace('-', '/')) },
    yAxis: [{ type: 'value', minInterval: 1, name: '人' }, { type: 'value', minInterval: 1, splitLine: { show: false } }],
    series: [{ name: '参观人数', type: 'bar', barMaxWidth: 22, data: stats.data.monthly.map(x => x.people), label: { show: true, position: 'top', color: '#5b6b80' } },
      { name: '场次', type: 'line', yAxisIndex: 1, smooth: true, data: stats.data.monthly.map(x => x.sessions) }],
  }), [stats.data])
  return <>
    <div className="biz-stats">
      <Stat k="待开展场次" v={k?.upcoming} unit="场" onClick={() => setQs({ tab: 'sessions' })} />
      <Stat k="待审核预约" v={k?.pending} unit="条" color={k?.pending ? '#d97706' : undefined} onClick={() => setQs({ tab: 'bookings' })} />
      <Stat k="近半年参观" v={fmtN(k?.visitors, 0)} unit="人次" color="#16a34a" />
      <Stat k="已开展场次" v={k?.sessionsDone} unit="场" />
      <Stat k="已发布科普" v={k?.science} unit="篇" onClick={() => setQs({ tab: 'science' })} />
    </div>
    <Tabs value={tab} onChange={v => setQs({ tab: v, sid: '' })} items={[{ k: 'sessions', n: '场次管理' }, { k: 'bookings', n: '预约审核', c: k?.pending }, { k: 'science', n: '科普内容' }, { k: 'stats', n: '参观统计' }]} />
    {tab === 'sessions' && <Sessions meta={meta.data} editable={editable} onChanged={stats.reload} onPick={s => setQs({ tab: 'bookings', sid: s.id })} />}
    {tab === 'bookings' && <Bookings editable={editable} sid={qs('sid')} setSid={v => setQs({ sid: v })} onChanged={stats.reload} />}
    {tab === 'science' && <Science meta={meta.data} editable={editable} onChanged={stats.reload} />}
    {tab === 'stats' && <Card title="近 6 个月开放日参观">{monO ? <div style={{ height: 320 }}><Chart option={monO} /></div> : <Loading st={stats} />}</Card>}
  </>
}

function Sessions({ meta, editable, onChanged, onPick }) {
  const st = useLoad(() => biz.get(P + '/openday/sessions'), [])
  const [sf, setSf] = useState(''), [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const [run, busy] = useAct()
  const list = (st.data || []).filter(s => sessMatch(s, sf))
  useEffect(() => setPage(1), [sf])
  const setStatus = async (s, to) => {
    const act = { open: '重新开放报名', closed: '截止报名', cancelled: '取消场次' }[to]
    const text = to === 'cancelled' ? `取消后公众端不再展示该场次，已有 ${s.approved + s.pending} 条预约需另行电话告知` : to === 'closed' ? '截止后公众端不再接受新预约，已提交的预约仍可审核' : '重新开放后公众端可继续预约剩余名额'
    const v = await askText(`${act} · ${s.title}（${text}）`, { placeholder: '备注（选填，不落库）', okText: act, danger: to === 'cancelled' })
    if (v == null) return
    run(() => biz.post(`${P}/openday/sessions/${s.id}/status`, { status: to }), `已${act}`).then(x => x && (st.reload(), onChanged()))
  }
  return <Card flush title="开放日场次" ext={<>
    <Select value={sf} onChange={setSf} options={S_FILTERS.map(([v, n]) => ({ v, n }))} />
    <Btn sm onClick={st.reload}>刷新</Btn>
    {editable && <Btn kind="pri" onClick={() => setAdding(true)}>+ 新建场次</Btn>}
  </>}>
    {!st.data ? <Loading st={st} /> : <>
      <Table rows={list.slice((page - 1) * 20, page * 20)} onRow={onPick} columns={[
        { k: 'startAt', t: '开始时间', w: 150, r: s => ts(s.startAt) }, { k: 'title', t: '场次' }, { k: 'plantName', t: '厂站' }, { k: 'address', t: '集合地点' },
        { k: 'cap', t: '已通过 / 待审 / 名额', num: true, r: s => `${s.approvedPeople} / ${s.pendingPeople} / ${s.capacity}` }, { k: 'remain', t: '剩余', num: true },
        { k: 'status', t: '状态', w: 100, r: s => s.finished && s.status !== 'cancelled' ? <Tag c="gray">已结束</Tag> : <STag map={SESS_ST} s={s.status} /> },
        ...(editable ? [{ k: 'op', t: '操作', w: 130, r: s => s.finished || s.status === 'cancelled' ? '' : <span style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
          {s.status === 'open' ? <Btn sm disabled={busy} onClick={() => setStatus(s, 'closed')}>截止</Btn> : <Btn sm disabled={busy} onClick={() => setStatus(s, 'open')}>开放</Btn>}
          <Btn sm kind="danger" disabled={busy} onClick={() => setStatus(s, 'cancelled')}>取消</Btn></span> }] : []),
      ]} />
      <Pager page={page} size={20} total={list.length} onChange={setPage} />
      <div className="biz-muted" style={{ padding: '0 16px 12px' }}>点击场次查看其预约</div>
    </>}
    {adding && <SessionCreate plants={meta?.plants} onClose={() => setAdding(false)} onDone={s => { setAdding(false); setSf(''); st.reload(); onChanged(); toast.ok(`已发布场次「${s.title}」`) }} />}
  </Card>
}

function SessionCreate({ plants, onClose, onDone }) {
  const tmr = new Date(); tmr.setDate(tmr.getDate() + 1); tmr.setHours(9, 30, 0, 0)
  const [v, setV] = useState({ plantId: '', title: '', startAt: localInput(tmr), hours: '2', capacity: '30', address: '', note: '' })
  const [run, busy] = useAct()
  const b = k => ({ value: v[k], onChange: x => setV(o => ({ ...o, [k]: x })) })
  const ok = () => {
    const t = new Date(v.startAt), now = new Date(), max = new Date(); max.setMonth(max.getMonth() + 6)
    const h = Number(v.hours), cap = Number(v.capacity), title = v.title.trim(), addr = v.address.trim(), note = v.note.trim()
    const msg = !v.plantId ? '请选择厂站' : len(title) < 4 || len(title) > 40 ? '场次名称需 4–40 字' : isNaN(t) || t <= now || t > max ? '开始时间需为未来 6 个月内'
      : !(h >= 0.5 && h <= 8) ? '时长需 0.5–8 小时' : !(Number.isInteger(cap) && cap >= 5 && cap <= 200) ? '名额需为 5–200 的整数'
      : len(addr) > 60 ? '集合地点不超过 60 字' : len(note) > 300 ? '参观须知不超过 300 字' : ''
    if (msg) return toast.err(msg)
    run(() => biz.post(P + '/openday/sessions', { plantId: Number(v.plantId), title, startAt: v.startAt, hours: h, capacity: cap, address: addr, note })).then(s => s && onDone(s))
  }
  return <Modal title="新建开放日场次" width={680} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={ok}>发布场次</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><Select {...b('plantId')} all="请选择" options={(plants || []).map(p => ({ v: String(p.id), n: p.name }))} /></Field>
      <Field label="场次名称" req hint={`${len(v.title.trim())} / 40 字`}><Input {...b('title')} maxLength={44} placeholder="如：走进污水厂 · 周末亲子场" /></Field>
      <Field label="开始时间" req><Input type="datetime-local" {...b('startAt')} min={localInput(new Date())} /></Field>
      <Field label="时长（小时）" req><Input type="number" min={0.5} max={8} step={0.5} {...b('hours')} /></Field>
      <Field label="名额（人）" req><Input type="number" min={5} max={200} step={1} {...b('capacity')} /></Field>
      <Field label="集合地点" hint="可空，默认厂站所在区与厂名"><Input {...b('address')} maxLength={64} /></Field>
      <Field label="参观须知" full hint={`${len(v.note.trim())} / 300 字`}><Area {...b('note')} maxLength={320} placeholder="携带证件、着装要求、儿童年龄限制等" /></Field>
    </div>
  </Modal>
}

function Bookings({ editable, sid, setSid, onChanged }) {
  const sess = useLoad(() => biz.get(P + '/openday/sessions'), [])
  const [bst, setBst] = useState('pending'), [page, setPage] = useState(1)
  const st = useLoad(() => biz.get(P + '/openday/bookings', { sessionId: sid, status: bst, page, size: 20 }), [sid, bst, page])
  const [run, busy] = useAct()
  useEffect(() => setPage(1), [sid, bst])
  const selSess = sid && (sess.data || []).find(s => s.id === Number(sid))
  const review = async (b, approve) => {
    const v = await askText(`${approve ? '通过' : '驳回'}预约 · ${b.code}：${b.name}（${b.phone}）「${b.sessionTitle}」${b.people} 人${b.unit ? ` · ${b.unit}` : ''}`,
      { placeholder: approve ? '审核意见，可空（≤100 字）' : '可空，默认“名额已满或预约信息不完整”（≤100 字）', okText: approve ? '通过' : '驳回', danger: !approve })
    if (v == null) return
    if (len(v) > 100) return toast.err('审核意见不超过 100 字')
    run(() => biz.post(`${P}/openday/bookings/${b.id}/review`, { approve, note: v }), approve ? '已通过预约' : '已驳回预约').then(x => x && (st.reload(), sess.reload(), onChanged()))
  }
  return <Card flush title="预约审核" ext={<>
    <Select value={sid} onChange={setSid} all="全部场次" style={{ maxWidth: 280 }} options={(sess.data || []).map(s => ({ v: String(s.id), n: `${ts(s.startAt).slice(0, 10)} ${s.title}` }))} />
    <Select value={bst} onChange={setBst} options={B_FILTERS.map(([v, n]) => ({ v, n }))} />
    {selSess && <span className="biz-muted">剩余名额 <b>{selSess.remain}</b> · {selSess.address}</span>}
  </>}>
    {!st.data ? <Loading st={st} /> : <>
      <Table rows={st.data.list} columns={[
        { k: 'code', t: '预约号', w: 150 }, { k: 'name', t: '预约人', w: 90 }, { k: 'phone', t: '手机号', w: 120 },
        { k: 'people', t: '人数', w: 60, num: true }, { k: 'unit', t: '单位', r: b => b.unit || '个人' },
        { k: 'sessionTitle', t: '场次', r: b => <>{b.sessionTitle}<div className="biz-muted" style={{ fontSize: 12 }}>{ts(b.sessionStart)}</div></> },
        { k: 'status', t: '状态', w: 90, r: b => <STag map={BOOK_ST} s={b.status} /> },
        { k: 'op', t: '审核', w: 140, r: b => b.status === 'pending' ? (editable && <span style={{ display: 'flex', gap: 6 }}>
          <Btn sm kind="pri" disabled={busy} onClick={() => review(b, true)}>通过</Btn><Btn sm kind="danger" disabled={busy} onClick={() => review(b, false)}>驳回</Btn></span>)
          : <span className="biz-muted" title={b.reviewNote}>{b.reviewer || '--'}{b.reviewNote ? `：${b.reviewNote}` : ''}</span> },
      ]} />
      <Pager page={page} size={20} total={st.data.total} onChange={setPage} />
    </>}
  </Card>
}

function Science({ meta, editable, onChanged }) {
  const st = useLoad(() => biz.get(P + '/openday/science'), [])
  const [cf, setCf] = useState(''), [ccat, setCcat] = useState(''), [page, setPage] = useState(1)
  const [dlg, setDlg] = useState(null)
  const cats = meta?.scienceCats || []
  const list = (st.data || []).filter(x => (!cf || x.item.status === cf) && (!ccat || x.item.category === ccat)).map(x => ({ ...x.item, editable: x.editable }))
  useEffect(() => setPage(1), [cf, ccat])
  return <Card flush title="科普内容" ext={<>
    <Select value={cf} onChange={setCf} options={[{ v: '', n: '全部状态' }, { v: 'published', n: '已发布' }, { v: 'draft', n: '草稿' }]} />
    <Select value={ccat} onChange={setCcat} all="全部栏目" options={cats} />
    {editable && <Btn kind="pri" onClick={() => setDlg({})}>+ 新建</Btn>}
  </>}>
    {!st.data ? <Loading st={st} /> : <>
      <Table rows={list.slice((page - 1) * 20, page * 20)} onRow={s => setDlg(s)} columns={[
        { k: 'category', t: '栏目', w: 100, r: s => <Tag c="blue">{s.category}</Tag> }, { k: 'title', t: '标题' }, { k: 'summary', t: '摘要' },
        { k: 'author', t: '作者', w: 90 }, { k: 'publishedAt', t: '发布时间', w: 150, r: s => s.publishedAt ? ts(s.publishedAt) : '未发布' },
        { k: 'views', t: '阅读', w: 70, num: true, r: s => fmtN(s.views, 0) }, { k: 'status', t: '状态', w: 80, r: s => <STag map={SCI_ST} s={s.status} /> },
        { k: 'op', t: '', w: 80, r: s => s.editable && editable ? <Btn sm kind="link">编辑</Btn> : <span className="biz-muted">{s.editable ? '查看' : '上级发布'}</span> },
      ]} />
      <Pager page={page} size={20} total={list.length} onChange={setPage} />
    </>}
    {dlg && <ScienceDlg s={dlg.id ? dlg : null} ro={dlg.id && !(dlg.editable && editable)} cats={cats} onClose={() => setDlg(null)}
      onDone={x => { setDlg(null); st.reload(); onChanged(); toast.ok(x?.item?.status === 'published' || x?.status === 'published' ? '科普内容已发布' : '草稿已保存') }} />}
  </Card>
}

function ScienceDlg({ s, ro, cats, onClose, onDone }) {
  const [v, setV] = useState({ title: s?.title || '', category: s?.category || cats[0] || '', summary: s?.summary || '', content: s?.content || '' })
  const [run, busy] = useAct()
  const b = k => ({ value: v[k], onChange: x => setV(o => ({ ...o, [k]: x })) })
  const save = status => {
    const body = { title: v.title.trim(), category: v.category, summary: v.summary.trim(), content: v.content.trim(), status }
    const msg = len(body.title) < 4 || len(body.title) > 60 ? '标题需 4–60 字' : !cats.includes(body.category) ? '请选择栏目'
      : len(body.summary) > 120 ? '摘要不超过 120 字' : len(body.content) < 10 || len(body.content) > 5000 ? '正文需 10–5000 字' : ''
    if (msg) return toast.err(msg)
    run(() => s?.id ? biz.put(`${P}/openday/science/${s.id}`, body) : biz.post(P + '/openday/science', body)).then(x => x && onDone(x))
  }
  if (ro) return <Modal title={`科普内容 · ${s.title}`} width={760} onClose={onClose}>
    <dl className="biz-desc">
      <div><dt>栏目</dt><dd>{s.category}</dd></div><div><dt>作者</dt><dd>{s.author || '--'}</dd></div>
      <div><dt>发布时间</dt><dd>{ts(s.publishedAt)}</dd></div><div><dt>阅读</dt><dd>{fmtN(s.views, 0)}</dd></div>
      {s.summary && <div className="biz-full"><dt>摘要</dt><dd>{s.summary}</dd></div>}
    </dl>
    <div style={{ whiteSpace: 'pre-wrap', maxHeight: 480, overflow: 'auto', lineHeight: 1.7 }}>{s.content}</div>
    {!s.editable && <div className="biz-muted" style={{ marginTop: 8 }}>该内容由上级单位发布，本级只读。</div>}
  </Modal>
  return <Modal title={s ? `编辑科普内容 · ${s.title}` : '新建科普内容'} width={820} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn disabled={busy} onClick={() => save('draft')}>{s?.status === 'published' ? '撤为草稿' : '存草稿'}</Btn>
    <Btn kind="pri" disabled={busy} onClick={() => save('published')}>{s?.status === 'published' ? '更新发布' : '发布'}</Btn></>}>
    <div className="biz-form">
      <Field label="标题" req hint={`${len(v.title.trim())} / 60 字`}><Input {...b('title')} maxLength={64} /></Field>
      <Field label="栏目" req><Select {...b('category')} options={cats} /></Field>
      <Field label="摘要" full hint={`${len(v.summary.trim())} / 120 字`}><Input {...b('summary')} maxLength={130} placeholder="可空，显示在公众门户列表" /></Field>
      <Field label="正文" req full hint={`${len(v.content.trim())} / 5000 字`}><Area {...b('content')} maxLength={5200} style={{ height: 320 }} /></Field>
    </div>
  </Modal>
}
