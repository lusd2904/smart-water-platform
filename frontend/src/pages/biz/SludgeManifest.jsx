// T41-04：污泥过磅与五联单流转工作台（出厂过磅净重、绝干泥量、发运 GPS 追踪、处置场回执对比、>3% 三段平衡硬门禁与异常复核归档）
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Loading, Table, Pager,
  Drawer, Modal, Field, Input, Area, Select, PlantSelect, Search, Steps, fmtN, fmtT, toast,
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

const SLUDGE_TYPE_OPTIONS = [
  { v: 'dewatered', n: '脱水污泥外运' },
  { v: 'compost', n: '堆肥资源化' },
  { v: 'incinerate', n: '焚烧处置' },
]

const STATUS_OPTIONS = [
  { v: 'created', n: '已过磅建单' },
  { v: 'dispatched', n: '已发运在途' },
  { v: 'received', n: '已签收待核销' },
  { v: 'verified', n: '已核销待归档' },
  { v: 'archived', n: '已归档闭环' },
]

const STATUS_COLOR = {
  created: 'gray',
  dispatched: 'blue',
  received: 'orange',
  verified: 'purple',
  archived: 'green',
}

const SLUDGE_TYPE_COLOR = {
  dewatered: 'blue',
  compost: 'green',
  incinerate: 'orange',
}

function fmtKgOrDash(v) {
  if (v == null || v === '') return '--'
  const n = Number(v)
  return Number.isFinite(n) ? `${fmtN(n, 2)} kg` : '--'
}

function fmtTonOrDash(v) {
  if (v == null || v === '') return '--'
  const n = Number(v)
  return Number.isFinite(n) ? fmtN(n / 1000, 2) : '--'
}

function fmtPctOrDash(v) {
  if (v == null || v === '') return '--'
  const n = Number(v)
  return Number.isFinite(n) ? `${fmtN(n, 2)}%` : '--'
}

function manifestSteps(status) {
  const items = [
    { n: '过磅建单', sub: '净重/绝干泥' },
    { n: '发运放行', sub: '车牌/GPS' },
    { n: '处置签收', sub: '回执比对' },
    { n: '三段核销', sub: '>3%复核门禁' },
    { n: '归档闭环', sub: '五联单留档' },
  ]
  const map = { created: 0, dispatched: 1, received: 2, verified: 3, archived: 5 }
  const cur = map[status] ?? 0
  return { items, cur, finished: status === 'archived' }
}

function DiffBadge({ row }) {
  if (row.diffPct == null) {
    return <span className="biz-muted">待回执核算</span>
  }
  const pct = Number(row.diffPct)
  if (!Number.isFinite(pct)) return <span className="biz-muted">--</span>
  if (pct <= 3) {
    return <Tag c="green" dot>偏差 {fmtN(pct, 2)}% · 合规</Tag>
  }
  if (row.diffApproved) {
    return <Tag c="orange" dot title={`已由 ${row.diffApprovedBy} 复核：${row.diffReason}`}>偏差 {fmtN(pct, 2)}% · 已复核</Tag>
  }
  return <Tag c="red" dot title="超过 3% 硬门禁红线，需先完成异常复核审批">偏差 {fmtN(pct, 2)}% · 超3%禁归档</Tag>
}

