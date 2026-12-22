import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, FilterBar, Tabs, Card, Table, Stat, Tag, Btn, Modal,
  Field, Input, Area, Select, Check, fmtN, fmtT,
} from './kit'

const ROOT = '/t85-rural-source'

const SOURCE_TYPE_OPTIONS = [
  { v: '山溪引水', n: '山溪引水' },
  { v: '深井地下水', n: '深井地下水' },
  { v: '小水库水源', n: '小水库水源' },
]

const BACKUP_MODE_OPTIONS = [
  { v: '启用备井', n: '启用备井' },
  { v: '邻村管网互联', n: '邻村管网互联' },
  { v: '应急运水车', n: '应急运水车' },
]

const STATUS_TONE = {
  正常取水: 'green',
  异常停取切备: 'red',
  备源保供中: 'orange',
  待审批: 'orange',
  保供执行中: 'blue',
  已终止归档: 'gray',
  已核准复取: 'green',
  已驳回: 'red',
}

const TYPE_TONE = {
  山溪引水: 'blue',
  深井地下水: 'purple',
  小水库水源: 'aqua',
}

const statusTag = v => <Tag c={STATUS_TONE[v] || 'gray'} dot>{v || '未知状态'}</Tag>
const typeTag = v => <Tag c={TYPE_TONE[v] || 'gray'}>{v || '--'}</Tag>
const listOf = st => (Array.isArray(st?.data?.list) ? st.data.list : [])

function safeNum(v, fallback = 0) {
  const n = Number(v)
  return Number.isFinite(n) ? n : fallback
}

function parseRequiredNum(raw, label) {
  const text = String(raw ?? '').trim()
  if (text === '') throw new Error(`请填写${label}`)
  const n = Number(text)
  if (!Number.isFinite(n)) throw new Error(`${label}必须为有效数值`)
  return n
}

