// 水利局“四预”防洪调度令与“三个一”偏差核算、山洪灾害“叫应”五要素闭环专属后台
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, Card, Stat, Tag, Btn, Tabs, Loading, Table,
  Drawer, Modal, Field, Input, Area, Select, FilterBar, Search, Steps,
  BizChart, BizIcon, toast, fmtN, fmtT,
} from './kit'

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const DISPATCH_TYPE = {
  pre_release: ['purple', '预泄调度'],
  flood_control: ['red', '防洪调度'],
  eco_flow: ['aqua', '生态调度'],
}

const DISPATCH_STATUS = {
  draft: ['gray', '草稿待下达'],
  issued: ['orange', '已下达待签收'],
  acked: ['blue', '已签收待执行'],
  executing: ['purple', '执行调度中'],
  completed: ['green', '已完成归档'],
}

const DISPATCH_NEXT = {
  draft: ['issued', '正式下达调度令', 'pri'],
  issued: ['acked', '管理所签收', 'soft'],
  acked: ['executing', '开始提闸执行', 'pri'],
  executing: ['completed', '完成并核算偏差', 'ok'],
}

const DISPATCH_STEPS = [
  { n: '编制草稿' },
  { n: '下达指令' },
  { n: '站所签收' },
  { n: '闸门执行' },
  { n: '三个一复盘' },
]

const ALERT_STATUS = {
  issued: ['red', '已叫应待回执'],
  acked: ['orange', '已应答组织中'],
  evacuated: ['blue', '已转移安置'],
  closed: ['green', '已闭环解除'],
}

const ALERT_NEXT = {
  issued: ['acked', '立即应答回执', 'pri'],
  acked: ['evacuated', '确认人员已转移', 'soft'],
  evacuated: ['closed', '解除警报闭环', 'ok'],
}

const ALERT_STEPS = [
  { n: '五要素叫应发布' },
  { n: '乡村应答回执' },
  { n: '全员转移安置' },
  { n: '核查解除闭环' },
]

function dispatchStepInfo(status) {
  const idx = { draft: 0, issued: 1, acked: 2, executing: 3, completed: 5 }[status]
  return { items: DISPATCH_STEPS, cur: idx ?? 0, finished: status === 'completed' }
}

function alertStepInfo(status) {
  const idx = { issued: 0, acked: 1, evacuated: 2, closed: 4 }[status]
  return { items: ALERT_STEPS, cur: idx ?? 0, finished: status === 'closed' }
}

const fmtSigned = (v, digits = 2, unit = '') => {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '未上报'
  const n = Number(v)
  const sign = n > 0 ? '+' : ''
  return `${sign}${fmtN(n, digits)}${unit ? ' ' + unit : ''}`
}

const fmtMeasure = (v, digits = 2, unit = '') => (
  v == null || v === '' || Number.isNaN(Number(v)) ? '--' : `${fmtN(v, digits)}${unit ? ' ' + unit : ''}`
)

const devTone = (val, warnLimit, errLimit) => {
  if (val == null || Number.isNaN(Number(val))) return 'gray'
  const abs = Math.abs(Number(val))
  if (abs >= errLimit) return 'red'
  if (abs >= warnLimit) return 'orange'
  return 'green'
}

const EMPTY_DISPATCH_FORM = {
  orderCode: '', reservoirId: '', reservoirName: '', dispatchType: 'pre_release',
  targetFlowM3s: '', targetStorageWanM3: '', targetLevelM: '', remark: '',
}

const EMPTY_ALERT_FORM = {
  alertCode: '', townName: '', villageName: '', rainfallMm: '',
  whoOrganize: '', whoEvacuate: '', whenEvacuate: '', whereToGo: '', noReturnRule: '',
  responseDeadlineMin: '15',
}