export default function SludgeManifest() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('material.txn') || can('material.purchase.approve')
  const canApprove = can('material.purchase.approve') || can('material.item.edit')
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const status = qs('status')
  const sludgeType = qs('sludgeType')
  const alertOnly = qs('alertOnly') === '1'
  const kw = qs('kw')
  const focusId = Number(qs('id')) || null

  const [page, setPage] = useState(1)
  const [editRow, setEditRow] = useState(null)
  const [receiveRow, setReceiveRow] = useState(null)
  const [diffRow, setDiffRow] = useState(null)
  const [detailRow, setDetailRow] = useState(null)
  const [lastError, setLastError] = useState('')

  const st = useLoad(
    () => biz.get('/t41-sludge-chem/sludge-manifests', { plantId, status, sludgeType, alertOnly, kw, page, size: 20 }),
    [plantId, status, sludgeType, alertOnly, kw, page]
  )
  const [run, busy] = useAct()
  const d = st.data
  const rows = d?.list ?? []
  const stats = d?.stats ?? null

  const pickFilter = patch => {
    setPage(1)
    setQs(patch)
  }

  const refreshAll = updated => {
    st.reload()
    if (updated && detailRow && detailRow.id === updated.id) {
      setDetailRow(updated)
    }
  }

  const handleDispatch = row => {
    setLastError('')
    run(
      () => biz.post(`/t41-sludge-chem/sludge-manifests/${row.id}/dispatch`, {
        carrierPlate: row.carrierPlate,
        gpsTrackNo: row.gpsTrackNo,
      }),
      `联单 ${row.manifestNo} 已发运放行`
    ).then(res => { if (res) refreshAll(res) })
  }

  const handleVerify = async row => {
    setLastError('')
    try {
      const res = await biz.post(`/t41-sludge-chem/sludge-manifests/${row.id}/verify`, {})
      toast.ok(`联单 ${row.manifestNo} 已核销确认`)
      refreshAll(res)
    } catch (e) {
      setLastError(e.message)
      toast.err(e.message)
    }
  }

  const handleArchive = async row => {
    setLastError('')
    try {
      const res = await biz.post(`/t41-sludge-chem/sludge-manifests/${row.id}/archive`, {})
      toast.ok(`联单 ${row.manifestNo} 已归档闭环`)
      refreshAll(res)
    } catch (e) {
      setLastError(e.message)
      toast.err(e.message)
    }
  }

  return <>
    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}
    {stats && <div className="biz-stats">
      <Stat k="五联单总数" icon="file" tone="blue" v={stats.total} unit="单"
        sub={`在途/待放行 ${stats.inTransit ?? '--'} 单 · 待核销 ${stats.pendingVerify ?? '--'} 单`} />
      <Stat k=">3% 偏差红灯预警" icon="alert" tone={stats.diffAlert > 0 ? 'red' : 'green'}
        v={stats.diffAlert} unit="单" color={stats.diffAlert > 0 ? '#dc2626' : '#16a34a'}
        sub="点击快筛超红线联单" onClick={() => pickFilter({ alertOnly: alertOnly ? '' : '1' })} />
      <Stat k="已归档闭环" icon="checkCircle" tone="green" v={stats.archived} unit="单"
        color="#16a34a" sub="三段平衡核销通过" onClick={() => pickFilter({ status: status === 'archived' ? '' : 'archived' })} />
      <Stat k="累计外运净重" icon="layers" tone="aqua" v={fmtTonOrDash(stats.totalNetKg)} unit="t"
        sub={stats.totalNetKg != null ? `${fmtN(stats.totalNetKg, 0)} kg（服务端净重汇总）` : '暂无数据'} />
      <Stat k="累计绝干泥量" icon="activity" tone="purple" v={fmtTonOrDash(stats.totalDryKg)} unit="t"
        sub={stats.totalDryKg != null ? `${fmtN(stats.totalDryKg, 0)} kg（按含水率折算）` : '暂无数据'} />
    </div>}

    <div className="biz-alert">
      污泥三段平衡硬门禁：出厂净重 = 毛重 − 皮重，绝干泥量 = 出厂净重 × (1 − 含水率%)；处置回执偏差率 = |回执净重 − 出厂净重| ÷ 出厂净重 × 100%。
      偏差超过 <b>3.0%</b> 时服务端直接返回 <b>400</b> 拦截核销归档，必须先完成「异常复核」填报原因并审批后方可归档。
    </div>

    {lastError && <div className="biz-alert biz-err" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
      <span>服务端门禁提示：{lastError}</span>
      <Btn sm onClick={() => setLastError('')}>关闭</Btn>
    </div>}

    <Card flush title="污泥外运与处置五联单台账" ext={<>
      <PlantSelect value={plantId} onChange={v => pickFilter({ plantId: v })} plants={plants} />
      <Select value={status} onChange={v => pickFilter({ status: v })} all="全部状态" options={STATUS_OPTIONS} />
      <Select value={sludgeType} onChange={v => pickFilter({ sludgeType: v })} all="全部污泥类型" options={SLUDGE_TYPE_OPTIONS} />
      <Btn kind={alertOnly ? 'danger' : undefined} icon="alert" onClick={() => pickFilter({ alertOnly: alertOnly ? '' : '1' })}>
        仅看偏差&gt;3%
      </Btn>
      <Search value={kw} onChange={v => pickFilter({ kw: v })} placeholder="联单号/车牌/GPS/处置单位" />
      <Btn icon="refresh" onClick={() => st.reload()}>刷新</Btn>
      {canEdit && <Btn kind="pri" icon="plus" onClick={() => setEditRow({})}>新建五联单</Btn>}
    </>}>
      {!d && st.loading ? <Loading st={st} /> : st.error && !d ? <Loading st={st} /> : <>
        <Table
          loading={st.loading}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => [r.diffAlert && !r.diffApproved && 'biz-row-over', focusId > 0 && Number(r.id) === focusId && 'biz-row-on'].filter(Boolean).join(' ') || undefined}
          empty="暂无污泥五联单记录"
          emptyAct={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setEditRow({})}>新建五联单</Btn> : undefined}
          columns={[
            {
              k: 'manifestNo', t: '五联单编号 / 厂站',
              r: r => <div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <a onClick={() => setDetailRow(r)} style={{ fontWeight: 600 }}>{r.manifestNo}</a>
                  <FocusBadge id={r.id} focusId={focusId} />
                </div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || `厂站#${r.plantId}`}</div>
              </div>,
            },
            {
              k: 'sludgeType', t: '污泥类型',
              r: r => <Tag c={SLUDGE_TYPE_COLOR[r.sludgeType] || 'gray'}>{r.sludgeTypeName || r.sludgeType}</Tag>,
            },
            {
              k: 'weights', t: '毛重 / 皮重 / 出厂净重', num: true,
              r: r => <div>
                <div><b>{fmtKgOrDash(r.outNetWeightKg)}</b></div>
                <div className="biz-muted" style={{ fontSize: 12 }}>
                  毛 {fmtN(r.grossWeightKg, 0)} / 皮 {fmtN(r.tareWeightKg, 0)}
                </div>
              </div>,
            },
            {
              k: 'drySolidsKg', t: '含水率 / 绝干泥量', num: true,
              r: r => <div>
                <div><b>{fmtKgOrDash(r.drySolidsKg)}</b></div>
                <div className="biz-muted" style={{ fontSize: 12 }}>含水率 {fmtPctOrDash(r.moisturePct)}</div>
              </div>,
            },
            {
              k: 'carrier', t: '发运车辆 / GPS 联单',
              r: r => <div>
                <div>{r.carrierPlate || '--'}</div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.gpsTrackNo || '待绑 GPS'}</div>
              </div>,
            },
            {
              k: 'destUnit', t: '处置单位 / 方式',
              r: r => <div>
                <div>{r.destUnit || '--'}</div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{r.destMethod || '--'}</div>
              </div>,
            },
            {
              k: 'receiptWeightKg', t: '处置回执净重', num: true,
              r: r => r.receiptWeightKg == null
                ? <span className="biz-muted">待签收</span>
                : <div>
                  <div><b>{fmtKgOrDash(r.receiptWeightKg)}</b></div>
                  <div className="biz-muted" style={{ fontSize: 12 }}>{fmtT(r.inAt)}</div>
                </div>,
            },
            {
              k: 'diffPct', t: '三段平衡偏差',
              r: r => <div>
                <DiffBadge row={r} />
                {r.diffApproved && <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>复核人：{r.diffApprovedBy}</div>}
              </div>,
            },
            {
              k: 'status', t: '状态',
              r: r => <Tag c={STATUS_COLOR[r.status] || 'gray'}>{r.statusName || r.status}</Tag>,
            },
            {
              k: 'op', t: '操作', fixed: 'right',
              r: r => <div style={{ display: 'inline-flex', gap: 6, flexWrap: 'wrap' }}>
                <Btn sm onClick={() => setDetailRow(r)}>详情</Btn>
                {canEdit && r.status !== 'archived' && <Btn sm onClick={() => setEditRow(r)}>编辑</Btn>}
                {canEdit && r.status === 'created' && <Btn sm kind="pri" disabled={busy} onClick={() => handleDispatch(r)}>发运放行</Btn>}
                {canEdit && (r.status === 'dispatched' || r.status === 'created') && (
                  <Btn sm kind="soft" onClick={() => setReceiveRow(r)}>录入回执</Btn>
                )}
                {canApprove && r.status === 'received' && r.diffAlert && !r.diffApproved && (
                  <Btn sm kind="danger" onClick={() => setDiffRow(r)}>异常复核</Btn>
                )}
                {canApprove && r.status === 'received' && (
                  <Btn sm kind="pri" disabled={busy} onClick={() => handleVerify(r)}>核销确认</Btn>
                )}
                {canApprove && (r.status === 'verified' || r.status === 'received') && (
                  <Btn sm kind="ok" disabled={busy} onClick={() => handleArchive(r)}>归档</Btn>
                )}
              </div>,
            },
          ]}
        />
        <Pager page={page} size={20} total={d?.total ?? 0} onChange={setPage} />
      </>}
    </Card>

    {editRow && (
      <SludgeEditModal
        row={editRow}
        plants={plants}
        defaultPlantId={plantId}
        onClose={() => setEditRow(null)}
        onSaved={res => { setEditRow(null); refreshAll(res) }}
      />
    )}

    {receiveRow && (
      <SludgeReceiveModal
        row={receiveRow}
        onClose={() => setReceiveRow(null)}
        onSaved={res => { setReceiveRow(null); refreshAll(res) }}
      />
    )}

    {diffRow && (
      <SludgeDiffApproveModal
        row={diffRow}
        onClose={() => setDiffRow(null)}
        onSaved={res => { setDiffRow(null); setLastError(''); refreshAll(res) }}
      />
    )}

    {detailRow && (
      <SludgeDetailDrawer
        row={detailRow}
        busy={busy}
        canEdit={canEdit}
        canApprove={canApprove}
        onClose={() => setDetailRow(null)}
        onDispatch={() => handleDispatch(detailRow)}
        onReceive={() => setReceiveRow(detailRow)}
        onDiffApprove={() => setDiffRow(detailRow)}
        onVerify={() => handleVerify(detailRow)}
        onArchive={() => handleArchive(detailRow)}
      />
    )}
  </>
}

