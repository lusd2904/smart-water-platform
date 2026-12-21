import React, { useMemo, useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Btn, Table, FilterBar, PlantSelect, Modal, Field, Input, Select, Area, fmtN } from './kit'

const empty = v => (v == null || v === '' ? '—' : v)
const money = v => (Number.isFinite(Number(v)) ? fmtN(Number(v), 2) : '—')

export default function ProjectChangeSettleOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [kind, setKind] = useState('projects')
  const [form, setForm] = useState(null)
  const [approveModal, setApproveModal] = useState(null)
  const [resolutionNo, setResolutionNo] = useState('')
  const [run, busy] = useAct()

  const projects = useLoad(() => biz.get('/t70-proj-settle/projects', { plantId }), [plantId])
  const changes = useLoad(() => biz.get('/t70-proj-settle/changes', { plantId }), [plantId])
  const settlements = useLoad(() => biz.get('/t70-proj-settle/settlements', { plantId }), [plantId])
  const payments = useLoad(() => biz.get('/t70-proj-settle/payments', { plantId }), [plantId])

  const rows = useMemo(
    () => ({
      projects: projects.data?.list || [],
      changes: changes.data?.list || [],
      settlements: settlements.data?.list || [],
      payments: payments.data?.list || [],
    }),
    [projects.data, changes.data, settlements.data, payments.data]
  )
  const reload = () => {
    projects.reload()
    changes.reload()
    settlements.reload()
    payments.reload()
  }

  const titles = { projects: '项目台账', changes: '设计变更', settlements: '竣工决算', payments: '决算拨付' }
  const defaults = {
    projects: { plantId: '', projectCode: '', projectName: '', approvedBudgetWan: '' },
    changes: { plantId: '', projectId: '', changeNo: '', reason: '', changeAmountWan: '', boardResolutionNo: '' },
    settlements: { plantId: '', projectId: '', settleNo: '', submittedWan: '', auditedWan: '', auditFirm: '' },
    payments: { plantId: '', projectId: '', settlementId: '', idempotencyKey: '', payAmountWan: '', handlerUserId: '' },
  }

  const open = type => {
    const pid = plantId || String(plants[0]?.id || '')
    const firstProj = rows.projects.find(p => String(p.plantId) === String(pid))
    setForm({ type, value: { ...defaults[type], plantId: pid, ...(type !== 'projects' && firstProj ? { projectId: String(firstProj.id) } : {}) } })
  }
  const set = (k, v) =>
    setForm(f =>
      f
        ? {
            ...f,
            value: {
              ...f.value,
              [k]: v,
              ...(k === 'plantId' ? { projectId: '', settlementId: '' } : {}),
              ...(k === 'projectId' ? { settlementId: '' } : {}),
            },
          }
        : f
    )

  const submit = async () => {
    if (!form) return
    const v = { ...form.value, plantId: Number(form.value.plantId) }
    if (form.type === 'projects') {
      v.approvedBudgetWan = Number(v.approvedBudgetWan)
    } else if (form.type === 'changes') {
      v.projectId = Number(v.projectId)
      v.changeAmountWan = Number(v.changeAmountWan)
    } else if (form.type === 'settlements') {
      v.projectId = Number(v.projectId)
      v.submittedWan = Number(v.submittedWan)
      v.auditedWan = Number(v.auditedWan)
    } else if (form.type === 'payments') {
      v.projectId = Number(v.projectId)
      v.settlementId = Number(v.settlementId)
      v.payAmountWan = Number(v.payAmountWan)
      v.handlerUserId = Number(v.handlerUserId)
    }
    const ok = await run(() => biz.post('/t70-proj-settle/' + form.type, v), '已保存')
    if (ok) {
      setForm(null)
      reload()
    }
  }

  const approve = async (type, row) => {
    if (type === 'changes') {
      setResolutionNo(row.boardResolutionNo || '')
      setApproveModal(row)
      return
    }
    const ok = await run(() => biz.put('/t70-proj-settle/' + type + '/' + row.id + '/approve', {}), '审批已完成')
    if (ok) reload()
  }

  const submitChangeApprove = async () => {
    if (!approveModal) return
    const ok = await run(
      () => biz.put('/t70-proj-settle/changes/' + approveModal.id + '/approve', { boardResolutionNo: resolutionNo }),
      '变更已审定'
    )
    if (ok) {
      setApproveModal(null)
      setResolutionNo('')
      reload()
    }
  }

  const projectOptions = rows.projects
    .filter(p => !form?.value?.plantId || String(p.plantId) === String(form.value.plantId))
    .map(p => ({ v: String(p.id), n: p.projectCode + ' · ' + p.projectName }))
  const settlementOptions = rows.settlements
    .filter(
      s =>
        s.status === '已审定' &&
        (!form?.value?.plantId || String(s.plantId) === String(form.value.plantId)) &&
        (!form?.value?.projectId || String(s.projectId) === String(form.value.projectId))
    )
    .map(s => ({ v: String(s.id), n: s.settleNo + ' · 审定 ' + money(s.auditedWan) + ' 万元' }))

  const columns = {
    projects: [
      { k: 'projectCode', t: '项目编号', w: 130 },
      { k: 'projectName', t: '项目名称', w: 210 },
      { k: 'approvedBudgetWan', t: '批复概算（万元）', num: true, r: r => money(r.approvedBudgetWan) },
      { k: 'approvedChangeWan', t: '已批变更（万元）', num: true, r: r => money(r.approvedChangeWan) },
      { k: 'paidWan', t: '累计拨付（万元）', num: true, r: r => money(r.paidWan) },
      { k: 'status', t: '状态', w: 130 },
      {
        k: 'op',
        t: '操作',
        r: r =>
          r.status === '在建' ? (
            <Btn sm kind="link" onClick={() => run(() => biz.put('/t70-proj-settle/projects/' + r.id + '/complete', {}), '项目已竣工待决算').then(ok => ok && reload())}>
              标记竣工
            </Btn>
          ) : (
            '—'
          ),
      },
    ],
    changes: [
      { k: 'changeNo', t: '变更编号', w: 150 },
      { k: 'projectId', t: '项目', r: r => rows.projects.find(p => p.id === r.projectId)?.projectName || '项目 #' + r.projectId },
      { k: 'reason', t: '变更原因', w: 220 },
      { k: 'changeAmountWan', t: '变更额（万元）', num: true, r: r => money(r.changeAmountWan) },
      { k: 'boardResolutionNo', t: '三重一大决议号', r: r => empty(r.boardResolutionNo) },
      { k: 'status', t: '状态' },
      { k: 'op', t: '操作', r: r => (r.status === '待审定' ? <Btn sm kind="pri" onClick={() => approve('changes', r)}>审定</Btn> : empty(r.approver)) },
    ],
    settlements: [
      { k: 'settleNo', t: '决算编号', w: 150 },
      { k: 'projectId', t: '项目', r: r => rows.projects.find(p => p.id === r.projectId)?.projectName || '项目 #' + r.projectId },
      { k: 'submittedWan', t: '送审（万元）', num: true, r: r => money(r.submittedWan) },
      { k: 'auditedWan', t: '审定（万元）', num: true, r: r => money(r.auditedWan) },
      { k: 'reductionRatePct', t: '审减率', num: true, r: r => (r.status === '已审定' ? money(r.reductionRatePct) + '%' : '待终审') },
      { k: 'status', t: '状态' },
      { k: 'op', t: '操作', r: r => (r.status === '待终审' ? <Btn sm kind="pri" onClick={() => approve('settlements', r)}>终审归档</Btn> : empty(r.finalApprover)) },
    ],
    payments: [
      { k: 'idempotencyKey', t: '幂等键', w: 190 },
      { k: 'settlementId', t: '决算单号', r: r => rows.settlements.find(s => s.id === r.settlementId)?.settleNo || '决算 #' + r.settlementId },
      { k: 'payAmountWan', t: '拨付金额（万元）', num: true, r: r => money(r.payAmountWan) },
      { k: 'handler', t: '经办人' },
      { k: 'approver', t: '审批人' },
      { k: 'status', t: '状态' },
      { k: 'paidAt', t: '拨付时间', r: r => (r.paidAt ? new Date(r.paidAt).toLocaleString('zh-CN') : '—') },
    ],
  }

  const active = { projects, changes, settlements, payments }[kind]

  return (
    <>
      <div className="biz-page-hd"><h2>基建变更超概红线与竣工决算防超付</h2></div>
      <div className="biz-alert biz-warn">累计设计变更超过批复概算 10% 时必须录入三重一大决议号；决算拨付累计金额不得超过审定金额。</div>
      <FilterBar right={<><Btn sm icon="refresh" onClick={reload}>刷新</Btn><Btn kind="pri" onClick={() => open(kind)}>+ 新增记录</Btn></>}>
        <PlantSelect value={plantId} onChange={setPlantId} plants={plants} />
      </FilterBar>
      <div className="biz-tabs">
        {Object.keys(titles).map(k => (
          <button type="button" key={k} className={'biz-tab' + (kind === k ? ' biz-on' : '')} onClick={() => setKind(k)}>
            {titles[k]} <span className="biz-tab-cnt">{rows[k].length}</span>
          </button>
        ))}
      </div>
      <Card flush title={titles[kind]} sub="金额单位：万元">
        <Table rows={rows[kind]} columns={columns[kind]} loading={active.loading} empty="暂无记录" />
      </Card>
      {form && (
        <Modal
          title={'新增' + titles[form.type]}
          onClose={() => setForm(null)}
          footer={<><Btn onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存</Btn></>}
        >
          <div className="biz-grid2">
            <Field label="厂站" req>
              <PlantSelect all={false} value={form.value.plantId || String(plants[0]?.id || '')} onChange={v => set('plantId', v)} plants={plants} />
            </Field>
            {form.type === 'projects' && (
              <>
                <Field label="项目编号" req><Input value={form.value.projectCode} onChange={v => set('projectCode', v)} /></Field>
                <Field label="项目名称" req><Input value={form.value.projectName} onChange={v => set('projectName', v)} /></Field>
                <Field label="批复概算（万元）" req><Input type="number" value={form.value.approvedBudgetWan} onChange={v => set('approvedBudgetWan', v)} /></Field>
              </>
            )}
            {form.type === 'changes' && (
              <>
                <Field label="项目" req><Select value={form.value.projectId} onChange={v => set('projectId', v)} options={projectOptions} all="请选择项目" /></Field>
                <Field label="变更编号" req><Input value={form.value.changeNo} onChange={v => set('changeNo', v)} /></Field>
                <Field label="变更金额（万元）" req><Input type="number" value={form.value.changeAmountWan} onChange={v => set('changeAmountWan', v)} /></Field>
                <Field label="变更原因" full req><Area value={form.value.reason} onChange={v => set('reason', v)} /></Field>
                <Field label="三重一大决议号"><Input value={form.value.boardResolutionNo} onChange={v => set('boardResolutionNo', v)} /></Field>
              </>
            )}
            {form.type === 'settlements' && (
              <>
                <Field label="项目" req><Select value={form.value.projectId} onChange={v => set('projectId', v)} options={projectOptions} all="请选择项目" /></Field>
                <Field label="决算编号" req><Input value={form.value.settleNo} onChange={v => set('settleNo', v)} /></Field>
                <Field label="送审金额（万元）" req><Input type="number" value={form.value.submittedWan} onChange={v => set('submittedWan', v)} /></Field>
                <Field label="审定金额（万元）" req><Input type="number" value={form.value.auditedWan} onChange={v => set('auditedWan', v)} /></Field>
                <Field label="审计机构"><Input value={form.value.auditFirm} onChange={v => set('auditFirm', v)} /></Field>
              </>
            )}
            {form.type === 'payments' && (
              <>
                <Field label="项目" req><Select value={form.value.projectId} onChange={v => set('projectId', v)} options={projectOptions} all="请选择项目" /></Field>
                <Field label="已审定决算单" req><Select value={form.value.settlementId} onChange={v => set('settlementId', v)} options={settlementOptions} all="请选择决算单" /></Field>
                <Field label="幂等键" req><Input value={form.value.idempotencyKey} onChange={v => set('idempotencyKey', v)} maxLength={96} /></Field>
                <Field label="本次拨付（万元）" req><Input type="number" value={form.value.payAmountWan} onChange={v => set('payAmountWan', v)} /></Field>
                <Field label="经办人用户编号" req><Input type="number" value={form.value.handlerUserId} onChange={v => set('handlerUserId', v)} /></Field>
              </>
            )}
          </div>
        </Modal>
      )}
      {approveModal && (
        <Modal
          title="审定设计变更"
          onClose={() => { setApproveModal(null); setResolutionNo('') }}
          footer={<><Btn onClick={() => { setApproveModal(null); setResolutionNo('') }}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitChangeApprove}>确认审定</Btn></>}
        >
          <p className="biz-muted">变更单：{approveModal.changeNo}（{money(approveModal.changeAmountWan)} 万元）。若累计变更超概算 10%，必须填写三重一大决议号。</p>
          <Field label="三重一大决议号"><Input value={resolutionNo} onChange={setResolutionNo} placeholder="超概 10% 时必填" /></Field>
        </Modal>
      )}
    </>
  )
}
