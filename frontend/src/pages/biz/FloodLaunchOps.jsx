// 防汛启动、网格依据与签到统一使用 DR3 业务接口并记录审计。
import React, { useEffect, useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { http } from '../../api'
import {
  biz, useLoad, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Loading, Table, Field,
  Input, Area, Select, Drawer, Steps, fmtT, today,
} from './kit'
import { exportCsv, NUM_STYLE } from './ReportMonthly'

const STATUS = {
  draft: ['orange', '待确认'], confirmed: ['red', '已启动'],
  cancelled: ['gray', '已撤销'], closed: ['green', '已解除'],
}
const NEXT = {
  draft: [['confirmed', '确认启动', 'pri'], ['cancelled', '撤销', 'soft']],
  confirmed: [['closed', '解除预案', 'soft']],
}
const ts = value => value ? fmtT(value) : '--'
const csvVal = value => (value == null || value === '' ? '--' : value)
const archiveStatusLabel = status => (
  status === 'closed' ? '已解除（已归档）'
    : status === 'cancelled' ? '已撤销（已归档）'
      : status === 'confirmed' ? '已启动（响应中）'
        : status === 'draft' ? '待确认（未归档）'
          : csvVal(status)
)
const LEVEL = { 1: 'Ⅰ级', 2: 'Ⅱ级', 3: 'Ⅲ级', 4: 'Ⅳ级' }
const RESPONSE_GRADES = [
  {
    level: 1, code: 'Ⅰ级', label: 'Ⅰ级（红色）', tagColor: 'red', accent: '#dc2626', bg: '#fef2f2', border: '#fecaca',
    rain1h: 70, depthCm: 40, points: 15,
    triggerText: '1h 雨强 ≥ 70 mm，或积水 > 40 cm 易涝点 ≥ 15 处',
    action: '启动全市联动，集团总指挥坐镇，全员上岗',
  },
  {
    level: 2, code: 'Ⅱ级', label: 'Ⅱ级（橙色）', tagColor: 'orange', accent: '#ea580c', bg: '#fff7ed', border: '#fed7aa',
    rain1h: 50, depthCm: 27, points: 8,
    triggerText: '1h 雨强 ≥ 50 mm，或积水 > 27 cm 易涝点 ≥ 8 处',
    action: '全部雨水泵站满负荷运行，调蓄池放空迎峰，交通管制联动',
  },
  {
    level: 3, code: 'Ⅲ级', label: 'Ⅲ级（黄色）', tagColor: 'orange', accent: '#d97706', bg: '#fffbeb', border: '#fde68a',
    rain1h: 30, depthCm: 27, points: 3,
    triggerText: '1h 雨强 ≥ 30 mm，或积水 > 27 cm 易涝点 ≥ 3 处',
    action: '抢险队伍集结待命，移动泵车前置至高风险易涝点',
  },
  {
    level: 4, code: 'Ⅳ级', label: 'Ⅳ级（蓝色）', tagColor: 'blue', accent: '#1677ff', bg: '#eff6ff', border: '#bfdbfe',
    rain1h: 20, depthCm: 15, points: 3,
    triggerText: '1h 雨强 ≥ 20 mm，或积水 > 15 cm 易涝点 ≥ 3 处',
    action: '防汛值班到岗，巡查易涝点，泵站预降液位',
  },
]
const GRADE_BY_LEVEL = Object.fromEntries(RESPONSE_GRADES.map(item => [item.level, item]))

const t29fluPrefill = t29fluParams => ({
  level: ['1', '2', '3', '4'].includes(t29fluParams.get('level')) ? t29fluParams.get('level') : '4',
  reason: (t29fluParams.get('reason') || '').slice(0, 255),
  gridRunId: (t29fluParams.get('gridRunId') || '').slice(0, 64),
  rainMm: t29fluParams.get('rainMm') || '', hours: t29fluParams.get('hours') || '',
})
const t29fluSource = item => item?.isDemo ? '演示 / 不计考核' : ({ measured: '实测', estimated: '估算', seed: '演示', missing: '缺测' }[item?.source] || '缺测')

function buildLifecycleSteps(status) {
  if (status === 'cancelled') {
    return { items: [{ n: '创建草稿' }, { n: '网格核验' }, { n: '已撤销归档' }], cur: 3, finished: true }
  }
  const items = [{ n: '创建草稿' }, { n: '网格核验审签' }, { n: '确认启动响应' }, { n: '解除预案闭环' }]
  if (status === 'closed') return { items, cur: 4, finished: true }
  if (status === 'confirmed') return { items, cur: 2, finished: false }
  return { items, cur: 1, finished: false }
}

export default function FloodLaunchOps() {
  const [t29fluParams] = useSearchParams()
  const t29fluQuery = t29fluParams.toString()
  const [t29fluDraft, t29fluSetDraft] = useState(() => t29fluPrefill(t29fluParams))
  const [t29fluGridRequest, t29fluSetGridRequest] = useState(null)
  const [t29fluCheck, t29fluSetCheck] = useState({ deployId: '', eventId: '', qty: '', lng: '', lat: '' })
  const [auditBatch, setAuditBatch] = useState('')
  const [sessionEvents, setSessionEvents] = useState([])
  const [statusFilter, setStatusFilter] = useState('')
  const [deployStatusFilter, setDeployStatusFilter] = useState('')
  const plants = usePlants()
  const plantMap = useMemo(() => Object.fromEntries(plants.map(p => [String(p.id), p.shortName || p.name])), [plants])
  useEffect(() => {
    t29fluSetDraft(t29fluPrefill(new URLSearchParams(t29fluQuery)))
    t29fluSetGridRequest(null)
  }, [t29fluQuery])
  const { can, me } = useBiz()
  const allowed = can('safety.flood.edit')
  const canViewAudit = can('system.audit.view')
  const list = useLoad(() => biz.get('/drainage/flood/launches'), [])
  const t29fluOps = useLoad(() => biz.get('/drainage/flood/ops'), [])
  const t29fluGrid = useLoad(() => t29fluGridRequest ? biz.get('/drainage/flood/grid-result', t29fluGridRequest) : Promise.resolve(null), [t29fluGridRequest])
  const auditQuery = useLoad(() => canViewAudit ? biz.get('/system/audit', { kw: 'drainage/flood/launches', size: 50 }) : Promise.resolve(null), [canViewAudit])
  const [run, busy] = useAct()
  const rows = list.data || []
  const counts = rows.reduce((out, item) => { out[item.status] = (out[item.status] || 0) + 1; return out }, {})
  const t29fluDeploys = t29fluOps.data?.deploy?.items || []
  const t29fluDeploy = t29fluDeploys.find(item => String(item.id) === t29fluCheck.deployId)
  const t29fluEvents = (t29fluOps.data?.events?.items || []).filter(item => item.status !== 'drained' && t29fluDeploy && item.plantId === t29fluDeploy.plantId && (!t29fluDeploy.waterlogPointId || item.waterlogPointId === t29fluDeploy.waterlogPointId))
  const t29fluGridParams = { gridRunId: t29fluDraft.gridRunId.trim(), rainMm: Number(t29fluDraft.rainMm), hours: Number(t29fluDraft.hours) }
  const t29fluValidScenario = Number.isFinite(t29fluGridParams.rainMm) && t29fluGridParams.rainMm > 0 && t29fluGridParams.rainMm <= 300 && Number.isFinite(t29fluGridParams.hours) && t29fluGridParams.hours > 0 && t29fluGridParams.hours <= 24
  const t29fluGridCurrent = JSON.stringify(t29fluGridRequest) === JSON.stringify(t29fluGridParams)
  const t29fluCanCreate = allowed && t29fluValidScenario && t29fluDraft.reason.trim() && t29fluGridCurrent && !t29fluGrid.loading && !t29fluGrid.error && t29fluGrid.data?.canTriggerRealPlan
  const avgIntensity = t29fluValidScenario ? t29fluGridParams.rainMm / t29fluGridParams.hours : null
  const matchedGrade = useMemo(() => {
    if (avgIntensity == null) return null
    return RESPONSE_GRADES.find(g => avgIntensity >= g.rain1h) || null
  }, [avgIntensity])
  const selectedGrade = GRADE_BY_LEVEL[Number(t29fluDraft.level)] || GRADE_BY_LEVEL[4]
  const operatorName = me?.user?.name || me?.user?.username || '当前操作员'

  const recordSessionEvent = (batch, actionLabel, detailText) => {
    setSessionEvents(prev => [{
      id: Date.now() + '-' + Math.random(),
      batch, actionLabel, detailText, actor: operatorName, at: new Date().toISOString(),
    }, ...prev])
  }

  const t29fluEditDraft = (key, value) => {
    t29fluSetDraft(prev => ({ ...prev, [key]: value }))
    t29fluSetGridRequest(null)
  }
  const t29fluCreate = () => {
    if (busy || !t29fluCanCreate) return
    run(() => biz.post('/drainage/flood/launches', { level: Number(t29fluDraft.level), reason: t29fluDraft.reason.trim(), ...t29fluGridParams, gridRunId: t29fluGrid.data.runId }), '防汛启动草稿已创建')
      .then(res => {
        if (res) {
          if (res.batch) recordSessionEvent(res.batch, '创建启动草稿', `${LEVEL[Number(t29fluDraft.level)] || ''} · 网格 ${res.gridRunId || t29fluGrid.data.runId}`)
          list.reload(); t29fluGrid.reload()
          if (canViewAudit) auditQuery.reload()
        }
      })
  }
  const move = (item, status, label) => {
    if (!allowed || busy || list.loading || list.error || !NEXT[item.status]?.some(([next]) => next === status) || (status === 'confirmed' && item.isDemo)) return
    if (!window.confirm(item.batch + '：' + label + '？')) return
    run(() => http.patch('/biz/drainage/flood/launches/' + encodeURIComponent(item.batch), { status }), item.batch + ' · ' + label + '完成')
      .then(ok => {
        if (ok) {
          recordSessionEvent(item.batch, label, `${STATUS[item.status]?.[1] || item.status} → ${STATUS[status]?.[1] || status}`)
          list.reload()
          if (canViewAudit) auditQuery.reload()
        }
      })
  }
  const actions = item => (NEXT[item.status] || []).filter(([status]) => allowed && !(status === 'confirmed' && item.isDemo))
  const t29fluCoordsValid = (!t29fluCheck.lng && !t29fluCheck.lat) || (t29fluCheck.lng.trim() !== '' && t29fluCheck.lat.trim() !== '' && Number.isFinite(Number(t29fluCheck.lng)) && Number.isFinite(Number(t29fluCheck.lat)) && Math.abs(Number(t29fluCheck.lng)) <= 180 && Math.abs(Number(t29fluCheck.lat)) <= 90)
  const t29fluCanCheckIn = allowed && t29fluDeploy && t29fluEvents.some(item => String(item.id) === t29fluCheck.eventId) && Number(t29fluCheck.qty) > 0 && Number(t29fluCheck.qty) <= t29fluDeploy.assignedQty && t29fluCoordsValid && !t29fluOps.loading && !t29fluOps.error
  const t29fluCheckIn = () => {
    if (busy || !t29fluCanCheckIn) return
    const body = { eventId: Number(t29fluCheck.eventId), qty: Number(t29fluCheck.qty),
      ...(t29fluCheck.lng !== '' ? { lng: Number(t29fluCheck.lng), lat: Number(t29fluCheck.lat) } : {}) }
    run(() => biz.post('/drainage/flood/deploys/' + encodeURIComponent(t29fluCheck.deployId) + '/check-in', body), '布防签到已记录')
      .then(ok => { if (ok) { t29fluOps.reload(); t29fluSetCheck({ deployId: '', eventId: '', qty: '', lng: '', lat: '' }) } })
  }

  const auditItem = useMemo(() => rows.find(item => item.batch === auditBatch) || null, [rows, auditBatch])
  const serverAuditRows = useMemo(() => {
    const logs = auditQuery.data?.list || []
    if (!auditItem) return []
    return logs.filter(log => String(log.path || '').includes(auditItem.batch))
  }, [auditQuery.data, auditItem])

  const filteredRows = useMemo(() => {
    if (!statusFilter) return rows
    if (statusFilter === 'archived') return rows.filter(item => item.status === 'closed' || item.status === 'cancelled')
    return rows.filter(item => item.status === statusFilter)
  }, [rows, statusFilter])
  const deployStatusOptions = useMemo(() => Array.from(new Set(t29fluDeploys.map(item => item.status).filter(Boolean))), [t29fluDeploys])
  const filteredDeploys = useMemo(() => (
    deployStatusFilter ? t29fluDeploys.filter(item => item.status === deployStatusFilter) : t29fluDeploys
  ), [t29fluDeploys, deployStatusFilter])

  const exportLaunchesCsv = () => {
    if (!filteredRows.length) return
    exportCsv(
      `防汛应急响应启动记录_${today()}.csv`,
      ['启动单号', '响应等级', '启动时间', '涉及区域/厂站', '应签到', '已签到', '处置措施', '归档状态', '发起人', '启动依据', '网格场次', '来源'],
      filteredRows.map(item => {
        const grade = GRADE_BY_LEVEL[Number(item.level)]
        const evPlantIds = Array.from(new Set((item.evidence || []).map(ev => String(ev.plantId)).filter(Boolean)))
        const areaList = evPlantIds.map(pid => plantMap[pid] || `厂站 ${pid}`)
        const areaText = areaList.length
          ? `${item.plants ?? areaList.length} 座厂站（${areaList.join('、')}）`
          : (item.plants != null ? `${item.plants} 座厂站` : '--')
        const evPidSet = new Set(evPlantIds)
        const matchedDeploys = evPidSet.size ? t29fluDeploys.filter(d => evPidSet.has(String(d.plantId))) : t29fluDeploys
        const assignedTotal = matchedDeploys.reduce((sum, d) => sum + (Number(d.assignedQty) || 0), 0)
        const checkedTotal = matchedDeploys.reduce((sum, d) => sum + (Number(d.checkedInQty) || 0), 0)
        const checkedTeams = matchedDeploys.filter(d => d.checkedInAt || d.status === '已到岗' || d.status === '抽排中').length
        return [
          csvVal(item.batch),
          csvVal(grade?.label || LEVEL[item.level] || item.level),
          ts(item.createdAt),
          csvVal(areaText),
          matchedDeploys.length ? `${matchedDeploys.length} 队 / 应到 ${assignedTotal}` : '--',
          matchedDeploys.length ? `${checkedTeams} 队 / 已到 ${checkedTotal}` : '--',
          csvVal(grade?.action),
          archiveStatusLabel(item.status),
          csvVal(item.issuer),
          csvVal(item.reason),
          csvVal(item.gridRunId),
          t29fluSource(item),
        ]
      })
    )
  }

  const exportDeploysCsv = () => {
    if (!filteredDeploys.length) return
    const fallbackLaunch = rows.find(r => r.status === 'confirmed') || rows[0]
    exportCsv(
      `各厂站防汛值班点名签收明细_${today()}.csv`,
      ['响应等级', '启动时间', '涉及区域/厂站', '队伍/资源', '布防地点', '应签到', '已签到', '签收状态', '签到时间', '签到事件', '签到坐标', '处置措施', '归档状态'],
      filteredDeploys.map(item => {
        const relLaunch = rows.find(r => (r.evidence || []).some(ev => String(ev.plantId) === String(item.plantId))) || fallbackLaunch
        const relGrade = relLaunch ? GRADE_BY_LEVEL[Number(relLaunch.level)] : null
        return [
          csvVal(relGrade?.label || (relLaunch ? (LEVEL[relLaunch.level] || relLaunch.level) : '')),
          relLaunch ? ts(relLaunch.createdAt) : '--',
          csvVal(plantMap[String(item.plantId)] || (item.plantId ? `厂站 ${item.plantId}` : '')),
          csvVal(item.resourceName),
          csvVal(item.targetPointName),
          item.assignedQty != null ? String(item.assignedQty) : '--',
          item.checkedInQty != null ? String(item.checkedInQty) : '--',
          csvVal(item.status),
          ts(item.checkedInAt),
          item.eventId ? String(item.eventId) : '--',
          item.location?.source === 'measured' ? `${item.location.lng}, ${item.location.lat}` : '缺测',
          csvVal(relGrade?.action),
          relLaunch ? archiveStatusLabel(relLaunch.status) : '--',
        ]
      })
    )
  }

  return <>
    <div className="biz-stats">
      <Stat k="启动单总数" v={list.data ? rows.length : null} unit="单" onClick={() => setStatusFilter('')} />
      <Stat k="待确认" v={list.data ? counts.draft || 0 : null} unit="单" onClick={() => setStatusFilter(s => s === 'draft' ? '' : 'draft')} />
      <Stat k="已启动" v={list.data ? counts.confirmed || 0 : null} unit="单" color={counts.confirmed ? '#dc2626' : undefined} onClick={() => setStatusFilter(s => s === 'confirmed' ? '' : 'confirmed')} />
      <Stat k="已解除 / 撤销" v={list.data ? (counts.closed || 0) + (counts.cancelled || 0) : null} unit="单" onClick={() => setStatusFilter(s => s === 'archived' ? '' : 'archived')} />
    </div>

    <Card title="应急响应分级（Ⅰ / Ⅱ / Ⅲ / Ⅳ 级）响应条件对比" sub="雨强达到阈值或积水超深易涝点数达到阈值即触发对应级别（就高判定）；点击等级卡可切换拟启动级别">
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10 }}>
        {RESPONSE_GRADES.map(grade => {
          const isSelected = String(grade.level) === String(t29fluDraft.level)
          const isMatched = matchedGrade?.level === grade.level
          return (
            <div key={grade.level}
              onClick={() => allowed && !busy && t29fluEditDraft('level', String(grade.level))}
              style={{
                padding: '10px 12px',
                borderRadius: 10,
                border: isSelected ? `2px solid ${grade.accent}` : `1px solid ${grade.border}`,
                background: isSelected ? grade.bg : '#fff',
                cursor: allowed && !busy ? 'pointer' : 'default',
                display: 'flex', flexDirection: 'column', gap: 6,
              }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, flexWrap: 'wrap' }}>
                <Tag c={grade.tagColor} dot>{grade.label}</Tag>
                <div style={{ display: 'flex', gap: 4 }}>
                  {isMatched && <Tag c="purple">雨强匹配</Tag>}
                  {isSelected && <Tag c="blue">当前选择</Tag>}
                </div>
              </div>
              <div style={{ fontSize: 12, color: '#334155' }}>
                <div><b>1h 雨强：</b>≥ {grade.rain1h} mm</div>
                <div><b>积水条件：</b>&gt; {grade.depthCm} cm 且 ≥ {grade.points} 处</div>
              </div>
              <div style={{ fontSize: 12, color: '#475569', lineHeight: 1.5, borderTop: '1px dashed #e2e8f0', paddingTop: 6 }}>
                <b>联动要求：</b>{grade.action}
              </div>
            </div>
          )
        })}
      </div>
      {avgIntensity != null && (
        <div className="biz-alert" style={{ marginTop: 10, marginBottom: 0 }}>
          <b>当前情景对比：</b>累计降雨 {t29fluGridParams.rainMm} mm / {t29fluGridParams.hours} h（平均雨强 <b>{avgIntensity.toFixed(1)} mm/h</b>），
          按雨强阈值对应 {matchedGrade ? <Tag c={matchedGrade.tagColor} dot>{matchedGrade.label}</Tag> : <Tag c="gray">未达 Ⅳ 级雨强阈值（&lt; 20 mm/h）</Tag>}；
          当前拟申请 <Tag c={selectedGrade.tagColor} dot>{selectedGrade.label}</Tag>（{selectedGrade.triggerText}）。
        </div>
      )}
    </Card>

    <Card title="新建防汛启动单" sub="建议参数已预填，请核实网格依据后创建草稿">
      <fieldset disabled={!allowed || busy} style={{ border: 0, padding: 0, margin: 0 }}>
        <div className="biz-form">
          <Field label="响应级别" req hint={selectedGrade.action}><Select value={t29fluDraft.level} onChange={value => t29fluEditDraft('level', value)} options={Object.entries(LEVEL).map(([v, n]) => ({ v, n: GRADE_BY_LEVEL[Number(v)]?.label || n }))} /></Field>
          <Field label="网格场次" hint="留空时读取当前范围同降雨情景的最新结果"><Input maxLength={64} value={t29fluDraft.gridRunId} onChange={value => t29fluEditDraft('gridRunId', value)} /></Field>
          <Field label="累计降雨量（mm）" req><Input type="number" min="0.01" max="300" step="any" value={t29fluDraft.rainMm} onChange={value => t29fluEditDraft('rainMm', value)} /></Field>
          <Field label="降雨历时（h）" req><Input type="number" min="0.01" max="24" step="any" value={t29fluDraft.hours} onChange={value => t29fluEditDraft('hours', value)} /></Field>
          <Field label="启动原因" req full><Area maxLength={255} value={t29fluDraft.reason} onChange={value => t29fluEditDraft('reason', value)} /></Field>
        </div>
        <div style={{ display: 'flex', gap: 8, marginTop: 12 }}>
          <Btn disabled={!t29fluValidScenario} onClick={() => t29fluSetGridRequest({ ...t29fluGridParams })}>核验网格依据</Btn>
          <Btn kind="pri" loading={busy} disabled={!t29fluCanCreate} onClick={t29fluCreate}>创建启动草稿</Btn>
        </div>
      </fieldset>
      {t29fluGridRequest && (t29fluGrid.error ? <div className="biz-alert biz-err">核验失败：{t29fluGrid.error}</div> : t29fluGrid.loading ? <Loading st={t29fluGrid} /> : t29fluGrid.data && <div className={'biz-alert ' + (t29fluGrid.data.canTriggerRealPlan ? 'biz-ok' : 'biz-warn')} style={{ marginTop: 12 }}>
        网格：{t29fluGrid.data.runId || '--'} · {t29fluSource(t29fluGrid.data)} · {ts(t29fluGrid.data.asOf)} · 分辨率 {t29fluGrid.data.resolutionM ?? '--'} m · {t29fluGrid.data.cells?.length || 0} 格
        <div>{t29fluGrid.data.canTriggerRealPlan ? '网格已校准，可申请真实预案；确认时会再次核验。' : t29fluGrid.data.degradationReason || '网格不可用于真实预案。'}</div>
      </div>)}
      <div className="biz-muted" style={{ marginTop: 8 }}>只有当前范围完整、实测、已校准且未降级的有效网格可创建启动单；演示和缺测建议不能创建真实预案。</div>
    </Card>
    {list.data && list.error && <div className="biz-alert biz-err">刷新失败：{list.error}，请刷新后办理。</div>}
    <Card flush title="防汛预案启动单" sub="确认、撤销与解除；点击行或「审计轨迹」可查看完整审签与网格留痕" ext={<>
      <Select value={statusFilter} onChange={setStatusFilter} all="全部状态" options={[
        { v: 'draft', n: '待确认' },
        { v: 'confirmed', n: '已启动' },
        { v: 'closed', n: '已解除' },
        { v: 'cancelled', n: '已撤销' },
        { v: 'archived', n: '已解除 / 撤销' },
      ]} />
      <Btn sm icon="file" disabled={!filteredRows.length} onClick={exportLaunchesCsv}>导出 CSV</Btn>
      <Btn sm loading={list.loading} disabled={busy} onClick={list.reload}>刷新</Btn>
    </>}>
      {!list.data ? <Loading st={list} /> : <Table rows={filteredRows} rowKey="batch" selected={auditBatch || undefined} onRow={item => setAuditBatch(item.batch)} columns={[
        { k: 'batch', t: '启动单号', w: 185, r: item => <div style={NUM_STYLE}><b>{item.batch}</b></div> },
        { k: 'plants', t: '涉及厂站', num: true, w: 92, r: item => <span style={NUM_STYLE}>{item.plants ?? '--'} 座</span> },
        { k: 'level', t: '响应级别', w: 116, r: item => {
          const g = GRADE_BY_LEVEL[Number(item.level)]
          return <Tag c={g?.tagColor || 'gray'} dot>{g?.label || LEVEL[item.level] || item.level}</Tag>
        } },
        { k: 'status', t: '状态', w: 100, r: item => <Tag c={STATUS[item.status]?.[0] || 'gray'} dot>{STATUS[item.status]?.[1] || item.status}</Tag> },
        { k: 'auditTrace', t: '启动 / 解除审计痕迹', w: 230, r: item => (
          <div style={{ fontSize: 12, lineHeight: 1.55 }}>
            <div><b>发起：</b>{item.issuer || '--'} · <span style={NUM_STYLE}>{ts(item.createdAt)}</span></div>
            <div className="biz-muted">
              <b>环节：</b>{item.status === 'draft' ? '待审签确认（未启动）'
                : item.status === 'confirmed' ? '已核验启动并处于响应中'
                  : item.status === 'closed' ? '已完成响应并解除预案'
                    : '草稿已撤销归档'}
            </div>
          </div>
        ) },
        { k: 'reason', t: '建议依据', r: item => item.reason || '--' },
        { k: 'evidence', t: '网格证据', r: item => <div><Tag c={item.isDemo ? 'orange' : 'blue'}>{t29fluSource(item)}</Tag>{(item.evidence || []).map(evidence => <div key={evidence.plantId} style={{ fontSize: 12, ...NUM_STYLE }}>{plantMap[String(evidence.plantId)] || `厂站 ${evidence.plantId}`} · {evidence.gridRunId} · {evidence.rainMm}mm / {evidence.hours}h · {ts(evidence.asOf)}</div>)}{!item.evidence?.length && <div className="biz-muted" style={{ fontSize: 12 }}>缺少真实网格证据，不能确认</div>}</div> },
        { k: 'op', t: '办理', w: 220, r: item => <span style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }} onClick={event => event.stopPropagation()}>
          <Btn sm onClick={() => setAuditBatch(item.batch)}>审计轨迹</Btn>
          {actions(item).map(([status, label, kind]) => <Btn key={status} sm kind={kind} disabled={busy || list.loading || !!list.error} onClick={() => move(item, status, label)}>{label}</Btn>)}
        </span> },
      ]} empty="暂无防汛启动单" />}
    </Card>
    <Card title="布防事件签到" sub="坐标仅记录本次人工签到，演示布防不计考核" ext={<>
      <Select value={deployStatusFilter} onChange={setDeployStatusFilter} all="全部签收状态" options={deployStatusOptions} />
      <Btn sm icon="file" disabled={!filteredDeploys.length} onClick={exportDeploysCsv}>导出 CSV</Btn>
      <Btn sm loading={t29fluOps.loading} disabled={busy} onClick={t29fluOps.reload}>刷新</Btn>
    </>}>
      {!t29fluOps.data ? <Loading st={t29fluOps} /> : <>
        {t29fluOps.error && <div className="biz-alert biz-err">刷新失败：{t29fluOps.error}</div>}
        <fieldset disabled={!allowed || busy || t29fluOps.loading || !!t29fluOps.error} style={{ border: 0, padding: 0, margin: 0 }}>
          <div className="biz-form">
            <Field label="布防任务" req><Select all="选择布防任务" value={t29fluCheck.deployId} options={t29fluDeploys.map(item => ({ v: String(item.id), n: item.resourceName + ' · ' + item.targetPointName + '（演示）' }))} onChange={value => t29fluSetCheck({ deployId: value, eventId: '', qty: '', lng: '', lat: '' })} /></Field>
            <Field label="关联积水事件" req><Select all="选择同厂站及易涝点的未结束事件" value={t29fluCheck.eventId} options={t29fluEvents.map(item => ({ v: String(item.id), n: item.code + ' · ' + item.pointName }))} onChange={value => t29fluSetCheck(prev => ({ ...prev, eventId: value }))} /></Field>
            <Field label="到岗数量" req hint={'布防数量：' + (t29fluDeploy?.assignedQty ?? '--')}><Input type="number" min="0.01" step="any" max={t29fluDeploy?.assignedQty} value={t29fluCheck.qty} onChange={value => t29fluSetCheck(prev => ({ ...prev, qty: value }))} /></Field>
            <Field label="本次签到经度（选填）"><Input type="number" min="-180" max="180" step="any" value={t29fluCheck.lng} onChange={value => t29fluSetCheck(prev => ({ ...prev, lng: value }))} /></Field>
            <Field label="本次签到纬度（选填）" hint="经纬度须同时填写；不填则位置为缺测"><Input type="number" min="-90" max="90" step="any" value={t29fluCheck.lat} onChange={value => t29fluSetCheck(prev => ({ ...prev, lat: value }))} /></Field>
          </div>
          <Btn kind="pri" loading={busy} disabled={!t29fluCanCheckIn} onClick={t29fluCheckIn}>记录布防签到</Btn>
        </fieldset>
        <Table rows={filteredDeploys} columns={[
          { k: 'plantId', t: '厂站', r: item => plantMap[String(item.plantId)] || (item.plantId ? `厂站 ${item.plantId}` : '--') },
          { k: 'resourceName', t: '队伍 / 资源' }, { k: 'targetPointName', t: '布防地点' },
          { k: 'assignedQty', t: '布防数量', num: true, r: item => <span style={NUM_STYLE}>{item.assignedQty ?? '--'}</span> },
          { k: 'checkedInQty', t: '本次到岗数量', num: true, r: item => <span style={NUM_STYLE}>{item.checkedInQty ?? '--'}</span> },
          { k: 'status', t: '签收状态', r: item => <Tag c={item.status === '已到岗' || item.status === '抽排中' ? 'green' : 'orange'} dot>{item.status || '--'}</Tag> },
          { k: 'eventId', t: '签到事件', num: true, r: item => <span style={NUM_STYLE}>{item.eventId || '--'}</span> },
          { k: 'checkedInAt', t: '签到时间', r: item => <span style={NUM_STYLE}>{ts(item.checkedInAt)}</span> },
          { k: 'location', t: '本次签到位置', r: item => <span style={NUM_STYLE}>{item.location?.source === 'measured' ? item.location.lng + ', ' + item.location.lat : '缺测'}</span> },
          { k: 'source', t: '来源', r: item => t29fluSource(item) },
        ]} empty="当前范围暂无布防任务" />
      </>}
    </Card>
    {!allowed && <div className="biz-alert biz-warn" style={{ marginTop: 12 }}>新建、办理与签到需要 safety.flood.edit 权限。</div>}
    <div className="biz-muted" style={{ marginTop: 8 }}>驾驶舱提供建议与业务入口，启动单在此创建并办理。</div>

    {auditItem && <Drawer title={`启动单审计轨迹：${auditItem.batch}`} sub={GRADE_BY_LEVEL[Number(auditItem.level)]?.label || LEVEL[auditItem.level]} width={700} onClose={() => setAuditBatch('')} footer={<>
      {actions(auditItem).map(([status, label, kind]) => (
        <Btn key={status} kind={kind} disabled={busy || list.loading || !!list.error} onClick={() => move(auditItem, status, label)}>{label}</Btn>
      ))}
      <Btn onClick={() => setAuditBatch('')}>关闭</Btn>
    </>}>
      <Steps {...buildLifecycleSteps(auditItem.status)} />
      <dl className="biz-desc">
        <div><dt>启动单号</dt><dd><b>{auditItem.batch}</b></dd></div>
        <div><dt>当前状态</dt><dd><Tag c={STATUS[auditItem.status]?.[0] || 'gray'} dot>{STATUS[auditItem.status]?.[1] || auditItem.status}</Tag></dd></div>
        <div><dt>响应级别</dt><dd><Tag c={GRADE_BY_LEVEL[Number(auditItem.level)]?.tagColor || 'gray'} dot>{GRADE_BY_LEVEL[Number(auditItem.level)]?.label || LEVEL[auditItem.level]}</Tag></dd></div>
        <div><dt>发起人</dt><dd>{auditItem.issuer || '--'}</dd></div>
        <div><dt>创建时间</dt><dd>{ts(auditItem.createdAt)}</dd></div>
        <div><dt>证据时刻</dt><dd>{ts(auditItem.asOf)}（<Tag c={auditItem.isDemo ? 'orange' : 'blue'}>{t29fluSource(auditItem)}</Tag>）</dd></div>
        <div><dt>网格场次</dt><dd>{auditItem.gridRunId || '--'}</dd></div>
        <div><dt>覆盖厂站</dt><dd>{auditItem.plants ?? '--'} 座</dd></div>
        <div className="biz-full"><dt>分级触发条件</dt><dd>{GRADE_BY_LEVEL[Number(auditItem.level)]?.triggerText || '--'}；处置要求：{GRADE_BY_LEVEL[Number(auditItem.level)]?.action || '--'}</dd></div>
        <div className="biz-full"><dt>启动原因</dt><dd>{auditItem.reason || '--'}</dd></div>
      </dl>

      <h4 style={{ margin: '14px 0 8px' }}>分厂站网格证据留痕</h4>
      <Table rowKey="plantId" rows={auditItem.evidence || []} empty="无真实网格证据（演示场次禁止确认启动）" columns={[
        { k: 'plantId', t: '厂站 ID', num: true, w: 90, r: ev => <span style={NUM_STYLE}>{ev.plantId ?? '--'}</span> },
        { k: 'gridRunId', t: '网格场次' },
        { k: 'rain', t: '降雨情景', num: true, r: ev => <span style={NUM_STYLE}>{ev.rainMm} mm / {ev.hours} h</span> },
        { k: 'source', t: '来源', r: ev => <Tag c={ev.isDemo ? 'orange' : 'blue'}>{t29fluSource(ev)}</Tag> },
        { k: 'asOf', t: '计算时刻', r: ev => <span style={NUM_STYLE}>{ts(ev.asOf)}</span> },
      ]} />

      <h4 style={{ margin: '16px 0 8px' }}>启动 / 解除审计时间线</h4>
      <div className="biz-timeline">
        <div className="biz-tl-item">
          <div className="biz-tl-hd">
            <Tag c="blue">发起草稿</Tag> · {auditItem.issuer || '--'}
            <span>{ts(auditItem.createdAt)}</span>
          </div>
          <div className="biz-tl-bd">创建 {GRADE_BY_LEVEL[Number(auditItem.level)]?.label || LEVEL[auditItem.level]} 启动草稿；依据：{auditItem.reason || '--'}</div>
        </div>
        <div className="biz-tl-item">
          <div className="biz-tl-hd">
            <Tag c={auditItem.evidence?.length && !auditItem.isDemo ? 'green' : 'orange'}>网格证据核验</Tag>
            <span>{ts(auditItem.asOf)}</span>
          </div>
          <div className="biz-tl-bd">
            {auditItem.evidence?.length
              ? `已关联 ${auditItem.evidence.length} 条厂站网格证据（场次 ${auditItem.gridRunId || '--'}，来源：${t29fluSource(auditItem)}）`
              : '未绑定有效实测网格证据，系统禁止确认启动真实预案'}
          </div>
        </div>
        {sessionEvents.filter(ev => ev.batch === auditItem.batch).map(ev => (
          <div className="biz-tl-item" key={ev.id}>
            <div className="biz-tl-hd">
              <Tag c="purple">{ev.actionLabel}</Tag> · {ev.actor}
              <span>{ts(ev.at)}</span>
            </div>
            <div className="biz-tl-bd">本次会话办理记录：{ev.detailText}</div>
          </div>
        ))}
        {serverAuditRows.map(log => (
          <div className="biz-tl-item" key={log.id}>
            <div className="biz-tl-hd">
              <Tag c={log.status < 400 ? 'green' : 'red'}>{log.action || log.method}</Tag> · {log.name || log.username || '--'}
              <span>{ts(log.ts)}</span>
            </div>
            <div className="biz-tl-bd">{log.method} {log.path}（HTTP {log.status}）</div>
          </div>
        ))}
        <div className="biz-tl-item">
          <div className="biz-tl-hd">
            <Tag c={STATUS[auditItem.status]?.[0] || 'gray'} dot>{STATUS[auditItem.status]?.[1] || auditItem.status}</Tag>
            <span>当前终态/节点</span>
          </div>
          <div className="biz-tl-bd">
            {auditItem.status === 'draft' && '等待具有 safety.flood.edit 权限的负责人核验网格证据后确认启动或撤销。'}
            {auditItem.status === 'confirmed' && '预案已正式启动，处于应急响应阶段；汛情缓解后请在此办理「解除预案」。'}
            {auditItem.status === 'closed' && '预案已正式解除，应急响应流程已闭环归档。'}
            {auditItem.status === 'cancelled' && '启动草稿已撤销，未进入应急响应。'}
          </div>
        </div>
      </div>
      {!canViewAudit && (
        <div className="biz-muted" style={{ fontSize: 12, marginTop: 4 }}>
          提示：完整服务端操作流水（/biz/system/audit）需具备 system.audit.view 权限；以上已展示启动单发起、网格证据与状态节点留痕。
        </div>
      )}
    </Drawer>}
  </>
}
