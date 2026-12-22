import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Card, Stat,
  FilterBar, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT, toast,
} from './kit'

const BASE = '/t86-mbr-maint'

const MEMBRANE_OPTIONS = [
  { v: 'PVDF中空纤维', n: 'PVDF中空纤维' },
  { v: 'PTFE平板膜', n: 'PTFE平板膜' },
  { v: '陶瓷超滤膜', n: '陶瓷超滤膜' },
]

const CHEM_OPTIONS = [
  { v: '次氯酸钠+柠檬酸', n: '次氯酸钠+柠檬酸' },
  { v: '草酸+碱洗', n: '草酸+碱洗' },
  { v: '次氯酸钠维护洗', n: '次氯酸钠维护洗' },
]

const DECISION_OPTIONS = [
  { v: '恢复运行', n: '恢复运行（需达标CIP+锁后合规复测+三方双签）' },
  { v: '转入报废更换', n: '转入报废更换（需已核验不可逆衰减CIP+异人双签）' },
]

const TRAIN_STATUS_FILTER = [
  { v: '正常运行', n: '正常运行' },
  { v: 'TMP超限锁列', n: 'TMP超限锁列' },
  { v: '待更换报废', n: '待更换报废' },
]

const STATUS_LABEL = {
  正常运行: '正常运行',
  TMP超限锁列: 'TMP超限锁列',
  待更换报废: '待更换报废',
  待核验: '待核验',
  清洗达标: '清洗达标',
  通量不可逆衰减: '通量不可逆衰减',
  待审批: '待审批',
  已核准: '已核准',
  已驳回: '已驳回',
}

const STATUS_TONE = {
  正常运行: 'green',
  TMP超限锁列: 'red',
  待更换报废: 'gray',
  待核验: 'orange',
  清洗达标: 'green',
  通量不可逆衰减: 'red',
  待审批: 'orange',
  已核准: 'green',
  已驳回: 'gray',
}

const showStatus = v => STATUS_LABEL[v] || '其他状态'
const isWwtpPlant = p => ((p?.bizType || '').trim() || 'wwtp') === 'wwtp'

const toIsoOrNull = (v, label = '时间') => {
  const text = String(v ?? '').trim()
  if (!text) return null
  const d = new Date(text)
  if (Number.isNaN(d.getTime())) throw new Error(`${label}格式无效`)
  return d.toISOString()
}

const parseRequiredNum = (raw, label) => {
  const s = String(raw ?? '').trim()
  if (!s) throw new Error(`请输入${label}`)
  const n = Number(s)
  if (!Number.isFinite(n)) throw new Error(`${label}必须为有效数字`)
  return n
}

