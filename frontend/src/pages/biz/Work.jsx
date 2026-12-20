// 我的工作：工作台（待办 / 已办 / 我发起 + 预警与工单概览 + 消息摘要）、预警处置、工单看板、消息中心
// T22-1：原驾驶舱「统一工作台」的预警研判处置、工单看板并入本组（biz/work/Alarms.jsx、biz/work/Board.jsx）
import React, { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { biz, useLoad, useQS, useAct, useBiz, Card, Stat, Tag, Btn, Tabs, Loading, Empty, Pager, Select, fmtT, today, toast, prioName, BizIcon, SlaBadge } from './kit'
import { exportCsv } from './ReportMonthly'
import { bizSub } from './menu'
import Alarms from './work/Alarms'
import Board from './work/Board'
import SectorHub from './work/SectorHub'
import { ALARM_SECTORS, AlarmLevelBadge, AlarmSlaBadge, SectorBadge, alarmLevelMeta, alarmMatchesSector, getAlarmSla, useAlarmClock } from './work/alarmMeta'

// 预警待办：确认（work.alarm）、研判处置（到预警处置页看证据链、生成并派发工单），后端同样校验
function AlarmActs({ a, onDone }) {
  const go = useNavigate()
  const { can } = useBiz()
  const [run, busy] = useAct()
  return <span style={{ display: 'flex', gap: 6 }}>
    {can('work.alarm') && <Btn sm disabled={busy} onClick={() => run(() => biz.post(`/work/alarms/${a.id}/ack`), '预警已确认').then(r => r && onDone())}>确认</Btn>}
    <Btn sm kind="pri" onClick={() => go(`/biz/work/alarms?status=all&id=${a.id}`)}>研判处置</Btn>
  </span>
}

export const kindName = {
  workorder: '工单', alarm: '预警', purchase: '采购', daily: '日报', report: '填报', task: '任务', assess: '考核', system: '系统', material: '物资',
  lims_sample: 'LIMS化验', hse_permit: '作业票', ops_handover: '交接班', sludge_manifest: '污泥联单',
  hydro_dispatch: '防洪调度', hydro_mountain: '山洪叫应', burst_valve: '爆管关阀', cis_reading: '抄表复核',
  hotline_ticket: '96xxx工单', eam_overhaul: '大修工程', eam_special_lock: '特检锁票', data_quality_lock: '月报锁批', ai_proposal: 'AI审签',
}
const kindColor = {
  workorder: 'blue', alarm: 'red', purchase: 'orange', daily: 'purple', report: 'purple', task: 'green', assess: 'orange', system: 'gray',
  lims_sample: 'aqua', hse_permit: 'red', ops_handover: 'purple', sludge_manifest: 'orange',
  hydro_dispatch: 'red', hydro_mountain: 'red', burst_valve: 'red', cis_reading: 'blue',
  hotline_ticket: 'orange', eam_overhaul: 'purple', eam_special_lock: 'red', data_quality_lock: 'orange', ai_proposal: 'purple',
}
const KindTag = ({ k }) => <Tag c={kindColor[k] || 'gray'}>{kindName[k] || k}</Tag>

export default function Work({ sub }) {
  if (sub === 'messages') return <Messages />
  if (sub === 'alarms') return <Alarms />
  if (sub === 'board') return <Board />
  return <Home />
}

// todoByKind 兼容 map 与 [{k,n}] 两种形式
const kv = x => Array.isArray(x) ? x.map(i => [i.k ?? i.kind, i.n ?? i.count]) : Object.entries(x || {})
const cnt = (arr, k) => (arr || []).find(x => x.k === String(k))?.n || 0

// ---------------------------------------------------------------- T23 工作台（设计稿 02：欢迎条 → 4 KPI → 待办与预警处置中心 | 快捷办理 / 工单概览 / 最新消息）
// 数据仍只来自 /work/home 与 /work/stats；sparkline 用接口返回事项的真实时间按天汇总（近 14 天），没有数据时不画。
const KIND_IC = {
  workorder: ['wrench', 'blue'], alarm: ['alert', 'red'], purchase: ['box', 'orange'], daily: ['clipboard', 'purple'], report: ['clipboard', 'purple'],
  task: ['checkSq', 'green'], assess: ['users', 'orange'], system: ['settings', 'gray'], material: ['box', 'aqua'],
  lims_sample: ['flask', 'aqua'], hse_permit: ['lock', 'red'], ops_handover: ['clipboard', 'purple'], sludge_manifest: ['box', 'orange'],
  hydro_dispatch: ['wave', 'red'], hydro_mountain: ['cloudRain', 'red'], burst_valve: ['drop', 'red'], cis_reading: ['gauge', 'blue'],
  hotline_ticket: ['headset', 'orange'], eam_overhaul: ['wrench', 'purple'], eam_special_lock: ['shield', 'red'], data_quality_lock: ['db', 'orange'], ai_proposal: ['bot', 'purple'],
}
const TONE_BG = { blue: ['#eff6ff', '#1677ff'], red: ['#fef2f2', '#ef4444'], orange: ['#fffbeb', '#d97706'], purple: ['#f5f3ff', '#7c3aed'], green: ['#ecfdf5', '#10b981'], gray: ['#f1f5f9', '#64748b'], aqua: ['#ecfeff', '#0891b2'] }
const KindIcon = ({ k }) => { const [ic, t] = KIND_IC[k] || ['file', 'gray']; const [bg, fg] = TONE_BG[t]; return <span className="biz-todo-kind" style={{ background: bg, color: fg }} title={kindName[k] || k}><BizIcon n={ic} s={18} /></span> }

// 近 n 天按天计数（真实事项时间），全 0 时返回 null（不画）
function byDay(items, pick, n = 14) {
  const day0 = new Date(); day0.setHours(0, 0, 0, 0)
  const out = Array(n).fill(0)
  ;(items || []).forEach(x => {
    const t = new Date(pick(x)); if (isNaN(t)) return
    t.setHours(0, 0, 0, 0)
    const i = n - 1 - Math.round((day0 - t) / 86400000)
    if (i >= 0 && i < n) out[i]++
  })
  return out.some(Boolean) ? out : null
}
const hello = () => { const h = new Date().getHours(); return h < 6 ? '夜深了' : h < 11 ? '早上好' : h < 13 ? '中午好' : h < 18 ? '下午好' : '晚上好' }
const WEEK = '日一二三四五六'

// 常用快捷办理：只列当前角色有菜单权限的真实子页
const QUICK = [
  ['work', 'command-hub', 'spark', '全域指挥中心', 'purple'], ['report', 'lims', 'flask', 'LIMS 化验', 'aqua'], ['safety', 'hse-permits', 'lock', '八大作业票', 'red'],
  ['hydro', 'flood', 'cloudRain', '防汛山洪', 'red'], ['assess', 'contract-rural', 'users', '外委农水考核', 'orange'], ['order', 'leak', 'drop', '漏损工单', 'blue'],
]

// T47-04 五大业务域待办实时统计定义（对齐 /api/biz/work/home 返回的 domainCounts）
const WORK_DOMAINS = [
  { k: 'water_quality', n: '水质合规', icon: 'drop', tone: 'aqua' },
  { k: 'safety_redline', n: '安全红线', icon: 'shield', tone: 'red' },
  { k: 'supply_drain', n: '供排调度', icon: 'wave', tone: 'blue' },
  { k: 'asset_finance', n: '资产财务', icon: 'money', tone: 'orange' },
  { k: 'data_ai', n: '数据 AI', icon: 'bot', tone: 'purple' },
]

function isUrgentTodoItem(it, nowTs) {
  if (!it) return false
  if (it.overdue || it.level === 1) return true
  if (it.kind === 'alarm') {
    const sla = getAlarmSla({ ...it, createdAt: it.time }, nowTs)
    return sla.state === 'overdue' || sla.state === 'near'
  }
  return false
}

function buildWorkCsvRow(it, isTodo, nowTs) {
  const parts = String(it?.sub || '').split(' · ').map(s => s.trim()).filter(Boolean)
  const code = it.code
    || (it.kind === 'workorder' && parts[1] ? parts[1] : parts.find(p => /^(?:WO|PR|TK|AL|FL|CMD|[A-Z]{2,})[-_0-9]+/i.test(p)))
    || (it.id ? `#${it.id}` : '--')
  const type = it.type || kindName[it.kind] || it.kind || '--'
  const plantName = it.plantName
    || (it.kind === 'daily'
      ? ((it.title || '').match(/^(.+?)\s+\d{4}-\d{2}-\d{2}/)?.[1] || '--')
      : (parts[0] || '--'))
  const urgency = it.level > 0
    ? (it.kind === 'alarm' ? `${alarmLevelMeta(it.level).short} ${alarmLevelMeta(it.level).label}` : (prioName[it.level] || `L${it.level}`))
    : '--'
  const status = it.status || '--'
  const ownerBase = [it.assignee, it.team].filter(Boolean).join(' / ')
  const owner = ownerBase
    || it.owner
    || (it.kind === 'daily' && it.sub ? it.sub.replace(/^(填报人|审核人)\s*/, '').trim() : '')
    || (it.kind === 'purchase' && parts.length >= 3 && !/^¥/.test(parts[1]) && !/^[A-Z]+-/.test(parts[1]) ? parts[1] : '')
    || '--'
  let dueAt = '--'
  if (it.dueAt) {
    dueAt = fmtT(it.dueAt)
  } else if (isTodo && (it.kind === 'task' || it.action === '超时督办') && it.time) {
    dueAt = fmtT(it.time)
  } else if (isTodo && it.kind === 'alarm') {
    const sla = getAlarmSla({ ...it, createdAt: it.time }, nowTs)
    if (sla.deadline) dueAt = fmtT(new Date(sla.deadline).toISOString())
  }
  const createdAt = it.createdAt
    ? fmtT(it.createdAt)
    : (isTodo && it.kind === 'task' ? '--' : (it.time ? fmtT(it.time) : '--'))
  return [code || '--', type || '--', it.title || '--', plantName || '--', urgency || '--', status || '--', owner || '--', dueAt || '--', createdAt || '--']
}

function Home() {
  const go = useNavigate()
  const { me, menu } = useBiz()
  const [qs, setQs] = useQS()
  const nowTs = useAlarmClock(15_000)
  const tab = qs('tab') || 'todo', kind = qs('kind'), sector = qs('sector'), urgent = qs('urgent') === '1'
  const [kw, setKw] = useState('')
  const st = useLoad(() => biz.get('/work/home'), [])
  const stats = useLoad(() => biz.get('/work/stats'), [])
  const d = st.data, s = stats.data
  const sparks = useMemo(() => d && {
    todo: byDay(d.todo, x => x.time), done: byDay(d.done, x => x.time),
    alarm: byDay((d.todo || []).filter(x => x.kind === 'alarm'), x => x.time), msg: byDay(d.messages, x => x.createdAt),
  }, [d])
  if (!d) return <Loading st={st} />
  const c = d.counts || {}
  const todo = d.todo || []
  const overdueN = todo.filter(x => x.overdue).length, urgentN = todo.filter(x => x.level === 1).length
  const urgentTodoN = todo.filter(x => isUrgentTodoItem(x, nowTs)).length
  const isTodo = tab === 'todo' || tab === 'alarm'
  const src = tab === 'alarm' ? todo.filter(x => x.kind === 'alarm') : d[tab] || []
  const k = kw.trim().toLowerCase()
  const list = src.filter(x =>
    (!kind || x.kind === kind) &&
    (!sector || alarmMatchesSector(x, sector)) &&
    (!(urgent && isTodo) || isUrgentTodoItem(x, nowTs)) &&
    (!k || `${x.title} ${x.sub || ''} ${x.status || ''}`.toLowerCase().includes(k))
  )
  const kinds = kv(d.todoByKind).filter(([, n]) => n)
  const read = async m => {
    if (!m.readAt) { await biz.post(`/work/messages/${m.id}/read`).catch(() => {}); window.dispatchEvent(new Event('biz-msg-changed')) }
    if (m.link) go(m.link); else st.reload()
  }
  const exportListCsv = () => {
    if (!list.length) {
      toast.err('当前列表无可导出的记录')
      return
    }
    const tabLabel = { todo: '全部待办', alarm: '预警处置', done: '已办', mine: '我发起的' }[tab] || tab
    exportCsv(
      `业务工作台_${tabLabel}_${today()}.csv`,
      ['工单编号', '类型', '标题', '厂站', '紧急度', '当前状态', '责任人/班组', '期限', '创建时间'],
      list.map(it => buildWorkCsvRow(it, isTodo, nowTs))
    )
    toast.ok(`已导出 ${list.length} 条工作台记录`)
  }
  const quick = QUICK.filter(([g, sub]) => menu(g) && bizSub(g, sub))
  const name = me?.user?.name || me?.user?.username || ''
  const now = new Date()
  return <>
    <div className="biz-greet">
      <div>
        <h2 className="biz-greet-t">{hello()}，{name}</h2>
        <div className="biz-greet-s">{now.getMonth() + 1} 月 {now.getDate()} 日 星期{WEEK[now.getDay()]} · 当前有 <b className="biz-blue">{c.todo || 0}</b> 项待办
          {overdueN > 0 && <>，其中 <b>{overdueN}</b> 项已超时</>}{c.unread > 0 && <>，<b className="biz-blue">{c.unread}</b> 条未读消息</>}</div>
      </div>
      <div className="biz-greet-ops">
        <Btn icon="refresh" onClick={() => { st.reload(); stats.reload() }}>刷新</Btn>
        {menu('report') && bizSub('report', 'daily') && <Btn icon="clipboard" onClick={() => go('/biz/report/daily')}>运行日报录入</Btn>}
        {menu('order') && <Btn kind="pri" onClick={() => go('/biz/order/workorders')}>+ 新建工单</Btn>}
      </div>
    </div>

    <div className="biz-kpis">
      <Stat k="我的待办" v={c.todo} icon="calendar" tone="blue" spark={sparks.todo} onClick={() => setQs({ tab: 'todo', kind: '', sector: '', urgent: '' })}
        sub={overdueN || urgentN ? `超时 ${overdueN} · 严重 ${urgentN}` : '暂无超时事项'} />
      <Stat k="待处置预警" v={s ? cnt(s.alarmByStatus, 'open') : null} unit="条" icon="alert" tone="red" color={s && cnt(s.alarmByStatus, 'open') ? '#dc2626' : undefined}
        spark={sparks.alarm} onClick={() => go('/biz/work/alarms?status=open')} sub={s ? `AI 研判未关闭 ${cnt(s.activeBySource, 'ai')} 条` : '加载中…'} />
      <Stat k="近 30 天已办" v={c.done} icon="checkSq" tone="green" spark={sparks.done} onClick={() => setQs({ tab: 'done', kind: '', sector: '', urgent: '' })} sub={`我发起的 ${c.mine || 0} 项`} />
      <Stat k="未读消息" v={c.unread} icon="bell" tone="purple" spark={sparks.msg} color={c.unread ? '#7c3aed' : undefined}
        onClick={() => go('/biz/work/messages?unread=1')} sub="点击进入消息中心" />
    </div>

    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: 10, marginBottom: 14 }}>
      {WORK_DOMAINS.map(dm => {
        const val = d.domainCounts?.[dm.k] ?? '--'
        const [bg, fg] = TONE_BG[dm.tone] || TONE_BG.blue
        const hasAlert = dm.k === 'safety_redline' && typeof val === 'number' && val > 0
        return (
          <button
            key={dm.k}
            type="button"
            onClick={() => go(`/biz/work/command-hub?domain=${dm.k}`)}
            title={`进入全域待办指挥中心查看「${dm.n}」待办`}
            style={{
              display: 'flex', alignItems: 'center', gap: 10, padding: '10px 14px',
              background: '#fff', border: `1px solid ${hasAlert ? '#fecaca' : '#e2e8f0'}`,
              borderRadius: 10, cursor: 'pointer', textAlign: 'left',
              boxShadow: '0 1px 2px rgba(15,23,42,.03)',
            }}
          >
            <span style={{ width: 34, height: 34, borderRadius: 8, background: bg, color: fg, display: 'inline-flex', alignItems: 'center', justifyContent: 'center', flex: 'none' }}>
              <BizIcon n={dm.icon} s={17} />
            </span>
            <span style={{ minWidth: 0, flex: 1 }}>
              <div style={{ fontSize: 12, color: '#64748b', lineHeight: 1.3 }}>{dm.n}</div>
              <div style={{ fontSize: 18, fontWeight: 700, color: hasAlert ? '#dc2626' : '#0f172a', fontVariantNumeric: 'tabular-nums', lineHeight: 1.3 }}>
                {val}<span style={{ fontSize: 11, fontWeight: 400, color: '#94a3b8', marginLeft: 3 }}>项</span>
              </div>
            </span>
            <BizIcon n="chevRight" s={14} c="#94a3b8" />
          </button>
        )
      })}
    </div>

    <SectorHub todos={todo} />

    <div className="biz-work-grid">
      <Card flush title="待办与预警处置中心" icon="checkSq" ext={<Tabs value={tab} onChange={t => setQs({ tab: t, kind: '', sector: '', urgent: '' })} items={[
        { k: 'todo', n: '全部待办', c: c.todo }, { k: 'alarm', n: '预警处置', c: todo.filter(x => x.kind === 'alarm').length },
        { k: 'done', n: '已办' }, { k: 'mine', n: '我发起的', c: c.mine }]} />}>
        <div className="biz-todo-bar">
          {tab === 'todo' && <>
            <button type="button" className={'biz-chip-f' + (!kind && !urgent ? ' biz-on' : '')} onClick={() => setQs({ kind: '', urgent: '' })}>全部 <b>{c.todo || 0}</b></button>
            {kinds.map(([kk, n]) => <button type="button" key={kk} className={'biz-chip-f' + (kind === kk ? ' biz-on' : '')}
              onClick={() => setQs({ kind: kind === kk ? '' : kk })}>{kindName[kk] || kk} <b>{n}</b></button>)}
          </>}
          <button
            type="button"
            className={'biz-chip-f' + (urgent && isTodo ? ' biz-on' : '')}
            style={urgent && isTodo ? { background: '#fef2f2', borderColor: '#fca5a5', color: '#dc2626' } : undefined}
            onClick={() => isTodo
              ? setQs({ urgent: urgent ? '' : '1' })
              : setQs({ tab: 'todo', kind: '', sector: '', urgent: '1' })}
            title="一键快筛超期或高优待办"
          >
            超期/高优待办 <b>{urgentTodoN}</b>
          </button>
          {tab !== 'todo' && <span className="biz-muted" style={{ fontSize: 13 }}>共 {list.length} 项</span>}
          <span className="biz-sp" />
          <span className="biz-search"><BizIcon n="search" s={14} />
            <input className="biz-in" style={{ width: 200, height: 30 }} placeholder="筛选标题 / 内容" value={kw} onChange={e => setKw(e.target.value)} /></span>
          <Btn sm icon="file" disabled={!list.length} onClick={exportListCsv} title="导出当前筛选后的工作台列表（UTF-8 BOM，缺值显示 --）">导出当前列表 CSV</Btn>
          {menu('order') && <Btn sm kind="soft" icon="grid" onClick={() => go('/biz/work/board')}>工单看板</Btn>}
        </div>
        {(tab === 'alarm' || kind === 'alarm') && (
          <div className="bw-sector-chips" style={{ padding: '8px 18px' }}>
            <span className="bw-sector-lbl">来源板块：</span>
            <button type="button" className={'bw-sector-chip' + (!sector ? ' bw-on' : '')} onClick={() => setQs({ sector: '' })}>全部 <b>{src.length}</b></button>
            {ALARM_SECTORS.map(sc => {
              const n = src.filter(x => alarmMatchesSector(x, sc.key)).length
              return (
                <button type="button" key={sc.key} className={'bw-sector-chip' + (sector === sc.key ? ' bw-on' : '')}
                  onClick={() => setQs({ sector: sector === sc.key ? '' : sc.key })}>
                  <BizIcon n={sc.icon} s={12} /><span>{sc.label}</span><b>{n}</b>
                </button>
              )
            })}
          </div>
        )}
        {!list.length && <Empty text={kw || kind || sector || (urgent && isTodo) ? '没有符合筛选条件的事项' : isTodo ? '暂无待办，干得漂亮' : '暂无记录'} icon={isTodo ? 'checkCircle' : 'inbox'} />}
        {list.map(it => <div className="biz-todo-item" key={it.kind + it.id}>
          <KindIcon k={it.kind} />
          <div className="biz-todo-main" onClick={() => it.link && go(it.link)}>
            <div className="biz-todo-t"><span>{it.title}</span>
              {it.level > 0 && <AlarmLevelBadge level={it.level} compact />}
              {it.overdue && <Tag c="red">超时</Tag>}</div>
            <div className="biz-todo-s" style={{ display: 'flex', flexWrap: 'wrap', gap: 5, alignItems: 'center' }}>
              <Tag c={kindColor[it.kind] || 'gray'}>{kindName[it.kind] || it.kind}</Tag>
              {it.kind === 'alarm' && <SectorBadge alarm={it} />}
              <span>{it.status && <>{it.status} · </>}{it.sub}</span>
            </div>
          </div>
          <div className="biz-todo-side">
            {isTodo && it.kind === 'alarm' ? <AlarmSlaBadge alarm={{ ...it, createdAt: it.time }} now={nowTs} compact />
              : isTodo && it.kind === 'task' ? <SlaBadge dueAt={it.time} overdue={it.overdue} />
                : isTodo && it.overdue ? <SlaBadge overdue />
                  : <span className="biz-todo-time">{fmtT(it.time)}</span>}
            {it.kind === 'alarm' && isTodo ? <AlarmActs a={it} onDone={() => { st.reload(); stats.reload() }} />
              : it.link && <Btn sm kind={isTodo ? 'pri' : undefined} onClick={() => go(it.link)}>{isTodo ? (it.action || '去办理') : '查看'}</Btn>}
          </div>
        </div>)}
      </Card>

      <div>
        {quick.length > 0 && <Card title="常用快捷办理" icon="zap">
          <div className="biz-quick">{quick.map(([g, sub, ic, n, t]) => {
            const [bg, fg] = TONE_BG[t]
            return <div key={g + sub} className="biz-quick-it" onClick={() => go(`/biz/${g}/${sub}`)}>
              <span className="biz-quick-ic" style={{ background: bg, color: fg }}><BizIcon n={ic} s={20} /></span>{n}</div>
          })}</div>
        </Card>}
        {menu('order') && <Card title="工单概览" icon="wrench" ext={<Btn sm kind="link" onClick={() => go('/biz/work/board')}>看板 ›</Btn>}>
          {!s ? <Loading st={stats} /> : <div className="biz-quick">
            {[['draft', '待确认'], ['pending', '待接单'], ['processing', '处理中'], ['review', '待审核']].map(([kk, n]) =>
              <WoMini key={kk} n={n} v={cnt(s.woByStatus, kk)} onClick={() => go('/biz/work/board')} />)}
            <WoMini n="超时工单" v={s.woOverdue} over onClick={() => go('/biz/order/workorders?overdue=1')} />
            <WoMini n="AI 研判预警" v={cnt(s.activeBySource, 'ai')} ai onClick={() => go('/biz/work/alarms?status=active&source=ai')} />
          </div>}
        </Card>}
        <Card flush title="最新消息与通知" icon="bell" ext={<Btn sm kind="link" onClick={() => go('/biz/work/messages')}>全部 ›</Btn>}>
          {!(d.messages || []).length && <Empty text="暂无消息" icon="bell" />}
          {(d.messages || []).slice(0, 8).map(m => <div className={'biz-msg-item' + (m.readAt ? '' : ' biz-unread')} key={m.id} onClick={() => read(m)}>
            <i className="biz-msg-dot" />
            <div className="biz-msg-main">
              <div className="biz-msg-t">{m.kind && <Tag c={kindColor[m.kind] || 'gray'}>{kindName[m.kind] || m.kind}</Tag>}<span>{m.title}</span></div>
              <div className="biz-msg-s">{m.sender || '系统'}</div>
            </div>
            <span className="biz-msg-time">{fmtT(m.createdAt).slice(5)}</span>
          </div>)}
        </Card>
      </div>
    </div>
  </>
}

