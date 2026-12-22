import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Stat,
  Tag, Btn, Modal, Field, Input, Area, Select, Check, FilterBar, fmtN, fmtT,
  toast, askText,
} from './kit'

const ROOT = '/t86-pipe-disinf'

const TABS = [
  { k: 'sections', n: '待并网管段台账' },
  { k: 'tests', n: '试压与高氯浸泡' },
  { k: 'samples', n: '冲洗末梢化验' },
  { k: 'permits', n: '并网双签许可' },
]

const SECTION_STATUS_OPTIONS = [
  { v: '待试压消毒', n: '待试压消毒' },
  { v: '复检整改锁定', n: '复检整改锁定' },
  { v: '已获准并网', n: '已获准并网' },
]

const STATUS_COLOR = {
  待试压消毒: 'blue',
  复检整改锁定: 'red',
  已获准并网: 'green',
  待审批: 'orange',
  已核准并网: 'green',
  已驳回: 'gray',
}

const statusTag = v => <Tag c={STATUS_COLOR[v] || 'gray'} dot>{v || '未知状态'}</Tag>
const listOf = st => (Array.isArray(st?.data?.list) ? st.data.list : [])

const pad2 = n => String(n).padStart(2, '0')
const toLocalInputValue = d => (
  `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}`
)

function parseRequiredNum(raw, label) {
  const text = String(raw ?? '').trim()
  if (text === '') throw new Error(`请填写${label}`)
  const value = Number(text)
  if (!Number.isFinite(value)) throw new Error(`${label}不是有效数值`)
  return value
}

function toISOStringField(raw, label, required = false) {
  const text = String(raw ?? '').trim()
  if (text === '') {
    if (required) throw new Error(`请选择${label}`)
    return ''
  }
  const d = new Date(text)
  if (Number.isNaN(d.getTime())) throw new Error(`${label}时间格式无效`)
  return d.toISOString()
}

const initSectionForm = plantId => ({
  plantId,
  sectionCode: '',
  roadName: '',
  dnMm: '',
  lengthM: '',
  workMpa: '',
})

const initTestForm = plantId => ({
  plantId,
  sectionId: '',
  testNo: '',
  testMpa: '',
  dropMpa: '',
  soakHours: '',
  chlorineMgL: '',
  testedAt: toLocalInputValue(new Date()),
  remark: '',
})

const initSampleForm = plantId => ({
  plantId,
  sectionId: '',
  sampleNo: '',
  turbidityNtu: '',
  residualClMgL: '',
  coliformDetected: false,
  sampledAt: toLocalInputValue(new Date()),
  remark: '',
})

const initPermitForm = plantId => ({
  plantId,
  sectionId: '',
  permitNo: '',
  tieInNote: '',
})