function SludgeEditModal({ row, plants, defaultPlantId, onClose, onSaved }) {
  const isEdit = Boolean(row.id)
  const initialPlant = row.plantId ? String(row.plantId) : (defaultPlantId || (plants[0] ? String(plants[0].id) : ''))
  const [f, setF] = useState({
    plantId: initialPlant,
    sludgeType: row.sludgeType || 'dewatered',
    grossWeightKg: row.grossWeightKg != null ? String(row.grossWeightKg) : '',
    tareWeightKg: row.tareWeightKg != null ? String(row.tareWeightKg) : '',
    moisturePct: row.moisturePct != null ? String(row.moisturePct) : '78.5',
    carrierPlate: row.carrierPlate || '',
    gpsTrackNo: row.gpsTrackNo || '',
    destUnit: row.destUnit || '',
    destMethod: row.destMethod || '',
    remark: row.remark || '',
  })
  const [run, busy] = useAct()

  const preview = useMemo(() => {
    const g = Number(f.grossWeightKg)
    const t = Number(f.tareWeightKg)
    const m = Number(f.moisturePct)
    if (!Number.isFinite(g) || !Number.isFinite(t) || g <= t) return { net: null, dry: null }
    const net = g - t
    const dry = Number.isFinite(m) && m >= 0 && m <= 100 ? net * (1 - m / 100) : null
    return { net, dry }
  }, [f.grossWeightKg, f.tareWeightKg, f.moisturePct])

  const setField = k => v => setF(prev => ({ ...prev, [k]: v }))

  const submit = () => {
    const payload = {
      plantId: Number(f.plantId),
      sludgeType: f.sludgeType,
      grossWeightKg: Number(f.grossWeightKg),
      tareWeightKg: Number(f.tareWeightKg),
      moisturePct: Number(f.moisturePct),
      carrierPlate: f.carrierPlate.trim(),
      gpsTrackNo: f.gpsTrackNo.trim(),
      destUnit: f.destUnit.trim(),
      destMethod: f.destMethod.trim(),
      remark: f.remark.trim(),
    }
    const req = isEdit
      ? () => biz.put(`/t41-sludge-chem/sludge-manifests/${row.id}`, payload)
      : () => biz.post('/t41-sludge-chem/sludge-manifests', payload)
    run(req, isEdit ? '五联单已更新' : '污泥五联单已建单').then(res => { if (res) onSaved(res) })
  }

  return (
    <Modal
      title={isEdit ? `编辑五联单 · ${row.manifestNo}` : '新建污泥外运五联单'}
      onClose={onClose}
      width={620}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submit}>{isEdit ? '保存修改' : '提交建单'}</Btn>
      </>}
    >
      <div className="biz-form">
        {!isEdit && (
          <Field label="所属厂站" req>
            <PlantSelect value={f.plantId} onChange={setField('plantId')} all={false} plants={plants} />
          </Field>
        )}
        <Field label="污泥类型" req>
          <Select value={f.sludgeType} onChange={setField('sludgeType')} options={SLUDGE_TYPE_OPTIONS} />
        </Field>
        <Field label="出厂过磅毛重 (kg)" req>
          <Input type="number" step="0.01" value={f.grossWeightKg} onChange={setField('grossWeightKg')} placeholder="例如 31500" />
        </Field>
        <Field label="空车皮重 (kg)" req>
          <Input type="number" step="0.01" value={f.tareWeightKg} onChange={setField('tareWeightKg')} placeholder="例如 11500" />
        </Field>
        <Field label="出厂污泥含水率 (%)" req hint="0% ~ 100%">
          <Input type="number" step="0.1" value={f.moisturePct} onChange={setField('moisturePct')} placeholder="例如 78.5" />
        </Field>
        <Field label="服务端预览（净重 / 绝干泥）">
          <div className="biz-alert" style={{ margin: 0, padding: '8px 10px' }}>
            出厂净重：<b>{preview.net == null ? '--' : `${fmtN(preview.net, 2)} kg`}</b>；
            绝干泥量：<b>{preview.dry == null ? '--' : `${fmtN(preview.dry, 2)} kg`}</b>
          </div>
        </Field>
        <Field label="承运车牌号" req>
          <Input value={f.carrierPlate} onChange={setField('carrierPlate')} placeholder="例如 苏E·8821D" />
        </Field>
        <Field label="GPS 联单轨迹号">
          <Input value={f.gpsTrackNo} onChange={setField('gpsTrackNo')} placeholder="留空则在发运放行时自动分配" />
        </Field>
        <Field label="接收处置单位" req>
          <Input value={f.destUnit} onChange={setField('destUnit')} placeholder="例如 苏州城东环保能源热电厂" />
        </Field>
        <Field label="处置工艺方式">
          <Input value={f.destMethod} onChange={setField('destMethod')} placeholder="例如 协同焚烧发电 / 好氧堆肥" />
        </Field>
        <Field label="备注说明" full>
          <Area rows={2} value={f.remark} onChange={setField('remark')} placeholder="填写污泥泥质、封签编号或特殊说明" />
        </Field>
      </div>
    </Modal>
  )
}

