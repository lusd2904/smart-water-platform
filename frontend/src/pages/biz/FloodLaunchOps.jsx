// 防汛启动、网格依据与签到统一使用 DR3 业务接口并记录审计。
import React, { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { http } from '../../api'
import { biz, useLoad, useAct, useBiz, Card, Stat, Tag, Btn, Loading, Table, Field, Input, Area, Select, fmtT } from './kit'

const STATUS = {
  draft: ['orange', '待确认'], confirmed: ['red', '已启动'],
  cancelled: ['gray', '已撤销'], closed: ['green', '已解除'],
}
const NEXT = {
  draft: [['confirmed', '确认启动', 'pri'], ['cancelled', '撤销', 'soft']],
  confirmed: [['closed', '解除预案', 'soft']],
}
const ts = value => value ? fmtT(value) : '--'
const LEVEL = { 1: 'Ⅰ级', 2: 'Ⅱ级', 3: 'Ⅲ级', 4: 'Ⅳ级' }
const t29fluPrefill = t29fluParams => ({
  level: ['1', '2', '3', '4'].includes(t29fluParams.get('level')) ? t29fluParams.get('level') : '4',
  reason: (t29fluParams.get('reason') || '').slice(0, 255),
  gridRunId: (t29fluParams.get('gridRunId') || '').slice(0, 64),
  rainMm: t29fluParams.get('rainMm') || '', hours: t29fluParams.get('hours') || '',
})
const t29fluSource = item => item?.isDemo ? '演示 / 不计考核' : ({ measured: '实测', estimated: '估算', seed: '演示', missing: '缺测' }[item?.source] || '缺测')

export default function FloodLaunchOps() {
  const [t29fluParams] = useSearchParams()
  const t29fluQuery = t29fluParams.toString()
  const [t29fluDraft, t29fluSetDraft] = useState(() => t29fluPrefill(t29fluParams))
  const [t29fluGridRequest, t29fluSetGridRequest] = useState(null)
  const [t29fluCheck, t29fluSetCheck] = useState({ deployId: '', eventId: '', qty: '', lng: '', lat: '' })
  useEffect(() => {
    t29fluSetDraft(t29fluPrefill(new URLSearchParams(t29fluQuery)))
    t29fluSetGridRequest(null)
  }, [t29fluQuery])
  const list = useLoad(() => biz.get('/drainage/flood/launches'), [])
  const t29fluOps = useLoad(() => biz.get('/drainage/flood/ops'), [])
  const t29fluGrid = useLoad(() => t29fluGridRequest ? biz.get('/drainage/flood/grid-result', t29fluGridRequest) : Promise.resolve(null), [t29fluGridRequest])
  const [run, busy] = useAct()
  const { can } = useBiz()
  const allowed = can('safety.flood.edit')
  const rows = list.data || []
  const counts = rows.reduce((out, item) => { out[item.status] = (out[item.status] || 0) + 1; return out }, {})
  const t29fluDeploys = t29fluOps.data?.deploy?.items || []
  const t29fluDeploy = t29fluDeploys.find(item => String(item.id) === t29fluCheck.deployId)
  const t29fluEvents = (t29fluOps.data?.events?.items || []).filter(item => item.status !== 'drained' && t29fluDeploy && item.plantId === t29fluDeploy.plantId && (!t29fluDeploy.waterlogPointId || item.waterlogPointId === t29fluDeploy.waterlogPointId))
  const t29fluGridParams = { gridRunId: t29fluDraft.gridRunId.trim(), rainMm: Number(t29fluDraft.rainMm), hours: Number(t29fluDraft.hours) }
  const t29fluValidScenario = Number.isFinite(t29fluGridParams.rainMm) && t29fluGridParams.rainMm > 0 && t29fluGridParams.rainMm <= 300 && Number.isFinite(t29fluGridParams.hours) && t29fluGridParams.hours > 0 && t29fluGridParams.hours <= 24
  const t29fluGridCurrent = JSON.stringify(t29fluGridRequest) === JSON.stringify(t29fluGridParams)
  const t29fluCanCreate = allowed && t29fluValidScenario && t29fluDraft.reason.trim() && t29fluGridCurrent && !t29fluGrid.loading && !t29fluGrid.error && t29fluGrid.data?.canTriggerRealPlan
  const t29fluEditDraft = (key, value) => {
    t29fluSetDraft(prev => ({ ...prev, [key]: value }))
    t29fluSetGridRequest(null)
  }
  const t29fluCreate = () => {
    if (busy || !t29fluCanCreate) return
    run(() => biz.post('/drainage/flood/launches', { level: Number(t29fluDraft.level), reason: t29fluDraft.reason.trim(), ...t29fluGridParams, gridRunId: t29fluGrid.data.runId }), '防汛启动草稿已创建')
      .then(ok => { if (ok) { list.reload(); t29fluGrid.reload() } })
  }
  const move = (item, status, label) => {
    if (!allowed || busy || list.loading || list.error || !NEXT[item.status]?.some(([next]) => next === status) || (status === 'confirmed' && item.isDemo)) return
    if (!window.confirm(item.batch + '：' + label + '？')) return
    run(() => http.patch('/biz/drainage/flood/launches/' + encodeURIComponent(item.batch), { status }), item.batch + ' · ' + label + '完成')
      .then(ok => ok && list.reload())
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

  return <>
    <div className="biz-stats">
      <Stat k="启动单总数" v={list.data ? rows.length : null} unit="单" />
      <Stat k="待确认" v={list.data ? counts.draft || 0 : null} unit="单" />
      <Stat k="已启动" v={list.data ? counts.confirmed || 0 : null} unit="单" color={counts.confirmed ? '#dc2626' : undefined} />
      <Stat k="已解除 / 撤销" v={list.data ? (counts.closed || 0) + (counts.cancelled || 0) : null} unit="单" />
    </div>
    <Card title="新建防汛启动单" sub="建议参数已预填，请核实网格依据后创建草稿">
      <fieldset disabled={!allowed || busy} style={{ border: 0, padding: 0, margin: 0 }}>
        <div className="biz-form">
          <Field label="响应级别" req><Select value={t29fluDraft.level} onChange={value => t29fluEditDraft('level', value)} options={Object.entries(LEVEL).map(([v, n]) => ({ v, n }))} /></Field>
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
    <Card flush title="防汛预案启动单" sub="确认、撤销与解除" ext={<Btn sm loading={list.loading} disabled={busy} onClick={list.reload}>刷新</Btn>}>
      {!list.data ? <Loading st={list} /> : <Table rows={rows} rowKey="batch" columns={[
        { k: 'batch', t: '启动单号', w: 180 },
        { k: 'level', t: '响应级别', w: 90, r: item => LEVEL[item.level] || item.level },
        { k: 'status', t: '状态', w: 100, r: item => <Tag c={STATUS[item.status]?.[0] || 'gray'}>{STATUS[item.status]?.[1] || item.status}</Tag> },
        { k: 'issuer', t: '发起人', w: 100 },
        { k: 'createdAt', t: '生成时间', w: 160, r: item => ts(item.createdAt) },
        { k: 'reason', t: '建议依据', r: item => item.reason || '--' },
        { k: 'evidence', t: '网格证据', r: item => <div><Tag c={item.isDemo ? 'orange' : 'blue'}>{t29fluSource(item)}</Tag>{(item.evidence || []).map(evidence => <div key={evidence.plantId}>厂站 {evidence.plantId} · {evidence.gridRunId} · {evidence.rainMm}mm / {evidence.hours}h · {ts(evidence.asOf)}</div>)}{!item.evidence?.length && <div>缺少真实网格证据，不能确认</div>}</div> },
        { k: 'op', t: '办理', w: 200, r: item => <span style={{ display: 'flex', gap: 6 }} onClick={event => event.stopPropagation()}>
          {actions(item).map(([status, label, kind]) => <Btn key={status} sm kind={kind} disabled={busy || list.loading || !!list.error} onClick={() => move(item, status, label)}>{label}</Btn>)}
        </span> },
      ]} empty="暂无防汛启动单" />}
    </Card>
    <Card title="布防事件签到" sub="坐标仅记录本次人工签到，演示布防不计考核" ext={<Btn sm loading={t29fluOps.loading} disabled={busy} onClick={t29fluOps.reload}>刷新</Btn>}>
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
        <Table rows={t29fluDeploys} columns={[
          { k: 'resourceName', t: '队伍 / 资源' }, { k: 'targetPointName', t: '布防地点' },
          { k: 'assignedQty', t: '布防数量' }, { k: 'checkedInQty', t: '本次到岗数量' },
          { k: 'eventId', t: '签到事件', r: item => item.eventId || '--' },
          { k: 'checkedInAt', t: '签到时间', r: item => ts(item.checkedInAt) },
          { k: 'location', t: '本次签到位置', r: item => item.location?.source === 'measured' ? item.location.lng + ', ' + item.location.lat : '缺测' },
          { k: 'source', t: '来源', r: item => t29fluSource(item) },
        ]} empty="当前范围暂无布防任务" />
      </>}
    </Card>
    {!allowed && <div className="biz-alert biz-warn" style={{ marginTop: 12 }}>新建、办理与签到需要 safety.flood.edit 权限。</div>}
    <div className="biz-muted" style={{ marginTop: 8 }}>驾驶舱提供建议与业务入口，启动单在此创建并办理。</div>
  </>
}
