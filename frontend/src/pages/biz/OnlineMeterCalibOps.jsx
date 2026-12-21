import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast, fmtT,
  Tabs, Card, Table, Stat, Tag, Btn, FilterBar, PlantSelect, Modal, Field, Input, Select, Area,
} from './kit'

const ROOT = '/t78-equip-calib'

const PARAM_OPTIONS = ['浊度', '余氯', 'COD', '氨氮', '电磁流量'].map(v => ({ v, n: v }))

const STATUS_LABEL = {
  在用有效: '在用有效',
  偏差锁数: '偏差锁数',
  已停用: '已停用',
  在库: '在库',
  过期冻结: '过期冻结',
  耗尽: '耗尽',
  待双签: '待双签',
  已解锁: '已解锁',
}

const STATUS_TONE = {
  在用有效: 'green',
  偏差锁数: 'red',
  已停用: 'gray',
  在库: 'green',
  过期冻结: 'red',
  耗尽: 'gray',
  待双签: 'orange',
  已解锁: 'green',
}

const showStatus = s => STATUS_LABEL[s] || '其他状态'
const statusTag = s => <Tag c={STATUS_TONE[s] || 'gray'}>{showStatus(s)}</Tag>

const toIsoOrNull = v => {
  if (!v || !String(v).trim()) return null
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? null : d.toISOString()
}

const parseRequiredNum = (raw, label) => {
  const s = String(raw ?? '').trim()
  if (!s) throw new Error(`请输入${label}`)
  const n = Number(s)
  if (!Number.isFinite(n)) throw new Error(`${label}必须为有效数字`)
  return n
}

const emptyMeter = (plantId = '') => ({
  plantId, meterCode: '', meterName: '', paramType: '浊度', maxErrPct: '5', calibDueAt: '',
})
const emptySolution = (plantId = '') => ({
  plantId, lotNo: '', solutionName: '', paramType: '浊度', stockMl: '500', expiryAt: '',
})
const emptyCompare = (plantId = '', meterId = '') => ({
  plantId, meterId, compareNo: '', onlineVal: '', labVal: '',
})
const emptyUnlock = (plantId = '', meterId = '') => ({
  plantId, meterId, unlockNo: '', rectifyNote: '',
})