function WoMini({ n, v, over, ai, onClick }) {
  const color = over && v ? '#dc2626' : ai && v ? '#7c3aed' : undefined
  return <div className="biz-quick-it" style={{ height: 72, gap: 2 }} onClick={onClick}>
    <span style={{ font: '700 22px/1.2 var(--biz-num-font)', color }}>{v ?? '--'}</span><span className="biz-muted" style={{ fontSize: 12 }}>{n}</span></div>
}

function Messages() {
  const go = useNavigate()
  const [qs, setQs] = useQS()
  const kind = qs('kind'), unread = qs('unread') === '1'
  const [page, setPage] = useState(1)
  const size = 20
  const st = useLoad(() => biz.get('/work/messages', { kind, unread, page, size }), [kind, unread, page])
  const [run, busy] = useAct()
  const d = st.data
  const changed = () => { window.dispatchEvent(new Event('biz-msg-changed')); st.reload() }
  const open = async m => {
    if (!m.readAt) { await biz.post(`/work/messages/${m.id}/read`).catch(() => {}); changed() }
    if (m.link) go(m.link)
  }
  const kinds = d?.unreadByKind || []
  return <Card flush title={<>消息中心 {d?.unread ? <span className="biz-muted" style={{ fontWeight: 400, fontSize: 13 }}>未读 {d.unread}</span> : null}</>}
    ext={<>
      <Select value={kind} onChange={v => { setPage(1); setQs({ kind: v }) }} all="全部类型"
        options={Object.keys(kindName).map(k => ({ v: k, n: kindName[k] + (kinds.find(x => x.k === k)?.n ? `（未读 ${kinds.find(x => x.k === k).n}）` : '') }))} />
      <Btn kind={unread ? 'pri' : undefined} onClick={() => { setPage(1); setQs({ unread: unread ? '' : '1' }) }}>只看未读</Btn>
      <Btn disabled={busy || !d?.unread} onClick={() => run(() => biz.post('/work/messages/read-all'), '已全部标记为已读').then(r => r && changed())}>全部已读</Btn>
    </>}>
    {!d ? <Loading st={st} /> : <>
      {!d.list?.length && <Empty text="暂无消息" />}
      {(d.list || []).map(m => <div className="biz-list-item" key={m.id}>
        <KindTag k={m.kind} />
        <div className="biz-li-main">
          <div className="biz-li-title" onClick={() => open(m)}>{!m.readAt && <span className="biz-dot" />}{m.title}</div>
          <div className="biz-li-sub" style={{ whiteSpace: 'pre-wrap' }}>{m.content}</div>
        </div>
        <div className="biz-li-side">
          <span>{m.sender}</span><span>{fmtT(m.createdAt)}</span>
          <span>{m.readAt ? '已读' : <a onClick={() => run(() => biz.post(`/work/messages/${m.id}/read`)).then(r => r && changed())}>标为已读</a>}</span>
        </div>
      </div>)}
      <Pager page={page} size={size} total={d.total} onChange={setPage} />
    </>}
  </Card>
}
