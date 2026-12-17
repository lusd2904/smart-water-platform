// T22-1 我的工作 › 预警处置：预警列表（状态/来源/板块/级别/厂站/关键字筛选、分页）+ 研判详情（证据链、指标近 24h 曲线与限值）
// + 确认 / 关闭（原因选填）/ 生成工单（预填建单默认值，可直接派发）。接口 /api/biz/work/alarms*（ext_biz_work.go / ext_biz_cockpit_trace.go）。
// 深链：?status=open|ack|active|closed|all &source=ai|rule|video &sector=supply|drainage|wwtp|hydro|rural|vision &level=1|2|3 &plantId= &kw= &id=<预警ID> &from= &kind= &stationId=
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Chart } from '../../../components/ui'
import { biz, useLoad, useQS, useAct, useBiz, Card, Stat, Tag, Btn, Loading, Empty, Pager, Select, PlantSelect, Search, Modal, Field, Input, Area, Steps,
  askText, fmtT, fmtN, today, toast, prioName, woStatusColor, light, BizIcon } from '../kit'
import { exportCsv } from '../ReportMonthly'
import AgentSign from './AgentSign'
import F4Linkage, { f4WoDraft } from './F4Linkage'
import { ALARM_LEVELS, ALARM_SECTORS, AlarmLevelBadge, AlarmSlaBadge, SectorBadge, alarmLevelMeta, alarmMatchesSector, parseAlarmDeepLink, primaryAlarmSector, useAlarmClock } from './alarmMeta'
import './work.css'

const SRC = { ai: ['AI', 'blue'], rule: ['规则', 'orange'], video: ['视频', 'green'] }
const LVL = { 1: ['严重', 'red'], 2: ['重要', 'orange'], 3: ['一般', 'yellow'] }
const AST = { open: ['未处理', 'red'], ack: ['已确认', 'orange'], closed: ['已关闭', 'gray'] }
const EV = { metric: ['指标数据', 'chart'], model: ['AI 模型', 'bot'], doc: ['规程知识', 'book'], rule: ['规则引擎', 'settings'], video: ['视觉算法', 'video'] }
const STATUS_OPTS = [['open', '未处理'], ['ack', '已确认跟踪中'], ['active', '未关闭（全部）'], ['closed', '已关闭'], ['all', '全部状态']]
const WO_TYPES = ['维修', '巡检', '保养', '工艺调整', '安全', '养护', '溯源排查']
const QUICK_LEVELS = [
  ['1', '红 · L1 严重', '#ef4444', { background: '#fef2f2', borderColor: '#fca5a5', color: '#b91c1c' }],
  ['2', '橙 · L2 重要', '#f97316', { background: '#fff7ed', borderColor: '#fdba74', color: '#c2410c' }],
  ['3', '黄 · L3 一般', '#eab308', { background: '#fefce8', borderColor: '#fde047', color: '#a16207' }],
]

const SrcTag = ({ s }) => <Tag c={SRC[s]?.[1] || 'gray'}>{SRC[s]?.[0] || s}</Tag>
const LvTag = ({ l }) => <AlarmLevelBadge level={l} />
const AlarmSt = ({ s }) => <Tag c={AST[s]?.[1] || 'gray'}>{AST[s]?.[0] || s}</Tag>
const kv = (arr, k) => (arr || []).find(x => x.k === String(k))?.n || 0

function extractAlarmMetricInfo(a) {
  let evItems = []
  if (a?.evidence) {
    if (Array.isArray(a.evidence)) {
      evItems = a.evidence
    } else if (typeof a.evidence === 'string') {
      const s = a.evidence.trim()
      if (s.startsWith('[') || s.startsWith('{')) {
        try {
          const parsed = JSON.parse(s)
          evItems = Array.isArray(parsed) ? parsed : (parsed ? [parsed] : [])
        } catch {
          evItems = []
        }
      }
    } else if (typeof a.evidence === 'object') {
      evItems = [a.evidence]
    }
  }
  const picked = evItems.find(x => x && x.type === 'metric')
    || evItems.find(x => x && (x.latest != null || x.value != null || x.limit != null || x.name || x.ref))
    || null
  const unit = picked?.unit ? ` ${picked.unit}` : ''
  let metric = picked
    ? (picked.name && picked.ref && picked.name !== picked.ref ? `${picked.name}（${picked.ref}）` : (picked.name || picked.ref || picked.desc || ''))
    : ''
  let actual = picked?.latest ?? picked?.value ?? picked?.actual
  let limit = picked?.limit ?? picked?.threshold

  const content = String(a?.content || '')
  if ((actual == null || limit == null) && content) {
    const m = content.match(/(?:实测[值：:\s]*|值\s*)([-+]?\d+(?:\.\d+)?)\s*(?:超过|超|高于|低于|\/)?\s*(?:限值|阈值|标准)?[：:\s]*([-+]?\d+(?:\.\d+)?)?/)
    if (m) {
      if (actual == null && m[1] != null) actual = m[1]
      if (limit == null && m[2] != null) limit = m[2]
    }
  }
  if (!metric) {
    const mName = content.match(/(?:监测点(?:超限)?\s*([^\s，。,]+)|([^\s，。,]{2,20})(?:超标|超限|偏高|偏低|异常))/)
    metric = (mName?.[1] || mName?.[2] || a?.title || '--')
  }
  const actTxt = actual != null && actual !== '' ? `${actual}${unit}` : ''
  const limTxt = limit != null && limit !== '' ? `${limit}${unit}` : ''
  const reading = actTxt && limTxt ? `${actTxt} / ${limTxt}` : (actTxt || limTxt || '--')
  return { metric: metric || '--', reading }
}