function SludgeReceiveModal({ row, onClose, onSaved }) {
  const [receiptWeightKg, setReceiptWeightKg] = useState(row.receiptWeightKg != null ? String(row.receiptWeightKg) : '')
  const [remark, setRemark] = useState(row.remark || '')
  const [run, busy] = useAct()

  const previewDiff = useMemo(() => {
    const outNet = Number(row.outNetWeightKg)
    const rcpt = Number(receiptWeightKg)
    if (!Number.isFinite(outNet) || outNet <= 0 || !Number.isFinite(rcpt) || rcpt <= 0) return null
    return Math.abs(rcpt - outNet) / outNet * 100
  }, [row.outNetWeightKg, receiptWeightKg])

  const submit = () => {
    run(
      () => biz.post(`/t41-sludge-chem/sludge-manifests/${row.id}/receive`, {
        receiptWeightKg: Number(receiptWeightKg),
        remark: remark.trim(),
      }),
      `联单 ${row.manifestNo} 回执已录入`
    ).then(res => { if (res) onSaved(res) })
  }

  return (
    <Modal
      title={`录入处置场签收回执 · ${row.manifestNo}`}
      onClose={onClose}
      width={520}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submit}>确认签收回执</Btn>
      </>}
    >
      <div className="biz-alert" style={{ marginBottom: 12 }}>
        出厂净重：<b>{fmtKgOrDash(row.outNetWeightKg)}</b> · 承运车辆：<b>{row.carrierPlate}</b> · 处置单位：<b>{row.destUnit}</b>
      </div>
      <div className="biz-form">
        <Field label="处置场签收净重 (kg)" req full>
          <Input type="number" step="0.01" value={receiptWeightKg} onChange={setReceiptWeightKg} placeholder="输入处置场复磅净重（kg）" />
        </Field>
        {previewDiff != null && (
          <Field label="预计三段平衡偏差率" full>
            <div className={'biz-alert' + (previewDiff > 3 ? ' biz-err' : '')} style={{ margin: 0 }}>
              预计偏差率：<b>{fmtN(previewDiff, 2)}%</b>
              {previewDiff > 3 ? '（已超过 3% 硬门禁红线，签收后需先提交异常复核审批才可归档）' : '（处于 3% 合规范围内，可直接核销归档）'}
            </div>
          </Field>
        )}
        <Field label="签收备注" full>
          <Area rows={2} value={remark} onChange={setRemark} placeholder="选填：磅单编号或运输情况说明" />
        </Field>
      </div>
    </Modal>
  )
}