export default function HydroFloodOps() {
  const { can } = useBiz() || { can: () => true }
  const canExec = can('order.dispatch.exec') || can('order.dispatch.edit')
  const canApprove = can('order.dispatch.edit') || can('safety.levee.close')
  const [qs, setQs] = useQS()
  const activeTab = qs('tab') === 'mountain' ? 'mountain' : 'dispatch'
  const focusId = Number(qs('id')) || null
  const [run, busy] = useAct()

  const overview = useLoad(() => biz.get('/t41-hydro/overview'), [])
  const reservoirs = useLoad(() => biz.get('/t41-hydro/reservoirs'), [])
  const dispatches = useLoad(() => biz.get('/t41-hydro/dispatches'), [])
  const alerts = useLoad(() => biz.get('/t41-hydro/mountain-alerts'), [])

  const reloadAll = () => {
    overview.reload()
    dispatches.reload()
    alerts.reload()
  }

  const ov = overview.data
  const resRows = reservoirs.data?.list || []
  const ordRows = dispatches.data?.list || []
  const mtnRows = alerts.data?.list || []

  const canManage = (ov?.canManage ?? false) && canExec
  const canRegionManage = (ov?.canRegionManage ?? false) && canApprove

  const timeoutPending = useMemo(
    () => mtnRows.filter(a => a.isTimeout && a.status !== 'closed'),
    [mtnRows]
  )

  return (
    <>
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">水利防洪“四预”调度令与山洪叫应闭环</h2>
          <div className="biz-page-s">聚焦防洪调度令严密状态机、“一个流量 · 一方库容 · 一厘米水位”精准偏差考核及山洪“叫应”五要素硬门禁</div>
        </div>
        <span className="biz-sp" />
        <Btn sm icon="refresh" loading={overview.loading || dispatches.loading || alerts.loading} onClick={reloadAll}>刷新联动</Btn>
      </div>

      {focusId > 0 && (
        <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <BizIcon n="pin" s={15} c="#1677ff" />
            当前定位单据 <b>#{focusId}</b>
          </span>
          <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
        </div>
      )}

      <div className="biz-stats">
        <Stat k="防洪调度令总数" v={ov ? ov.dispatchTotal : null} unit="份" icon="dispatch" tone="blue"
          sub={ov ? `在途执行 ${ov.dispatchActive} 份 · 已归档 ${ov.dispatchCompleted} 份` : undefined}
          onClick={() => setQs({ tab: 'dispatch' })} />
        <Stat k="在途防洪调度令" v={ov ? ov.dispatchActive : null} unit="份" icon="activity" tone="purple"
          sub="严格按 draft→issued→acked→executing→completed 流转"
          onClick={() => setQs({ tab: 'dispatch' })} />
        <Stat k="山洪叫应闭环单" v={ov ? ov.mountainAlertTotal : null} unit="单" icon="cloudRain" tone="aqua"
          sub={ov ? `未闭环 ${ov.mountainUnclosed} 单` : undefined}
          onClick={() => setQs({ tab: 'mountain' })} />
        <Stat k="超时未应答高危督办" v={ov ? ov.mountainTimeout : null} unit="单" icon="alert" tone="red"
          color={ov?.mountainTimeout > 0 ? '#dc2626' : undefined}
          sub="超出规定应答时限自动标红督办"
          onClick={() => setQs({ tab: 'mountain' })} />
      </div>

      {timeoutPending.length > 0 && (
        <div className="biz-alert biz-err" style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <BizIcon n="alert" s={17} />
          <span>
            <b>山洪叫应超时紧急督办：</b>当前有 <b>{timeoutPending.length}</b> 个山洪防御行政村叫应单已超过应答时限未闭环（
            {timeoutPending.map(x => `${x.townName}${x.villageName}`).join('、')}），请立即电话叫应并落实转移！
          </span>
          <span className="biz-sp" />
          {activeTab !== 'mountain' && (
            <Btn sm kind="danger" onClick={() => setQs({ tab: 'mountain' })}>立即前往督办</Btn>
          )}
        </div>
      )}

      <Tabs value={activeTab} onChange={tab => setQs({ tab })} items={[
        { k: 'dispatch', n: '防洪调度令与“三个一”偏差', icon: 'dispatch', c: ordRows.filter(x => x.status !== 'completed').length || null },
        { k: 'mountain', n: '山洪叫应五要素与超时督办', icon: 'cloudRain', c: timeoutPending.length || null },
      ]} />

      {activeTab === 'dispatch' ? (
        <DispatchTab
          rows={ordRows}
          reservoirs={resRows}
          loading={dispatches.loading}
          error={dispatches.error}
          canManage={canManage}
          canRegionManage={canRegionManage}
          focusId={focusId}
          busy={busy}
          run={run}
          onChanged={reloadAll}
        />
      ) : (
        <MountainAlertTab
          rows={mtnRows}
          loading={alerts.loading}
          error={alerts.error}
          canManage={canManage}
          canRegionManage={canRegionManage}
          focusId={focusId}
          busy={busy}
          run={run}
          onChanged={reloadAll}
        />
      )}
    </>
  )
}

// ---------------------------------------------------------------- Tab 1：防洪调度令与“三个一”偏差