export default function SupplyPipeDisinfOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [sectionStatus, setSectionStatus] = useState('')
  const [tab, setTab] = useState('sections')
  const [modal, setModal] = useState('')
  const [tick, setTick] = useState(0)

  const [sectionForm, setSectionForm] = useState(() => initSectionForm(''))
  const [testForm, setTestForm] = useState(() => initTestForm(''))
  const [sampleForm, setSampleForm] = useState(() => initSampleForm(''))
  const [permitForm, setPermitForm] = useState(() => initPermitForm(''))
  const [run, busy] = useAct()

  const baseParams = plantId ? { plantId } : {}
  const sectionParams = {
    ...(plantId ? { plantId } : {}),
    ...(sectionStatus ? { status: sectionStatus } : {}),
  }

  const sectionsSt = useLoad(() => biz.get(`${ROOT}/sections`, sectionParams), [plantId, sectionStatus, tick])
  const testsSt = useLoad(() => biz.get(`${ROOT}/tests`, baseParams), [plantId, tick])
  const samplesSt = useLoad(() => biz.get(`${ROOT}/samples`, baseParams), [plantId, tick])
  const permitsSt = useLoad(() => biz.get(`${ROOT}/permits`, baseParams), [plantId, tick])

  const sections = listOf(sectionsSt)
  const tests = listOf(testsSt)
  const samples = listOf(samplesSt)
  const permits = listOf(permitsSt)

  const plantMap = useMemo(
    () => new Map(plants.map(p => [Number(p.id), p.shortName || p.name || `水厂#${p.id}`])),
    [plants],
  )
  const sectionMap = useMemo(
    () => new Map(sections.map(s => [Number(s.id), s])),
    [sections],
  )

  // 弹窗打开或水厂列表异步到达时，自动补填默认归属水厂 ID
  useEffect(() => {
    if (!modal || !plants.length) return
    const fallbackPid = String(plantId || plants[0]?.id || '')
    if (!fallbackPid) return
    if (modal === 'section' && !sectionForm.plantId) {
      setSectionForm(prev => ({ ...prev, plantId: fallbackPid }))
    } else if (modal === 'test' && !testForm.plantId) {
      setTestForm(prev => ({ ...prev, plantId: fallbackPid }))
    } else if (modal === 'sample' && !sampleForm.plantId) {
      setSampleForm(prev => ({ ...prev, plantId: fallbackPid }))
    } else if (modal === 'permit' && !permitForm.plantId) {
      setPermitForm(prev => ({ ...prev, plantId: fallbackPid }))
    }
  }, [modal, plants, plantId, sectionForm.plantId, testForm.plantId, sampleForm.plantId, permitForm.plantId])

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => setModal('')
  const defaultPlant = () => String(plantId || plants[0]?.id || '')

  const execAction = async (fn, okMsg, closeAfter = false) => {
    const res = await run(fn, okMsg)
    if (res) {
      if (closeAfter) closeModal()
      refresh()
    }
    return res
  }

  const openModal = kind => {
    const pid = defaultPlant()
    if (kind === 'section') setSectionForm(initSectionForm(pid))
    if (kind === 'test') setTestForm(initTestForm(pid))
    if (kind === 'sample') setSampleForm(initSampleForm(pid))
    if (kind === 'permit') setPermitForm(initPermitForm(pid))
    setModal(kind)
  }

  const lockedCount = sections.filter(s => s.status === '复检整改锁定').length
  const tiedInCount = sections.filter(s => s.status === '已获准并网').length
  const passedTestsCount = tests.filter(t => t.passed).length
  const passedSamplesCount = samples.filter(s => s.passed).length
  const pendingPermitsCount = permits.filter(p => p.status === '待审批').length
  const totalLengthM = sections.reduce((sum, s) => sum + (Number(s.lengthM) || 0), 0)

  const loadErr = [sectionsSt, testsSt, samplesSt, permitsSt].find(x => x.error)

  const tabItems = TABS.map(t => {
    if (t.k === 'permits' && pendingPermitsCount) return { ...t, c: pendingPermitsCount }
    return t
  })

  const sectionLabel = id => {
    const s = sectionMap.get(Number(id))
    return s ? `${s.sectionCode} · ${s.roadName}（DN${s.dnMm}）` : `管段#${id}`
  }

  const buildSectionOptions = (pid, placeholder) => ([
    { v: '', n: placeholder },
    ...sections
      .filter(s => s.status !== '已获准并网' && (!pid || String(s.plantId) === String(pid)))
      .map(s => ({
        v: String(s.id),
        n: `${s.sectionCode} · ${s.roadName}（DN${s.dnMm} · 工作压 ${fmtN(s.workMpa, 2)} MPa · ${s.status}）`,
      })),
  ])

  const testSectionOptions = useMemo(
    () => buildSectionOptions(testForm.plantId, '请选择待试压/复检供水管段'),
    [sections, testForm.plantId],
  )
  const sampleSectionOptions = useMemo(
    () => buildSectionOptions(sampleForm.plantId, '请选择待冲洗化验供水管段'),
    [sections, sampleForm.plantId],
  )
  const permitSectionOptions = useMemo(
    () => buildSectionOptions(permitForm.plantId, '请选择申请并网通水供水管段'),
    [sections, permitForm.plantId],
  )

  const sectionCols = [
    { k: 'plantId', t: '归属水厂', r: row => plantMap.get(Number(row.plantId)) || `水厂#${row.plantId}` },
    { k: 'sectionCode', t: '管段编号' },
    { k: 'roadName', t: '所在道路/管段名称' },
    { k: 'dnMm', t: '管径(mm)', num: true, r: row => `DN${row.dnMm}` },
    { k: 'lengthM', t: '长度(m)', num: true, r: row => fmtN(row.lengthM, 2) },
    { k: 'workMpa', t: '工作压力(MPa)', num: true, r: row => fmtN(row.workMpa, 2) },
    {
      k: 'reqMpa',
      t: '试压门限(1.5×)',
      num: true,
      r: row => fmtN(Math.round(Number(row.workMpa || 0) * 1.5 * 100) / 100, 2),
    },
    { k: 'lastTestFailAt', t: '最近试压失败', r: row => fmtT(row.lastTestFailAt) },
    { k: 'lastLabFailAt', t: '最近化验失败', r: row => fmtT(row.lastLabFailAt) },
    { k: 'creator', t: '建档人', r: row => row.creator || '--' },
    { k: 'status', t: '管段状态', r: row => statusTag(row.status) },
  ]

  const testCols = [
    { k: 'testNo', t: '试压单号' },
    { k: 'plantId', t: '归属水厂', r: row => plantMap.get(Number(row.plantId)) || `水厂#${row.plantId}` },
    { k: 'sectionId', t: '关联管段', r: row => sectionLabel(row.sectionId) },
    { k: 'testMpa', t: '试验压力(MPa)', num: true, r: row => fmtN(row.testMpa, 2) },
    { k: 'dropMpa', t: '稳压压降(MPa)', num: true, r: row => fmtN(row.dropMpa, 2) },
    { k: 'soakHours', t: '浸泡时长(h)', num: true, r: row => fmtN(row.soakHours, 2) },
    { k: 'chlorineMgL', t: '有效氯(mg/L)', num: true, r: row => fmtN(row.chlorineMgL, 2) },
    {
      k: 'passed',
      t: 'GB 50268 判定',
      r: row => (row.passed
        ? <Tag c="green" dot>试压浸泡合格</Tag>
        : <Tag c="red" dot>不合格锁定</Tag>),
    },
    { k: 'inspector', t: '检验人', r: row => row.inspector || '--' },
    { k: 'testedAt', t: '完成时间', r: row => fmtT(row.testedAt) },
    { k: 'remark', t: '备注', r: row => row.remark || '--' },
  ]

  const sampleCols = [
    { k: 'sampleNo', t: '化验单号' },
    { k: 'plantId', t: '归属水厂', r: row => plantMap.get(Number(row.plantId)) || `水厂#${row.plantId}` },
    { k: 'sectionId', t: '关联管段', r: row => sectionLabel(row.sectionId) },
    { k: 'turbidityNtu', t: '浊度(NTU)', num: true, r: row => fmtN(row.turbidityNtu, 2) },
    { k: 'residualClMgL', t: '末梢余氯(mg/L)', num: true, r: row => fmtN(row.residualClMgL, 2) },
    {
      k: 'coliformDetected',
      t: '大肠菌群',
      r: row => (row.coliformDetected
        ? <Tag c="red" dot>检出超标</Tag>
        : <Tag c="green">未检出</Tag>),
    },
    {
      k: 'passed',
      t: '水质判定',
      r: row => (row.passed
        ? <Tag c="green" dot>化验合格</Tag>
        : <Tag c="red" dot>不合格锁定</Tag>),
    },
    { k: 'analyst', t: '化验人', r: row => row.analyst || '--' },
    { k: 'sampledAt', t: '采样化验时间', r: row => fmtT(row.sampledAt) },
    { k: 'remark', t: '备注', r: row => row.remark || '--' },
  ]

  const permitCols = [
    { k: 'permitNo', t: '并网许可单号' },
    { k: 'plantId', t: '归属水厂', r: row => plantMap.get(Number(row.plantId)) || `水厂#${row.plantId}` },
    { k: 'sectionId', t: '关联管段', r: row => sectionLabel(row.sectionId) },
    { k: 'tieInNote', t: '并网通水说明', r: row => row.tieInNote || '--' },
    { k: 'creator', t: '申请人', r: row => row.creator || '--' },
    { k: 'approver', t: '审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: row => fmtT(row.approvedAt) },
    { k: 'rejectReason', t: '驳回意见', r: row => row.rejectReason || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待审批' && (
        <div style={{ display: 'flex', gap: 6 }}>
          <Btn
            sm
            kind="ok"
            loading={busy}
            onClick={() => execAction(
              () => biz.put(`${ROOT}/permits/${Number(row.id)}/approve`, {}),
              '已通过试压浸泡、连续两次水质化验与三方异人双签核准并网',
            )}
          >
            核准并网
          </Btn>
          <Btn
            sm
            kind="danger"
            loading={busy}
            onClick={async () => {
              const reason = await askText('驳回管段并网通水许可申请', {
                placeholder: '填写驳回意见（选填）',
                okText: '确认驳回',
                danger: true,
              })
              if (reason === null) return
              await execAction(
                () => biz.put(`${ROOT}/permits/${Number(row.id)}/reject`, { reason }),
                '已驳回管段并网通水许可申请',
              )
            }}
          >
            驳回
          </Btn>
        </div>
      ),
    },
  ]

  const submitSection = () => execAction(
    async () => {
      const pid = parseRequiredNum(sectionForm.plantId, '归属水厂')
      const dnMm = parseRequiredNum(sectionForm.dnMm, '管径 DN(mm)')
      if (!Number.isInteger(dnMm) || dnMm <= 0) {
        throw new Error('管径 DN(mm) 必须为大于 0 的整数')
      }
      const lengthM = parseRequiredNum(sectionForm.lengthM, '管段长度(m)')
      const workMpa = parseRequiredNum(sectionForm.workMpa, '工作压力(MPa)')
      return biz.post(`${ROOT}/sections`, {
        plantId: pid,
        sectionCode: sectionForm.sectionCode.trim(),
        roadName: sectionForm.roadName.trim(),
        dnMm,
        lengthM,
        workMpa,
      })
    },
    '待并网供水管段台账已登记',
    true,
  )

  const submitTest = async () => {
    const res = await run(async () => {
      const pid = parseRequiredNum(testForm.plantId, '归属水厂')
      const sid = parseRequiredNum(testForm.sectionId, '关联供水管段')
      const testMpa = parseRequiredNum(testForm.testMpa, '试验压力(MPa)')
      const dropMpa = parseRequiredNum(testForm.dropMpa, '稳压压降(MPa)')
      const soakHours = parseRequiredNum(testForm.soakHours, '高氯浸泡时长(h)')
      const chlorineMgL = parseRequiredNum(testForm.chlorineMgL, '有效氯浓度(mg/L)')
      const testedAt = toISOStringField(testForm.testedAt, '试压消毒完成时间', false)
      return biz.post(`${ROOT}/tests`, {
        plantId: pid,
        sectionId: sid,
        testNo: testForm.testNo.trim(),
        testMpa,
        dropMpa,
        soakHours,
        chlorineMgL,
        testedAt,
        remark: testForm.remark.trim(),
      })
    })
    if (res) {
      if (res.passed) {
        toast.ok('水压试验与高氯浸泡记录已登记且 GB 50268 判定合格')
      } else {
        toast.err('试压或高氯浸泡指标未达标！记录已留证落库，管段已自动锁定待返工复检')
      }
      closeModal()
      refresh()
    }
  }

  const submitSample = async () => {
    const res = await run(async () => {
      const pid = parseRequiredNum(sampleForm.plantId, '归属水厂')
      const sid = parseRequiredNum(sampleForm.sectionId, '关联供水管段')
      const turbidityNtu = parseRequiredNum(sampleForm.turbidityNtu, '浊度(NTU)')
      const residualClMgL = parseRequiredNum(sampleForm.residualClMgL, '末梢余氯(mg/L)')
      const sampledAt = toISOStringField(sampleForm.sampledAt, '采样化验时间', false)
      return biz.post(`${ROOT}/samples`, {
        plantId: pid,
        sectionId: sid,
        sampleNo: sampleForm.sampleNo.trim(),
        turbidityNtu,
        residualClMgL,
        coliformDetected: !!sampleForm.coliformDetected,
        sampledAt,
        remark: sampleForm.remark.trim(),
      })
    })
    if (res) {
      if (res.passed) {
        toast.ok('冲洗末梢水质化验合格已入账（并网须满足连续两次合格）')
      } else {
        toast.err('冲洗水质化验不合格！记录已留证落库，管段已自动锁定并重置连续双检基线')
      }
      closeModal()
      refresh()
    }
  }

  const submitPermit = () => execAction(
    async () => {
      const pid = parseRequiredNum(permitForm.plantId, '归属水厂')
      const sid = parseRequiredNum(permitForm.sectionId, '关联供水管段')
      return biz.post(`${ROOT}/permits`, {
        plantId: pid,
        sectionId: sid,
        permitNo: permitForm.permitNo.trim(),
        tieInNote: permitForm.tieInNote.trim(),
      })
    },
    '管段并网通水许可申请已提交待三方异人双签核准',
    true,
  )

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">新建/大修供水主干管试压消毒与并网通水双签管控</h2>
          <p className="biz-muted">严格落实 GB 50268 试压与高氯浸泡达标判定、冲洗末梢连续两次水质化验硬门禁及三方异人双签核准并网</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat
          k="管控主干管段"
          v={sections.length}
          unit="段"
          tone="blue"
          sub={`总长 ${fmtN(totalLengthM, 1)} m · 已并网 ${tiedInCount} 段`}
        />
        <Stat
          k="复检整改锁定"
          v={lockedCount}
          unit="段"
          tone="red"
          sub="试压/化验不合格自动锁定并推进基线"
        />
        <Stat
          k="合格试压 / 化验"
          v={`${passedTestsCount} / ${passedSamplesCount}`}
          unit="份"
          tone="green"
          sub={`总试压 ${tests.length} 份 · 总化验 ${samples.length} 份`}
        />
        <Stat
          k="待审批并网许可"
          v={pendingPermitsCount}
          unit="单"
          tone="orange"
          sub="须试压达标+连续双检合格+三方异人双签"
        />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
        <Select
          value={sectionStatus}
          onChange={setSectionStatus}
          all="全部管段状态"
          options={SECTION_STATUS_OPTIONS}
          style={{ minWidth: 150 }}
        />
      </FilterBar>

      <Tabs items={tabItems} value={tab} onChange={setTab} />

      {tab === 'sections' && (
        <Card
          title="待并网新建/大修供水主干管段台账"
          sub="维护设计管径、长度与工作压力；试压失败与化验失败独立记录单调基线，防止跨表 ID 混用"
          ext={<Btn kind="pri" onClick={() => openModal('section')}>+ 登记管段</Btn>}
        >
          <Table columns={sectionCols} rows={sections} loading={sectionsSt.loading} empty="暂无供水主干管段台账记录" />
        </Card>
      )}

      {tab === 'tests' && (
        <Card
          title="水压试验与高氯消毒浸泡记录"
          sub="服务端按试验压 >= 1.5×工作压、压降 <= 0.05 MPa、浸泡 >= 24h、有效氯 >= 20 mg/L 自动判定；不合格留证落库并自动锁定"
          ext={<Btn kind="pri" onClick={() => openModal('test')}>+ 录入试压浸泡</Btn>}
        >
          <Table columns={testCols} rows={tests} loading={testsSt.loading} empty="暂无水压试验与高氯浸泡记录" />
        </Card>
      )}

      {tab === 'samples' && (
        <Card
          title="冲洗后末梢水质化验单"
          sub="服务端按浊度 <= 1.0 NTU、末梢余氯 0.3~4.0 mg/L 且大肠菌群未检出自动判定；并网核准强校验最新连续两次全部合格"
          ext={<Btn kind="pri" onClick={() => openModal('sample')}>+ 录入水质化验</Btn>}
        >
          <Table columns={sampleCols} rows={samples} loading={samplesSt.loading} empty="暂无冲洗末梢水质化验记录" />
        </Card>
      )}

      {tab === 'permits' && (
        <Card
          title="供水管段并网通水三方双签许可"
          sub="核准并网硬门禁：最新试压合格晚于试压失败基线 + 最新连续两次化验合格晚于化验失败基线 + 审批人不同于申请人、试压检验人、最新化验人"
          ext={<Btn kind="pri" onClick={() => openModal('permit')}>+ 申请并网许可</Btn>}
        >
          <Table columns={permitCols} rows={permits} loading={permitsSt.loading} empty="暂无并网通水许可申请单" />
        </Card>
      )}

      {modal === 'section' && (
        <Modal
          title="登记新建/大修供水主干管段"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitSection}>确认登记</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂"
                value={sectionForm.plantId}
                onChange={v => setSectionForm(s => ({ ...s, plantId: v }))}
              />
            </Field>
            <Field label="管段编号" req>
              <Input
                placeholder="例如 PD-SEC-2026-001"
                value={sectionForm.sectionCode}
                onChange={v => setSectionForm(s => ({ ...s, sectionCode: v }))}
              />
            </Field>
            <Field label="所在道路/管段名称" req full>
              <Input
                placeholder="例如 滨江大道DN600主干管改造段"
                value={sectionForm.roadName}
                onChange={v => setSectionForm(s => ({ ...s, roadName: v }))}
              />
            </Field>
            <Field label="设计管径 DN（mm）" req>
              <Input
                type="number"
                min="1"
                step="1"
                placeholder="须大于 0，例如 600"
                value={sectionForm.dnMm}
                onChange={v => setSectionForm(s => ({ ...s, dnMm: v }))}
              />
            </Field>
            <Field label="管段长度（m）" req>
              <Input
                type="number"
                min="0.01"
                step="0.01"
                placeholder="须大于 0，例如 850"
                value={sectionForm.lengthM}
                onChange={v => setSectionForm(s => ({ ...s, lengthM: v }))}
              />
            </Field>
            <Field label="设计工作压力（MPa）" req full hint="试压门限将按 1.5 × 工作压力（保留两位小数）自动计算">
              <Input
                type="number"
                min="0.01"
                step="0.01"
                placeholder="须大于 0，例如 0.60"
                value={sectionForm.workMpa}
                onChange={v => setSectionForm(s => ({ ...s, workMpa: v }))}
              />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'test' && (
        <Modal
          title="录入水压试验与高氯浸泡记录"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitTest}>提交试压记录</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂"
                value={testForm.plantId}
                onChange={v => setTestForm(s => ({ ...s, plantId: v, sectionId: '' }))}
              />
            </Field>
            <Field label="关联供水管段" req>
              <Select
                value={testForm.sectionId}
                onChange={v => setTestForm(s => ({ ...s, sectionId: v }))}
                options={testSectionOptions}
              />
            </Field>
            <Field label="试压消毒单号" req>
              <Input
                placeholder="例如 PD-TST-2026-001"
                value={testForm.testNo}
                onChange={v => setTestForm(s => ({ ...s, testNo: v }))}
              />
            </Field>
            <Field label="试压消毒完成时间" hint="不得晚于当前时间 1 分钟以上">
              <Input
                type="datetime-local"
                value={testForm.testedAt}
                onChange={v => setTestForm(s => ({ ...s, testedAt: v }))}
              />
            </Field>
            <Field label="试验压力（MPa）" req hint="达标门限 >= 1.5 × 工作压力">
              <Input
                type="number"
                min="0.01"
                step="0.01"
                placeholder="例如 0.95"
                value={testForm.testMpa}
                onChange={v => setTestForm(s => ({ ...s, testMpa: v }))}
              />
            </Field>
            <Field label="稳压压降（MPa）" req hint="达标门限 <= 0.05 MPa">
              <Input
                type="number"
                min="0"
                step="0.01"
                placeholder="例如 0.02"
                value={testForm.dropMpa}
                onChange={v => setTestForm(s => ({ ...s, dropMpa: v }))}
              />
            </Field>
            <Field label="高氯浸泡时长（h）" req hint="达标门限 >= 24.0 小时">
              <Input
                type="number"
                min="0.01"
                step="0.1"
                placeholder="例如 24.5"
                value={testForm.soakHours}
                onChange={v => setTestForm(s => ({ ...s, soakHours: v }))}
              />
            </Field>
            <Field label="消毒液有效氯（mg/L）" req hint="达标门限 >= 20.0 mg/L">
              <Input
                type="number"
                min="0"
                step="0.1"
                placeholder="例如 25.0"
                value={testForm.chlorineMgL}
                onChange={v => setTestForm(s => ({ ...s, chlorineMgL: v }))}
              />
            </Field>
            <Field label="现场试压与浸泡说明" full>
              <Area
                rows={3}
                placeholder="记录打压泵表号、稳压巡线情况及排氯中和措施"
                value={testForm.remark}
                onChange={v => setTestForm(s => ({ ...s, remark: v }))}
              />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'sample' && (
        <Modal
          title="录入冲洗后末梢水质化验单"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitSample}>提交化验单</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂"
                value={sampleForm.plantId}
                onChange={v => setSampleForm(s => ({ ...s, plantId: v, sectionId: '' }))}
              />
            </Field>
            <Field label="关联供水管段" req>
              <Select
                value={sampleForm.sectionId}
                onChange={v => setSampleForm(s => ({ ...s, sectionId: v }))}
                options={sampleSectionOptions}
              />
            </Field>
            <Field label="水质化验单号" req>
              <Input
                placeholder="例如 PD-LAB-2026-001"
                value={sampleForm.sampleNo}
                onChange={v => setSampleForm(s => ({ ...s, sampleNo: v }))}
              />
            </Field>
            <Field label="采样化验时间" hint="不得晚于当前时间 1 分钟以上">
              <Input
                type="datetime-local"
                value={sampleForm.sampledAt}
                onChange={v => setSampleForm(s => ({ ...s, sampledAt: v }))}
              />
            </Field>
            <Field label="浊度（NTU）" req hint="达标门限 <= 1.0 NTU">
              <Input
                type="number"
                min="0"
                step="0.01"
                placeholder="例如 0.40"
                value={sampleForm.turbidityNtu}
                onChange={v => setSampleForm(s => ({ ...s, turbidityNtu: v }))}
              />
            </Field>
            <Field label="末梢余氯（mg/L）" req hint="达标范围 0.30 ~ 4.00 mg/L">
              <Input
                type="number"
                min="0"
                step="0.01"
                placeholder="例如 0.80"
                value={sampleForm.residualClMgL}
                onChange={v => setSampleForm(s => ({ ...s, residualClMgL: v }))}
              />
            </Field>
            <Field label="总大肠菌群检测结果" full hint="检出大肠菌群将立即判定不合格并锁定管段">
              <Check
                checked={sampleForm.coliformDetected}
                onChange={v => setSampleForm(s => ({ ...s, coliformDetected: v }))}
              >
                检出总大肠菌群（勾选表示不合格）
              </Check>
            </Field>
            <Field label="化验与取样说明" full>
              <Area
                rows={3}
                placeholder="记录末端排放口采样点位、冲洗历时及化验复核备注"
                value={sampleForm.remark}
                onChange={v => setSampleForm(s => ({ ...s, remark: v }))}
              />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'permit' && (
        <Modal
          title="申请供水管段并网通水许可"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="ok" loading={busy} onClick={submitPermit}>提交待审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂"
                value={permitForm.plantId}
                onChange={v => setPermitForm(s => ({ ...s, plantId: v, sectionId: '' }))}
              />
            </Field>
            <Field label="关联供水管段" req>
              <Select
                value={permitForm.sectionId}
                onChange={v => setPermitForm(s => ({ ...s, sectionId: v }))}
                options={permitSectionOptions}
              />
            </Field>
            <Field label="并网许可单号" req full>
              <Input
                placeholder="例如 PD-PRM-2026-001"
                value={permitForm.permitNo}
                onChange={v => setPermitForm(s => ({ ...s, permitNo: v }))}
              />
            </Field>
            <Field label="并网通水方案与说明" full>
              <Area
                rows={3}
                placeholder="说明碰口施工完成情况、开启联络阀顺序、试压及连续两次水质化验达标结论"
                value={permitForm.tieInNote}
                onChange={v => setPermitForm(s => ({ ...s, tieInNote: v }))}
              />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