function SludgeDiffApproveModal({ row, onClose, onSaved }) {
  const [diffReason, setDiffReason] = useState(row.diffReason || '')
  const [run, busy] = useAct()

  const submit = () => {
    run(
      () => biz.post(`/t41-sludge-chem/sludge-manifests/${row.id}/diff-approve`, { diffReason: diffReason.trim() }),
      `联单 ${row.manifestNo} 异常偏差复核已通过`
    ).then(res => { if (res) onSaved(res) })
  }

  return (
    <Modal
      title={`三段平衡异常偏差复核审批 · ${row.manifestNo}`}
      onClose={onClose}
      width={540}
      footer={<>
        <Btn onClick={onClose}>取消</Btn>
        <Btn kind="danger" loading={busy} disabled={!diffReason.trim()} onClick={submit}>审批通过异常复核</Btn>
      </>}
    >
      <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
        出厂净重 <b>{fmtKgOrDash(row.outNetWeightKg)}</b>，处置回执净重 <b>{fmtKgOrDash(row.receiptWeightKg)}</b>，
        三段平衡偏差率 <b>{fmtPctOrDash(row.diffPct)}</b>（超过 3.0% 红线）。
        请核查 GPS 运输轨迹、地磅复校单据并填写合规差异说明后予以审批放行。
      </div>
      <Field label="异常差异原因与核查结论" req full>
        <Area
          rows={4}
          value={diffReason}
          onChange={setDiffReason}
          placeholder="例如：核查 GPS 轨迹无偏航停留，差异系长途运输沥水及处置场地磅零点复校所致，双方签字确认无抛洒。"
        />
      </Field>
    </Modal>
  )
}

