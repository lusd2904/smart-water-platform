import React, { useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, Tabs, Card, Table, Stat, Tag, Btn,
  Modal, Field, Input, Area, Select, FilterBar, fmtT,
} from './kit'

const ROOT = '/t77-booster-ops'

const TABS = [
  { k: 'rooms', n: '加压泵房台账' },
  { k: 'energy', n: '单位能耗对标' },
  { k: 'backflow', n: '倒流防止器年检' },
  { k: 'plans', n: '错峰变频方案' },
]

const BOOST_MODES = [
  { v: '无负压', n: '无负压' },
  { v: '箱式加压', n: '箱式加压' },
  { v: '叠压调蓄', n: '叠压调蓄' },
]

const PASS_OPTIONS = [
  { v: 'true', n: '合格' },
  { v: 'false', n: '不合格（触发锁停）' },
]

const STATUS_LABEL = {
  运行中: '运行中',
  已锁停: '已锁停',
  整改中: '整改中',
  正常: '正常',
  超基准红牌: '超基准红牌',
  已复核归因: '已复核归因',
  合格: '合格',
  不合格锁停: '不合格锁停',
  已复核解锁: '已复核解锁',
  待批准: '待批准',
  已启用: '已启用',
  已停用: '已停用',
}

const STATUS_TONE = {
  运行中: 'green',
  正常: 'green',
  合格: 'green',
  已复核归因: 'green',
  已复核解锁: 'green',
  已启用: 'green',
  整改中: 'orange',
  待批准: 'orange',
  已锁停: 'red',
  超基准红牌: 'red',
  不合格锁停: 'red',
  已停用: 'gray',
}

const renderStatus = status => (
  <Tag c={STATUS_TONE[status] || 'gray'}>{STATUS_LABEL[status] || '其他状态'}</Tag>
)

const parseRequiredNum = (raw, label) => {
  const s = String(raw ?? '').trim()
  if (!s) {
    toast.err(`请填写${label}`)
    return null
  }
  const n = Number(s)
  if (!Number.isFinite(n)) {
    toast.err(`${label}格式无效`)
    return null
  }
  return n
}

const initRoom = plantId => ({
  plantId: plantId || '',
  roomCode: '',
  roomName: '',
  boostMode: '无负压',
  benchmarkKwh: '0.38',
  designPressureMpa: '0.50',
  backflowDueAt: '',
})

const initEnergy = plantId => ({
  plantId: plantId || '',
  roomId: '',
  logNo: '',
  supplyM3: '',
  powerKwh: '',
  liftMpa: '',
})

const initBackflow = plantId => ({
  plantId: plantId || '',
  roomId: '',
  testNo: '',
  checkPressureMpa: '0.055',
  passed: 'true',
})

const initPlan = plantId => ({
  plantId: plantId || '',
  roomId: '',
  planNo: '',
  peakStart: '07:30',
  peakEnd: '21:00',
  targetPressureMpa: '0.45',
  expectedSavePct: '12',
})

