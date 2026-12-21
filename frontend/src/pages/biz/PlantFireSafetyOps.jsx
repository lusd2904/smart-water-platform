import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Stat,
  Tag, Btn, Modal, Field, Input, Area, Select, Check, FilterBar, toast, fmtN, fmtT,
} from './kit'

const ROOT = '/t81-hse-fire'

const TABS = [
  { k: 'zones', n: '防火分区台账' },
  { k: 'checks', n: '消防设施巡检' },
  { k: 'hotworks', n: '动火许可联动' },
  { k: 'unlocks', n: '缺陷整改解禁' },
]

const RISK_OPTIONS = [
  { v: '甲类', n: '甲类（高危易燃易爆）' },
  { v: '乙类', n: '乙类（次高危防火区）' },
  { v: '丙类', n: '丙类（常规重点防火区）' },
]

const RISK_COLOR = {
  甲类: 'red',
  乙类: 'orange',
  丙类: 'blue',
}

const STATUS_MAP = {
  正常受控: '正常受控',
  缺陷禁动火: '缺陷禁动火',
  已停用: '已停用',
  待双签: '待双签',
  已批准动火: '已批准动火',
  已完工关闭: '已完工关闭',
  待复核: '待复核',
  已解禁: '已解禁',
}

const STATUS_COLOR = {
  正常受控: 'green',
  缺陷禁动火: 'red',
  已停用: 'gray',
  待双签: 'orange',
  已批准动火: 'blue',
  已完工关闭: 'green',
  待复核: 'orange',
  已解禁: 'green',
}

const statusText = v => STATUS_MAP[v] || '其他状态'
const statusTag = v => <Tag c={STATUS_COLOR[v] || 'gray'} dot>{statusText(v)}</Tag>
const riskTag = v => <Tag c={RISK_COLOR[v] || 'gray'}>{v || '--'}</Tag>
const listOf = st => Array.isArray(st?.data?.list) ? st.data.list : []
const safeNum = (v, fallback = 0) => {
  const n = Number(v)
  return Number.isFinite(n) ? n : fallback
}
const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

const initZoneForm = plantId => ({
  plantId,
  zoneCode: '',
  zoneName: '',
  riskLevel: '甲类',
  hydrantCount: '4',
})

const initCheckForm = plantId => ({
  plantId,
  zoneId: '',
  checkNo: '',
  pressureMpa: '0.22',
  extinguisherOk: true,
  alarmLinked: true,
  defectNote: '',
})

const initHotWorkForm = plantId => ({
  plantId,
  zoneId: '',
  permitNo: '',
  workDesc: '',
  gasCleared: true,
  fireWatchName: '',
})

const initUnlockForm = plantId => ({
  plantId,
  zoneId: '',
  unlockNo: '',
  rectifyDetail: '',
})

