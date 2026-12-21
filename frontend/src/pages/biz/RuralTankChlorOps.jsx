import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast, fmtT,
  Tabs, Card, Table, Stat, Tag, Btn, FilterBar, PlantSelect, Modal, Field, Input, Select, Area,
} from './kit'

const ROOT = '/t80-rural-tank'

const STATUS_LABEL = {
  正常蓄水: '正常蓄水',
  停泵锁池: '停泵锁池',
  清洗消毒中: '清洗消毒中',
  已停用: '已停用',
  洗消中: '洗消中',
  验收合格: '验收合格',
  待双签: '待双签',
  已复供: '已复供',
}

const STATUS_TONE = {
  正常蓄水: 'green',
  停泵锁池: 'red',
  清洗消毒中: 'orange',
  已停用: 'gray',
  洗消中: 'orange',
  验收合格: 'green',
  待双签: 'orange',
  已复供: 'green',
}

const showStatus = s => STATUS_LABEL[s] || '其他状态'
const statusTag = s => <Tag c={STATUS_TONE[s] || 'gray'}>{showStatus(s)}</Tag>

const fmtDec = (v, n = 2) => {
  const num = Number(v)
  return Number.isFinite(num) ? num.toFixed(n) : '0.00'
}
const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

const emptyTank = (plantId = '') => ({
  plantId, tankCode: '', tankName: '', villageName: '', capacityM3: '200', minLevelM: '0.8', maxLevelM: '3.5',
})

const emptyChlorLog = (plantId = '', tankId = '') => ({
  plantId, tankId, logNo: '', levelM: '2.0', residualClMgL: '0.5', turbidityNtu: '0.3',
})

const emptyClean = (plantId = '', tankId = '') => ({
  plantId, tankId, orderNo: '', disinfectant: '次氯酸钠溶液(有效氯10%)', cleanTeam: '',
})

const emptyRestore = (plantId = '', tankId = '') => ({
  plantId, tankId, restoreNo: '', rectifyNote: '',
})

