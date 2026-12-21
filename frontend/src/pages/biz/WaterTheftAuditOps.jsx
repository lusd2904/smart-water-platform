import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Stat,
  Tag, Btn, Modal, Field, Input, Area, Select, Check, FilterBar, fmtN, fmtT,
} from './kit'

const ROOT = '/t78-water-theft'

const TABS = [
  { k: 'cases', n: '窃水立案台账' },
  { k: 'assessments', n: '违约水量核定' },
  { k: 'recoveries', n: '违约金追缴核销' },
  { k: 'referrals', n: '重大案件移送执法' },
]

const METHOD_OPTIONS = [
  { v: '私接旁通', n: '私接旁通' },
  { v: '倒装水表', n: '倒装水表' },
  { v: '磁铁干扰', n: '磁铁干扰' },
  { v: '盗用消火栓', n: '盗用消火栓' },
]

const STATUS_MAP = {
  已立案: '已立案',
  待追缴: '待追缴',
  已结案: '已结案',
  移送执法: '移送执法',
  待复核: '待复核',
  已核定: '已核定',
  待核销: '待核销',
  已核销: '已核销',
  待批准: '待批准',
  已移送: '已移送',
}

const STATUS_COLOR = {
  已立案: 'blue',
  待追缴: 'orange',
  已结案: 'green',
  移送执法: 'red',
  待复核: 'orange',
  已核定: 'green',
  待核销: 'orange',
  已核销: 'green',
  待批准: 'purple',
  已移送: 'red',
}

const statusText = v => STATUS_MAP[v] || '其他状态'
const statusTag = v => <Tag c={STATUS_COLOR[v] || 'gray'} dot>{statusText(v)}</Tag>
const listOf = st => st.data?.list || []

const parseRequiredNum = (raw, label) => {
  const s = String(raw ?? '').trim()
  if (!s) throw new Error(`请输入${label}`)
  const n = Number(s)
  if (!Number.isFinite(n)) throw new Error(`${label}必须为有效数字`)
  return n
}

const initCaseForm = plantId => ({
  plantId,
  caseNo: '',
  accountNo: '',
  suspectName: '',
  theftMethod: '私接旁通',
  evidenceSummary: '',
  refusedRectify: false,
})

const initAssessForm = plantId => ({
  plantId,
  caseId: '',
  assessNo: '',
  diameterMm: '50',
  flowVelocityMs: '1.2',
  durationHours: '24',
  unitPriceYuan: '4.5',
  penaltyRate: '3',
})

const initRecoveryForm = plantId => ({
  plantId,
  caseId: '',
  assessmentId: '',
  bankReceiptNo: '',
  amountYuan: '',
})

const initReferralForm = plantId => ({
  plantId,
  caseId: '',
  referralNo: '',
  agencyName: '',
  legalBasis: '',
})