function nowLocalInput() {
  const d = new Date()
  const pad = n => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function toLocalISO(raw, label) {
  const text = String(raw ?? '').trim()
  if (!text) return undefined
  const d = new Date(text)
  if (Number.isNaN(d.getTime())) throw new Error(`${label}格式无效`)
  return d.toISOString()
}

const initSourceForm = plantId => ({
  plantId,
  sourceCode: '',
  sourceName: '',
  sourceType: '山溪引水',
  designM3Day: '1200',
  backupSourceName: '',
})

const initPatrolForm = plantId => ({
  plantId,
  sourceId: '',
  patrolNo: '',
  fenceIntact: true,
  turbidityNtu: '3.2',
  nh3nMgL: '0.18',
  patrolledAt: nowLocalInput(),
  remark: '',
})

const initSwitchForm = plantId => ({
  plantId,
  sourceId: '',
  switchNo: '',
  backupMode: '启用备井',
  supplyM3Day: '800',
  remark: '',
})

const initResumeForm = plantId => ({
  plantId,
  sourceId: '',
  reqNo: '',
  retestPatrolId: '',
  remark: '',
})

export default function RuralSourceGuardOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('sources')
  const [modal, setModal] = useState('')
  const [noteModal, setNoteModal] = useState(null)
  const [noteText, setNoteText] = useState('')
  const [sourceForm, setSourceForm] = useState(() => initSourceForm(''))
  const [patrolForm, setPatrolForm] = useState(() => initPatrolForm(''))
  const [switchForm, setSwitchForm] = useState(() => initSwitchForm(''))
  const [resumeForm, setResumeForm] = useState(() => initResumeForm(''))
  const [tick, setTick] = useState(0)
  const [run, busy] = useAct()

  const params = useMemo(() => (plantId ? { plantId } : {}), [plantId])
  const sourcesSt = useLoad(() => biz.get(`${ROOT}/sources`, params), [plantId, tick])
  const patrolsSt = useLoad(() => biz.get(`${ROOT}/patrols`, params), [plantId, tick])
  const switchesSt = useLoad(() => biz.get(`${ROOT}/switches`, params), [plantId, tick])
  const resumesSt = useLoad(() => biz.get(`${ROOT}/resumes`, params), [plantId, tick])

  const sources = listOf(sourcesSt)
  const patrols = listOf(patrolsSt)
  const switches = listOf(switchesSt)
  const resumes = listOf(resumesSt)

  const plantMap = useMemo(
    () => new Map(plants.map(p => [safeNum(p.id), p.shortName || p.name || `水厂#${p.id}`])),
    [plants],
  )
  const sourceMap = useMemo(
    () => new Map(sources.map(s => [safeNum(s.id), s])),
    [sources],
  )
  const patrolMap = useMemo(
    () => new Map(patrols.map(p => [safeNum(p.id), p])),
    [patrols],
  )

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => setModal('')
  const closeNoteModal = () => {
    setNoteModal(null)
    setNoteText('')
  }
  const defaultPlantId = String(plantId || plants[0]?.id || '')
  const defaultPlant = () => defaultPlantId

  useEffect(() => {
    if (!modal || !defaultPlantId) return
    if (modal === 'source' && !sourceForm.plantId) {
      setSourceForm(s => (s.plantId ? s : { ...s, plantId: defaultPlantId }))
    } else if (modal === 'patrol' && !patrolForm.plantId) {
      setPatrolForm(s => (s.plantId ? s : { ...s, plantId: defaultPlantId }))
    } else if (modal === 'switch' && !switchForm.plantId) {
      setSwitchForm(s => (s.plantId ? s : { ...s, plantId: defaultPlantId }))
    } else if (modal === 'resume' && !resumeForm.plantId) {
      setResumeForm(s => (s.plantId ? s : { ...s, plantId: defaultPlantId }))
    }
  }, [modal, defaultPlantId, sourceForm.plantId, patrolForm.plantId, switchForm.plantId, resumeForm.plantId])

  const execAction = async (fn, okMsg, after) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (after) after()
      refresh()
    }
  }

  const openModal = kind => {
    const pid = defaultPlant()
    if (kind === 'source') setSourceForm(initSourceForm(pid))
    if (kind === 'patrol') setPatrolForm(initPatrolForm(pid))
    if (kind === 'switch') setSwitchForm(initSwitchForm(pid))
    if (kind === 'resume') setResumeForm(initResumeForm(pid))
    setModal(kind)
  }

  const openNoteAction = (kind, row) => {
    setNoteText('')
    setNoteModal({ kind, row })
  }

  const sourceLabel = id => {
    const s = sourceMap.get(safeNum(id))
    return s ? `${s.sourceCode} · ${s.sourceName || s.sourceCode}` : `水源#${safeNum(id)}`
  }

  const patrolSourceOptions = useMemo(() => ([
    { v: '', n: '请选择所属水源地' },
    ...sources
      .filter(s => !patrolForm.plantId || String(s.plantId) === String(patrolForm.plantId))
      .map(s => ({ v: String(s.id), n: `${s.sourceCode} · ${s.sourceName || s.sourceCode}（${s.status}）` })),
  ]), [sources, patrolForm.plantId])

  const abnormalSourceOptions = useMemo(() => ([
    { v: '', n: '请选择非正常取水水源地' },
    ...sources
      .filter(s => s.status !== '正常取水' && (!switchForm.plantId || String(s.plantId) === String(switchForm.plantId)))
      .map(s => ({ v: String(s.id), n: `${s.sourceCode} · ${s.sourceName || s.sourceCode}（${s.status}）` })),
  ]), [sources, switchForm.plantId])

  const resumeSourceOptions = useMemo(() => ([
    { v: '', n: '请选择待复取水源地' },
    ...sources
      .filter(s => (s.status === '异常停取切备' || s.status === '备源保供中')
        && (!resumeForm.plantId || String(s.plantId) === String(resumeForm.plantId)))
      .map(s => ({ v: String(s.id), n: `${s.sourceCode} · ${s.sourceName || s.sourceCode}（${s.status}）` })),
  ]), [sources, resumeForm.plantId])

  const retestPatrolOptions = useMemo(() => {
    const sid = safeNum(resumeForm.sourceId)
    const src = sourceMap.get(sid)
    const lockId = safeNum(src?.lastLockId)
    const rows = patrols.filter(p => (
      safeNum(p.sourceId) === sid
      && p.fenceIntact
      && !p.abnormal
      && (!lockId || safeNum(p.id) > lockId)
    ))
    return [
      { v: '', n: '自动关联锁后最新合规复检（选填）' },
      ...rows.map(p => ({
        v: String(p.id),
        n: `${p.patrolNo} · 浊度 ${fmtN(p.turbidityNtu, 2)} NTU / 氨氮 ${fmtN(p.nh3nMgL, 2)} mg/L（${fmtT(p.patrolledAt)}）`,
      })),
    ]
  }, [patrols, resumeForm.sourceId, sourceMap])

  const stats = useMemo(() => {
    const designSum = sources.reduce((sum, s) => sum + safeNum(s.designM3Day, 0), 0)
    const stoppedCount = sources.filter(s => s.status === '异常停取切备').length
    const backupCount = sources.filter(s => s.status === '备源保供中').length
    const activeSwitches = switches.filter(x => x.status === '保供执行中').length
    const pendingSwitches = switches.filter(x => x.status === '待审批').length
    const pendingResumes = resumes.filter(x => x.status === '待审批').length
    const abnormalPatrols = patrols.filter(x => x.abnormal).length
    return {
      designSum,
      stoppedCount,
      backupCount,
      activeSwitches,
      pendingSwitches,
      pendingResumes,
      abnormalPatrols,
    }
  }, [sources, patrols, switches, resumes])

  const tabs = useMemo(() => [
    { k: 'sources', n: '水源地台账', c: sources.length },
    { k: 'patrols', n: '围网与原水巡查', c: patrols.length },
    { k: 'switches', n: '备源切换保供令', c: switches.length },
    { k: 'resumes', n: '复检恢复取水', c: resumes.length },
  ], [sources.length, patrols.length, switches.length, resumes.length])

  const loadErr = [sourcesSt, patrolsSt, switchesSt, resumesSt].find(x => x.error)

  const sourceCols = [
    { k: 'sourceCode', t: '水源编码' },
    { k: 'plantId', t: '归属水厂', r: row => plantMap.get(safeNum(row.plantId)) || `水厂#${safeNum(row.plantId)}` },
    { k: 'sourceName', t: '水源地名称', r: row => row.sourceName || row.sourceCode },
    { k: 'sourceType', t: '水源类型', r: row => typeTag(row.sourceType) },
    { k: 'designM3Day', t: '设计规模(m³/d)', num: true, r: row => fmtN(row.designM3Day, 2) },
    { k: 'backupSourceName', t: '备用水源', r: row => row.backupSourceName || '--' },
    { k: 'lastLockId', t: '锁源巡查ID', num: true, r: row => (safeNum(row.lastLockId) > 0 ? `#${safeNum(row.lastLockId)}` : '--') },
    { k: 'lastLockAt', t: '最近锁源时间', r: row => fmtT(row.lastLockAt) },
    { k: 'lastLocker', t: '红牌锁源人', r: row => row.lastLocker || '--' },
    { k: 'status', t: '管控状态', r: row => statusTag(row.status) },
  ]

  const patrolCols = [
    { k: 'patrolNo', t: '巡查单号' },
    { k: 'sourceId', t: '所属水源地', r: row => sourceLabel(row.sourceId) },
    { k: 'fenceIntact', t: '围网立标', r: row => (row.fenceIntact ? <Tag c="green">完好</Tag> : <Tag c="red">破损/缺失</Tag>) },
    {
      k: 'turbidityNtu',
      t: '原水浊度(NTU)',
      num: true,
      r: row => {
        const v = safeNum(row.turbidityNtu, 0)
        return <span style={v > 10 ? { color: '#ef4444', fontWeight: 600 } : undefined}>{fmtN(v, 2)}</span>
      },
    },
    {
      k: 'nh3nMgL',
      t: '原水氨氮(mg/L)',
      num: true,
      r: row => {
        const v = safeNum(row.nh3nMgL, 0)
        return <span style={v > 0.5 ? { color: '#ef4444', fontWeight: 600 } : undefined}>{fmtN(v, 2)}</span>
      },
    },
    { k: 'abnormal', t: '自动判定', r: row => (row.abnormal ? <Tag c="red" dot>异常停取切备</Tag> : <Tag c="green" dot>合规正常</Tag>) },
    { k: 'inspector', t: '巡查人', r: row => row.inspector || '--' },
    { k: 'patrolledAt', t: '巡查时间', r: row => fmtT(row.patrolledAt) },
    { k: 'remark', t: '巡查说明', r: row => row.remark || '--' },
  ]

  const switchCols = [
    { k: 'switchNo', t: '保供令编号' },
    { k: 'sourceId', t: '关联水源地', r: row => sourceLabel(row.sourceId) },
    { k: 'backupMode', t: '保供方式', r: row => <Tag c="blue">{row.backupMode || '--'}</Tag> },
    { k: 'supplyM3Day', t: '保供水量(m³/d)', num: true, r: row => fmtN(row.supplyM3Day, 2) },
    { k: 'creator', t: '发起人', r: row => row.creator || '--' },
    { k: 'approver', t: '审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: row => fmtT(row.approvedAt) },
    { k: 'finishedAt', t: '归档时间', r: row => fmtT(row.finishedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => (
        <div style={{ display: 'flex', gap: 6 }}>
          {row.status === '待审批' && (
            <>
              <Btn
                sm
                kind="pri"
                loading={busy}
                onClick={() => execAction(
                  () => biz.put(`${ROOT}/switches/${safeNum(row.id)}/approve`, {}),
                  '切备保供令已异人双签核准，水源进入备源保供中',
                )}
              >
                双签核准
              </Btn>
              <Btn sm kind="danger" loading={busy} onClick={() => openNoteAction('rejectSwitch', row)}>
                驳回
              </Btn>
            </>
          )}
          {row.status === '保供执行中' && (
            <Btn sm kind="ok" loading={busy} onClick={() => openNoteAction('finishSwitch', row)}>
              终止归档
            </Btn>
          )}
        </div>
      ),
    },
  ]

  const resumeCols = [
    { k: 'reqNo', t: '复取申请单号' },
    { k: 'sourceId', t: '关联水源地', r: row => sourceLabel(row.sourceId) },
    {
      k: 'retestPatrolId',
      t: '复检巡查依据',
      r: row => {
        const pid = safeNum(row.retestPatrolId)
        if (!pid) return '--'
        const pat = patrolMap.get(pid)
        return pat ? `${pat.patrolNo}（${fmtT(pat.patrolledAt)}）` : `巡查#${pid}`
      },
    },
    { k: 'creator', t: '申请人', r: row => row.creator || '--' },
    { k: 'approver', t: '三方审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: row => fmtT(row.approvedAt) },
    { k: 'remark', t: '复取说明', r: row => row.remark || '--' },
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
              () => biz.put(`${ROOT}/resumes/${safeNum(row.id)}/approve`, {}),
              '主水源已通过三方异人双签核准恢复取水，保供单同步归档',
            )}
          >
            核准复取
          </Btn>
          <Btn sm kind="danger" loading={busy} onClick={() => openNoteAction('rejectResume', row)}>
            驳回
          </Btn>
        </div>
      ),
    },
  ]

  const submitSource = () => {
    let payload
    try {
      const pid = parseRequiredNum(sourceForm.plantId, '归属水厂')
      const designM3Day = parseRequiredNum(sourceForm.designM3Day, '设计日取水量')
      payload = {
        plantId: pid,
        sourceCode: sourceForm.sourceCode.trim(),
        sourceName: sourceForm.sourceName.trim(),
        sourceType: sourceForm.sourceType,
        designM3Day,
        backupSourceName: sourceForm.backupSourceName.trim(),
      }
    } catch (e) {
      toast.err(e.message)
      return
    }
    execAction(() => biz.post(`${ROOT}/sources`, payload), '农村集中供水水源地台账已登记', closeModal)
  }

  const submitPatrol = () => {
    let payload
    try {
      const pid = parseRequiredNum(patrolForm.plantId, '归属水厂')
      const sid = parseRequiredNum(patrolForm.sourceId, '所属水源地')
      const turbidityNtu = parseRequiredNum(patrolForm.turbidityNtu, '原水浊度')
      const nh3nMgL = parseRequiredNum(patrolForm.nh3nMgL, '原水氨氮浓度')
      const patrolledAt = toLocalISO(patrolForm.patrolledAt, '巡查时间')
      payload = {
        plantId: pid,
        sourceId: sid,
        patrolNo: patrolForm.patrolNo.trim(),
        fenceIntact: Boolean(patrolForm.fenceIntact),
        turbidityNtu,
        nh3nMgL,
        patrolledAt,
        remark: patrolForm.remark.trim(),
      }
    } catch (e) {
      toast.err(e.message)
      return
    }
    execAction(() => biz.post(`${ROOT}/patrols`, payload), '水源地围网与原水快检记录已提交并完成门禁判定', closeModal)
  }

  const submitSwitch = () => {
    let payload
    try {
      const pid = parseRequiredNum(switchForm.plantId, '归属水厂')
      const sid = parseRequiredNum(switchForm.sourceId, '关联水源地')
      const supplyM3Day = parseRequiredNum(switchForm.supplyM3Day, '应急保供日水量')
      payload = {
        plantId: pid,
        sourceId: sid,
        switchNo: switchForm.switchNo.trim(),
        backupMode: switchForm.backupMode,
        supplyM3Day,
        remark: switchForm.remark.trim(),
      }
    } catch (e) {
      toast.err(e.message)
      return
    }
    execAction(() => biz.post(`${ROOT}/switches`, payload), '备用水源切换保供令已提交待双签审批', closeModal)
  }

  const submitResume = () => {
    let payload
    try {
      const pid = parseRequiredNum(resumeForm.plantId, '归属水厂')
      const sid = parseRequiredNum(resumeForm.sourceId, '关联水源地')
      const retestPatrolId = String(resumeForm.retestPatrolId ?? '').trim() === ''
        ? 0
        : parseRequiredNum(resumeForm.retestPatrolId, '复检巡查依据')
      payload = {
        plantId: pid,
        sourceId: sid,
        reqNo: resumeForm.reqNo.trim(),
        retestPatrolId,
        remark: resumeForm.remark.trim(),
      }
    } catch (e) {
      toast.err(e.message)
      return
    }
    execAction(() => biz.post(`${ROOT}/resumes`, payload), '主水源复检恢复取水审批单已提交待三方双签', closeModal)
  }

  const submitNoteAction = () => {
    if (!noteModal) return
    const { kind, row } = noteModal
    const id = safeNum(row.id)
    const body = noteText.trim() ? { reason: noteText.trim(), remark: noteText.trim() } : {}
    if (kind === 'rejectSwitch') {
      execAction(() => biz.put(`${ROOT}/switches/${id}/reject`, body), '备源切换保供令已异人驳回', closeNoteModal)
    } else if (kind === 'finishSwitch') {
      execAction(() => biz.put(`${ROOT}/switches/${id}/finish`, body), '备源保供令已异人终止归档', closeNoteModal)
    } else if (kind === 'rejectResume') {
      execAction(() => biz.put(`${ROOT}/resumes/${id}/reject`, body), '恢复取水申请单已异人驳回', closeNoteModal)
    }
  }

  const noteModalMeta = {
    rejectSwitch: { title: '异人驳回切备保供令', ok: '确认驳回', kind: 'danger', placeholder: '选填驳回原因（例如备源水量不足或方案待完善）' },
    finishSwitch: { title: '异人终止归档保供令', ok: '确认归档', kind: 'ok', placeholder: '选填终止归档备注（归档不会直接恢复主水源取水）' },
    rejectResume: { title: '异人驳回恢复取水申请', ok: '确认驳回', kind: 'danger', placeholder: '选填驳回原因（例如要求补充原水氨氮复测数据）' },
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">农村集中供水水源地围网巡查与停取切备管控</h2>
          <p className="biz-muted">
            围网破损或原水浊度 &gt; 10 NTU / 氨氮 &gt; 0.5 mg/L 自动红牌停取、应急切备异人双签保供、锁后最新合规复检三方异人核准恢复取水
          </p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="集中供水水源" v={sources.length} unit="处" tone="blue" sub={`设计规模 ${fmtN(stats.designSum, 0)} m³/d`} />
        <Stat k="停取切备/保供中" v={stats.stoppedCount + stats.backupCount} unit="处" tone="red" sub={`停取待切备 ${stats.stoppedCount} · 保供中 ${stats.backupCount}`} />
        <Stat k="保供执行中切备令" v={stats.activeSwitches} unit="宗" tone="orange" sub={`待审批切备令 ${stats.pendingSwitches} 宗`} />
        <Stat k="待审批复取申请" v={stats.pendingResumes} unit="宗" tone="purple" sub={`异常红牌巡查累计 ${stats.abnormalPatrols} 次`} />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={tabs} value={tab} onChange={setTab} />

      {tab === 'sources' && (
        <Card
          title="农村集中供水水源地台账"
          sub="按山溪引水、深井地下水、小水库水源分级建档，异常巡查自动记录锁源巡查 ID、时间及红牌锁源人"
          ext={<Btn kind="pri" onClick={() => openModal('source')}>+ 新增水源地</Btn>}
        >
          <Table columns={sourceCols} rows={sources} loading={sourcesSt.loading} empty="暂无农村集中供水水源地台账" />
        </Card>
      )}

      {tab === 'patrols' && (
        <Card
          title="保护区围网立标与原水快检巡查"
          sub="围网破损、原水浊度 > 10.0 NTU 或氨氮 > 0.5 mg/L 任一触发即持久化落库并自动将水源置为异常停取切备"
          ext={<Btn kind="pri" onClick={() => openModal('patrol')}>+ 录入巡查/复检</Btn>}
        >
          <Table columns={patrolCols} rows={patrols} loading={patrolsSt.loading} empty="暂无水源地巡查与复检记录" />
        </Card>
      )}

      {tab === 'switches' && (
        <Card
          title="备用水源切换与应急保供令"
          sub="仅非正常取水水源可发起，同水源禁止重复待审批；异人双签核准后推进水源为备源保供中"
          ext={<Btn kind="pri" onClick={() => openModal('switch')}>+ 发起切备保供令</Btn>}
        >
          <Table columns={switchCols} rows={switches} loading={switchesSt.loading} empty="暂无备源切换保供令记录" />
        </Card>
      )}

      {tab === 'resumes' && (
        <Card
          title="主水源复检合格恢复取水双签"
          sub="核准前须锁后最新一次巡查完全合规、无待审批切备单，且审批人与申请人、红牌锁源人、最新复检人均不同；核准时自动终止归档保供单"
          ext={<Btn kind="pri" onClick={() => openModal('resume')}>+ 申请恢复取水</Btn>}
        >
          <Table columns={resumeCols} rows={resumes} loading={resumesSt.loading} empty="暂无主水源恢复取水审批单" />
        </Card>
      )}

      {modal === 'source' && (
        <Modal
          title="新增农村集中供水水源地"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitSource}>确认建档</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂"
                value={sourceForm.plantId}
                onChange={v => setSourceForm(s => ({ ...s, plantId: v }))}
              />
            </Field>
            <Field label="水源地编码" req>
              <Input placeholder="例如 RS-SRC-202601" value={sourceForm.sourceCode} onChange={v => setSourceForm(s => ({ ...s, sourceCode: v }))} />
            </Field>
            <Field label="水源地名称" req>
              <Input placeholder="例如 青龙山溪集中取水口" value={sourceForm.sourceName} onChange={v => setSourceForm(s => ({ ...s, sourceName: v }))} />
            </Field>
            <Field label="水源类型" req>
              <Select value={sourceForm.sourceType} onChange={v => setSourceForm(s => ({ ...s, sourceType: v }))} options={SOURCE_TYPE_OPTIONS} />
            </Field>
            <Field label="设计日取水量（m³/d）" req>
              <Input type="number" min="0.01" step="0.01" value={sourceForm.designM3Day} onChange={v => setSourceForm(s => ({ ...s, designM3Day: v }))} />
            </Field>
            <Field label="备用水源名称" req>
              <Input placeholder="例如 青龙村备用深井" value={sourceForm.backupSourceName} onChange={v => setSourceForm(s => ({ ...s, backupSourceName: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'patrol' && (
        <Modal
          title="录入水源地围网立标与原水快检巡查"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitPatrol}>提交巡查</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂"
                value={patrolForm.plantId}
                onChange={v => setPatrolForm(s => ({ ...s, plantId: v, sourceId: '' }))}
              />
            </Field>
            <Field label="所属水源地" req>
              <Select value={patrolForm.sourceId} onChange={v => setPatrolForm(s => ({ ...s, sourceId: v }))} options={patrolSourceOptions} />
            </Field>
            <Field label="巡查单号" req>
              <Input placeholder="例如 RS-PAT-202601" value={patrolForm.patrolNo} onChange={v => setPatrolForm(s => ({ ...s, patrolNo: v }))} />
            </Field>
            <Field label="巡查时间" req hint="不得晚于当前时间">
              <Input type="datetime-local" value={patrolForm.patrolledAt} onChange={v => setPatrolForm(s => ({ ...s, patrolledAt: v }))} />
            </Field>
            <Field label="原水浊度（NTU）" req hint="红线阈值 10.0 NTU，超过即自动红牌停取">
              <Input type="number" min="0" step="0.01" value={patrolForm.turbidityNtu} onChange={v => setPatrolForm(s => ({ ...s, turbidityNtu: v }))} />
            </Field>
            <Field label="原水氨氮（mg/L）" req hint="红线阈值 0.50 mg/L，超过即自动红牌停取">
              <Input type="number" min="0" step="0.01" value={patrolForm.nh3nMgL} onChange={v => setPatrolForm(s => ({ ...s, nh3nMgL: v }))} />
            </Field>
            <Field label="保护区围网与界碑标牌核验" full>
              <Check checked={patrolForm.fenceIntact} onChange={v => setPatrolForm(s => ({ ...s, fenceIntact: v }))}>
                一级水源保护区物理围网、警示标牌及立标完整无破损（未勾选将自动红牌停取）
              </Check>
            </Field>
            <Field label="巡查与异常/复检备注" full>
              <Area rows={3} placeholder="记录围网现状、降雨浑浊度变化或清淤冲洗复检情况" value={patrolForm.remark} onChange={v => setPatrolForm(s => ({ ...s, remark: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'switch' && (
        <Modal
          title="发起备用水源切换/应急保供令"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitSwitch}>提交待审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂"
                value={switchForm.plantId}
                onChange={v => setSwitchForm(s => ({ ...s, plantId: v, sourceId: '' }))}
              />
            </Field>
            <Field label="关联异常水源地" req>
              <Select value={switchForm.sourceId} onChange={v => setSwitchForm(s => ({ ...s, sourceId: v }))} options={abnormalSourceOptions} />
            </Field>
            <Field label="切备保供令编号" req>
              <Input placeholder="例如 RS-SW-202601" value={switchForm.switchNo} onChange={v => setSwitchForm(s => ({ ...s, switchNo: v }))} />
            </Field>
            <Field label="备源保供方式" req>
              <Select value={switchForm.backupMode} onChange={v => setSwitchForm(s => ({ ...s, backupMode: v }))} options={BACKUP_MODE_OPTIONS} />
            </Field>
            <Field label="应急保供日水量（m³/d）" req full>
              <Input type="number" min="0.01" step="0.01" value={switchForm.supplyM3Day} onChange={v => setSwitchForm(s => ({ ...s, supplyM3Day: v }))} />
            </Field>
            <Field label="保供调度方案说明" full>
              <Area rows={3} placeholder="说明备井启泵、邻村管网互联阀门切换或应急运水车频次" value={switchForm.remark} onChange={v => setSwitchForm(s => ({ ...s, remark: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'resume' && (
        <Modal
          title="申请主水源复检合格恢复取水"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="ok" loading={busy} onClick={submitResume}>提交待审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂"
                value={resumeForm.plantId}
                onChange={v => setResumeForm(s => ({ ...s, plantId: v, sourceId: '', retestPatrolId: '' }))}
              />
            </Field>
            <Field label="待恢复取水水源地" req>
              <Select
                value={resumeForm.sourceId}
                onChange={v => setResumeForm(s => ({ ...s, sourceId: v, retestPatrolId: '' }))}
                options={resumeSourceOptions}
              />
            </Field>
            <Field label="恢复取水申请单号" req>
              <Input placeholder="例如 RS-RES-202601" value={resumeForm.reqNo} onChange={v => setResumeForm(s => ({ ...s, reqNo: v }))} />
            </Field>
            <Field label="关联锁后合格复检" hint="核准时服务端强制复核最新一次巡查严格晚于锁源基线">
              <Select value={resumeForm.retestPatrolId} onChange={v => setResumeForm(s => ({ ...s, retestPatrolId: v }))} options={retestPatrolOptions} />
            </Field>
            <Field label="整改与复检恢复说明" full>
              <Area rows={3} placeholder="说明围网修复、沉淀过滤恢复及原水快检连续达标情况" value={resumeForm.remark} onChange={v => setResumeForm(s => ({ ...s, remark: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {noteModal && (
        <Modal
          title={noteModalMeta[noteModal.kind]?.title || '确认操作'}
          onClose={closeNoteModal}
          width={460}
          footer={(
            <>
              <Btn onClick={closeNoteModal}>取消</Btn>
              <Btn kind={noteModalMeta[noteModal.kind]?.kind || 'pri'} loading={busy} onClick={submitNoteAction}>
                {noteModalMeta[noteModal.kind]?.ok || '确定'}
              </Btn>
            </>
          )}
        >
          <Field label="操作备注（选填）" full>
            <Area
              rows={3}
              placeholder={noteModalMeta[noteModal.kind]?.placeholder || '填写操作备注'}
              value={noteText}
              onChange={setNoteText}
            />
          </Field>
        </Modal>
      )}
    </div>
  )
}