export default function PlantFireSafetyOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('zones')
  const [modal, setModal] = useState('')
  const [tick, setTick] = useState(0)
  const [zoneForm, setZoneForm] = useState(() => initZoneForm(''))
  const [checkForm, setCheckForm] = useState(() => initCheckForm(''))
  const [hotWorkForm, setHotWorkForm] = useState(() => initHotWorkForm(''))
  const [unlockForm, setUnlockForm] = useState(() => initUnlockForm(''))
  const [run, busy] = useAct()

  const params = plantId ? { plantId } : {}
  const zonesSt = useLoad(() => biz.get(ROOT + '/zones', params), [plantId, tick])
  const checksSt = useLoad(() => biz.get(ROOT + '/checks', params), [plantId, tick])
  const hotWorksSt = useLoad(() => biz.get(ROOT + '/hotworks', params), [plantId, tick])
  const unlocksSt = useLoad(() => biz.get(ROOT + '/unlocks', params), [plantId, tick])

  const zones = listOf(zonesSt)
  const checks = listOf(checksSt)
  const hotWorks = listOf(hotWorksSt)
  const unlocks = listOf(unlocksSt)

  const zoneMap = useMemo(() => new Map(zones.map(z => [safeNum(z.id), z])), [zones])
  const plantMap = useMemo(() => new Map(plants.map(p => [safeNum(p.id), p.shortName || p.name || `#${p.id}`])), [plants])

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
    if (kind === 'zone') setZoneForm(initZoneForm(pid))
    if (kind === 'check') setCheckForm(initCheckForm(pid))
    if (kind === 'hotwork') setHotWorkForm(initHotWorkForm(pid))
    if (kind === 'unlock') setUnlockForm(initUnlockForm(pid))
    setModal(kind)
  }

  useEffect(() => {
    if (!modal || plants.length === 0) return
    const pid = String(plantId || plants[0]?.id || '')
    if (!pid) return
    if (modal === 'zone' && !zoneForm.plantId) setZoneForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'check' && !checkForm.plantId) setCheckForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'hotwork' && !hotWorkForm.plantId) setHotWorkForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'unlock' && !unlockForm.plantId) setUnlockForm(s => (s.plantId ? s : { ...s, plantId: pid }))
  }, [modal, plants, plantId, zoneForm.plantId, checkForm.plantId, hotWorkForm.plantId, unlockForm.plantId])

  const lockedZonesCount = zones.filter(z => z.status === '缺陷禁动火').length
  const totalHydrants = zones.reduce((sum, z) => sum + safeNum(z.hydrantCount, 0), 0)
  const pendingHotWorks = hotWorks.filter(x => x.status === '待双签').length
  const approvedHotWorks = hotWorks.filter(x => x.status === '已批准动火').length
  const pendingUnlocks = unlocks.filter(x => x.status === '待复核').length

  const loadErr = [zonesSt, checksSt, hotWorksSt, unlocksSt].find(x => x.error)

  const checkZoneOptions = useMemo(() => ([
    { v: '', n: '请选择非停用防火分区' },
    ...zones
      .filter(z => z.status !== '已停用' && (!checkForm.plantId || String(z.plantId) === String(checkForm.plantId)))
      .map(z => ({ v: String(z.id), n: `${z.zoneCode} · ${z.zoneName}（${statusText(z.status)}）` })),
  ]), [zones, checkForm.plantId])

  const hotWorkZoneOptions = useMemo(() => ([
    { v: '', n: '请选择正常受控防火分区' },
    ...zones
      .filter(z => z.status === '正常受控' && (!hotWorkForm.plantId || String(z.plantId) === String(hotWorkForm.plantId)))
      .map(z => ({ v: String(z.id), n: `${z.zoneCode} · ${z.zoneName}（${z.riskLevel}）` })),
  ]), [zones, hotWorkForm.plantId])

  const unlockZoneOptions = useMemo(() => ([
    { v: '', n: '请选择缺陷禁动火分区' },
    ...zones
      .filter(z => z.status === '缺陷禁动火' && (!unlockForm.plantId || String(z.plantId) === String(unlockForm.plantId)))
      .map(z => ({ v: String(z.id), n: `${z.zoneCode} · ${z.zoneName}` })),
  ]), [zones, unlockForm.plantId])

  const zoneLabel = id => {
    const z = zoneMap.get(safeNum(id))
    return z ? `${z.zoneCode} · ${z.zoneName}` : `#${safeNum(id)}`
  }

  const zoneCols = [
    { k: 'plantId', t: '所属厂站', r: row => plantMap.get(safeNum(row.plantId)) || `厂站#${safeNum(row.plantId)}` },
    { k: 'zoneCode', t: '分区编码' },
    { k: 'zoneName', t: '防火分区名称' },
    { k: 'riskLevel', t: '危险等级', r: row => riskTag(row.riskLevel) },
    { k: 'hydrantCount', t: '消火栓数(个)', num: true, r: row => fmtN(safeNum(row.hydrantCount), 0) },
    { k: 'lastLockId', t: '最近锁区巡检ID', num: true, r: row => safeNum(row.lastLockId) > 0 ? `#${safeNum(row.lastLockId)}` : '--' },
    { k: 'lastLockAt', t: '最近锁区时间', r: row => fmtT(row.lastLockAt) },
    { k: 'status', t: '管控状态', r: row => statusTag(row.status) },
  ]

  const checkCols = [
    { k: 'checkNo', t: '巡检单号' },
    { k: 'zoneId', t: '防火分区', r: row => zoneLabel(row.zoneId) },
    {
      k: 'pressureMpa',
      t: '静压(MPa)',
      num: true,
      r: row => {
        const p = safeNum(row.pressureMpa, 0)
        return <span style={p < 0.15 ? { color: '#ef4444', fontWeight: 600 } : undefined}>{fmtN(p, 2)}</span>
      },
    },
    { k: 'extinguisherOk', t: '器材效期', r: row => row.extinguisherOk ? <Tag c="green">有效完好</Tag> : <Tag c="red">过期/缺失</Tag> },
    { k: 'alarmLinked', t: '报警联动', r: row => row.alarmLinked ? <Tag c="green">联动正常</Tag> : <Tag c="red">未联动</Tag> },
    { k: 'passed', t: '巡检判定', r: row => row.passed ? <Tag c="green" dot>合格</Tag> : <Tag c="red" dot>不合格(锁动火)</Tag> },
    { k: 'defectNote', t: '缺陷/复检说明', r: row => row.defectNote || '--' },
    { k: 'inspector', t: '巡检人', r: row => row.inspector || '--' },
    { k: 'checkedAt', t: '巡检时间', r: row => fmtT(row.checkedAt) },
  ]

  const hotWorkCols = [
    { k: 'permitNo', t: '动火票号' },
    { k: 'zoneId', t: '防火分区', r: row => zoneLabel(row.zoneId) },
    { k: 'workDesc', t: '动火作业内容', r: row => row.workDesc || '--' },
    { k: 'gasCleared', t: '气体检测', r: row => row.gasCleared ? <Tag c="green">检测合格</Tag> : <Tag c="red">未合格</Tag> },
    { k: 'fireWatchName', t: '看火人', r: row => row.fireWatchName || '--' },
    { k: 'applicant', t: '申请人', r: row => row.applicant || '--' },
    { k: 'approver', t: '审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => (
        <div style={{ display: 'flex', gap: 6 }}>
          {row.status === '待双签' && (
            <Btn
              sm
              kind="pri"
              loading={busy}
              onClick={() => execAction(() => biz.put(`${ROOT}/hotworks/${safeNum(row.id)}/approve`, {}), '动火许可已完成异人双签批准')}
            >
              双签批准
            </Btn>
          )}
          {row.status === '已批准动火' && (
            <Btn
              sm
              kind="ok"
              loading={busy}
              onClick={() => execAction(() => biz.put(`${ROOT}/hotworks/${safeNum(row.id)}/close`, {}), '动火作业票已完工关闭')}
            >
              完工关闭
            </Btn>
          )}
        </div>
      ),
    },
  ]

  const unlockCols = [
    { k: 'unlockNo', t: '解禁单号' },
    { k: 'zoneId', t: '防火分区', r: row => zoneLabel(row.zoneId) },
    { k: 'rectifyDetail', t: '缺陷整改及复检说明', r: row => row.rectifyDetail || '--' },
    { k: 'applicant', t: '申请人', r: row => row.applicant || '--' },
    { k: 'approver', t: '复核审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '解禁时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待复核' && (
        <Btn
          sm
          kind="ok"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/unlocks/${safeNum(row.id)}/approve`, {}), '整改复检已异人双签解禁，防火区恢复正常受控')}
        >
          异人解禁
        </Btn>
      ),
    },
  ]

  const submitZone = () => {
    const pid = parseReqNum(zoneForm.plantId)
    if (!Number.isInteger(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    const hydrantCount = parseReqNum(zoneForm.hydrantCount)
    if (!Number.isInteger(hydrantCount) || hydrantCount <= 0) {
      toast.err('消火栓配置数量必须为大于 0 的整数')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/zones`, {
        plantId: pid,
        zoneCode: zoneForm.zoneCode.trim(),
        zoneName: zoneForm.zoneName.trim(),
        riskLevel: zoneForm.riskLevel,
        hydrantCount,
      }),
      '重点防火分区已登记',
      true,
    )
  }

  const submitCheck = () => {
    const pid = parseReqNum(checkForm.plantId)
    if (!Number.isInteger(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    const zid = parseReqNum(checkForm.zoneId)
    if (!Number.isInteger(zid) || zid <= 0) {
      toast.err('请选择关联防火分区')
      return
    }
    const pressureMpa = parseReqNum(checkForm.pressureMpa)
    if (!Number.isFinite(pressureMpa) || pressureMpa < 0) {
      toast.err('请输入有效的最不利点静压数值（MPa）')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/checks`, {
        plantId: pid,
        zoneId: zid,
        checkNo: checkForm.checkNo.trim(),
        pressureMpa,
        extinguisherOk: Boolean(checkForm.extinguisherOk),
        alarmLinked: Boolean(checkForm.alarmLinked),
        defectNote: checkForm.defectNote.trim(),
      }),
      '消防设施巡检已录入并完成自动门禁判定',
      true,
    )
  }

  const submitHotWork = () => {
    const pid = parseReqNum(hotWorkForm.plantId)
    if (!Number.isInteger(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    const zid = parseReqNum(hotWorkForm.zoneId)
    if (!Number.isInteger(zid) || zid <= 0) {
      toast.err('请选择作业防火分区')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/hotworks`, {
        plantId: pid,
        zoneId: zid,
        permitNo: hotWorkForm.permitNo.trim(),
        workDesc: hotWorkForm.workDesc.trim(),
        gasCleared: Boolean(hotWorkForm.gasCleared),
        fireWatchName: hotWorkForm.fireWatchName.trim(),
      }),
      '动火作业许可申请已提交待双签',
      true,
    )
  }

  const submitUnlock = () => {
    const pid = parseReqNum(unlockForm.plantId)
    if (!Number.isInteger(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    const zid = parseReqNum(unlockForm.zoneId)
    if (!Number.isInteger(zid) || zid <= 0) {
      toast.err('请选择缺陷禁动火分区')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/unlocks`, {
        plantId: pid,
        zoneId: zid,
        unlockNo: unlockForm.unlockNo.trim(),
        rectifyDetail: unlockForm.rectifyDetail.trim(),
      }),
      '消防缺陷整改解禁申请已提交待复核',
      true,
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">厂站重点防火区消防设施与动火门禁</h2>
          <p className="biz-muted">消防静压与报警联动巡检自动红牌锁动火、动火作业双签联动门禁、锁后合格复检三方异人解禁销号</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="重点防火分区" v={zones.length} unit="处" tone="blue" sub={`消火栓共计 ${fmtN(totalHydrants, 0)} 个`} />
        <Stat k="缺陷禁动火红牌" v={lockedZonesCount} unit="处" tone="red" sub="静压 < 0.15 MPa 或报警/器材异常自动锁定" />
        <Stat k="待双签动火许可" v={pendingHotWorks} unit="张" tone="orange" sub={`已批准动火 ${approvedHotWorks} 张`} />
        <Stat k="待复核解禁申请" v={pendingUnlocks} unit="宗" tone="purple" sub="须锁后合格复检且三方异人签批" />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      {tab === 'zones' && (
        <Card
          title="重点防火分区台账"
          sub="按甲/乙/丙类火灾危险性分级管控，巡检不合格自动切换为缺陷禁动火红牌状态"
          ext={<Btn kind="pri" onClick={() => openModal('zone')}>+ 新增防火分区</Btn>}
        >
          <Table columns={zoneCols} rows={zones} loading={zonesSt.loading} empty="暂无重点防火分区台账" />
        </Card>
      )}

      {tab === 'checks' && (
        <Card
          title="消防设施巡检与红牌锁动火"
          sub="服务端按最不利点静压 ≥ 0.15 MPa、器材效期完好且报警联动正常强制判定，任一项不达标即自动锁动火"
          ext={<Btn kind="pri" onClick={() => openModal('check')}>+ 录入消防巡检</Btn>}
        >
          <Table columns={checkCols} rows={checks} loading={checksSt.loading} empty="暂无消防设施巡检记录" />
        </Card>
      )}

      {tab === 'hotworks' && (
        <Card
          title="动火作业许可联动门禁"
          sub="缺陷禁动火或已停用分区、气体检测未合格均禁止申请与批准；审批须异人双签"
          ext={<Btn kind="pri" onClick={() => openModal('hotwork')}>+ 申请动火许可</Btn>}
        >
          <Table columns={hotWorkCols} rows={hotWorks} loading={hotWorksSt.loading} empty="暂无动火作业许可记录" />
        </Card>
      )}

      {tab === 'unlocks' && (
        <Card
          title="消防缺陷整改复检解禁"
          sub="解禁审批须校验存在最近锁区后的有效合格复检，且审批人与申请人、复检巡检人均不同"
          ext={<Btn kind="pri" onClick={() => openModal('unlock')}>+ 提交整改解禁</Btn>}
        >
          <Table columns={unlockCols} rows={unlocks} loading={unlocksSt.loading} empty="暂无整改解禁申请记录" />
        </Card>
      )}

      {modal === 'zone' && (
        <Modal
          title="新增重点防火分区"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitZone}>确认登记</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="所属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={zoneForm.plantId} onChange={v => setZoneForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="防火区编码" req>
              <Input placeholder="例如 HF-ZN-202601" value={zoneForm.zoneCode} onChange={v => setZoneForm(s => ({ ...s, zoneCode: v }))} />
            </Field>
            <Field label="防火区名称" req>
              <Input placeholder="例如 加氯间及危化品库房" value={zoneForm.zoneName} onChange={v => setZoneForm(s => ({ ...s, zoneName: v }))} />
            </Field>
            <Field label="火灾危险性等级" req>
              <Select value={zoneForm.riskLevel} onChange={v => setZoneForm(s => ({ ...s, riskLevel: v }))} options={RISK_OPTIONS} />
            </Field>
            <Field label="消火栓配置数量（个）" req>
              <Input type="number" min="1" step="1" value={zoneForm.hydrantCount} onChange={v => setZoneForm(s => ({ ...s, hydrantCount: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'check' && (
        <Modal
          title="录入消防设施巡检记录"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitCheck}>提交巡检</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="所属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={checkForm.plantId} onChange={v => setCheckForm(s => ({ ...s, plantId: v, zoneId: '' }))} />
            </Field>
            <Field label="关联防火分区" req>
              <Select value={checkForm.zoneId} onChange={v => setCheckForm(s => ({ ...s, zoneId: v }))} options={checkZoneOptions} />
            </Field>
            <Field label="巡检单号" req>
              <Input placeholder="例如 HF-CHK-202601" value={checkForm.checkNo} onChange={v => setCheckForm(s => ({ ...s, checkNo: v }))} />
            </Field>
            <Field label="最不利点静压（MPa）" req hint="规范下限 0.15 MPa，低于该值将自动红牌锁定禁动火">
              <Input type="number" min="0" step="0.01" value={checkForm.pressureMpa} onChange={v => setCheckForm(s => ({ ...s, pressureMpa: v }))} />
            </Field>
            <Field label="消防器材效期核验">
              <Check checked={checkForm.extinguisherOk} onChange={v => setCheckForm(s => ({ ...s, extinguisherOk: v }))}>
                灭火器及消防器材均在有效期内且压力正常
              </Check>
            </Field>
            <Field label="声光报警联动核验">
              <Check checked={checkForm.alarmLinked} onChange={v => setCheckForm(s => ({ ...s, alarmLinked: v }))}>
                火灾自动报警与泵房联动正常
              </Check>
            </Field>
            <Field label="巡检及缺陷说明" full>
              <Area rows={3} placeholder="记录压力实测值、灭火器效期台账核对及报警联动测试结果" value={checkForm.defectNote} onChange={v => setCheckForm(s => ({ ...s, defectNote: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'hotwork' && (
        <Modal
          title="申请动火作业许可"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitHotWork}>提交待双签</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="所属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={hotWorkForm.plantId} onChange={v => setHotWorkForm(s => ({ ...s, plantId: v, zoneId: '' }))} />
            </Field>
            <Field label="作业防火分区" req>
              <Select value={hotWorkForm.zoneId} onChange={v => setHotWorkForm(s => ({ ...s, zoneId: v }))} options={hotWorkZoneOptions} />
            </Field>
            <Field label="动火票号" req>
              <Input placeholder="例如 HF-HW-202601" value={hotWorkForm.permitNo} onChange={v => setHotWorkForm(s => ({ ...s, permitNo: v }))} />
            </Field>
            <Field label="现场专职看火人" req>
              <Input placeholder="填写持证看火人姓名" value={hotWorkForm.fireWatchName} onChange={v => setHotWorkForm(s => ({ ...s, fireWatchName: v }))} />
            </Field>
            <Field label="动火前气体检测" full>
              <Check checked={hotWorkForm.gasCleared} onChange={v => setHotWorkForm(s => ({ ...s, gasCleared: v }))}>
                可燃气体与有毒有害气体检测合格（不合格禁止提交）
              </Check>
            </Field>
            <Field label="动火作业内容与防护措施" req full>
              <Area rows={3} placeholder="说明动火点位、作业方式、隔离措施及灭火器材配置情况" value={hotWorkForm.workDesc} onChange={v => setHotWorkForm(s => ({ ...s, workDesc: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'unlock' && (
        <Modal
          title="提交消防缺陷整改解禁申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="ok" loading={busy} onClick={submitUnlock}>提交待复核</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="所属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={unlockForm.plantId} onChange={v => setUnlockForm(s => ({ ...s, plantId: v, zoneId: '' }))} />
            </Field>
            <Field label="缺陷禁动火分区" req>
              <Select value={unlockForm.zoneId} onChange={v => setUnlockForm(s => ({ ...s, zoneId: v }))} options={unlockZoneOptions} />
            </Field>
            <Field label="解禁单号" req>
              <Input placeholder="例如 HF-ULK-202601" value={unlockForm.unlockNo} onChange={v => setUnlockForm(s => ({ ...s, unlockNo: v }))} />
            </Field>
            <Field label="缺陷整改闭环说明" req full>
              <Area rows={3} placeholder="说明消火栓稳压检修、器材更换及联动恢复过程，解禁前须录入锁后合格复检" value={unlockForm.rectifyDetail} onChange={v => setUnlockForm(s => ({ ...s, rectifyDetail: v }))} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