export default function WaterTheftAuditOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('cases')
  const [modal, setModal] = useState('')
  const [tick, setTick] = useState(0)
  const [caseForm, setCaseForm] = useState(() => initCaseForm(''))
  const [assessForm, setAssessForm] = useState(() => initAssessForm(''))
  const [recoveryForm, setRecoveryForm] = useState(() => initRecoveryForm(''))
  const [referralForm, setReferralForm] = useState(() => initReferralForm(''))
  const [run, busy] = useAct()

  const params = plantId ? { plantId } : {}
  const casesSt = useLoad(() => biz.get(ROOT + '/cases', params), [plantId, tick])
  const assessSt = useLoad(() => biz.get(ROOT + '/assessments', params), [plantId, tick])
  const recoverySt = useLoad(() => biz.get(ROOT + '/recoveries', params), [plantId, tick])
  const referralSt = useLoad(() => biz.get(ROOT + '/referrals', params), [plantId, tick])

  const cases = listOf(casesSt)
  const assessments = listOf(assessSt)
  const recoveries = listOf(recoverySt)
  const referrals = listOf(referralSt)

  const caseMap = useMemo(() => new Map(cases.map(x => [x.id, x])), [cases])
  const assessMap = useMemo(() => new Map(assessments.map(x => [x.id, x])), [assessments])

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => setModal('')
  const defaultPlant = () => String(plantId || plants[0]?.id || '')

  const execAction = async (fn, okMsg, closeAfter = false) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (closeAfter) closeModal()
      refresh()
    }
  }

  const openModal = kind => {
    const pid = defaultPlant()
    if (kind === 'case') setCaseForm(initCaseForm(pid))
    if (kind === 'assessment') setAssessForm(initAssessForm(pid))
    if (kind === 'recovery') setRecoveryForm(initRecoveryForm(pid))
    if (kind === 'referral') setReferralForm(initReferralForm(pid))
    setModal(kind)
  }

  const pendingRecoveryCount = cases.filter(x => x.status === '待追缴').length
  const referredCount = cases.filter(x => x.status === '移送执法').length
  const approvedPenaltySum = assessments
    .filter(x => x.status === '已核定')
    .reduce((sum, x) => sum + (Number(x.penaltyYuan) || 0), 0)
  const verifiedRecoverySum = recoveries
    .filter(x => x.status === '已核销')
    .reduce((sum, x) => sum + (Number(x.amountYuan) || 0), 0)

  const loadErr = [casesSt, assessSt, recoverySt, referralSt].find(x => x.error)

  const filedCaseOptions = useMemo(() => ([
    { v: '', n: '请选择已立案案件' },
    ...cases
      .filter(x => x.status === '已立案' && (!assessForm.plantId || String(x.plantId) === String(assessForm.plantId)))
      .map(x => ({ v: String(x.id), n: `${x.caseNo} · ${x.suspectName}` })),
  ]), [cases, assessForm.plantId])

  const approvedAssessOptions = useMemo(() => ([
    { v: '', n: '请选择已核定核定单' },
    ...assessments
      .filter(x => x.status === '已核定' && (!recoveryForm.plantId || String(x.plantId) === String(recoveryForm.plantId)))
      .map(x => {
        const c = caseMap.get(x.caseId)
        return { v: String(x.id), n: `${x.assessNo} · ${c ? c.caseNo : '案件#' + x.caseId} · 违约金 ${fmtN(x.penaltyYuan)} 元` }
      }),
  ]), [assessments, recoveryForm.plantId, caseMap])

  const referralCaseOptions = useMemo(() => ([
    { v: '', n: '请选择符合条件的涉案记录' },
    ...cases
      .filter(x => (x.status === '已立案' || x.status === '待追缴') && (!referralForm.plantId || String(x.plantId) === String(referralForm.plantId)))
      .map(x => ({
        v: String(x.id),
        n: `${x.caseNo} · ${x.suspectName}${x.refusedRectify ? '（拒不整改）' : ''}`,
      })),
  ]), [cases, referralForm.plantId])

  const caseCols = [
    { k: 'caseNo', t: '案件编号' },
    { k: 'accountNo', t: '涉事户号' },
    { k: 'suspectName', t: '嫌疑对象' },
    { k: 'theftMethod', t: '窃水方式' },
    { k: 'refusedRectify', t: '拒不整改', r: row => row.refusedRectify ? <Tag c="red">拒不整改</Tag> : <Tag c="gray">配合整改</Tag> },
    { k: 'evidenceSummary', t: '取证摘要', r: row => row.evidenceSummary || '--' },
    { k: 'foundAt', t: '立案发现时间', r: row => fmtT(row.foundAt) },
    { k: 'reporter', t: '立案人', r: row => row.reporter || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
  ]

  const assessCols = [
    { k: 'assessNo', t: '核定单号' },
    { k: 'caseId', t: '关联案号', r: row => caseMap.get(row.caseId)?.caseNo || `#${row.caseId}` },
    { k: 'diameterMm', t: '管径(mm)', num: true, r: row => fmtN(row.diameterMm, 1) },
    { k: 'flowVelocityMs', t: '流速(m/s)', num: true, r: row => fmtN(row.flowVelocityMs, 2) },
    { k: 'durationHours', t: '时长(h)', num: true, r: row => fmtN(row.durationHours, 1) },
    { k: 'unitPriceYuan', t: '水价(元/m³)', num: true, r: row => fmtN(row.unitPriceYuan, 2) },
    { k: 'penaltyRate', t: '倍率', num: true, r: row => fmtN(row.penaltyRate, 1) },
    { k: 'volumeM3', t: '核定水量(m³)', num: true, r: row => fmtN(row.volumeM3, 2) },
    { k: 'penaltyYuan', t: '违约金(元)', num: true, r: row => fmtN(row.penaltyYuan, 2) },
    { k: 'creator', t: '核算人', r: row => row.creator || '--' },
    { k: 'reviewer', t: '复核人', r: row => row.reviewer || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待复核' && (
        <Btn
          sm
          kind="pri"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/assessments/${row.id}/approve`, {}), '核定单已完成异人复核并转入待追缴')}
        >
          异人复核
        </Btn>
      ),
    },
  ]

  const recoveryCols = [
    { k: 'bankReceiptNo', t: '银行回单号' },
    { k: 'caseId', t: '关联案号', r: row => caseMap.get(row.caseId)?.caseNo || `#${row.caseId}` },
    { k: 'assessmentId', t: '关联核定单', r: row => assessMap.get(row.assessmentId)?.assessNo || `#${row.assessmentId}` },
    { k: 'amountYuan', t: '实缴金额(元)', num: true, r: row => fmtN(row.amountYuan, 2) },
    { k: 'creator', t: '登记人', r: row => row.creator || '--' },
    { k: 'reviewer', t: '核销人', r: row => row.reviewer || '--' },
    { k: 'verifiedAt', t: '核销时间', r: row => fmtT(row.verifiedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待核销' && (
        <Btn
          sm
          kind="ok"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/recoveries/${row.id}/verify`, {}), '银行回单已完成异人核销')}
        >
          异人核销
        </Btn>
      ),
    },
  ]

  const referralCols = [
    { k: 'referralNo', t: '移送单号' },
    { k: 'caseId', t: '关联案号', r: row => caseMap.get(row.caseId)?.caseNo || `#${row.caseId}` },
    { k: 'agencyName', t: '接收执法机关' },
    { k: 'legalBasis', t: '法律依据', r: row => row.legalBasis || '--' },
    { k: 'amountYuan', t: '涉案核定金额(元)', num: true, r: row => fmtN(row.amountYuan, 2) },
    { k: 'proposer', t: '提请人', r: row => row.proposer || '--' },
    { k: 'approver', t: '批准人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '批准时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待批准' && (
        <Btn
          sm
          kind="danger"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/referrals/${row.id}/approve`, {}), '重大案件已双签批准并移送行政执法')}
        >
          双签批准
        </Btn>
      ),
    },
  ]

  const submitCase = () => execAction(
    () => biz.post(`${ROOT}/cases`, {
      plantId: Number(caseForm.plantId),
      caseNo: caseForm.caseNo.trim(),
      accountNo: caseForm.accountNo.trim(),
      suspectName: caseForm.suspectName.trim(),
      theftMethod: caseForm.theftMethod,
      evidenceSummary: caseForm.evidenceSummary.trim(),
      refusedRectify: Boolean(caseForm.refusedRectify),
    }),
    '窃水稽查立案已登记',
    true,
  )

  const submitAssessment = () => execAction(
    async () => biz.post(`${ROOT}/assessments`, {
      plantId: Number(assessForm.plantId),
      caseId: Number(assessForm.caseId),
      assessNo: assessForm.assessNo.trim(),
      diameterMm: parseRequiredNum(assessForm.diameterMm, '窃水管径'),
      flowVelocityMs: parseRequiredNum(assessForm.flowVelocityMs, '核算流速'),
      durationHours: parseRequiredNum(assessForm.durationHours, '窃水时长'),
      unitPriceYuan: parseRequiredNum(assessForm.unitPriceYuan, '执行水价'),
      penaltyRate: parseRequiredNum(assessForm.penaltyRate, '违约金倍率'),
    }),
    '违约水量与金额核定单已创建',
    true,
  )

  const submitRecovery = () => {
    const selectedAssess = assessMap.get(Number(recoveryForm.assessmentId))
    return execAction(
      async () => biz.post(`${ROOT}/recoveries`, {
        plantId: Number(recoveryForm.plantId),
        caseId: Number(selectedAssess?.caseId || recoveryForm.caseId),
        assessmentId: Number(recoveryForm.assessmentId),
        bankReceiptNo: recoveryForm.bankReceiptNo.trim(),
        amountYuan: parseRequiredNum(recoveryForm.amountYuan, '实缴金额'),
      }),
      '银行回单追缴记录已登记',
      true,
    )
  }

  const submitReferral = () => execAction(
    () => biz.post(`${ROOT}/referrals`, {
      plantId: Number(referralForm.plantId),
      caseId: Number(referralForm.caseId),
      referralNo: referralForm.referralNo.trim(),
      agencyName: referralForm.agencyName.trim(),
      legalBasis: referralForm.legalBasis.trim(),
    }),
    '重大案件移送执法申请已提交',
    true,
  )

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">反窃水稽查与违约追缴</h2>
          <p className="biz-muted">窃水立案取证、截面积流速违约水量核定、银行回单防重追缴核销与重大案件移送执法双签</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="立案总数" v={cases.length} unit="宗" tone="blue" />
        <Stat k="待追缴案件" v={pendingRecoveryCount} unit="宗" tone="orange" />
        <Stat k="已核定违约金" v={fmtN(approvedPenaltySum, 2)} unit="元" tone="green" sub={`已核销 ${fmtN(verifiedRecoverySum, 2)} 元`} />
        <Stat k="已移送执法" v={referredCount} unit="宗" tone="red" />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      {tab === 'cases' && (
        <Card
          title="窃水稽查立案台账"
          ext={<Btn kind="pri" onClick={() => openModal('case')}>+ 新建稽查立案</Btn>}
        >
          <Table columns={caseCols} rows={cases} loading={casesSt.loading} empty="暂无窃水立案记录" />
        </Card>
      )}

      {tab === 'assessments' && (
        <Card
          title="违约水量与金额核定"
          sub="水量与违约金由服务端按截面积 × 流速 × 时长 × 3600 强制核算"
          ext={<Btn kind="pri" onClick={() => openModal('assessment')}>+ 新建核定单</Btn>}
        >
          <Table columns={assessCols} rows={assessments} loading={assessSt.loading} empty="暂无违约核定单" />
        </Card>
      )}

      {tab === 'recoveries' && (
        <Card
          title="违约金银行回单追缴核销"
          sub="银行回单号全局唯一防重，足额核销自动结案"
          ext={<Btn kind="pri" onClick={() => openModal('recovery')}>+ 登记追缴回单</Btn>}
        >
          <Table columns={recoveryCols} rows={recoveries} loading={recoverySt.loading} empty="暂无追缴回单记录" />
        </Card>
      )}

      {tab === 'referrals' && (
        <Card
          title="重大案件移送行政执法"
          sub="涉案核定违约金 ≥ 10000 元或拒不整改方可移送，须异人双签批准"
          ext={<Btn kind="pri" onClick={() => openModal('referral')}>+ 发起移送申请</Btn>}
        >
          <Table columns={referralCols} rows={referrals} loading={referralSt.loading} empty="暂无移送执法记录" />
        </Card>
      )}

      {modal === 'case' && (
        <Modal
          title="新建窃水稽查立案"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitCase}>确认立案</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={caseForm.plantId} onChange={v => setCaseForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="案件编号" req>
              <Input placeholder="例如 WT-CASE-202601" value={caseForm.caseNo} onChange={v => setCaseForm(s => ({ ...s, caseNo: v }))} />
            </Field>
            <Field label="涉事户号" req>
              <Input placeholder="例如 ACC-2026001" value={caseForm.accountNo} onChange={v => setCaseForm(s => ({ ...s, accountNo: v }))} />
            </Field>
            <Field label="嫌疑对象" req>
              <Input placeholder="单位或个人名称" value={caseForm.suspectName} onChange={v => setCaseForm(s => ({ ...s, suspectName: v }))} />
            </Field>
            <Field label="窃水方式" req>
              <Select value={caseForm.theftMethod} onChange={v => setCaseForm(s => ({ ...s, theftMethod: v }))} options={METHOD_OPTIONS} />
            </Field>
            <Field label="整改配合情况">
              <Check checked={caseForm.refusedRectify} onChange={v => setCaseForm(s => ({ ...s, refusedRectify: v }))}>
                嫌疑对象拒不整改
              </Check>
            </Field>
            <Field label="现场取证摘要" full>
              <Area rows={3} placeholder="记录私接管径、照片录像编号及现场笔录要点" value={caseForm.evidenceSummary} onChange={v => setCaseForm(s => ({ ...s, evidenceSummary: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'assessment' && (
        <Modal
          title="新建违约水量与金额核定单"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitAssessment}>提交待复核</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={assessForm.plantId} onChange={v => setAssessForm(s => ({ ...s, plantId: v, caseId: '' }))} />
            </Field>
            <Field label="关联立案案件" req>
              <Select value={assessForm.caseId} onChange={v => setAssessForm(s => ({ ...s, caseId: v }))} options={filedCaseOptions} />
            </Field>
            <Field label="核定单号" req>
              <Input placeholder="例如 WT-AS-202601" value={assessForm.assessNo} onChange={v => setAssessForm(s => ({ ...s, assessNo: v }))} />
            </Field>
            <Field label="窃水管径（mm）" req>
              <Input type="number" min="1" step="1" value={assessForm.diameterMm} onChange={v => setAssessForm(s => ({ ...s, diameterMm: v }))} />
            </Field>
            <Field label="核算流速（m/s）" req>
              <Input type="number" min="0.01" step="0.1" value={assessForm.flowVelocityMs} onChange={v => setAssessForm(s => ({ ...s, flowVelocityMs: v }))} />
            </Field>
            <Field label="窃水时长（小时）" req>
              <Input type="number" min="0.1" step="1" value={assessForm.durationHours} onChange={v => setAssessForm(s => ({ ...s, durationHours: v }))} />
            </Field>
            <Field label="执行水价（元/m³）" req>
              <Input type="number" min="0.01" step="0.1" value={assessForm.unitPriceYuan} onChange={v => setAssessForm(s => ({ ...s, unitPriceYuan: v }))} />
            </Field>
            <Field label="违约金倍率" req>
              <Input type="number" min="0.1" step="0.5" value={assessForm.penaltyRate} onChange={v => setAssessForm(s => ({ ...s, penaltyRate: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'recovery' && (
        <Modal
          title="登记违约金追缴银行回单"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitRecovery}>提交待核销</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={recoveryForm.plantId} onChange={v => setRecoveryForm(s => ({ ...s, plantId: v, assessmentId: '', caseId: '' }))} />
            </Field>
            <Field label="已核定核定单" req>
              <Select
                value={recoveryForm.assessmentId}
                onChange={v => {
                  const found = assessMap.get(Number(v))
                  setRecoveryForm(s => ({ ...s, assessmentId: v, caseId: found ? String(found.caseId) : '' }))
                }}
                options={approvedAssessOptions}
              />
            </Field>
            <Field label="银行回单号（防重）" req>
              <Input placeholder="输入唯一银行电子回单号" value={recoveryForm.bankReceiptNo} onChange={v => setRecoveryForm(s => ({ ...s, bankReceiptNo: v }))} />
            </Field>
            <Field label="实缴金额（元）" req>
              <Input type="number" min="0.01" step="0.01" value={recoveryForm.amountYuan} onChange={v => setRecoveryForm(s => ({ ...s, amountYuan: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'referral' && (
        <Modal
          title="发起重大案件移送行政执法"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="danger" loading={busy} onClick={submitReferral}>提交双签审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={referralForm.plantId} onChange={v => setReferralForm(s => ({ ...s, plantId: v, caseId: '' }))} />
            </Field>
            <Field label="关联窃水案件" req>
              <Select value={referralForm.caseId} onChange={v => setReferralForm(s => ({ ...s, caseId: v }))} options={referralCaseOptions} />
            </Field>
            <Field label="移送单号" req>
              <Input placeholder="例如 WT-REF-202601" value={referralForm.referralNo} onChange={v => setReferralForm(s => ({ ...s, referralNo: v }))} />
            </Field>
            <Field label="接收行政执法机关" req>
              <Input placeholder="例如 市水务综合行政执法支队" value={referralForm.agencyName} onChange={v => setReferralForm(s => ({ ...s, agencyName: v }))} />
            </Field>
            <Field label="移送法律依据与案情摘要" req full>
              <Area rows={3} placeholder="说明涉案违约金额或拒不整改事实及适用条例条款" value={referralForm.legalBasis} onChange={v => setReferralForm(s => ({ ...s, legalBasis: v }))} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