function SludgeDetailDrawer({ row, busy, canEdit, canApprove, onClose, onDispatch, onReceive, onDiffApprove, onVerify, onArchive }) {
  const stp = manifestSteps(row.status)
  return (
    <Drawer
      title={`五联单详情 · ${row.manifestNo}`}
      sub={`${row.plantName || `厂站#${row.plantId}`} · ${row.sludgeTypeName || row.sludgeType}`}
      width={660}
      onClose={onClose}
      ext={<Tag c={STATUS_COLOR[row.status] || 'gray'}>{row.statusName || row.status}</Tag>}
      footer={<>
        {canEdit && row.status === 'created' && <Btn kind="pri" disabled={busy} onClick={onDispatch}>发运放行</Btn>}
        {canEdit && (row.status === 'dispatched' || row.status === 'created') && <Btn kind="soft" onClick={onReceive}>录入处置回执</Btn>}
        {canApprove && row.status === 'received' && row.diffAlert && !row.diffApproved && <Btn kind="danger" onClick={onDiffApprove}>异常复核审批</Btn>}
        {canApprove && row.status === 'received' && <Btn kind="pri" disabled={busy} onClick={onVerify}>核销确认</Btn>}
        {canApprove && (row.status === 'verified' || row.status === 'received') && <Btn kind="ok" disabled={busy} onClick={onArchive}>归档闭环</Btn>}
        <Btn onClick={onClose}>关闭</Btn>
      </>}
    >
      <Steps items={stp.items} cur={stp.cur} finished={stp.finished} />
      <div className="biz-stats" style={{ marginTop: 14 }}>
        <Stat k="出厂净重" v={fmtN(row.outNetWeightKg, 2)} unit="kg" tone="blue" sub={`毛 ${fmtN(row.grossWeightKg, 0)} - 皮 ${fmtN(row.tareWeightKg, 0)}`} />
        <Stat k="绝干泥量" v={fmtN(row.drySolidsKg, 2)} unit="kg" tone="purple" sub={`含水率 ${fmtPctOrDash(row.moisturePct)}`} />
        <Stat k="处置回执净重" v={row.receiptWeightKg == null ? '待签收' : fmtN(row.receiptWeightKg, 2)} unit={row.receiptWeightKg == null ? '' : 'kg'} tone="aqua" />
        <Stat k="三段平衡偏差" v={row.diffPct == null ? '待核算' : fmtN(row.diffPct, 2)} unit={row.diffPct == null ? '' : '%'}
          tone={row.diffAlert ? 'red' : 'green'} color={row.diffAlert ? '#dc2626' : '#16a34a'} />
      </div>

      <Card title="运输与处置联单信息" style={{ marginTop: 12 }}>
        <div className="biz-form">
          <Field label="承运车牌号"><div>{row.carrierPlate || '--'}</div></Field>
          <Field label="GPS 轨迹联单号"><div>{row.gpsTrackNo || '--'}</div></Field>
          <Field label="接收处置单位"><div>{row.destUnit || '--'}</div></Field>
          <Field label="处置工艺方式"><div>{row.destMethod || '--'}</div></Field>
          <Field label="建单人"><div>{row.creator || '--'}</div></Field>
          <Field label="发运放行人 / 时间"><div>{row.dispatcher || '--'} · {fmtT(row.outAt)}</div></Field>
          <Field label="处置场签收时间"><div>{fmtT(row.inAt)}</div></Field>
          <Field label="核销确认人"><div>{row.verifier || '--'}</div></Field>
          <Field label="备注" full><div>{row.remark || '--'}</div></Field>
        </div>
      </Card>

      {(row.diffAlert || row.diffApproved) && (
        <Card title="三段平衡异常复核记录" style={{ marginTop: 12 }}>
          {row.diffApproved ? (
            <div className="biz-form">
              <Field label="复核审批人"><div>{row.diffApprovedBy}</div></Field>
              <Field label="审批时间"><div>{fmtT(row.diffApprovedAt)}</div></Field>
              <Field label="复核原因与结论" full><div>{row.diffReason}</div></Field>
            </div>
          ) : (
            <div className="biz-alert biz-err" style={{ margin: 0 }}>
              当前偏差 {fmtPctOrDash(row.diffPct)} 已超过 3.0% 硬门禁，尚未完成异常复核审批，核销与归档接口将强制拦截。
            </div>
          )}
        </Card>
      )}
    </Drawer>
  )
}