const pad2 = n => String(n).padStart(2, '0')
const localNowInput = () => {
  const d = new Date()
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}`
}

export default function WwtpMbrMaintOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [tab, setTab] = useState('trains')
  const [modal, setModal] = useState('')
  const [verifyRow, setVerifyRow] = useState(null)
  const [verifyNote, setVerifyNote] = useState('')
  const [decideRow, setDecideRow] = useState(null)
  const [decideAction, setDecideAction] = useState('approve')
  const [decideNote, setDecideNote] = useState('')
  const [run, busy] = useAct()

  const [form, setForm] = useState({
    plantId: '',
    trainId: '',
    trainCode: '',
    trainName: '',
    membraneType: 'PVDF中空纤维',
    designFluxLmh: '20',
    maxTmpKpa: '35',
    minFluxRecoveryPct: '85',
    installAt: '',
    logNo: '',
    tmpKpa: '22',
    fluxLmh: '18',
    permeateTurbNtu: '0.15',
    loggedAt: '',
    remark: '',
    cipNo: '',
    chemFormula: '次氯酸钠+柠檬酸',
    preFluxLmh: '11',
    postFluxLmh: '18',
    cleanedAt: '',
    reqNo: '',
    decisionType: '恢复运行',
    reason: '',
  })

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const wwtpPlants = useMemo(() => {
    const list = plants.filter(isWwtpPlant)
    return list.length ? list : plants
  }, [plants])

  const defaultPlantId = String(plantId || wwtpPlants[0]?.id || plants[0]?.id || '')

  const trainsSt = useLoad(() => biz.get(`${BASE}/trains`, { plantId, status: statusFilter }), [plantId, statusFilter])
  const logsSt = useLoad(() => biz.get(`${BASE}/logs`, { plantId }), [plantId])
  const cipsSt = useLoad(() => biz.get(`${BASE}/cips`, { plantId }), [plantId])
  const resumesSt = useLoad(() => biz.get(`${BASE}/resumes`, { plantId }), [plantId])

  const trains = trainsSt.data?.list || []
  const logs = logsSt.data?.list || []
  const cips = cipsSt.data?.list || []
  const resumes = resumesSt.data?.list || []

  const firstErr = [trainsSt, logsSt, cipsSt, resumesSt].find(s => s.error)

  const plantNameMap = useMemo(() => {
    const m = new Map()
    plants.forEach(p => m.set(Number(p.id), p.shortName || p.name || `厂站#${p.id}`))
    return m
  }, [plants])

  const trainMap = useMemo(() => {
    const m = new Map()
    trains.forEach(t => m.set(Number(t.id), t))
    return m
  }, [trains])

  const stats = useMemo(() => {
    const normalTrains = trains.filter(t => t.status === '正常运行').length
    const lockedTrains = trains.filter(t => t.status === 'TMP超限锁列').length
    const pendingCips = cips.filter(c => c.status === '待核验').length
    const pendingResumes = resumes.filter(r => r.status === '待审批').length
    return { normalTrains, lockedTrains, pendingCips, pendingResumes }
  }, [trains, cips, resumes])

  const reloadAll = () => {
    trainsSt.reload()
    logsSt.reload()
    cipsSt.reload()
    resumesSt.reload()
  }

  const getSelectableTrains = (pid, mode) => {
    const numPid = Number(pid)
    return trains.filter(t => {
      if (numPid && Number(t.plantId) !== numPid) return false
      if (mode === 'resume') return t.status === 'TMP超限锁列'
      return t.status !== '待更换报废'
    })
  }

  const trainOptionsForModal = useMemo(
    () => getSelectableTrains(form.plantId, modal).map(t => ({
      v: String(t.id),
      n: `${t.trainCode} · ${t.trainName || t.trainCode}（${showStatus(t.status)} · 限值 ${fmtN(t.maxTmpKpa, 1)} kPa）`,
    })),
    [trains, form.plantId, modal],
  )

  const selectedTrain = useMemo(
    () => trainMap.get(Number(form.trainId)) || null,
    [trainMap, form.trainId],
  )

  const logRiskPreview = useMemo(() => {
    if (!selectedTrain) return null
    const tmp = Number(form.tmpKpa)
    const turb = Number(form.permeateTurbNtu)
    if (!Number.isFinite(tmp) || !Number.isFinite(turb)) return null
    const overTmp = tmp > Number(selectedTrain.maxTmpKpa)
    const overTurb = turb > 0.5
    return { overTmp, overTurb, abnormal: overTmp || overTurb }
  }, [selectedTrain, form.tmpKpa, form.permeateTurbNtu])

  const cipPreview = useMemo(() => {
    if (!selectedTrain || Number(selectedTrain.designFluxLmh) <= 0) return null
    const post = Number(form.postFluxLmh)
    if (!Number.isFinite(post) || post <= 0) return null
    const pct = (post / Number(selectedTrain.designFluxLmh)) * 100
    const passed = pct >= Number(selectedTrain.minFluxRecoveryPct || 85)
    return { pct, passed }
  }, [selectedTrain, form.postFluxLmh])

  // 厂站列表异步加载完成或弹窗打开时，自动补填默认归属厂站与默认候选膜列。
  useEffect(() => {
    if (!modal || form.plantId || !defaultPlantId) return
    setForm(prev => {
      if (prev.plantId) return prev
      const candidates = trains.filter(t => {
        if (Number(defaultPlantId) && Number(t.plantId) !== Number(defaultPlantId)) return false
        if (modal === 'resume') return t.status === 'TMP超限锁列'
        return t.status !== '待更换报废'
      })
      return {
        ...prev,
        plantId: defaultPlantId,
        trainId: prev.trainId || (candidates[0] ? String(candidates[0].id) : ''),
      }
    })
  }, [modal, form.plantId, defaultPlantId, trains])

  const openModal = (kind, presetTrain = null) => {
    const defaultPlant = presetTrain
      ? String(presetTrain.plantId)
      : defaultPlantId
    const candidates = getSelectableTrains(defaultPlant, kind)
    const defaultTrainId = presetTrain
      ? String(presetTrain.id)
      : (candidates[0] ? String(candidates[0].id) : '')
    const seq = String(Date.now()).slice(-6)
    const nowStr = localNowInput()
    setForm({
      plantId: defaultPlant,
      trainId: defaultTrainId,
      trainCode: `MM-TR-${seq}`,
      trainName: '',
      membraneType: 'PVDF中空纤维',
      designFluxLmh: '20',
      maxTmpKpa: '35',
      minFluxRecoveryPct: '85',
      installAt: nowStr,
      logNo: `MM-LOG-${seq}`,
      tmpKpa: '22',
      fluxLmh: '18',
      permeateTurbNtu: '0.15',
      loggedAt: nowStr,
      remark: '',
      cipNo: `MM-CIP-${seq}`,
      chemFormula: '次氯酸钠+柠檬酸',
      preFluxLmh: '11',
      postFluxLmh: '18',
      cleanedAt: nowStr,
      reqNo: `MM-REQ-${seq}`,
      decisionType: '恢复运行',
      reason: '',
    })
    setModal(kind)
  }

  const handlePlantChangeInModal = nextPid => {
    const candidates = getSelectableTrains(nextPid, modal)
    setForm(prev => ({
      ...prev,
      plantId: nextPid,
      trainId: candidates[0] ? String(candidates[0].id) : '',
    }))
  }

  const submitTrain = async () => {
    if (!Number(form.plantId)) return toast.err('请选择归属污水厂')
    if (!String(form.trainCode || '').trim()) return toast.err('请填写膜列编码')
    const ok = await run(async () => {
      const designFluxLmh = parseRequiredNum(form.designFluxLmh, '设计产水通量(LMH)')
      const maxTmpKpa = parseRequiredNum(form.maxTmpKpa, '允许最大跨膜压差(kPa)')
      const minFluxRecoveryPct = parseRequiredNum(form.minFluxRecoveryPct, 'CIP最低通量恢复率(%)')
      return biz.post(`${BASE}/trains`, {
        plantId: Number(form.plantId),
        trainCode: String(form.trainCode).trim(),
        trainName: String(form.trainName || '').trim(),
        membraneType: form.membraneType,
        designFluxLmh,
        maxTmpKpa,
        minFluxRecoveryPct,
        installAt: toIsoOrNull(form.installAt, '膜组件安装时间'),
      })
    }, 'MBR/UF 膜列台账已登记')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitLog = async () => {
    if (!Number(form.plantId)) return toast.err('请选择归属污水厂')
    if (!Number(form.trainId)) return toast.err('请选择关联膜列')
    if (!String(form.logNo || '').trim()) return toast.err('请填写监测单号')
    const ok = await run(async () => {
      const tmpKpa = parseRequiredNum(form.tmpKpa, '跨膜压差 TMP(kPa)')
      const fluxLmh = parseRequiredNum(form.fluxLmh, '产水通量(LMH)')
      const permeateTurbNtu = parseRequiredNum(form.permeateTurbNtu, '产水浊度(NTU)')
      return biz.post(`${BASE}/logs`, {
        plantId: Number(form.plantId),
        trainId: Number(form.trainId),
        logNo: String(form.logNo).trim(),
        tmpKpa,
        fluxLmh,
        permeateTurbNtu,
        loggedAt: toIsoOrNull(form.loggedAt, '监测时间'),
        remark: String(form.remark || '').trim(),
      })
    }, 'TMP 与通量监测记录已保存')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitCip = async () => {
    if (!Number(form.plantId)) return toast.err('请选择归属污水厂')
    if (!Number(form.trainId)) return toast.err('请选择关联膜列')
    if (!String(form.cipNo || '').trim()) return toast.err('请填写 CIP 清洗单号')
    const ok = await run(async () => {
      const preFluxLmh = parseRequiredNum(form.preFluxLmh, '清洗前通量(LMH)')
      const postFluxLmh = parseRequiredNum(form.postFluxLmh, '清洗后通量(LMH)')
      return biz.post(`${BASE}/cips`, {
        plantId: Number(form.plantId),
        trainId: Number(form.trainId),
        cipNo: String(form.cipNo).trim(),
        chemFormula: form.chemFormula,
        preFluxLmh,
        postFluxLmh,
        cleanedAt: toIsoOrNull(form.cleanedAt, '清洗完成时间'),
      })
    }, '离线 CIP 清洗记录已登记，等待异人核验')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitVerifyCip = async () => {
    if (!verifyRow) return
    const ok = await run(
      () => biz.put(`${BASE}/cips/${verifyRow.id}/verify`, { verifyNote: String(verifyNote || '').trim() }),
      '离线 CIP 通量恢复已完成异人核验',
    )
    if (ok) {
      setVerifyRow(null)
      setVerifyNote('')
      reloadAll()
    }
  }

  const submitResume = async () => {
    if (!Number(form.plantId)) return toast.err('请选择归属污水厂')
    if (!Number(form.trainId)) return toast.err('请选择处于 TMP超限锁列 的膜列')
    if (!String(form.reqNo || '').trim()) return toast.err('请填写审批单号')
    const ok = await run(
      () => biz.post(`${BASE}/resumes`, {
        plantId: Number(form.plantId),
        trainId: Number(form.trainId),
        reqNo: String(form.reqNo).trim(),
        decisionType: form.decisionType,
        reason: String(form.reason || '').trim(),
      }),
      '膜列复运/报废更换审批单已提交',
    )
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitDecideResume = async () => {
    if (!decideRow) return
    const isApprove = decideAction === 'approve'
    const ok = await run(
      () => biz.put(`${BASE}/resumes/${decideRow.id}/${isApprove ? 'approve' : 'reject'}`, {
        approveNote: String(decideNote || '').trim(),
      }),
      isApprove ? '双签审批已核准并同步更新膜列状态' : '审批申请已异人驳回',
    )
    if (ok) {
      setDecideRow(null)
      setDecideNote('')
      reloadAll()
    }
  }

  const trainCols = [
    { k: 'trainCode', t: '膜列编码', r: r => r.trainCode || '--' },
    { k: 'plantId', t: '归属污水厂', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    { k: 'trainName', t: '膜列名称', r: r => r.trainName || r.trainCode || '--' },
    { k: 'membraneType', t: '膜组件类型', r: r => <Tag c="blue">{r.membraneType || '--'}</Tag> },
    { k: 'designFluxLmh', t: '设计通量(LMH)', num: true, r: r => fmtN(r.designFluxLmh, 2) },
    { k: 'maxTmpKpa', t: 'TMP上限(kPa)', num: true, r: r => fmtN(r.maxTmpKpa, 2) },
    { k: 'minFluxRecoveryPct', t: '最低恢复率(%)', num: true, r: r => `${fmtN(r.minFluxRecoveryPct, 1)}%` },
    { k: 'installAt', t: '安装投运时间', r: r => fmtT(r.installAt) },
    { k: 'lastLockAt', t: '最近锁列时间', r: r => fmtT(r.lastLockAt) },
    { k: 'lastLocker', t: '锁列操作人', r: r => r.lastLocker || '--' },
    { k: 'status', t: '膜列状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {r.status !== '待更换报废' && (
            <>
              <Btn sm disabled={busy} onClick={() => openModal('log', r)}>录监测</Btn>
              <Btn sm disabled={busy} onClick={() => openModal('cip', r)}>登CIP</Btn>
            </>
          )}
          {r.status === 'TMP超限锁列' && (
            <Btn sm kind="pri" disabled={busy} onClick={() => openModal('resume', r)}>复运/报废</Btn>
          )}
          {r.status === '待更换报废' && <span className="biz-muted">已锁定报废</span>}
        </div>
      ),
    },
  ]

  const logCols = [
    { k: 'logNo', t: '监测单号', r: r => r.logNo || '--' },
    { k: 'plantId', t: '归属污水厂', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    {
      k: 'trainId',
      t: 'MBR/UF膜列',
      r: r => {
        const t = trainMap.get(Number(r.trainId))
        return t ? `${t.trainCode} · ${t.trainName || t.trainCode}` : `膜列#${r.trainId}`
      },
    },
    { k: 'tmpKpa', t: '跨膜压差(kPa)', num: true, r: r => fmtN(r.tmpKpa, 2) },
    { k: 'fluxLmh', t: '产水通量(LMH)', num: true, r: r => fmtN(r.fluxLmh, 2) },
    {
      k: 'permeateTurbNtu',
      t: '产水浊度(NTU)',
      num: true,
      r: r => <Tag c={Number(r.permeateTurbNtu) > 0.5 ? 'red' : 'green'}>{fmtN(r.permeateTurbNtu, 2)}</Tag>,
    },
    {
      k: 'abnormal',
      t: '判定结论',
      r: r => <Tag dot c={r.abnormal ? 'red' : 'green'}>{r.abnormal ? '超限锁列' : '运行正常'}</Tag>,
    },
    { k: 'operator', t: '监测人', r: r => r.operator || '--' },
    { k: 'loggedAt', t: '监测时间', r: r => fmtT(r.loggedAt) },
    { k: 'remark', t: '备注', r: r => r.remark || '--' },
  ]

  const cipCols = [
    { k: 'cipNo', t: 'CIP单号', r: r => r.cipNo || '--' },
    { k: 'plantId', t: '归属污水厂', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    {
      k: 'trainId',
      t: 'MBR/UF膜列',
      r: r => {
        const t = trainMap.get(Number(r.trainId))
        return t ? `${t.trainCode} · ${t.trainName || t.trainCode}` : `膜列#${r.trainId}`
      },
    },
    { k: 'chemFormula', t: '药剂配方', r: r => <Tag c="blue">{r.chemFormula || '--'}</Tag> },
    { k: 'preFluxLmh', t: '洗前通量(LMH)', num: true, r: r => fmtN(r.preFluxLmh, 2) },
    { k: 'postFluxLmh', t: '洗后通量(LMH)', num: true, r: r => fmtN(r.postFluxLmh, 2) },
    {
      k: 'recoveryPct',
      t: '通量恢复率(%)',
      num: true,
      r: r => <Tag c={r.passed ? 'green' : 'red'}>{`${fmtN(r.recoveryPct, 2)}%`}</Tag>,
    },
    { k: 'cleanedAt', t: '清洗完成时间', r: r => fmtT(r.cleanedAt) },
    { k: 'creator', t: '清洗登记人', r: r => r.creator || '--' },
    { k: 'verifier', t: '异人核验人', r: r => r.verifier || '--' },
    { k: 'verifiedAt', t: '核验时间', r: r => fmtT(r.verifiedAt) },
    { k: 'status', t: '核验状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '操作',
      r: r => (r.status === '待核验'
        ? <Btn sm kind="pri" disabled={busy} onClick={() => { setVerifyRow(r); setVerifyNote('') }}>异人核验</Btn>
        : <span className="biz-muted">{r.verifyNote || '已核验'}</span>),
    },
  ]

  const resumeCols = [
    { k: 'reqNo', t: '审批单号', r: r => r.reqNo || '--' },
    { k: 'plantId', t: '归属污水厂', r: r => plantNameMap.get(Number(r.plantId)) || `厂站#${r.plantId}` },
    {
      k: 'trainId',
      t: 'MBR/UF膜列',
      r: r => {
        const t = trainMap.get(Number(r.trainId))
        return t ? `${t.trainCode} · ${t.trainName || t.trainCode}` : `膜列#${r.trainId}`
      },
    },
    {
      k: 'decisionType',
      t: '处置类型',
      r: r => <Tag c={r.decisionType === '恢复运行' ? 'blue' : 'orange'}>{r.decisionType || '--'}</Tag>,
    },
    { k: 'reason', t: '申请说明', r: r => r.reason || '--' },
    { k: 'creator', t: '申请人', r: r => r.creator || '--' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: r => fmtT(r.approvedAt) },
    { k: 'status', t: '审批状态', r: r => <Tag dot c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '操作',
      r: r => (r.status === '待审批'
        ? (
          <div style={{ display: 'flex', gap: 6 }}>
            <Btn sm kind="pri" disabled={busy} onClick={() => { setDecideRow(r); setDecideAction('approve'); setDecideNote('') }}>双签核准</Btn>
            <Btn sm kind="danger" disabled={busy} onClick={() => { setDecideRow(r); setDecideAction('reject'); setDecideNote('') }}>异人驳回</Btn>
          </div>
        )
        : <span className="biz-muted">{r.approveNote || '--'}</span>),
    },
  ]

  return (
    <div className="biz-page">
      <div className="biz-grid-4">
        <Stat k="正常运行膜列" v={stats.normalTrains} unit="列" tone="green" icon="cpu" />
        <Stat k="TMP超限锁列" v={stats.lockedTrains} unit="列" tone="red" icon="alert" />
        <Stat k="待核验离线CIP" v={stats.pendingCips} unit="单" tone="orange" icon="zap" />
        <Stat k="待双签复运/报废" v={stats.pendingResumes} unit="单" tone="purple" icon="lock" />
      </div>

      {firstErr && (
        <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
          数据加载异常：{firstErr.error}
        </div>
      )}

      <Card
        title="污水厂 MBR/UF 膜组 TMP 锁列、离线 CIP 通量核验与复运/报废双签管控"
        sub="TMP 超限或产水浊度 > 0.5 NTU 自动锁列 · CIP 通量恢复率服务端核算与异人核验 · 三方异人双签复运或报废更换"
        ext={<>
          <Btn sm kind="soft" icon="refresh" onClick={reloadAll}>刷新</Btn>
          <Btn sm kind="pri" onClick={() => openModal('train')}>+ 新增膜列</Btn>
          <Btn sm kind="ok" onClick={() => openModal('log')}>+ 录入TMP监测</Btn>
          <Btn sm onClick={() => openModal('cip')}>+ 登记离线CIP</Btn>
          <Btn sm onClick={() => openModal('resume')}>+ 提交复运/报废</Btn>
        </>}
      >
        <FilterBar>
          <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
          <Select
            value={statusFilter}
            onChange={setStatusFilter}
            all="全部膜列状态"
            options={TRAIN_STATUS_FILTER}
            style={{ width: 150 }}
          />
          {(plantId || statusFilter) && (
            <Btn sm kind="soft" onClick={() => { setPlantId(''); setStatusFilter('') }}>重置筛选</Btn>
          )}
        </FilterBar>

        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            { k: 'trains', n: 'MBR/UF膜列台账', c: trains.length },
            { k: 'logs', n: 'TMP与通量监测', c: logs.length },
            { k: 'cips', n: '离线CIP清洗核验', c: stats.pendingCips || cips.length },
            { k: 'resumes', n: '复运/报废双签审批', c: stats.pendingResumes || resumes.length },
          ]}
        />

        {tab === 'trains' && <Table columns={trainCols} rows={trains} loading={trainsSt.loading} empty="暂无 MBR/UF 膜列台账" />}
        {tab === 'logs' && <Table columns={logCols} rows={logs} loading={logsSt.loading} empty="暂无 TMP/通量监测记录" />}
        {tab === 'cips' && <Table columns={cipCols} rows={cips} loading={cipsSt.loading} empty="暂无离线 CIP 清洗核验单" />}
        {tab === 'resumes' && <Table columns={resumeCols} rows={resumes} loading={resumesSt.loading} empty="暂无复运或报废更换审批单" />}
      </Card>

      {modal === 'train' && (
        <Modal
          title="新增 MBR/UF 膜列台账"
          onClose={() => setModal('')}
          footer={<>
            <Btn onClick={() => setModal('')}>取消</Btn>
            <Btn kind="pri" loading={busy} onClick={submitTrain}>保存膜列台账</Btn>
          </>}
        >
          <div className="biz-form">
            <Field label="归属污水厂" req>
              <PlantSelect plants={plants} all="请选择归属污水厂" value={form.plantId} onChange={v => setField('plantId', v)} />
            </Field>
            <Field label="膜列编码" req>
              <Input value={form.trainCode} onChange={v => setField('trainCode', v)} placeholder="如 MM-TR-01" />
            </Field>
            <Field label="膜列名称" full>
              <Input value={form.trainName} onChange={v => setField('trainName', v)} placeholder="如 一期A列PVDF中空纤维膜组（留空默认同编码）" />
            </Field>
            <Field label="膜组件类型" req>
              <Select value={form.membraneType} onChange={v => setField('membraneType', v)} options={MEMBRANE_OPTIONS} />
            </Field>
            <Field label="设计产水通量(LMH)" req hint="必须大于 0">
              <Input type="number" step="0.1" value={form.designFluxLmh} onChange={v => setField('designFluxLmh', v)} />
            </Field>
            <Field label="允许最大TMP(kPa)" req hint="超过此上限将自动锁列">
              <Input type="number" step="0.5" value={form.maxTmpKpa} onChange={v => setField('maxTmpKpa', v)} />
            </Field>
            <Field label="CIP最低恢复率(%)" req hint="区间 (0, 100]%，默认 85%">
              <Input type="number" step="0.5" value={form.minFluxRecoveryPct} onChange={v => setField('minFluxRecoveryPct', v)} />
            </Field>
            <Field label="膜组件安装时间" full hint="不得晚于当前时间">
              <Input type="datetime-local" value={form.installAt} onChange={v => setField('installAt', v)} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'log' && (
        <Modal
          title="录入膜列 TMP / 通量 / 产水浊度监测"
          onClose={() => setModal('')}
          footer={<>
            <Btn onClick={() => setModal('')}>取消</Btn>
            <Btn kind="pri" loading={busy} onClick={submitLog}>提交监测记录</Btn>
          </>}
        >
          <div className="biz-form">
            <Field label="归属污水厂" req>
              <PlantSelect plants={plants} all="请选择归属污水厂" value={form.plantId} onChange={handlePlantChangeInModal} />
            </Field>
            <Field label="监测单号" req>
              <Input value={form.logNo} onChange={v => setField('logNo', v)} placeholder="如 MM-LOG-001" />
            </Field>
            <Field label="关联膜列" req full hint="待更换报废膜列禁止再录入运行监测">
              <Select value={form.trainId} onChange={v => setField('trainId', v)} all="请选择MBR/UF膜列" options={trainOptionsForModal} />
            </Field>
            <Field label="跨膜压差 TMP(kPa)" req>
              <Input type="number" step="0.1" value={form.tmpKpa} onChange={v => setField('tmpKpa', v)} />
            </Field>
            <Field label="产水通量(LMH)" req>
              <Input type="number" step="0.1" value={form.fluxLmh} onChange={v => setField('fluxLmh', v)} />
            </Field>
            <Field label="产水浊度(NTU)" req hint="> 0.5 NTU 将触发超限锁列">
              <Input type="number" step="0.01" value={form.permeateTurbNtu} onChange={v => setField('permeateTurbNtu', v)} />
            </Field>
            <Field label="监测时间" hint="不得晚于当前时间">
              <Input type="datetime-local" value={form.loggedAt} onChange={v => setField('loggedAt', v)} />
            </Field>
            <Field label="巡检备注" full>
              <Input value={form.remark} onChange={v => setField('remark', v)} placeholder="记录在线仪表校核或运行工况说明" />
            </Field>
            {logRiskPreview && (
              <Field label="自动锁列预检" full>
                <Tag c={logRiskPreview.abnormal ? 'red' : 'green'}>
                  {logRiskPreview.abnormal
                    ? `触发异常：${logRiskPreview.overTmp ? 'TMP超过上限 ' : ''}${logRiskPreview.overTurb ? '产水浊度>0.5 NTU ' : ''}，提交后将自动置为 TMP超限锁列`
                    : '指标在安全范围内，判定为正常运行监测'}
                </Tag>
              </Field>
            )}
          </div>
        </Modal>
      )}

      {modal === 'cip' && (
        <Modal
          title="登记离线化学清洗（CIP）与通量恢复核验"
          onClose={() => setModal('')}
          footer={<>
            <Btn onClick={() => setModal('')}>取消</Btn>
            <Btn kind="pri" loading={busy} onClick={submitCip}>提交并服务端核算恢复率</Btn>
          </>}
        >
          <div className="biz-form">
            <Field label="归属污水厂" req>
              <PlantSelect plants={plants} all="请选择归属污水厂" value={form.plantId} onChange={handlePlantChangeInModal} />
            </Field>
            <Field label="CIP单号" req>
              <Input value={form.cipNo} onChange={v => setField('cipNo', v)} placeholder="如 MM-CIP-001" />
            </Field>
            <Field label="关联膜列" req full>
              <Select value={form.trainId} onChange={v => setField('trainId', v)} all="请选择MBR/UF膜列" options={trainOptionsForModal} />
            </Field>
            <Field label="化学清洗药剂配方" req>
              <Select value={form.chemFormula} onChange={v => setField('chemFormula', v)} options={CHEM_OPTIONS} />
            </Field>
            <Field label="清洗完成时间" hint="复运解锁要求清洗时间晚于锁列时间">
              <Input type="datetime-local" value={form.cleanedAt} onChange={v => setField('cleanedAt', v)} />
            </Field>
            <Field label="清洗前通量(LMH)" req>
              <Input type="number" step="0.1" value={form.preFluxLmh} onChange={v => setField('preFluxLmh', v)} />
            </Field>
            <Field label="清洗后通量(LMH)" req hint="必须大于 0">
              <Input type="number" step="0.1" value={form.postFluxLmh} onChange={v => setField('postFluxLmh', v)} />
            </Field>
            {cipPreview && (
              <Field label="通量恢复率试算" full>
                <Tag c={cipPreview.passed ? 'green' : 'red'}>
                  预计恢复率 {fmtN(cipPreview.pct, 2)}%（标准 ≥ {fmtN(selectedTrain?.minFluxRecoveryPct || 85, 1)}%，
                  {cipPreview.passed ? '预计达标，待异人核验确认' : '低于达标线，核验后将判定通量不可逆衰减'}）
                </Tag>
              </Field>
            )}
          </div>
        </Modal>
      )}

      {modal === 'resume' && (
        <Modal
          title="提交膜列复运解锁 / 报废更换审批单"
          onClose={() => setModal('')}
          footer={<>
            <Btn onClick={() => setModal('')}>取消</Btn>
            <Btn kind="pri" loading={busy} onClick={submitResume}>提交双签审批</Btn>
          </>}
        >
          <div className="biz-form">
            <Field label="归属污水厂" req>
              <PlantSelect plants={plants} all="请选择归属污水厂" value={form.plantId} onChange={handlePlantChangeInModal} />
            </Field>
            <Field label="审批单号" req>
              <Input value={form.reqNo} onChange={v => setField('reqNo', v)} placeholder="如 MM-REQ-001" />
            </Field>
            <Field label="锁列膜列" req full hint="仅 TMP超限锁列 膜列且无在途待审批申请时可提交">
              <Select value={form.trainId} onChange={v => setField('trainId', v)} all="请选择TMP超限锁列膜列" options={trainOptionsForModal} />
            </Field>
            <Field label="处置决策类型" req full>
              <Select value={form.decisionType} onChange={v => setField('decisionType', v)} options={DECISION_OPTIONS} />
            </Field>
            <Field label="申请原因与佐证说明" full>
              <Area rows={4} value={form.reason} onChange={v => setField('reason', v)} placeholder="简述离线 CIP 清洗效果、复测数据或膜组老化报废评估依据" />
            </Field>
          </div>
        </Modal>
      )}

      {verifyRow && (
        <Modal
          title={`离线 CIP 通量恢复异人核验 · ${verifyRow.cipNo}`}
          onClose={() => setVerifyRow(null)}
          footer={<>
            <Btn onClick={() => setVerifyRow(null)}>取消</Btn>
            <Btn kind="pri" loading={busy} onClick={submitVerifyCip}>确认异人核验</Btn>
          </>}
        >
          <div className="biz-form">
            <Field label="清洗核算结果" full>
              <div className="biz-muted" style={{ fontSize: 13 }}>
                配方：{verifyRow.chemFormula}，洗前 {fmtN(verifyRow.preFluxLmh, 2)} LMH → 洗后 {fmtN(verifyRow.postFluxLmh, 2)} LMH，
                通量恢复率 <b>{fmtN(verifyRow.recoveryPct, 2)}%</b>，
                核验后将置为 <b>{verifyRow.passed ? '清洗达标' : '通量不可逆衰减'}</b>（登记人：{verifyRow.creator || '--'}）
              </div>
            </Field>
            <Field label="核验意见" full hint="核验人必须与清洗登记人为不同人员">
              <Area rows={3} value={verifyNote} onChange={setVerifyNote} placeholder="选填核验结论与现场抽检确认说明" />
            </Field>
          </div>
        </Modal>
      )}

      {decideRow && (
        <Modal
          title={`${decideAction === 'approve' ? '双签核准' : '异人驳回'} · ${decideRow.reqNo}`}
          onClose={() => setDecideRow(null)}
          footer={<>
            <Btn onClick={() => setDecideRow(null)}>取消</Btn>
            <Btn kind={decideAction === 'approve' ? 'pri' : 'danger'} loading={busy} onClick={submitDecideResume}>
              {decideAction === 'approve' ? '确认双签核准' : '确认异人驳回'}
            </Btn>
          </>}
        >
          <div className="biz-form">
            <Field label="审批单概况" full>
              <div className="biz-muted" style={{ fontSize: 13 }}>
                处置类型：<b>{decideRow.decisionType}</b>，申请人：{decideRow.creator || '--'}。
                {decideAction === 'approve'
                  ? (decideRow.decisionType === '恢复运行'
                    ? ' 核准需满足：无待核验CIP、锁后最新CIP达标、锁后最新监测复测合格，且审批人不同于申请人、锁列人与最新复测人。'
                    : ' 核准需满足：无待核验CIP、最新已核验CIP为通量不可逆衰减，且审批人不同于申请人与锁列人。')
                  : ' 驳回人必须与申请人为不同人员。'}
              </div>
            </Field>
            <Field label="审批意见" full>
              <Area rows={3} value={decideNote} onChange={setDecideNote} placeholder="请填写双签审批意见或驳回整改要求" />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