export default function OnlineMeterCalibOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('meters')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState('')
  const [meterForm, setMeterForm] = useState(() => emptyMeter())
  const [solForm, setSolForm] = useState(() => emptySolution())
  const [consumeForm, setConsumeForm] = useState({ id: '', lotNo: '', useMl: '20' })
  const [cmpForm, setCmpForm] = useState(() => emptyCompare())
  const [ulkForm, setUlkForm] = useState(() => emptyUnlock())

  const [run, busy] = useAct()
  const params = useMemo(() => (plantId ? { plantId } : {}), [plantId])

  const stMeters = useLoad(() => biz.get(ROOT + '/meters', params), [plantId, tick])
  const stSolutions = useLoad(() => biz.get(ROOT + '/solutions', params), [plantId, tick])
  const stCompares = useLoad(() => biz.get(ROOT + '/compares', params), [plantId, tick])
  const stUnlocks = useLoad(() => biz.get(ROOT + '/unlocks', params), [plantId, tick])

  const meters = stMeters.data?.list || []
  const solutions = stSolutions.data?.list || []
  const compares = stCompares.data?.list || []
  const unlocks = stUnlocks.data?.list || []

  const meterById = useMemo(() => {
    const map = {}
    meters.forEach(m => { map[m.id] = m })
    return map
  }, [meters])

  const defaultPlantId = plantId || String(plants[0]?.id || '')
  const refresh = () => setTick(n => n + 1)
  const close = () => setModal('')

  const submitAndRefresh = async (fn, okMsg) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      close()
      refresh()
    }
  }

  const lockedCount = meters.filter(m => m.status === '偏差锁数').length
  const inStockCount = solutions.filter(s => s.status === '在库').length
  const pendingUnlockCount = unlocks.filter(u => u.status === '待双签').length
  const firstErr = [stMeters, stSolutions, stCompares, stUnlocks].find(s => s.error)

  const plantMeters = (pid, onlyLocked = false) => meters
    .filter(m => (!pid || String(m.plantId) === String(pid)) && (!onlyLocked || m.status === '偏差锁数'))
    .map(m => ({ v: String(m.id), n: `${m.meterCode} · ${m.meterName}（${showStatus(m.status)}）` }))

  const meterCols = [
    { k: 'meterCode', t: '仪表编号', r: r => r.meterCode || '--' },
    { k: 'meterName', t: '仪表名称', r: r => r.meterName || '--' },
    { k: 'paramType', t: '监测指标', r: r => r.paramType || '--' },
    { k: 'maxErrPct', t: '允许最大偏差(%)', num: true, r: r => Number(r.maxErrPct ?? 0).toFixed(2) },
    { k: 'calibDueAt', t: '校准到期时间', r: r => fmtT(r.calibDueAt) },
    { k: 'lastLockAt', t: '最近锁数时间', r: r => fmtT(r.lastLockAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6 }}>
          {r.status !== '已停用' && (
            <Btn sm onClick={() => { setCmpForm(emptyCompare(String(r.plantId), String(r.id))); setModal('compare') }}>
              录入比对
            </Btn>
          )}
          {r.status === '偏差锁数' && (
            <Btn sm kind="pri" onClick={() => { setUlkForm(emptyUnlock(String(r.plantId), String(r.id))); setModal('unlock') }}>
              申请解锁
            </Btn>
          )}
        </div>
      ),
    },
  ]

  const solCols = [
    { k: 'lotNo', t: '标液批号', r: r => r.lotNo || '--' },
    { k: 'solutionName', t: '参比溶液名称', r: r => r.solutionName || '--' },
    { k: 'paramType', t: '适用指标', r: r => r.paramType || '--' },
    { k: 'stockMl', t: '当前库存(mL)', num: true, r: r => Number(r.stockMl ?? 0).toFixed(2) },
    { k: 'expiryAt', t: '有效期截止', r: r => fmtT(r.expiryAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '在库'
          ? <Btn sm kind="pri" onClick={() => { setConsumeForm({ id: String(r.id), lotNo: r.lotNo, useMl: '20' }); setModal('consume') }}>领用核销</Btn>
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const cmpCols = [
    { k: 'compareNo', t: '比对单号', r: r => r.compareNo || '--' },
    { k: 'meterId', t: '在线仪表', r: r => meterById[r.meterId]?.meterName || `#${r.meterId}` },
    { k: 'onlineVal', t: '在线读数', num: true, r: r => Number(r.onlineVal ?? 0).toFixed(3) },
    { k: 'labVal', t: '实验室参比值', num: true, r: r => Number(r.labVal ?? 0).toFixed(3) },
    { k: 'errPct', t: '相对偏差(%)', num: true, r: r => Number(r.errPct ?? 0).toFixed(2) },
    { k: 'passed', t: '判定结果', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '比对合格' : '超差锁数'}</Tag> },
    { k: 'operator', t: '比对操作人', r: r => r.operator || '--' },
    { k: 'comparedAt', t: '比对时间', r: r => fmtT(r.comparedAt) },
  ]

  const ulkCols = [
    { k: 'unlockNo', t: '解锁单号', r: r => r.unlockNo || '--' },
    { k: 'meterId', t: '关联仪表', r: r => meterById[r.meterId]?.meterName || `#${r.meterId}` },
    { k: 'rectifyNote', t: '整改复测说明', r: r => r.rectifyNote || '--' },
    { k: 'applicant', t: '申请人', r: r => r.applicant || '--' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '解锁时间', r: r => fmtT(r.approvedAt) },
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
              onClick={() => submitAndRefresh(() => biz.put(`${ROOT}/unlocks/${r.id}/approve`, {}), '复测双签解锁成功，仪表已恢复在用有效')}
            >
              双签解锁
            </Btn>
          )
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const submitMeter = async () => {
    if (!Number(meterForm.plantId)) { toast.err('请选择归属厂站'); return }
    await submitAndRefresh(
      async () => biz.post(ROOT + '/meters', {
        plantId: Number(meterForm.plantId),
        meterCode: meterForm.meterCode.trim(),
        meterName: meterForm.meterName.trim(),
        paramType: meterForm.paramType,
        maxErrPct: parseRequiredNum(meterForm.maxErrPct, '允许最大偏差(%)'),
        calibDueAt: toIsoOrNull(meterForm.calibDueAt),
      }),
      '在线仪表台账已保存',
    )
  }

  const submitSolution = async () => {
    if (!Number(solForm.plantId)) { toast.err('请选择归属厂站'); return }
    await submitAndRefresh(
      async () => {
        const stockMl = parseRequiredNum(solForm.stockMl, '初始库存(mL)')
        const expiryAt = toIsoOrNull(solForm.expiryAt)
        if (!expiryAt) throw new Error('请选择有效期截止时间')
        return biz.post(ROOT + '/solutions', {
          plantId: Number(solForm.plantId),
          lotNo: solForm.lotNo.trim(),
          solutionName: solForm.solutionName.trim(),
          paramType: solForm.paramType,
          stockMl,
          expiryAt,
        })
      },
      '标液参比溶液台账已登记',
    )
  }

  const submitConsume = async () => {
    await submitAndRefresh(
      async () => biz.put(`${ROOT}/solutions/${consumeForm.id}/consume`, {
        useMl: parseRequiredNum(consumeForm.useMl, '领用核销量(mL)'),
      }),
      '标液领用核销已完成',
    )
  }

  const submitCompare = async () => {
    if (!Number(cmpForm.plantId) || !Number(cmpForm.meterId)) { toast.err('请选择归属厂站与在线仪表'); return }
    await submitAndRefresh(
      async () => biz.post(ROOT + '/compares', {
        plantId: Number(cmpForm.plantId),
        meterId: Number(cmpForm.meterId),
        compareNo: cmpForm.compareNo.trim(),
        onlineVal: parseRequiredNum(cmpForm.onlineVal, '在线仪表读数'),
        labVal: parseRequiredNum(cmpForm.labVal, '实验室参比值'),
      }),
      '比对记录已保存并完成偏差判定',
    )
  }

  const submitUnlock = async () => {
    if (!Number(ulkForm.plantId) || !Number(ulkForm.meterId)) { toast.err('请选择归属厂站与锁数仪表'); return }
    await submitAndRefresh(
      () => biz.post(ROOT + '/unlocks', {
        plantId: Number(ulkForm.plantId),
        meterId: Number(ulkForm.meterId),
        unlockNo: ulkForm.unlockNo.trim(),
        rectifyNote: ulkForm.rectifyNote.trim(),
      }),
      '复测解锁申请已提交，等待异人双签审批',
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">在线仪表比对校准与标液效期管控</h2>
          <p className="biz-muted">在线仪表比对超差自动锁数、标液参比溶液效期防负库存核销、整改复测异人双签解锁闭环</p>
        </div>
      </div>

      {firstErr && <div className="biz-alert biz-err">加载失败：{firstErr.error}</div>}

      <FilterBar right={<Btn sm kind="soft" onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="在线仪表台账" v={meters.length} unit="台" tone="blue" />
        <Stat k="偏差锁数仪表" v={lockedCount} unit="台" tone={lockedCount ? 'red' : 'green'} />
        <Stat k="在库有效标液" v={inStockCount} unit="批" tone="aqua" />
        <Stat k="待双签解锁单" v={pendingUnlockCount} unit="单" tone={pendingUnlockCount ? 'orange' : 'green'} />
      </div>

      <Card>
        <Tabs
          items={[
            { k: 'meters', n: '在线仪表台账' },
            { k: 'solutions', n: '标液效期核销' },
            { k: 'compares', n: '比对偏差记录' },
            { k: 'unlocks', n: '复测双签解锁' },
          ]}
          value={tab}
          onChange={setTab}
        />

        {tab === 'meters' && (
          <Card
            title="在线仪表校准与锁数状态"
            ext={<Btn kind="pri" onClick={() => { setMeterForm(emptyMeter(defaultPlantId)); setModal('meter') }}>+ 新增仪表</Btn>}
          >
            <Table columns={meterCols} rows={meters} loading={stMeters.loading} empty="暂无在线仪表台账" />
          </Card>
        )}

        {tab === 'solutions' && (
          <Card
            title="标液与参比溶液库存台账"
            ext={<Btn kind="pri" onClick={() => { setSolForm(emptySolution(defaultPlantId)); setModal('solution') }}>+ 登记标液</Btn>}
          >
            <Table columns={solCols} rows={solutions} loading={stSolutions.loading} empty="暂无标液参比溶液台账" />
          </Card>
        )}

        {tab === 'compares' && (
          <Card
            title="在线与实验室比对记录"
            ext={<Btn kind="pri" onClick={() => { setCmpForm(emptyCompare(defaultPlantId, '')); setModal('compare') }}>+ 录入比对</Btn>}
          >
            <Table columns={cmpCols} rows={compares} loading={stCompares.loading} empty="暂无比对记录" />
          </Card>
        )}

        {tab === 'unlocks' && (
          <Card
            title="偏差锁数整改复测双签解锁单"
            ext={<Btn kind="pri" onClick={() => { setUlkForm(emptyUnlock(defaultPlantId, '')); setModal('unlock') }}>+ 发起解锁</Btn>}
          >
            <Table columns={ulkCols} rows={unlocks} loading={stUnlocks.loading} empty="暂无解锁申请单" />
          </Card>
        )}
      </Card>

      {modal === 'meter' && (
        <Modal
          title="新增在线监测仪表"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitMeter}>保存仪表</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={meterForm.plantId} onChange={v => setMeterForm(f => ({ ...f, plantId: v }))} />
            </Field>
            <Field label="仪表编号" req>
              <Input value={meterForm.meterCode} onChange={v => setMeterForm(f => ({ ...f, meterCode: v }))} placeholder="如 EC-MT-01" />
            </Field>
            <Field label="仪表名称" req>
              <Input value={meterForm.meterName} onChange={v => setMeterForm(f => ({ ...f, meterName: v }))} placeholder="如 出水浊度在线分析仪" />
            </Field>
            <Field label="监测指标" req>
              <Select value={meterForm.paramType} onChange={v => setMeterForm(f => ({ ...f, paramType: v }))} options={PARAM_OPTIONS} />
            </Field>
            <Field label="允许最大偏差(%)" req>
              <Input type="number" step="0.1" value={meterForm.maxErrPct} onChange={v => setMeterForm(f => ({ ...f, maxErrPct: v }))} />
            </Field>
            <Field label="校准到期时间">
              <Input type="datetime-local" value={meterForm.calibDueAt} onChange={v => setMeterForm(f => ({ ...f, calibDueAt: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'solution' && (
        <Modal
          title="登记标液与参比溶液"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitSolution}>登记入库</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={solForm.plantId} onChange={v => setSolForm(f => ({ ...f, plantId: v }))} />
            </Field>
            <Field label="标液批号" req>
              <Input value={solForm.lotNo} onChange={v => setSolForm(f => ({ ...f, lotNo: v }))} placeholder="如 EC-LOT-202601" />
            </Field>
            <Field label="参比溶液名称" req>
              <Input value={solForm.solutionName} onChange={v => setSolForm(f => ({ ...f, solutionName: v }))} placeholder="如 400NTU浊度标液" />
            </Field>
            <Field label="适用指标" req>
              <Select value={solForm.paramType} onChange={v => setSolForm(f => ({ ...f, paramType: v }))} options={PARAM_OPTIONS} />
            </Field>
            <Field label="初始库存(mL)" req>
              <Input type="number" step="0.1" value={solForm.stockMl} onChange={v => setSolForm(f => ({ ...f, stockMl: v }))} />
            </Field>
            <Field label="有效期截止时间" req>
              <Input type="datetime-local" value={solForm.expiryAt} onChange={v => setSolForm(f => ({ ...f, expiryAt: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'consume' && (
        <Modal
          title={`标液领用核销 · ${consumeForm.lotNo}`}
          onClose={close}
          width={440}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitConsume}>确认核销</Btn>
            </>
          )}
        >
          <Field label="领用核销量(mL)" req hint="超期标液将自动落库冻结并拦截；并发领用严防负库存">
            <Input type="number" step="0.1" value={consumeForm.useMl} onChange={v => setConsumeForm(f => ({ ...f, useMl: v }))} />
          </Field>
        </Modal>
      )}

      {modal === 'compare' && (
        <Modal
          title="录入在线与实验室比对记录"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitCompare}>提交比对</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={cmpForm.plantId} onChange={v => setCmpForm(f => ({ ...f, plantId: v, meterId: '' }))} />
            </Field>
            <Field label="在线仪表" req>
              <Select value={cmpForm.meterId} onChange={v => setCmpForm(f => ({ ...f, meterId: v }))} all="请选择仪表" options={plantMeters(cmpForm.plantId, false)} />
            </Field>
            <Field label="比对单号" req>
              <Input value={cmpForm.compareNo} onChange={v => setCmpForm(f => ({ ...f, compareNo: v }))} placeholder="如 EC-CMP-001" />
            </Field>
            <Field label="在线仪表读数" req>
              <Input type="number" step="0.001" value={cmpForm.onlineVal} onChange={v => setCmpForm(f => ({ ...f, onlineVal: v }))} />
            </Field>
            <Field label="实验室参比值(>0)" req>
              <Input type="number" step="0.001" value={cmpForm.labVal} onChange={v => setCmpForm(f => ({ ...f, labVal: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'unlock' && (
        <Modal
          title="发起偏差锁数复测解锁申请"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitUnlock}>提交解锁申请</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={ulkForm.plantId} onChange={v => setUlkForm(f => ({ ...f, plantId: v, meterId: '' }))} />
            </Field>
            <Field label="锁数仪表" req>
              <Select value={ulkForm.meterId} onChange={v => setUlkForm(f => ({ ...f, meterId: v }))} all="请选择偏差锁数仪表" options={plantMeters(ulkForm.plantId, true)} />
            </Field>
            <Field label="解锁单号" req>
              <Input value={ulkForm.unlockNo} onChange={v => setUlkForm(f => ({ ...f, unlockNo: v }))} placeholder="如 EC-ULK-001" />
            </Field>
            <Field label="整改与复测说明" req full>
              <Area rows={3} value={ulkForm.rectifyNote} onChange={v => setUlkForm(f => ({ ...f, rectifyNote: v }))} placeholder="填写探头清洗、校准与实验室复测情况" />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