function DispatchTab({ rows, reservoirs, loading, error, canManage, canRegionManage, focusId, busy, run, onChanged }) {
  const [statusFilter, setStatusFilter] = useState('')
  const [typeFilter, setTypeFilter] = useState('')
  const [kw, setKw] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [form, setForm] = useState(EMPTY_DISPATCH_FORM)
  const [detail, setDetail] = useState(null)
  const [measureForm, setMeasureForm] = useState({ actualFlowM3s: '', actualStorageWanM3: '', actualLevelM: '', remark: '' })

  const filtered = useMemo(() => {
    const k = kw.trim().toLowerCase()
    return sortFocusTop(rows.filter(r => {
      if (statusFilter && r.status !== statusFilter) return false
      if (typeFilter && r.dispatchType !== typeFilter) return false
      if (k && ![r.orderCode, r.reservoirName, r.remark, r.issuer].some(s => String(s || '').toLowerCase().includes(k))) return false
      return true
    }), focusId)
  }, [rows, statusFilter, typeFilter, kw, focusId])

  const measuredOrders = useMemo(
    () => rows.filter(r => r.devFlowM3s != null || r.devStorageM3 != null || r.devLevelCm != null),
    [rows]
  )

  const devChartOption = useMemo(() => {
    if (!measuredOrders.length) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { data: ['流量偏差 (m³/s)', '水位偏差 (cm)'] },
      xAxis: { type: 'category', data: measuredOrders.map(r => r.orderCode) },
      yAxis: { type: 'value', name: '偏差值' },
      series: [
        { name: '流量偏差 (m³/s)', type: 'bar', data: measuredOrders.map(r => r.devFlowM3s) },
        { name: '水位偏差 (cm)', type: 'bar', data: measuredOrders.map(r => r.devLevelCm) },
      ],
    }
  }, [measuredOrders])

  const openDetail = r => {
    setDetail(r)
    setMeasureForm({
      actualFlowM3s: r.actualFlowM3s == null ? '' : String(r.actualFlowM3s),
      actualStorageWanM3: r.actualStorageWanM3 == null ? '' : String(r.actualStorageWanM3),
      actualLevelM: r.actualLevelM == null ? '' : String(r.actualLevelM),
      remark: '',
    })
  }

  const submitCreate = async () => {
    if (!form.reservoirId && !form.reservoirName.trim()) {
      toast.err('请选择调度水库或填写水库名称')
      return
    }
    if (form.targetFlowM3s === '' || form.targetStorageWanM3 === '' || form.targetLevelM === '') {
      toast.err('请完整填写目标流量、目标库容与目标控制水位')
      return
    }
    const ok = await run(
      () => biz.post('/t41-hydro/dispatches', {
        orderCode: form.orderCode.trim(),
        reservoirId: form.reservoirId ? Number(form.reservoirId) : 0,
        reservoirName: form.reservoirName.trim(),
        dispatchType: form.dispatchType,
        targetFlowM3s: Number(form.targetFlowM3s),
        targetStorageWanM3: Number(form.targetStorageWanM3),
        targetLevelM: Number(form.targetLevelM),
        remark: form.remark.trim(),
      }),
      '防洪调度令草稿已生成'
    )
    if (ok) {
      setCreateOpen(false)
      setForm(EMPTY_DISPATCH_FORM)
      onChanged()
    }
  }

  const parseMeasurePayload = () => {
    const body = {}
    if (measureForm.actualFlowM3s !== '') body.actualFlowM3s = Number(measureForm.actualFlowM3s)
    if (measureForm.actualStorageWanM3 !== '') body.actualStorageWanM3 = Number(measureForm.actualStorageWanM3)
    if (measureForm.actualLevelM !== '') body.actualLevelM = Number(measureForm.actualLevelM)
    if (measureForm.remark.trim()) body.remark = measureForm.remark.trim()
    return body
  }

  const advanceOrder = async (item, toStatus, withMeasure = false) => {
    const payload = { toStatus, ...(withMeasure ? parseMeasurePayload() : {}) }
    const ok = await run(
      () => biz.put(`/t41-hydro/dispatches/${item.id}/transition`, payload),
      `调度令已推进至「${DISPATCH_STATUS[toStatus]?.[1] || toStatus}」`
    )
    if (ok) {
      if (detail?.id === item.id) setDetail(ok)
      onChanged()
    }
  }

  const saveMeasureOnly = async () => {
    const body = parseMeasurePayload()
    if (body.actualFlowM3s == null && body.actualStorageWanM3 == null && body.actualLevelM == null) {
      toast.err('请至少填写一项实测执行数据')
      return
    }
    const ok = await run(
      () => biz.put(`/t41-hydro/dispatches/${detail.id}/measure`, body),
      '实测数据与“三个一”偏差已精准核算落库'
    )
    if (ok) {
      setDetail(ok)
      onChanged()
    }
  }

  // 突出展示最近一条已核算“三个一”偏差的重点调度令
  const spotlight = measuredOrders[0] || rows[0] || null

  return (
    <>
      {spotlight && (
        <Card title={`“三个一”精准调度偏差看板 · ${spotlight.orderCode}（${spotlight.reservoirName}）`} icon="target"
          sub="严格对照水利部“一个流量、一方库容、一厘米水位”精控口径由服务端自动核算">
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 14 }}>
            <div style={{ padding: '14px 16px', borderRadius: 10, border: '1px solid #dbeafe', background: '#f8fbff' }}>
              <div className="biz-muted" style={{ fontSize: 12.5 }}>一个流量偏差（目标 {fmtMeasure(spotlight.targetFlowM3s, 2, 'm³/s')}）</div>
              <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', marginTop: 6 }}>
                <span style={{ fontSize: 24, fontWeight: 700, color: spotlight.devFlowM3s == null ? '#64748b' : '#1677ff', ...NUM_STYLE }}>
                  {fmtSigned(spotlight.devFlowM3s, 2, 'm³/s')}
                </span>
                <Tag c={devTone(spotlight.devFlowM3s, 1.0, 3.0)}>实测 {fmtMeasure(spotlight.actualFlowM3s, 2, 'm³/s')}</Tag>
              </div>
            </div>
            <div style={{ padding: '14px 16px', borderRadius: 10, border: '1px solid #ccfbf1', background: '#f4fefe' }}>
              <div className="biz-muted" style={{ fontSize: 12.5 }}>一方库容偏差（目标 {fmtMeasure(spotlight.targetStorageWanM3, 2, '万m³')}）</div>
              <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', marginTop: 6 }}>
                <span style={{ fontSize: 24, fontWeight: 700, color: spotlight.devStorageM3 == null ? '#64748b' : '#0891b2', ...NUM_STYLE }}>
                  {fmtSigned(spotlight.devStorageM3, 0, 'm³')}
                </span>
                <Tag c={devTone(spotlight.devStorageM3, 5000, 20000)}>实测 {fmtMeasure(spotlight.actualStorageWanM3, 2, '万m³')}</Tag>
              </div>
            </div>
            <div style={{ padding: '14px 16px', borderRadius: 10, border: '1px solid #ede9fe', background: '#faf8ff' }}>
              <div className="biz-muted" style={{ fontSize: 12.5 }}>一厘米水位偏差（目标 {fmtMeasure(spotlight.targetLevelM, 2, 'm')}）</div>
              <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', marginTop: 6 }}>
                <span style={{ fontSize: 24, fontWeight: 700, color: spotlight.devLevelCm == null ? '#64748b' : '#7c3aed', ...NUM_STYLE }}>
                  {fmtSigned(spotlight.devLevelCm, 1, 'cm')}
                </span>
                <Tag c={devTone(spotlight.devLevelCm, 3, 8)}>实测 {fmtMeasure(spotlight.actualLevelM, 2, 'm')}</Tag>
              </div>
            </div>
          </div>
        </Card>
      )}

      <Card title="已核算调度令“流量 · 水位”偏差对比" icon="chart" sub="仅展示已上报实测值的调度令，未上报不补零">
        {loading && !rows.length ? <Loading /> : <BizChart option={devChartOption} height={220} />}
      </Card>

      <FilterBar right={<>
        {canRegionManage && <Btn kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>编制防洪调度令</Btn>}
      </>}>
        <Select value={statusFilter} onChange={setStatusFilter} all="全部调度状态" options={[
          { v: 'draft', n: '草稿待下达' },
          { v: 'issued', n: '已下达待签收' },
          { v: 'acked', n: '已签收待执行' },
          { v: 'executing', n: '执行调度中' },
          { v: 'completed', n: '已完成归档' },
        ]} />
        <Select value={typeFilter} onChange={setTypeFilter} all="全部调度类型" options={[
          { v: 'pre_release', n: '预泄调度' },
          { v: 'flood_control', n: '防洪调度' },
          { v: 'eco_flow', n: '生态调度' },
        ]} />
        <Search value={kw} onChange={setKw} placeholder="令号/水库名称/下达人" />
      </FilterBar>

      {error && !rows.length ? <div className="biz-alert biz-err">加载失败：{error}</div> : null}

      <Card flush title="防洪调度令与偏差核查台账" sub="禁止状态跳步或逆行；点击行或「详情/核算」可展开 5 步状态条与实测偏差填报">
        {loading && !rows.length ? <Loading /> : (
          <Table
            rows={filtered}
            rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
            onRow={openDetail}
            empty="暂无防洪调度令"
            columns={[
              {
                k: 'orderCode', t: '调度令编号 / 水库', w: 220,
                r: r => (
                  <div>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      <span style={{ fontWeight: 600, ...NUM_STYLE }}>{r.orderCode}</span>
                      <FocusBadge id={r.id} focusId={focusId} />
                    </div>
                    <div className="biz-muted" style={{ fontSize: 12 }}>{r.reservoirName}</div>
                  </div>
                ),
              },
              {
                k: 'dispatchType', t: '调度类型', w: 100,
                r: r => <Tag c={DISPATCH_TYPE[r.dispatchType]?.[0] || 'gray'}>{DISPATCH_TYPE[r.dispatchType]?.[1] || r.dispatchType}</Tag>,
              },
              {
                k: 'target', t: '调度目标（流量 / 库容 / 水位）', w: 220,
                r: r => (
                  <div style={{ fontSize: 12, lineHeight: 1.6, ...NUM_STYLE }}>
                    <div>流量 <b>{fmtMeasure(r.targetFlowM3s, 2, 'm³/s')}</b></div>
                    <div>库容 <b>{fmtMeasure(r.targetStorageWanM3, 2, '万m³')}</b> · 水位 <b>{fmtMeasure(r.targetLevelM, 2, 'm')}</b></div>
                  </div>
                ),
              },
              {
                k: 'deviations', t: '“三个一”偏差（流量 / 库容 / 水位）', w: 240,
                r: r => (
                  <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap', ...NUM_STYLE }}>
                    <Tag c={devTone(r.devFlowM3s, 1.0, 3.0)}>流 {fmtSigned(r.devFlowM3s, 2, 'm³/s')}</Tag>
                    <Tag c={devTone(r.devStorageM3, 5000, 20000)}>库 {fmtSigned(r.devStorageM3, 0, 'm³')}</Tag>
                    <Tag c={devTone(r.devLevelCm, 3, 8)}>水 {fmtSigned(r.devLevelCm, 1, 'cm')}</Tag>
                  </div>
                ),
              },
              {
                k: 'status', t: '流转状态', w: 125,
                r: r => <Tag c={DISPATCH_STATUS[r.status]?.[0] || 'gray'} dot>{DISPATCH_STATUS[r.status]?.[1] || r.status}</Tag>,
              },
              {
                k: 'op', t: '办理', w: 195,
                r: r => {
                  const next = DISPATCH_NEXT[r.status]
                  const allowNext = next && ((next[0] === 'issued' && canRegionManage) || (next[0] !== 'issued' && canManage))
                  return (
                    <span style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }} onClick={e => e.stopPropagation()}>
                      <Btn sm onClick={() => openDetail(r)}>详情/核算</Btn>
                      {allowNext && next[0] !== 'completed' && (
                        <Btn sm kind={next[2]} disabled={busy} onClick={() => advanceOrder(r, next[0], false)}>{next[1]}</Btn>
                      )}
                    </span>
                  )
                },
              },
            ]}
          />
        )}
      </Card>

      {createOpen && (
        <Modal title="编制防洪调度令草稿" onClose={() => setCreateOpen(false)} width={620} footer={<>
          <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitCreate}>保存草稿</Btn>
        </>}>
          <div className="biz-form">
            <Field label="调度水库" req>
              <Select all="选择纳管水库" value={form.reservoirId} onChange={v => {
                const hit = reservoirs.find(x => String(x.id) === v)
                setForm(f => ({ ...f, reservoirId: v, reservoirName: hit ? hit.resName : f.reservoirName }))
              }} options={reservoirs.map(r => ({ v: String(r.id), n: `${r.resName}（${r.safetyClass}）` }))} />
            </Field>
            <Field label="调度类型" req>
              <Select value={form.dispatchType} onChange={v => setForm(f => ({ ...f, dispatchType: v }))} options={[
                { v: 'pre_release', n: '预泄腾库调度' },
                { v: 'flood_control', n: '防洪泄洪调度' },
                { v: 'eco_flow', n: '生态基流调度' },
              ]} />
            </Field>
            <Field label="目标下泄流量 (m³/s)" req>
              <Input type="number" step="0.01" value={form.targetFlowM3s} onChange={v => setForm(f => ({ ...f, targetFlowM3s: v }))} placeholder="如 45.0" />
            </Field>
            <Field label="目标控制库容 (万m³)" req>
              <Input type="number" step="0.01" value={form.targetStorageWanM3} onChange={v => setForm(f => ({ ...f, targetStorageWanM3: v }))} placeholder="如 1280.0" />
            </Field>
            <Field label="目标控制水位 (m)" req>
              <Input type="number" step="0.01" value={form.targetLevelM} onChange={v => setForm(f => ({ ...f, targetLevelM: v }))} placeholder="如 34.20" />
            </Field>
            <Field label="调度令编号（留空自动生成）">
              <Input value={form.orderCode} onChange={v => setForm(f => ({ ...f, orderCode: v }))} placeholder="HYD-ORD-..." />
            </Field>
            <Field label="调度令指令说明" full>
              <Area value={form.remark} onChange={v => setForm(f => ({ ...f, remark: v }))} placeholder="写明开闸孔数、安全泄量及下游预警联动要求" />
            </Field>
          </div>
        </Modal>
      )}

      {detail && (
        <Drawer
          title={`调度令详情与“三个一”偏差：${detail.orderCode}`}
          sub={`${detail.reservoirName} · ${DISPATCH_TYPE[detail.dispatchType]?.[1] || detail.dispatchType}`}
          width={700}
          onClose={() => setDetail(null)}
          footer={<>
            <Btn onClick={() => setDetail(null)}>关闭</Btn>
            {DISPATCH_NEXT[detail.status] && ((DISPATCH_NEXT[detail.status][0] === 'issued' && canRegionManage) || (DISPATCH_NEXT[detail.status][0] !== 'issued' && canManage)) && (
              <Btn kind={DISPATCH_NEXT[detail.status][2]} loading={busy}
                onClick={() => advanceOrder(detail, DISPATCH_NEXT[detail.status][0], detail.status === 'executing' || detail.status === 'acked')}>
                {DISPATCH_NEXT[detail.status][1]}
              </Btn>
            )}
          </>}
        >
          <Steps {...dispatchStepInfo(detail.status)} />

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 10, marginBottom: 16 }}>
            <div style={{ padding: 12, borderRadius: 10, border: '1px solid #dbeafe', background: '#f8fbff' }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>一个流量偏差</div>
              <div style={{ fontSize: 20, fontWeight: 700, marginTop: 4, ...NUM_STYLE }}>{fmtSigned(detail.devFlowM3s, 2, 'm³/s')}</div>
            </div>
            <div style={{ padding: 12, borderRadius: 10, border: '1px solid #ccfbf1', background: '#f4fefe' }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>一方库容偏差</div>
              <div style={{ fontSize: 20, fontWeight: 700, marginTop: 4, ...NUM_STYLE }}>{fmtSigned(detail.devStorageM3, 0, 'm³')}</div>
            </div>
            <div style={{ padding: 12, borderRadius: 10, border: '1px solid #ede9fe', background: '#faf8ff' }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>一厘米水位偏差</div>
              <div style={{ fontSize: 20, fontWeight: 700, marginTop: 4, ...NUM_STYLE }}>{fmtSigned(detail.devLevelCm, 1, 'cm')}</div>
            </div>
          </div>

          <dl className="biz-desc">
            <div><dt>调度令状态</dt><dd><Tag c={DISPATCH_STATUS[detail.status]?.[0] || 'gray'} dot>{DISPATCH_STATUS[detail.status]?.[1] || detail.status}</Tag></dd></div>
            <div><dt>下达 / 签收人</dt><dd>{detail.issuer || '--'} / {detail.ackedBy || '--'}</dd></div>
            <div><dt>目标流量</dt><dd style={NUM_STYLE}>{fmtMeasure(detail.targetFlowM3s, 2, 'm³/s')}</dd></div>
            <div><dt>实测流量</dt><dd style={NUM_STYLE}>{fmtMeasure(detail.actualFlowM3s, 2, 'm³/s')}</dd></div>
            <div><dt>目标库容</dt><dd style={NUM_STYLE}>{fmtMeasure(detail.targetStorageWanM3, 2, '万m³')}</dd></div>
            <div><dt>实测库容</dt><dd style={NUM_STYLE}>{fmtMeasure(detail.actualStorageWanM3, 2, '万m³')}</dd></div>
            <div><dt>目标水位</dt><dd style={NUM_STYLE}>{fmtMeasure(detail.targetLevelM, 2, 'm')}</dd></div>
            <div><dt>实测水位</dt><dd style={NUM_STYLE}>{fmtMeasure(detail.actualLevelM, 2, 'm')}</dd></div>
            <div><dt>下达时间</dt><dd>{fmtT(detail.issuedAt)}</dd></div>
            <div><dt>签收时间</dt><dd>{fmtT(detail.ackedAt)}</dd></div>
            <div><dt>执行时间</dt><dd>{fmtT(detail.executedAt)}</dd></div>
            <div><dt>完成时间</dt><dd>{fmtT(detail.completedAt)}</dd></div>
            <div className="biz-full"><dt>调度说明</dt><dd>{detail.remark || '--'}</dd></div>
          </dl>

          {(detail.status === 'executing' || detail.status === 'completed' || detail.status === 'acked') && canManage && (
            <Card title="实测执行数据填报与“三个一”自动核算" sub="提交后服务端自动按 (实测-目标) 计算 m³/s、m³、cm 偏差">
              <div className="biz-form biz-three">
                <Field label="实测流量 (m³/s)">
                  <Input type="number" step="0.01" value={measureForm.actualFlowM3s} onChange={v => setMeasureForm(f => ({ ...f, actualFlowM3s: v }))} />
                </Field>
                <Field label="实测库容 (万m³)">
                  <Input type="number" step="0.01" value={measureForm.actualStorageWanM3} onChange={v => setMeasureForm(f => ({ ...f, actualStorageWanM3: v }))} />
                </Field>
                <Field label="实测水位 (m)">
                  <Input type="number" step="0.01" value={measureForm.actualLevelM} onChange={v => setMeasureForm(f => ({ ...f, actualLevelM: v }))} />
                </Field>
                <Field label="执行备注" full>
                  <Input value={measureForm.remark} onChange={v => setMeasureForm(f => ({ ...f, remark: v }))} placeholder="如 2孔闸门开启至1.2m，运行平稳" />
                </Field>
              </div>
              {(detail.status === 'executing' || detail.status === 'completed') && (
                <div style={{ marginTop: 12, display: 'flex', justifyContent: 'flex-end' }}>
                  <Btn kind="soft" loading={busy} onClick={saveMeasureOnly}>仅保存实测并重算偏差</Btn>
                </div>
              )}
            </Card>
          )}
        </Drawer>
      )}
    </>
  )
}