export default function BoosterPumpRoomOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('rooms')
  const [modal, setModal] = useState('')
  const [roomForm, setRoomForm] = useState(() => initRoom(''))
  const [energyForm, setEnergyForm] = useState(() => initEnergy(''))
  const [backflowForm, setBackflowForm] = useState(() => initBackflow(''))
  const [planForm, setPlanForm] = useState(() => initPlan(''))
  const [reviewTarget, setReviewTarget] = useState(null)
  const [reviewNote, setReviewNote] = useState('')
  const [run, busy] = useAct()

  const params = plantId ? { plantId } : {}
  const roomsSt = useLoad(() => biz.get(ROOT + '/rooms', params), [plantId])
  const energySt = useLoad(() => biz.get(ROOT + '/energy-logs', params), [plantId])
  const backflowSt = useLoad(() => biz.get(ROOT + '/backflow-tests', params), [plantId])
  const plansSt = useLoad(() => biz.get(ROOT + '/freq-plans', params), [plantId])

  const rooms = roomsSt.data?.list || []
  const energyLogs = energySt.data?.list || []
  const backflowTests = backflowSt.data?.list || []
  const freqPlans = plansSt.data?.list || []

  const reloadAll = () => {
    roomsSt.reload()
    energySt.reload()
    backflowSt.reload()
    plansSt.reload()
  }

  const defaultPlant = plantId || String(plants[0]?.id || '')
  const plantLabel = id => plants.find(p => Number(p.id) === Number(id))?.name || String(id || '--')
  const roomLabel = id => {
    const r = rooms.find(x => Number(x.id) === Number(id))
    return r ? `${r.roomCode} · ${r.roomName}` : String(id || '--')
  }
  const roomOptions = pid => [
    { v: '', n: '请选择加压泵房' },
    ...rooms
      .filter(r => !pid || String(r.plantId) === String(pid))
      .map(r => ({ v: String(r.id), n: `${r.roomCode} ${r.roomName}` })),
  ]

  const openCreate = () => {
    if (tab === 'rooms') {
      setRoomForm(initRoom(defaultPlant))
      setModal('room')
    } else if (tab === 'energy') {
      setEnergyForm(initEnergy(defaultPlant))
      setModal('energy')
    } else if (tab === 'backflow') {
      setBackflowForm(initBackflow(defaultPlant))
      setModal('backflow')
    } else {
      setPlanForm(initPlan(defaultPlant))
      setModal('plan')
    }
  }

  const submitRoom = async () => {
    if (!Number(roomForm.plantId)) { toast.err('请选择归属厂站'); return }
    const benchmarkKwh = parseRequiredNum(roomForm.benchmarkKwh, '单位能耗基准(kWh/m³·MPa)')
    if (benchmarkKwh === null) return
    const designPressureMpa = parseRequiredNum(roomForm.designPressureMpa, '设计压力(MPa)')
    if (designPressureMpa === null) return
    const payload = {
      plantId: Number(roomForm.plantId),
      roomCode: roomForm.roomCode.trim(),
      roomName: roomForm.roomName.trim(),
      boostMode: roomForm.boostMode,
      benchmarkKwh,
      designPressureMpa,
      backflowDueAt: roomForm.backflowDueAt ? new Date(roomForm.backflowDueAt).toISOString() : null,
    }
    const ok = await run(() => biz.post(ROOT + '/rooms', payload), '加压泵房台账已建档')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitEnergy = async () => {
    if (!Number(energyForm.plantId) || !Number(energyForm.roomId)) {
      toast.err('请选择归属厂站与加压泵房')
      return
    }
    const supplyM3 = parseRequiredNum(energyForm.supplyM3, '供水量(m³)')
    if (supplyM3 === null) return
    const powerKwh = parseRequiredNum(energyForm.powerKwh, '耗电量(kWh)')
    if (powerKwh === null) return
    const liftMpa = parseRequiredNum(energyForm.liftMpa, '增压扬程(MPa)')
    if (liftMpa === null) return
    const payload = {
      plantId: Number(energyForm.plantId),
      roomId: Number(energyForm.roomId),
      logNo: energyForm.logNo.trim(),
      supplyM3,
      powerKwh,
      liftMpa,
    }
    const ok = await run(() => biz.post(ROOT + '/energy-logs', payload), '能耗核算记录已提交')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const submitReview = async () => {
    if (!reviewTarget) return
    const ok = await run(
      () => biz.put(`${ROOT}/energy-logs/${reviewTarget.id}/review`, { reviewNote: reviewNote.trim() }),
      '超基准红牌已复核归因',
    )
    if (ok) {
      setReviewTarget(null)
      setReviewNote('')
      reloadAll()
    }
  }

  const submitBackflow = async () => {
    if (!Number(backflowForm.plantId) || !Number(backflowForm.roomId)) {
      toast.err('请选择归属厂站与加压泵房')
      return
    }
    const checkPressureMpa = parseRequiredNum(backflowForm.checkPressureMpa, '校验压差(MPa)')
    if (checkPressureMpa === null) return
    const payload = {
      plantId: Number(backflowForm.plantId),
      roomId: Number(backflowForm.roomId),
      testNo: backflowForm.testNo.trim(),
      checkPressureMpa,
      passed: backflowForm.passed === 'true',
    }
    const ok = await run(() => biz.post(ROOT + '/backflow-tests', payload), '倒流防止器检测记录已保存')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const unlockBackflow = async row => {
    const ok = await run(
      () => biz.put(`${ROOT}/backflow-tests/${row.id}/unlock`, {}),
      '倒流防止器已复核解锁并恢复运行',
    )
    if (ok) reloadAll()
  }

  const submitPlan = async () => {
    if (!Number(planForm.plantId) || !Number(planForm.roomId)) {
      toast.err('请选择归属厂站与加压泵房')
      return
    }
    const targetPressureMpa = parseRequiredNum(planForm.targetPressureMpa, '目标出水压力(MPa)')
    if (targetPressureMpa === null) return
    const expectedSavePct = parseRequiredNum(planForm.expectedSavePct, '预计节能率(%)')
    if (expectedSavePct === null) return
    const payload = {
      plantId: Number(planForm.plantId),
      roomId: Number(planForm.roomId),
      planNo: planForm.planNo.trim(),
      peakStart: planForm.peakStart.trim(),
      peakEnd: planForm.peakEnd.trim(),
      targetPressureMpa,
      expectedSavePct,
    }
    const ok = await run(() => biz.post(ROOT + '/freq-plans', payload), '错峰变频方案已提交双签审批')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const approvePlan = async row => {
    const ok = await run(
      () => biz.put(`${ROOT}/freq-plans/${row.id}/approve`, {}),
      '错峰变频节能方案已双签启用',
    )
    if (ok) reloadAll()
  }

  const loadErr = [roomsSt, energySt, backflowSt, plansSt].find(s => s.error)?.error
  const loading = [roomsSt, energySt, backflowSt, plansSt].some(s => s.loading)

  const roomCols = [
    { k: 'roomCode', t: '泵房编号' },
    { k: 'roomName', t: '泵房名称' },
    { k: 'plantId', t: '归属厂站', r: r => plantLabel(r.plantId) },
    { k: 'boostMode', t: '加压方式' },
    { k: 'benchmarkKwh', t: '能耗基准(kWh/m³·MPa)', num: true },
    { k: 'designPressureMpa', t: '设计压力(MPa)', num: true },
    { k: 'backflowDueAt', t: '年检到期时间', r: r => fmtT(r.backflowDueAt) },
    { k: 'status', t: '运行状态', r: r => renderStatus(r.status) },
  ]

  const energyCols = [
    { k: 'logNo', t: '核算单号' },
    { k: 'roomId', t: '加压泵房', r: r => roomLabel(r.roomId) },
    { k: 'supplyM3', t: '供水量(m³)', num: true },
    { k: 'powerKwh', t: '耗电量(kWh)', num: true },
    { k: 'liftMpa', t: '增压扬程(MPa)', num: true },
    { k: 'unitKwh', t: '单位能耗', num: true },
    { k: 'operator', t: '记录人' },
    { k: 'recordedAt', t: '记录时间', r: r => fmtT(r.recordedAt) },
    { k: 'status', t: '状态', r: r => renderStatus(r.status) },
    { k: 'reviewer', t: '复核人', r: r => r.reviewer || '--' },
    { k: 'reviewNote', t: '归因说明', r: r => r.reviewNote || '--' },
    {
      k: 'op',
      t: '操作',
      r: r => r.status === '超基准红牌' ? (
        <Btn sm kind="pri" onClick={() => { setReviewTarget(r); setReviewNote('') }}>异人复核归因</Btn>
      ) : null,
    },
  ]

  const backflowCols = [
    { k: 'testNo', t: '检测单号' },
    { k: 'roomId', t: '加压泵房', r: r => roomLabel(r.roomId) },
    { k: 'checkPressureMpa', t: '校验压差(MPa)', num: true },
    { k: 'passed', t: '结论', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '合格' : '不合格'}</Tag> },
    { k: 'inspector', t: '检测人' },
    { k: 'testedAt', t: '检测时间', r: r => fmtT(r.testedAt) },
    { k: 'reviewer', t: '解锁复核人', r: r => r.reviewer || '--' },
    { k: 'status', t: '状态', r: r => renderStatus(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => r.status === '不合格锁停' ? (
        <Btn sm kind="pri" loading={busy} onClick={() => unlockBackflow(r)}>异人复核解锁</Btn>
      ) : null,
    },
  ]

  const planCols = [
    { k: 'planNo', t: '方案编号' },
    { k: 'roomId', t: '加压泵房', r: r => roomLabel(r.roomId) },
    { k: 'peakWindow', t: '错峰时段', r: r => `${r.peakStart || '--'} ~ ${r.peakEnd || '--'}` },
    { k: 'targetPressureMpa', t: '目标压力(MPa)', num: true },
    { k: 'expectedSavePct', t: '预计节能率(%)', num: true },
    { k: 'proposer', t: '提议人' },
    { k: 'approver', t: '批准人', r: r => r.approver || '--' },
    { k: 'status', t: '状态', r: r => renderStatus(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => r.status === '待批准' ? (
        <Btn sm kind="pri" loading={busy} onClick={() => approvePlan(r)}>异人双签启用</Btn>
      ) : null,
    },
  ]

  const lockedCount = rooms.filter(r => r.status === '已锁停').length
  const redEnergyCount = energyLogs.filter(r => r.status === '超基准红牌').length
  const pendingPlansCount = freqPlans.filter(r => r.status === '待批准').length

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">二次供水加压泵房能耗与倒流防止器管控</h2>
          <p className="biz-muted">加压泵房台账、单位能耗自动核算红牌、倒流防止器年检锁停解锁与错峰变频双签</p>
        </div>
        <Btn kind="pri" onClick={openCreate}>
          新增{TABS.find(t => t.k === tab)?.n}
        </Btn>
      </div>

      {loadErr && <div className="biz-alert biz-err">数据加载失败：{loadErr}</div>}

      <FilterBar>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
        <Btn sm kind="soft" onClick={reloadAll}>刷新</Btn>
      </FilterBar>

      <div className="biz-stats">
        <Stat k="加压泵房总数" v={rooms.length} unit="座" tone="blue" />
        <Stat k="年检锁停泵房" v={lockedCount} unit="座" tone={lockedCount > 0 ? 'red' : 'green'} />
        <Stat k="能耗超基准红牌" v={redEnergyCount} unit="条" tone={redEnergyCount > 0 ? 'orange' : 'green'} />
        <Stat k="待双签变频方案" v={pendingPlansCount} unit="项" tone="purple" />
      </div>

      <Card title="加压泵房安全节能运行台账">
        <Tabs items={TABS} value={tab} onChange={setTab} />
        {tab === 'rooms' && <Table columns={roomCols} rows={rooms} loading={loading} empty="暂无加压泵房台账" />}
        {tab === 'energy' && <Table columns={energyCols} rows={energyLogs} loading={loading} empty="暂无能耗对标记录" />}
        {tab === 'backflow' && <Table columns={backflowCols} rows={backflowTests} loading={loading} empty="暂无倒流防止器检测记录" />}
        {tab === 'plans' && <Table columns={planCols} rows={freqPlans} loading={loading} empty="暂无错峰变频节能方案" />}
      </Card>

      {modal === 'room' && (
        <Modal
          title="新增加压泵房台账"
          onClose={() => !busy && setModal('')}
          footer={(
            <>
              <Btn kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitRoom}>保存台账</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={roomForm.plantId} onChange={v => setRoomForm(x => ({ ...x, plantId: v }))} />
            </Field>
            <Field label="泵房编号" req>
              <Input value={roomForm.roomCode} onChange={v => setRoomForm(x => ({ ...x, roomCode: v }))} placeholder="如 BP-RM-003" />
            </Field>
            <Field label="泵房名称" req>
              <Input value={roomForm.roomName} onChange={v => setRoomForm(x => ({ ...x, roomName: v }))} placeholder="请输入加压泵房名称" />
            </Field>
            <Field label="加压方式" req>
              <Select value={roomForm.boostMode} onChange={v => setRoomForm(x => ({ ...x, boostMode: v }))} options={BOOST_MODES} />
            </Field>
            <Field label="单位能耗基准(kWh/m³·MPa)" req>
              <Input type="number" step="0.01" value={roomForm.benchmarkKwh} onChange={v => setRoomForm(x => ({ ...x, benchmarkKwh: v }))} />
            </Field>
            <Field label="设计压力(MPa)" req>
              <Input type="number" step="0.01" value={roomForm.designPressureMpa} onChange={v => setRoomForm(x => ({ ...x, designPressureMpa: v }))} />
            </Field>
            <Field label="倒流防止器年检到期时间">
              <Input type="datetime-local" value={roomForm.backflowDueAt} onChange={v => setRoomForm(x => ({ ...x, backflowDueAt: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'energy' && (
        <Modal
          title="填报单位能耗对标记录"
          onClose={() => !busy && setModal('')}
          footer={(
            <>
              <Btn kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitEnergy}>提交核算</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={energyForm.plantId} onChange={v => setEnergyForm(x => ({ ...x, plantId: v, roomId: '' }))} />
            </Field>
            <Field label="加压泵房" req>
              <Select value={energyForm.roomId} onChange={v => setEnergyForm(x => ({ ...x, roomId: v }))} options={roomOptions(energyForm.plantId)} />
            </Field>
            <Field label="核算单号" req>
              <Input value={energyForm.logNo} onChange={v => setEnergyForm(x => ({ ...x, logNo: v }))} placeholder="如 BP-EN-20261222-01" />
            </Field>
            <Field label="供水量(m³)" req>
              <Input type="number" step="0.1" value={energyForm.supplyM3} onChange={v => setEnergyForm(x => ({ ...x, supplyM3: v }))} />
            </Field>
            <Field label="耗电量(kWh)" req>
              <Input type="number" step="0.1" value={energyForm.powerKwh} onChange={v => setEnergyForm(x => ({ ...x, powerKwh: v }))} />
            </Field>
            <Field label="增压扬程(MPa)" req>
              <Input type="number" step="0.01" value={energyForm.liftMpa} onChange={v => setEnergyForm(x => ({ ...x, liftMpa: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'backflow' && (
        <Modal
          title="登记倒流防止器年检记录"
          onClose={() => !busy && setModal('')}
          footer={(
            <>
              <Btn kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitBackflow}>提交记录</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={backflowForm.plantId} onChange={v => setBackflowForm(x => ({ ...x, plantId: v, roomId: '' }))} />
            </Field>
            <Field label="加压泵房" req>
              <Select value={backflowForm.roomId} onChange={v => setBackflowForm(x => ({ ...x, roomId: v }))} options={roomOptions(backflowForm.plantId)} />
            </Field>
            <Field label="检测单号" req>
              <Input value={backflowForm.testNo} onChange={v => setBackflowForm(x => ({ ...x, testNo: v }))} placeholder="如 BP-BF-20261222-01" />
            </Field>
            <Field label="校验压差(MPa)" req>
              <Input type="number" step="0.001" value={backflowForm.checkPressureMpa} onChange={v => setBackflowForm(x => ({ ...x, checkPressureMpa: v }))} />
            </Field>
            <Field label="检测结论" req>
              <Select value={backflowForm.passed} onChange={v => setBackflowForm(x => ({ ...x, passed: v }))} options={PASS_OPTIONS} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'plan' && (
        <Modal
          title="新建错峰变频节能方案"
          onClose={() => !busy && setModal('')}
          footer={(
            <>
              <Btn kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitPlan}>提交审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={planForm.plantId} onChange={v => setPlanForm(x => ({ ...x, plantId: v, roomId: '' }))} />
            </Field>
            <Field label="加压泵房" req>
              <Select value={planForm.roomId} onChange={v => setPlanForm(x => ({ ...x, roomId: v }))} options={roomOptions(planForm.plantId)} />
            </Field>
            <Field label="方案编号" req>
              <Input value={planForm.planNo} onChange={v => setPlanForm(x => ({ ...x, planNo: v }))} placeholder="如 BP-FQ-20261222-01" />
            </Field>
            <Field label="高峰开始时段" req>
              <Input value={planForm.peakStart} onChange={v => setPlanForm(x => ({ ...x, peakStart: v }))} placeholder="07:30" />
            </Field>
            <Field label="高峰结束时段" req>
              <Input value={planForm.peakEnd} onChange={v => setPlanForm(x => ({ ...x, peakEnd: v }))} placeholder="21:00" />
            </Field>
            <Field label="目标出水压力(MPa)" req>
              <Input type="number" step="0.01" value={planForm.targetPressureMpa} onChange={v => setPlanForm(x => ({ ...x, targetPressureMpa: v }))} />
            </Field>
            <Field label="预计节能率(%)" req>
              <Input type="number" step="0.1" value={planForm.expectedSavePct} onChange={v => setPlanForm(x => ({ ...x, expectedSavePct: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {reviewTarget && (
        <Modal
          title={`能耗红牌复核归因 · ${reviewTarget.logNo}`}
          onClose={() => !busy && setReviewTarget(null)}
          footer={(
            <>
              <Btn kind="soft" onClick={() => setReviewTarget(null)}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitReview}>确认复核</Btn>
            </>
          )}
        >
          <Field label="超基准归因与整改说明" req>
            <Area rows={4} value={reviewNote} onChange={setReviewNote} placeholder="请填写能耗偏高原因分析及处理措施" />
          </Field>
        </Modal>
      )}
    </div>
  )
}