async function fetchAllFilteredAlarms(params, totalHint) {
  const pageSize = 200
  const maxPages = Math.min(5, Math.max(1, Math.ceil((totalHint || pageSize) / pageSize)))
  const all = []
  for (let p = 1; p <= maxPages; p++) {
    const res = await biz.get('/work/alarms-enriched', { ...params, page: p, size: pageSize })
    const chunk = res?.list || []
    all.push(...chunk)
    if (chunk.length < pageSize || all.length >= (res?.total || all.length)) break
  }
  return all
}

export default function Alarms() {
  const [qs, setQs] = useQS()
  const deep = parseAlarmDeepLink(qs)
  const now = useAlarmClock(15_000)
  const status = deep.status
  const source = qs('source'), level = qs('level'), plantId = qs('plantId'), kw = qs('kw')
  const sector = deep.sector
  const page = +qs('page') || 1, size = 15
  const fetchSize = sector ? 100 : size
  const fetchPage = sector ? 1 : page

  const st = useLoad(() => biz.get('/work/alarms-enriched', {
    status: status === 'all' ? '' : status,
    source,
    level,
    plantId,
    kw,
    page: fetchPage,
    size: fetchSize,
  }), [status, source, level, plantId, kw, fetchPage, fetchSize])

  const [ver, setVer] = useState(0)
  const [exporting, setExporting] = useState(false)
  const targetRowRef = useRef(null)
  const d = st.data
  const rawList = d?.list || []

  const sectorCounts = useMemo(() => {
    const m = { '': rawList.length }
    ALARM_SECTORS.forEach(s => { m[s.key] = rawList.filter(a => alarmMatchesSector(a, s.key)).length })
    return m
  }, [rawList])

  const filteredList = useMemo(() => (
    sector ? rawList.filter(a => alarmMatchesSector(a, sector)) : rawList
  ), [rawList, sector])

  const list = useMemo(() => (
    sector ? filteredList.slice((page - 1) * size, page * size) : rawList
  ), [sector, filteredList, rawList, page, size])

  const totalCount = sector ? filteredList.length : (d?.total || 0)
  const deepId = deep.id ? String(deep.id) : ''
  const sel = deepId || (list[0] ? String(list[0].id) : '')
  const deepInList = deepId && list.some(a => String(a.id) === deepId)

  useEffect(() => {
    if (deepInList && targetRowRef.current) {
      targetRowRef.current.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
    }
  }, [deepInList, sel, page, sector])

  const f = patch => setQs({ ...patch, page: '', id: '', alarmId: '' })
  const clearDeep = () => setQs({ status: 'open', source: '', level: '', plantId: '', kw: '', sector: '', kind: '', stationId: '', scenario: '', id: '', alarmId: '', page: '' })
  const changed = () => { st.reload(); setVer(v => v + 1) }
  const activeSectorMeta = ALARM_SECTORS.find(s => s.key === sector)

  const exportAlarmsCsv = async () => {
    if (exporting) return
    let rows = filteredList
    const needFetchAll = (!sector && totalCount > filteredList.length) || (sector && (d?.total || 0) > rawList.length)
    if (needFetchAll) {
      setExporting(true)
      try {
        const all = await fetchAllFilteredAlarms({
          status: status === 'all' ? '' : status,
          source,
          level,
          plantId,
          kw,
        }, d?.total || totalCount)
        rows = sector ? all.filter(a => alarmMatchesSector(a, sector)) : all
      } catch (e) {
        toast.err((e?.message || '拉取全量筛选清单失败') + '，已改用当前页数据')
      } finally {
        setExporting(false)
      }
    }
    if (!rows.length) {
      toast.err('当前筛选条件下无可导出的预警')
      return
    }
    exportCsv(
      `预警处置清单_${today()}.csv`,
      ['预警ID', '级别', '标题', '类别', '板块', '来源', '站点', '触发指标', '实测/限值', '状态', '转工单编号', '触发时间'],
      rows.map(a => {
        const lvMeta = alarmLevelMeta(a.level)
        const { metric, reading } = extractAlarmMetricInfo(a)
        return [
          a.id ?? '--',
          a.level ? `${lvMeta.short} ${lvMeta.label}` : '--',
          a.title || '--',
          a.category || '--',
          primaryAlarmSector(a)?.label || '--',
          SRC[a.source]?.[0] || a.source || '--',
          a.plantName || (a.plantId ? `站点 #${a.plantId}` : '--'),
          metric || '--',
          reading || '--',
          AST[a.status]?.[1] || a.status || '--',
          a.woCode || (a.woId ? `#${a.woId}` : '--'),
          a.createdAt ? fmtT(a.createdAt, true) : '--',
        ]
      })
    )
    toast.ok(`已导出 ${rows.length} 条预警记录`)
  }

  return <>
    <div className="biz-stats">
      <Stat k="未处理预警" v={d ? kv(d.alarmByStatus, 'open') : null} unit="条" color="#dc2626" onClick={() => f({ status: 'open', source: '', level: '', sector: '' })} />
      <Stat k="其中 严重 / 重要" v={d ? `${kv(d.openByLevel, 1)} / ${kv(d.openByLevel, 2)}` : null} color="#ea580c" onClick={() => f({ status: 'open', source: '', level: '1', sector: '' })} />
      <Stat k="已确认跟踪中" v={d ? kv(d.alarmByStatus, 'ack') : null} unit="条" onClick={() => f({ status: 'ack', source: '', level: '', sector: '' })} />
      <Stat k="AI 研判预警（未关闭）" v={d ? kv(d.activeBySource, 'ai') : null} unit="条" color="#722ed1" onClick={() => f({ status: 'active', source: 'ai', level: '', sector: '' })} />
    </div>

    {deep.isDeep && (
      <div className="bw-deep-banner">
        <BizIcon n="compass" s={15} />
        <span>
          <b>驾驶舱深链定位</b>
          {deep.fromLabel && <> · 来源：<b>{deep.fromLabel}</b></>}
          {deep.kindLabel && <> · 场景：{deep.kindLabel}</>}
          {activeSectorMeta && <> · 板块：<Tag c={activeSectorMeta.color}>{activeSectorMeta.full}</Tag></>}
          {deep.stationId && <> · 站点 #{deep.stationId}</>}
          {deepId && <> · 定位预警 <b>#{deepId}</b>{deepInList ? '（已在左侧高亮）' : d ? '（未在当前列表页命中，右侧已直连研判）' : ''}</>}
        </span>
        <span className="biz-sp" />
        {deepId && !deepInList && (status !== 'all' || sector || source || level || plantId || kw) && (
          <Btn sm kind="pri" onClick={() => setQs({ status: 'all', sector: '', source: '', level: '', plantId: '', kw: '', page: '' })}>切换到全量列表定位</Btn>
        )}
        <Btn sm onClick={clearDeep}>重置筛选</Btn>
      </div>
    )}

    <div className="bw-split">
      <Card flush title="预警列表" ext={<>
        <Btn sm icon="file" loading={exporting} disabled={!totalCount && !filteredList.length} onClick={exportAlarmsCsv} title="导出当前筛选后的预警清单（UTF-8 BOM，缺值显示 --）">导出预警 CSV</Btn>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
      </>}>
        <div className="bw-bar">
          <Select value={status} onChange={v => f({ status: v })} options={STATUS_OPTS.map(([v, n]) => ({ v, n }))} />
          <Select value={source} onChange={v => f({ source: v })} all="全部来源" options={Object.entries(SRC).map(([v, [n]]) => ({ v, n }))} />
          <Select value={level} onChange={v => f({ level: v })} all="全部级别" options={Object.entries(LVL).map(([v, [n]]) => ({ v, n: `${ALARM_LEVELS[v].short} ${n}` }))} />
          <PlantSelect value={plantId} onChange={v => f({ plantId: v })} />
          <Search value={kw} onChange={v => f({ kw: v })} placeholder="标题/内容/类别" />
        </div>
        <div className="bw-sector-chips" aria-label="级别与状态快速过滤">
          <span className="bw-sector-lbl">级别快筛：</span>
          <button type="button" className={'bw-sector-chip' + (!level ? ' bw-on' : '')} onClick={() => f({ level: '' })}>
            全部级别
          </button>
          {QUICK_LEVELS.map(([lv, label, dotColor, toneStyle]) => {
            const on = String(level) === lv
            return (
              <button
                type="button"
                key={lv}
                className={'bw-sector-chip' + (on ? ' bw-on' : '')}
                style={on ? toneStyle : undefined}
                onClick={() => f({ level: on ? '' : lv })}
                title={`按${label}快速过滤`}
              >
                <i className="bw-lv-dot" style={{ background: dotColor }} />
                <span>{label}</span>
                {d && status === 'open' && <b>{kv(d.openByLevel, lv)}</b>}
              </button>
            )
          })}
          <span className="bw-sector-lbl" style={{ marginLeft: 6 }}>状态快筛：</span>
          {[
            ['active', '未关闭（全部）', d ? kv(d.alarmByStatus, 'open') + kv(d.alarmByStatus, 'ack') : null],
            ['open', '未处理', d ? kv(d.alarmByStatus, 'open') : null],
            ['ack', '已确认', d ? kv(d.alarmByStatus, 'ack') : null],
            ['all', '全部', null],
          ].map(([stKey, stLabel, cntVal]) => {
            const on = status === stKey
            return (
              <button
                type="button"
                key={stKey}
                className={'bw-sector-chip' + (on ? ' bw-on' : '')}
                onClick={() => f({ status: stKey })}
                title={`快速切换为${stLabel}`}
              >
                <span>{stLabel}</span>
                {cntVal != null && <b>{cntVal}</b>}
              </button>
            )
          })}
        </div>
        <div className="bw-sector-chips" aria-label="来源板块筛选">
          <span className="bw-sector-lbl">来源板块：</span>
          <button type="button" className={'bw-sector-chip' + (!sector ? ' bw-on' : '')} onClick={() => f({ sector: '', kind: '' })}>
            全部板块{d ? <b>{sector ? rawList.length : d.total}</b> : null}
          </button>
          {ALARM_SECTORS.map(s => (
            <button
              type="button"
              key={s.key}
              className={'bw-sector-chip' + (sector === s.key ? ' bw-on' : '')}
              onClick={() => f({ sector: sector === s.key ? '' : s.key, kind: '' })}
              title={`筛选${s.full}板块预警`}
            >
              <BizIcon n={s.icon} s={13} />
              <span>{s.label}</span>
              {d && <b>{sectorCounts[s.key] || 0}</b>}
            </button>
          ))}
        </div>
        {!d ? <Loading st={st} /> : <>
          {!list.length && <Empty text={sector ? `当前「${activeSectorMeta?.label || sector}」板块暂无匹配预警` : '暂无预警'} />}
          {list.map(a => {
            const isTarget = deepId && String(a.id) === deepId
            const isSel = String(a.id) === sel
            return (
              <div
                key={a.id}
                ref={isTarget ? targetRowRef : undefined}
                className={'biz-list-item bw-al' + (isSel ? ' bw-on' : '') + (isTarget ? ' bw-deep-target' : '')}
                onClick={() => setQs({ id: a.id })}
              >
                <span className={'bw-lv bw-lv' + a.level} />
                <div className="biz-li-main">
                  <div className="biz-li-title">
                    {isTarget && <span className="bw-deep-tag">深链定位</span>}
                    <span>{a.title}</span>
                  </div>
                  <div className="biz-li-sub" style={{ display: 'flex', flexWrap: 'wrap', gap: 5, alignItems: 'center', marginTop: 5 }}>
                    <LvTag l={a.level} />
                    <SectorBadge alarm={a} />
                    <SrcTag s={a.source} />
                    <span>{a.category} · {a.plantName}</span>
                    {a.woCode && <span>· 已建单 {a.woCode}{a.woStatus === 'done' ? '（已结案）' : ''}</span>}
                    {a.ackBy && a.status === 'ack' && <span>· 确认人 {a.ackBy}</span>}
                    {a.status === 'closed' && a.closer && <span>· 关闭人 {a.closer}{a.autoClosed ? '（自动消警）' : ''}</span>}
                  </div>
                </div>
                <div className="biz-li-side">
                  <AlarmSlaBadge alarm={a} now={now} compact />
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                    <AlarmSt s={a.status} />
                    <span>{fmtT(a.createdAt).slice(5)}</span>
                  </div>
                </div>
              </div>
            )
          })}
          <Pager page={page} size={size} total={totalCount} onChange={p => setQs({ page: p > 1 ? p : '' })} />
        </>}
      </Card>
      {sel ? <AlarmDetail key={sel + '-' + ver} id={sel} now={now} isDeepTarget={deepId === String(sel)} onChanged={changed} />
        : <Card title="预警研判与处置"><Empty text="请选择左侧预警" /></Card>}
    </div>
  </>
}

function AlarmDetail({ id, now, isDeepTarget, onChanged }) {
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
    <div className="bw-det-h">
      {isDeepTarget && <span className="bw-deep-tag">深链定位</span>}
      <LvTag l={a.level} />
      <SectorBadge alarm={a} />
      <span>{a.title}</span>
      <AlarmSlaBadge alarm={a} now={now} workorder={w} />
      {autoClosed && <Tag c="green">工单结案自动消警</Tag>}
    </div>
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
      <div><dt>来源</dt><dd><SrcTag s={a.source} /> <SectorBadge alarm={a} showVision={false} /></dd></div><div><dt>状态</dt><dd><AlarmSt s={a.status} /></dd></div>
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
  animation: false,
  animationDuration: 0,
  animationDurationUpdate: 0,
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
  const [errors, setErrors] = useState({})
  const set = k => v => {
    setF(o => ({ ...o, [k]: v }))
    if (errors[k]) setErrors(e => ({ ...e, [k]: '' }))
  }
  const [run, busy] = useAct()
  const names = (ns.data || []).map(x => typeof x === 'string' ? x : x.name)
  const types = WO_TYPES.includes(f.type) ? WO_TYPES : [f.type, ...WO_TYPES]
  const validate = () => {
    const next = {}
    if (!f.title.trim()) next.title = '请填写工单标题'
    else if ([...f.title.trim()].length > 120) next.title = '工单标题不超过 120 字'
    if (f.dueHours !== '' && (Number.isNaN(Number(f.dueHours)) || Number(f.dueHours) < 0 || Number(f.dueHours) > 8760)) {
      next.dueHours = '处理时限须在 0 ~ 8760 小时之间'
    }
    setErrors(next)
    return Object.keys(next).length === 0
  }
  const submit = () => {
    if (!validate()) return
    run(() => biz.post(`/work/alarm-traces/${a.id}/towo`, { ...f, title: f.title.trim(), priority: +f.priority, dueHours: +f.dueHours || 0 }),
      f.assignee ? `已生成工单并派发给 ${f.assignee}` : '已生成工单').then(r => r && onDone(r))
  }
  return <Modal title="由预警生成工单" width={620} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" disabled={busy} onClick={submit}>{f.assignee ? '生成并派发' : '生成工单'}</Btn></>}>
    <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
      生成后工单进入「待接单」，选了处理人即派发给他并发站内消息；未处理的预警自动置为「已确认」。{a.source === 'ai' && ' 该预警来自 AI 研判，请人工核实证据链后再派发。'}
    </div>
    {Object.values(errors).some(Boolean) && (
      <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>请先修正表单标注项后再提交。</div>
    )}
    <div className="biz-form">
      <Field label="标题" req full hint={errors.title ? <span className="biz-over">{errors.title}</span> : undefined}>
        <Input bad={!!errors.title} value={f.title} onChange={set('title')} placeholder="请输入处置工单标题" />
      </Field>
      <Field label="类型"><Select value={f.type} onChange={set('type')} options={types} /></Field>
      <Field label="优先级"><Select value={f.priority} onChange={set('priority')} options={[1, 2, 3].map(v => ({ v: String(v), n: `${ALARM_LEVELS[v].short} ${ALARM_LEVELS[v].label}（${prioName[v]}）` }))} /></Field>
      <Field label="处理人" hint="不选则待接单，由接单人承接"><Select value={f.assignee} onChange={set('assignee')} all="暂不指派" options={names} /></Field>
      <Field label="时限（小时）" hint={errors.dueHours ? <span className="biz-over">{errors.dueHours}</span> : '留空按流程配置'}>
        <Input type="number" min="0" bad={!!errors.dueHours} value={f.dueHours} onChange={set('dueHours')} />
      </Field>
      <Field label="内容" full><Area rows={5} value={f.content} onChange={set('content')} /></Field>
    </div>
  </Modal>
}