export default function RuralTankChlorOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('tanks')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState('')
  const [tankForm, setTankForm] = useState(() => emptyTank())
  const [logForm, setLogForm] = useState(() => emptyChlorLog())
  const [cleanForm, setCleanForm] = useState(() => emptyClean())
  const [restoreForm, setRestoreForm] = useState(() => emptyRestore())

  const [run, busy] = useAct()
  const params = useMemo(() => (plantId ? { plantId } : {}), [plantId])

  const stTanks = useLoad(() => biz.get(ROOT + '/tanks', params), [plantId, tick])
  const stLogs = useLoad(() => biz.get(ROOT + '/chlor-logs', params), [plantId, tick])
  const stCleanings = useLoad(() => biz.get(ROOT + '/cleanings', params), [plantId, tick])
  const stRestores = useLoad(() => biz.get(ROOT + '/restores', params), [plantId, tick])

  const tanks = stTanks.data?.list || []
  const chlorLogs = stLogs.data?.list || []
  const cleanings = stCleanings.data?.list || []
  const restores = stRestores.data?.list || []

  const tankById = useMemo(() => {
    const map = {}
    tanks.forEach(t => { map[t.id] = t })
    return map
  }, [tanks])

  const defaultPlantId = plantId || String(plants[0]?.id || '')
  const refresh = () => setTick(n => n + 1)
  const close = () => setModal('')

  useEffect(() => {
    if (!modal || !plants.length) return
    const fallback = String(plantId || plants[0]?.id || '')
    if (!fallback) return
    if (modal === 'tank' && !tankForm.plantId) setTankForm(f => (f.plantId ? f : { ...f, plantId: fallback }))
    if (modal === 'chlor' && !logForm.plantId) setLogForm(f => (f.plantId ? f : { ...f, plantId: fallback }))
    if (modal === 'clean' && !cleanForm.plantId) setCleanForm(f => (f.plantId ? f : { ...f, plantId: fallback }))
    if (modal === 'restore' && !restoreForm.plantId) setRestoreForm(f => (f.plantId ? f : { ...f, plantId: fallback }))
  }, [modal, plants, plantId, tankForm.plantId, logForm.plantId, cleanForm.plantId, restoreForm.plantId])

  const submitAndRefresh = async (fn, okMsg) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      close()
      refresh()
    }
  }

  const lockedCount = tanks.filter(t => t.status === '停泵锁池').length
  const cleaningCount = cleanings.filter(c => c.status === '洗消中').length
  const pendingRestoreCount = restores.filter(r => r.status === '待双签').length
  const firstErr = [stTanks, stLogs, stCleanings, stRestores].find(s => s.error)

  const plantTankOptions = (pid, mode = 'active') => tanks
    .filter(t => {
      if (pid && String(t.plantId) !== String(pid)) return false
      if (mode === 'restorable') return t.status === '停泵锁池' || t.status === '清洗消毒中'
      return t.status !== '已停用'
    })
    .map(t => ({ v: String(t.id), n: `${t.tankCode} · ${t.tankName}（${showStatus(t.status)}）` }))

  const tankCols = [
    { k: 'tankCode', t: '水池编号', r: r => r.tankCode || '--' },
    { k: 'tankName', t: '水池名称', r: r => r.tankName || '--' },
    { k: 'villageName', t: '服务村庄', r: r => r.villageName || '--' },
    { k: 'capacityM3', t: '容积(m³)', num: true, r: r => fmtDec(r.capacityM3 ?? 0, 2) },
    { k: 'minLevelM', t: '防干烧下限(m)', num: true, r: r => fmtDec(r.minLevelM ?? 0, 2) },
    { k: 'maxLevelM', t: '防溢流上限(m)', num: true, r: r => fmtDec(r.maxLevelM ?? 0, 2) },
    { k: 'lastLockAt', t: '最近锁池时间', r: r => fmtT(r.lastLockAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {r.status !== '已停用' && (
            <Btn sm onClick={() => { setLogForm(emptyChlorLog(String(r.plantId), String(r.id))); setModal('chlor') }}>
              录入巡测
            </Btn>
          )}
          {r.status !== '已停用' && (
            <Btn sm onClick={() => { setCleanForm(emptyClean(String(r.plantId), String(r.id))); setModal('clean') }}>
              发起洗消
            </Btn>
          )}
          {(r.status === '停泵锁池' || r.status === '清洗消毒中') && (
            <Btn sm kind="pri" onClick={() => { setRestoreForm(emptyRestore(String(r.plantId), String(r.id))); setModal('restore') }}>
              申请复供
            </Btn>
          )}
        </div>
      ),
    },
  ]

  const logCols = [
    { k: 'logNo', t: '巡测单号', r: r => r.logNo || '--' },
    { k: 'tankId', t: '高位水池', r: r => tankById[r.tankId]?.tankName || `#${Number(r.tankId || 0)}` },
    { k: 'levelM', t: '实测液位(m)', num: true, r: r => fmtDec(r.levelM ?? 0, 2) },
    { k: 'residualClMgL', t: '游离余氯(mg/L)', num: true, r: r => fmtDec(r.residualClMgL ?? 0, 3) },
    { k: 'turbidityNtu', t: '出水浊度(NTU)', num: true, r: r => fmtDec(r.turbidityNtu ?? 0, 2) },
    { k: 'passed', t: '合规判定', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '巡测合格' : '超标锁池'}</Tag> },
    { k: 'failReason', t: '不达标原因', r: r => r.failReason || '--' },
    { k: 'operator', t: '巡测操作人', r: r => r.operator || '--' },
    { k: 'sampledAt', t: '采样时间', r: r => fmtT(r.sampledAt) },
  ]

  const cleanCols = [
    { k: 'orderNo', t: '洗消单号', r: r => r.orderNo || '--' },
    { k: 'tankId', t: '高位水池', r: r => tankById[r.tankId]?.tankName || `#${Number(r.tankId || 0)}` },
    { k: 'disinfectant', t: '消毒剂', r: r => r.disinfectant || '--' },
    { k: 'cleanTeam', t: '洗消班组', r: r => r.cleanTeam || '--' },
    { k: 'creator', t: '创建人', r: r => r.creator || '--' },
    { k: 'verifier', t: '异人验收人', r: r => r.verifier || '--' },
    { k: 'verifiedAt', t: '验收时间', r: r => fmtT(r.verifiedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '洗消中'
          ? (
            <Btn
              sm
              kind="pri"
              loading={busy}
              onClick={() => submitAndRefresh(() => biz.put(`${ROOT}/cleanings/${Number(r.id)}/verify`, {}), '洗消工单已异人验收合格，请完成水质复检后走双签复供')}
            >
              异人验收
            </Btn>
          )
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const restoreCols = [
    { k: 'restoreNo', t: '复供单号', r: r => r.restoreNo || '--' },
    { k: 'tankId', t: '高位水池', r: r => tankById[r.tankId]?.tankName || `#${Number(r.tankId || 0)}` },
    { k: 'rectifyNote', t: '整改复检说明', r: r => r.rectifyNote || '--' },
    { k: 'applicant', t: '申请人', r: r => r.applicant || '--' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '复供时间', r: r => fmtT(r.approvedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '待双签'
          ? (
            <Btn
              sm
              kind="pri"
              loading={busy}
              onClick={() => submitAndRefresh(() => biz.put(`${ROOT}/restores/${Number(r.id)}/approve`, {}), '复供双签解锁成功，高位水池已恢复正常蓄水')}
            >
              双签复供
            </Btn>
          )
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const submitTank = async () => {
    const pid = parseReqNum(tankForm.plantId)
    const cap = parseReqNum(tankForm.capacityM3)
    const minL = parseReqNum(tankForm.minLevelM)
    const maxL = parseReqNum(tankForm.maxLevelM)
    if (!Number.isFinite(pid) || pid <= 0) { toast.err('请选择归属厂站'); return }
    if (!Number.isFinite(cap) || cap <= 0 || !Number.isFinite(minL) || minL <= 0 || !Number.isFinite(maxL) || maxL <= minL) {
      toast.err('请填写合法的容积及液位上下限（最高液位须大于最低液位）')
      return
    }
    await submitAndRefresh(
      () => biz.post(ROOT + '/tanks', {
        plantId: pid,
        tankCode: tankForm.tankCode.trim(),
        tankName: tankForm.tankName.trim(),
        villageName: tankForm.villageName.trim(),
        capacityM3: cap,
        minLevelM: minL,
        maxLevelM: maxL,
      }),
      '高位水池台账已保存',
    )
  }

  const submitChlorLog = async () => {
    const pid = parseReqNum(logForm.plantId)
    const tid = parseReqNum(logForm.tankId)
    const levelM = parseReqNum(logForm.levelM)
    const residualClMgL = parseReqNum(logForm.residualClMgL)
    const turbidityNtu = parseReqNum(logForm.turbidityNtu)
    if (!Number.isFinite(pid) || pid <= 0 || !Number.isFinite(tid) || tid <= 0) { toast.err('请选择归属厂站与高位水池'); return }
    if (!Number.isFinite(levelM) || levelM < 0 || !Number.isFinite(residualClMgL) || residualClMgL < 0 || !Number.isFinite(turbidityNtu) || turbidityNtu < 0) {
      toast.err('液位、游离余氯与浊度须为非负数值')
      return
    }
    await submitAndRefresh(
      () => biz.post(ROOT + '/chlor-logs', {
        plantId: pid,
        tankId: tid,
        logNo: logForm.logNo.trim(),
        levelM,
        residualClMgL,
        turbidityNtu,
      }),
      '液位与余氯巡测记录已提交并完成合规判定',
    )
  }

  const submitClean = async () => {
    const pid = Number(cleanForm.plantId)
    const tid = Number(cleanForm.tankId)
    if (!pid || !tid) { toast.err('请选择归属厂站与高位水池'); return }
    await submitAndRefresh(
      () => biz.post(ROOT + '/cleanings', {
        plantId: pid,
        tankId: tid,
        orderNo: cleanForm.orderNo.trim(),
        disinfectant: cleanForm.disinfectant.trim(),
        cleanTeam: cleanForm.cleanTeam.trim(),
      }),
      '水池清洗消毒工单已创建，水池已置为清洗消毒中',
    )
  }

  const submitRestore = async () => {
    const pid = Number(restoreForm.plantId)
    const tid = Number(restoreForm.tankId)
    if (!pid || !tid) { toast.err('请选择归属厂站与锁池/洗消水池'); return }
    await submitAndRefresh(
      () => biz.post(ROOT + '/restores', {
        plantId: pid,
        tankId: tid,
        restoreNo: restoreForm.restoreNo.trim(),
        rectifyNote: restoreForm.rectifyNote.trim(),
      }),
      '复供申请已提交，等待异人双签审批',
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">农村高位水池液位防干烧、投氯余氯与洗消复供管控</h2>
          <p className="biz-muted">高位蓄水池防干烧/防溢流与余氯浊度超标自动停泵锁池、清洗消毒异人验收、复检合规双签复供闭环</p>
        </div>
      </div>

      {firstErr && <div className="biz-alert biz-err">加载失败：{firstErr.error}</div>}

      <FilterBar right={<Btn sm kind="soft" onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="高位水池台账" v={Number(tanks.length)} unit="座" tone="blue" />
        <Stat k="停泵锁池水池" v={Number(lockedCount)} unit="座" tone={lockedCount ? 'red' : 'green'} />
        <Stat k="洗消中工单" v={Number(cleaningCount)} unit="单" tone={cleaningCount ? 'orange' : 'aqua'} />
        <Stat k="待双签复供单" v={Number(pendingRestoreCount)} unit="单" tone={pendingRestoreCount ? 'orange' : 'green'} />
      </div>

      <Card>
        <Tabs
          items={[
            { k: 'tanks', n: '高位水池台账' },
            { k: 'chlorLogs', n: '液位与余氯巡测' },
            { k: 'cleanings', n: '清洗消毒验收' },
            { k: 'restores', n: '复供双签解锁' },
          ]}
          value={tab}
          onChange={setTab}
        />

        {tab === 'tanks' && (
          <Card
            title="农村高位水池与防干烧锁池台账"
            ext={<Btn kind="pri" onClick={() => { setTankForm(emptyTank(defaultPlantId)); setModal('tank') }}>+ 新增高位水池</Btn>}
          >
            <Table columns={tankCols} rows={tanks} loading={stTanks.loading} empty="暂无高位水池台账" />
          </Card>
        )}

        {tab === 'chlorLogs' && (
          <Card
            title="液位防干烧与投氯余氯浊度巡测记录"
            ext={<Btn kind="pri" onClick={() => { setLogForm(emptyChlorLog(defaultPlantId, '')); setModal('chlor') }}>+ 录入巡测</Btn>}
          >
            <Table columns={logCols} rows={chlorLogs} loading={stLogs.loading} empty="暂无液位与余氯巡测记录" />
          </Card>
        )}

        {tab === 'cleanings' && (
          <Card
            title="水池清洗消毒与异人验收工单"
            ext={<Btn kind="pri" onClick={() => { setCleanForm(emptyClean(defaultPlantId, '')); setModal('clean') }}>+ 发起洗消</Btn>}
          >
            <Table columns={cleanCols} rows={cleanings} loading={stCleanings.loading} empty="暂无清洗消毒工单" />
          </Card>
        )}

        {tab === 'restores' && (
          <Card
            title="锁池/洗消后复检合规双签复供单"
            ext={<Btn kind="pri" onClick={() => { setRestoreForm(emptyRestore(defaultPlantId, '')); setModal('restore') }}>+ 发起复供</Btn>}
          >
            <Table columns={restoreCols} rows={restores} loading={stRestores.loading} empty="暂无复供双签申请单" />
          </Card>
        )}
      </Card>

      {modal === 'tank' && (
        <Modal
          title="新增农村高位水池"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitTank}>保存水池</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={tankForm.plantId} onChange={v => setTankForm(f => ({ ...f, plantId: v }))} />
            </Field>
            <Field label="水池编号" req>
              <Input value={tankForm.tankCode} onChange={v => setTankForm(f => ({ ...f, tankCode: v }))} placeholder="如 RT-TK-01" />
            </Field>
            <Field label="水池名称" req>
              <Input value={tankForm.tankName} onChange={v => setTankForm(f => ({ ...f, tankName: v }))} placeholder="如 青山村东坡高位蓄水池" />
            </Field>
            <Field label="服务村庄" req>
              <Input value={tankForm.villageName} onChange={v => setTankForm(f => ({ ...f, villageName: v }))} placeholder="如 青山村" />
            </Field>
            <Field label="设计容积(m³)" req>
              <Input type="number" step="1" value={tankForm.capacityM3} onChange={v => setTankForm(f => ({ ...f, capacityM3: v }))} />
            </Field>
            <Field label="防干烧最低液位(m)" req>
              <Input type="number" step="0.05" value={tankForm.minLevelM} onChange={v => setTankForm(f => ({ ...f, minLevelM: v }))} />
            </Field>
            <Field label="防溢流最高液位(m)" req>
              <Input type="number" step="0.05" value={tankForm.maxLevelM} onChange={v => setTankForm(f => ({ ...f, maxLevelM: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'chlor' && (
        <Modal
          title="录入液位与投氯余氯巡测记录"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitChlorLog}>提交巡测</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={logForm.plantId} onChange={v => setLogForm(f => ({ ...f, plantId: v, tankId: '' }))} />
            </Field>
            <Field label="高位水池" req>
              <Select value={logForm.tankId} onChange={v => setLogForm(f => ({ ...f, tankId: v }))} all="请选择高位水池" options={plantTankOptions(logForm.plantId, 'active')} />
            </Field>
            <Field label="巡测单号" req>
              <Input value={logForm.logNo} onChange={v => setLogForm(f => ({ ...f, logNo: v }))} placeholder="如 RT-CL-001" />
            </Field>
            <Field label="实测液位(m)" req hint="低于下限防干烧、高于上限防溢流将自动锁池">
              <Input type="number" step="0.01" value={logForm.levelM} onChange={v => setLogForm(f => ({ ...f, levelM: v }))} />
            </Field>
            <Field label="游离余氯(mg/L)" req hint="合规区间 0.05 ~ 2.0 mg/L">
              <Input type="number" step="0.01" value={logForm.residualClMgL} onChange={v => setLogForm(f => ({ ...f, residualClMgL: v }))} />
            </Field>
            <Field label="出水浊度(NTU)" req hint="合规标准 ≤ 1.0 NTU">
              <Input type="number" step="0.01" value={logForm.turbidityNtu} onChange={v => setLogForm(f => ({ ...f, turbidityNtu: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'clean' && (
        <Modal
          title="发起高位水池清洗消毒工单"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitClean}>提交洗消工单</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={cleanForm.plantId} onChange={v => setCleanForm(f => ({ ...f, plantId: v, tankId: '' }))} />
            </Field>
            <Field label="高位水池" req>
              <Select value={cleanForm.tankId} onChange={v => setCleanForm(f => ({ ...f, tankId: v }))} all="请选择高位水池" options={plantTankOptions(cleanForm.plantId, 'active')} />
            </Field>
            <Field label="洗消单号" req>
              <Input value={cleanForm.orderNo} onChange={v => setCleanForm(f => ({ ...f, orderNo: v }))} placeholder="如 RT-CLN-001" />
            </Field>
            <Field label="消毒剂" req>
              <Input value={cleanForm.disinfectant} onChange={v => setCleanForm(f => ({ ...f, disinfectant: v }))} placeholder="如 次氯酸钠溶液(有效氯10%)" />
            </Field>
            <Field label="洗消班组" req full>
              <Input value={cleanForm.cleanTeam} onChange={v => setCleanForm(f => ({ ...f, cleanTeam: v }))} placeholder="如 农饮运维一班" />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'restore' && (
        <Modal
          title="发起高位水池复供双签解锁申请"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitRestore}>提交复供申请</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={restoreForm.plantId} onChange={v => setRestoreForm(f => ({ ...f, plantId: v, tankId: '' }))} />
            </Field>
            <Field label="待复供水池" req>
              <Select value={restoreForm.tankId} onChange={v => setRestoreForm(f => ({ ...f, tankId: v }))} all="请选择停泵锁池或清洗消毒中水池" options={plantTankOptions(restoreForm.plantId, 'restorable')} />
            </Field>
            <Field label="复供单号" req>
              <Input value={restoreForm.restoreNo} onChange={v => setRestoreForm(f => ({ ...f, restoreNo: v }))} placeholder="如 RT-RST-001" />
            </Field>
            <Field label="整改与复检说明" req full>
              <Area rows={3} value={restoreForm.rectifyNote} onChange={v => setRestoreForm(f => ({ ...f, rectifyNote: v }))} placeholder="填写液位恢复、洗消验收及余氯浊度复检达标情况" />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