// ---------------------------------------------------------------- Tab 2：山洪灾害“叫应”五要素与超时督办

function MountainAlertTab({ rows, loading, error, canManage, canRegionManage, focusId, busy, run, onChanged }) {
  const [statusFilter, setStatusFilter] = useState('')
  const [timeoutOnly, setTimeoutOnly] = useState(false)
  const [kw, setKw] = useState('')
  const [form, setForm] = useState(EMPTY_ALERT_FORM)
  const [detail, setDetail] = useState(null)

  const timeoutAlerts = useMemo(
    () => rows.filter(a => a.isTimeout && a.status !== 'closed'),
    [rows]
  )

  const filtered = useMemo(() => {
    const k = kw.trim().toLowerCase()
    return sortFocusTop(rows.filter(r => {
      if (statusFilter && r.status !== statusFilter) return false
      if (timeoutOnly && !r.isTimeout) return false
      if (k && ![r.alertCode, r.townName, r.villageName, r.whoOrganize, r.whereToGo].some(s => String(s || '').toLowerCase().includes(k))) return false
      return true
    }), focusId)
  }, [rows, statusFilter, timeoutOnly, kw, focusId])

  const fiveReady = [
    form.whoOrganize, form.whoEvacuate, form.whenEvacuate, form.whereToGo, form.noReturnRule,
  ].every(v => String(v || '').trim() !== '')

  const submitAlert = async () => {
    if (!form.townName.trim() || !form.villageName.trim()) {
      toast.err('请填写乡镇与行政村/自然村名称')
      return
    }
    if (!fiveReady) {
      toast.err('山洪“叫应”五要素（谁组织、转移谁、何时转、转何处、不擅返要求）必须全部填写')
      return
    }
    const ok = await run(
      () => biz.post('/t41-hydro/mountain-alerts', {
        alertCode: form.alertCode.trim(),
        townName: form.townName.trim(),
        villageName: form.villageName.trim(),
        rainfallMm: form.rainfallMm === '' ? 0 : Number(form.rainfallMm),
        whoOrganize: form.whoOrganize.trim(),
        whoEvacuate: form.whoEvacuate.trim(),
        whenEvacuate: form.whenEvacuate.trim(),
        whereToGo: form.whereToGo.trim(),
        noReturnRule: form.noReturnRule.trim(),
        responseDeadlineMin: form.responseDeadlineMin === '' ? 15 : Number(form.responseDeadlineMin),
      }),
      '山洪灾害“叫应”单已发布下达'
    )
    if (ok) {
      setForm(EMPTY_ALERT_FORM)
      onChanged()
    }
  }

  const advanceAlert = async (item, toStatus) => {
    const ok = await run(
      () => biz.put(`/t41-hydro/mountain-alerts/${item.id}/transition`, { toStatus }),
      `叫应单状态已更新为「${ALERT_STATUS[toStatus]?.[1] || toStatus}」`
    )
    if (ok) {
      if (detail?.id === item.id) setDetail(ok)
      onChanged()
    }
  }

  return (
    <>
      {timeoutAlerts.length > 0 && (
        <Card title={`超时未响应高亮督办面板（${timeoutAlerts.length} 单）`} icon="alert"
          sub="超过规定应答时限尚未回执闭环的高风险山洪转移村组，请立即追呼督办">
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(320px, 1fr))', gap: 12 }}>
            {timeoutAlerts.map(item => (
              <div key={item.id} style={{ padding: '12px 14px', borderRadius: 10, border: '1.5px solid #fca5a5', background: '#fef2f2' }}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                  <b style={{ color: '#991b1b', fontSize: 15 }}>{item.townName} · {item.villageName}</b>
                  <Tag c="red" dot>已超时（限 {item.responseDeadlineMin} 分钟）</Tag>
                </div>
                <div style={{ fontSize: 12.5, color: '#7f1d1d', marginTop: 6, lineHeight: 1.6 }}>
                  <div><b>降雨实测：</b>{fmtMeasure(item.rainfallMm, 1, 'mm')} · <b>发布时刻：</b>{fmtT(item.issuedAt)}</div>
                  <div><b>谁组织：</b>{item.whoOrganize}</div>
                  <div><b>转移谁：</b>{item.whoEvacuate}</div>
                  <div><b>转何处：</b>{item.whereToGo}</div>
                </div>
                <div style={{ marginTop: 10, display: 'flex', gap: 8 }}>
                  <Btn sm onClick={() => setDetail(item)}>查看五要素</Btn>
                  {ALERT_NEXT[item.status] && canManage && (
                    <Btn sm kind="danger" loading={busy} onClick={() => advanceAlert(item, ALERT_NEXT[item.status][0])}>
                      {ALERT_NEXT[item.status][1]}
                    </Btn>
                  )}
                </div>
              </div>
            ))}
          </div>
        </Card>
      )}

      {canRegionManage && (
        <Card title="山洪“叫应”五要素刚性填报发布" icon="send"
          sub="谁组织、转移谁、何时转、转何处、不擅返要求五项缺一不可，缺项服务端强制拦截（HTTP 400）">
          <div className="biz-form biz-three">
            <Field label="乡镇名称" req>
              <Input value={form.townName} onChange={v => setForm(f => ({ ...f, townName: v }))} placeholder="如 光福镇" />
            </Field>
            <Field label="行政村 / 自然村" req>
              <Input value={form.villageName} onChange={v => setForm(f => ({ ...f, villageName: v }))} placeholder="如 冲山自然村" />
            </Field>
            <Field label="实时降雨量 (mm) / 应答时限 (分钟)">
              <div style={{ display: 'flex', gap: 8 }}>
                <Input type="number" step="0.1" value={form.rainfallMm} onChange={v => setForm(f => ({ ...f, rainfallMm: v }))} placeholder="雨量 mm" />
                <Input type="number" min="1" value={form.responseDeadlineMin} onChange={v => setForm(f => ({ ...f, responseDeadlineMin: v }))} placeholder="时限分" />
              </div>
            </Field>
            <Field label="1. 谁组织（包保责任人）" req>
              <Input bad={!form.whoOrganize.trim()} value={form.whoOrganize} onChange={v => setForm(f => ({ ...f, whoOrganize: v }))} placeholder="明确镇村具体组织人" />
            </Field>
            <Field label="2. 转移谁（受威胁群众）" req>
              <Input bad={!form.whoEvacuate.trim()} value={form.whoEvacuate} onChange={v => setForm(f => ({ ...f, whoEvacuate: v }))} placeholder="明确户数/人数及特殊群体" />
            </Field>
            <Field label="3. 何时转（触发时限）" req>
              <Input bad={!form.whenEvacuate.trim()} value={form.whenEvacuate} onChange={v => setForm(f => ({ ...f, whenEvacuate: v }))} placeholder="如 接警后 15 分钟内" />
            </Field>
            <Field label="4. 转何处（安置点位）" req>
              <Input bad={!form.whereToGo.trim()} value={form.whereToGo} onChange={v => setForm(f => ({ ...f, whereToGo: v }))} placeholder="明确安全避险安置点" />
            </Field>
            <Field label="5. 不擅返要求（闭环纪律）" req full>
              <Input bad={!form.noReturnRule.trim()} value={form.noReturnRule} onChange={v => setForm(f => ({ ...f, noReturnRule: v }))} placeholder="明确预警未解除前严禁人员私自返家" />
            </Field>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 12, marginTop: 12 }}>
            <Btn kind="pri" icon="send" loading={busy} onClick={submitAlert}>发布山洪叫应单</Btn>
            <span className={fiveReady ? 'biz-muted' : 'biz-over'} style={{ fontSize: 12.5 }}>
              {fiveReady ? '五要素已齐备，可立即下发叫应' : '五要素存在未填项，服务端将按刚性门禁拦截'}
            </span>
          </div>
        </Card>
      )}

      <FilterBar>
        <Select value={statusFilter} onChange={setStatusFilter} all="全部叫应状态" options={[
          { v: 'issued', n: '已叫应待回执' },
          { v: 'acked', n: '已应答组织中' },
          { v: 'evacuated', n: '已转移安置' },
          { v: 'closed', n: '已闭环解除' },
        ]} />
        <Btn sm kind={timeoutOnly ? 'danger' : undefined} onClick={() => setTimeoutOnly(v => !v)}>
          {timeoutOnly ? '仅看超时预警（开）' : '筛选超时预警'}
        </Btn>
        <Search value={kw} onChange={setKw} placeholder="单号/乡镇/村组/责任人" />
      </FilterBar>

      {error && !rows.length ? <div className="biz-alert biz-err">加载失败：{error}</div> : null}

      <Card flush title="山洪灾害“叫应”闭环台账" sub="点击任意记录查看完整“五要素”与应答处置时间链">
        {loading && !rows.length ? <Loading /> : (
          <Table
            rows={filtered}
            rowClass={r => [r.isTimeout && r.status !== 'closed' && 'biz-row-over', focusId > 0 && Number(r.id) === focusId && 'biz-row-on'].filter(Boolean).join(' ') || undefined}
            onRow={setDetail}
            empty="暂无山洪叫应单"
            columns={[
              {
                k: 'alertCode', t: '叫应单号 / 村组', w: 205,
                r: r => (
                  <div>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      <span style={{ fontWeight: 600, ...NUM_STYLE }}>{r.alertCode}</span>
                      <FocusBadge id={r.id} focusId={focusId} />
                    </div>
                    <div style={{ fontSize: 12.5 }}>{r.townName} · {r.villageName}</div>
                  </div>
                ),
              },
              {
                k: 'rainfallMm', t: '降雨 / 时限', num: true, w: 125,
                r: r => (
                  <div style={NUM_STYLE}>
                    <div><b>{fmtMeasure(r.rainfallMm, 1, 'mm')}</b></div>
                    <div className="biz-muted" style={{ fontSize: 12 }}>限 {r.responseDeadlineMin} 分钟</div>
                  </div>
                ),
              },
              {
                k: 'five', t: '“叫应”五要素摘要',
                r: r => (
                  <div style={{ fontSize: 12, lineHeight: 1.55 }}>
                    <div><b>谁组织：</b>{r.whoOrganize} · <b>转移谁：</b>{r.whoEvacuate}</div>
                    <div><b>何时转：</b>{r.whenEvacuate} · <b>转何处：</b>{r.whereToGo}</div>
                    <div className="biz-muted"><b>不擅返：</b>{r.noReturnRule}</div>
                  </div>
                ),
              },
              {
                k: 'timeout', t: '超时预警', w: 110,
                r: r => r.isTimeout
                  ? <Tag c="red" icon="alert">已超时</Tag>
                  : <Tag c="green" icon="check">时限内</Tag>,
              },
              {
                k: 'status', t: '闭环状态', w: 120,
                r: r => <Tag c={ALERT_STATUS[r.status]?.[0] || 'gray'} dot>{ALERT_STATUS[r.status]?.[1] || r.status}</Tag>,
              },
              {
                k: 'op', t: '办理', w: 180,
                r: r => {
                  const next = ALERT_NEXT[r.status]
                  return (
                    <span style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }} onClick={e => e.stopPropagation()}>
                      <Btn sm onClick={() => setDetail(r)}>五要素</Btn>
                      {next && canManage && (
                        <Btn sm kind={next[2]} disabled={busy} onClick={() => advanceAlert(r, next[0])}>{next[1]}</Btn>
                      )}
                    </span>
                  )
                },
              },
            ]}
          />
        )}
      </Card>

      {detail && (
        <Drawer
          title={`山洪叫应五要素详情：${detail.alertCode}`}
          sub={`${detail.townName} · ${detail.villageName}`}
          width={640}
          onClose={() => setDetail(null)}
          footer={<>
            <Btn onClick={() => setDetail(null)}>关闭</Btn>
            {ALERT_NEXT[detail.status] && canManage && (
              <Btn kind={ALERT_NEXT[detail.status][2]} loading={busy} onClick={() => advanceAlert(detail, ALERT_NEXT[detail.status][0])}>
                {ALERT_NEXT[detail.status][1]}
              </Btn>
            )}
          </>}
        >
          <Steps {...alertStepInfo(detail.status)} />
          {detail.isTimeout && (
            <div className="biz-alert biz-err">该叫应单已超出 {detail.responseDeadlineMin} 分钟应答时限，请优先核查人员转移与安置台账！</div>
          )}
          <dl className="biz-desc">
            <div><dt>叫应单号</dt><dd><b>{detail.alertCode}</b></dd></div>
            <div><dt>当前状态</dt><dd><Tag c={ALERT_STATUS[detail.status]?.[0] || 'gray'} dot>{ALERT_STATUS[detail.status]?.[1] || detail.status}</Tag></dd></div>
            <div><dt>乡镇村组</dt><dd>{detail.townName} · {detail.villageName}</dd></div>
            <div><dt>实测雨量</dt><dd>{fmtMeasure(detail.rainfallMm, 1, 'mm')}</dd></div>
            <div><dt>发布时刻</dt><dd>{fmtT(detail.issuedAt)}</dd></div>
            <div><dt>应答人/时刻</dt><dd>{detail.ackedBy || '--'} · {fmtT(detail.ackedAt)}</dd></div>
            <div className="biz-full"><dt>1. 谁组织</dt><dd>{detail.whoOrganize}</dd></div>
            <div className="biz-full"><dt>2. 转移谁</dt><dd>{detail.whoEvacuate}</dd></div>
            <div className="biz-full"><dt>3. 何时转</dt><dd>{detail.whenEvacuate}</dd></div>
            <div className="biz-full"><dt>4. 转何处</dt><dd>{detail.whereToGo}</dd></div>
            <div className="biz-full"><dt>5. 不擅返要求</dt><dd>{detail.noReturnRule}</dd></div>
          </dl>
        </Drawer>
      )}
    </>
  )
}
