import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast, fmtT,
  Tabs, Card, Table, Stat, Tag, Btn, FilterBar, PlantSelect, Modal, Field, Input, Select, Area, Check,
} from './kit'

const ROOT = '/t81-eam-lease'

const CATEGORY_OPTIONS = ['大流量泵车', '气测仪', '漏点相关仪', '吊装工器具'].map(v => ({ v, n: v }))

const STATUS_LABEL = {
  在库可借: '在库可借',
  已出借: '已出借',
  检定超期锁借: '检定超期锁借',
  待修停用: '待修停用',
  待双签出库: '待双签出库',
  出借中: '出借中',
  已归还: '已归还',
  待复核归库: '待复核归库',
  已办结: '已办结',
  待核销: '待核销',
  已核销: '已核销',
}

const STATUS_TONE = {
  在库可借: 'green',
  已出借: 'blue',
  检定超期锁借: 'red',
  待修停用: 'orange',
  待双签出库: 'orange',
  出借中: 'blue',
  已归还: 'green',
  待复核归库: 'orange',
  已办结: 'green',
  待核销: 'orange',
  已核销: 'green',
}

const showStatus = s => STATUS_LABEL[s] || '其他状态'
const statusTag = s => <Tag c={STATUS_TONE[s] || 'gray'}>{showStatus(s)}</Tag>

const toIsoOrNull = v => {
  if (!v || !String(v).trim()) return null
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? null : d.toISOString()
}

const safeAmount = v => {
  const n = Number(v)
  return Number.isFinite(n) ? n.toFixed(2) : '0.00'
}
const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

const emptyGear = (plantId = '') => ({
  plantId, gearCode: '', gearName: '', category: '大流量泵车', inspectDueAt: '',
})
const emptyLoan = (plantId = '', gearId = '', borrowerPlantId = '') => ({
  plantId, gearId, loanNo: '', borrowerPlantId, purpose: '', dueReturnAt: '',
})
const emptyReturn = (plantId = '', loanId = '') => ({
  plantId, loanId, checkNo: '', intact: true, damageNote: '',
})
const emptyClaim = (plantId = '', returnCheckId = '') => ({
  plantId, returnCheckId, claimNo: '', repairYuan: '', liableUnit: '',
})

export default function EamSharedGearOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('gears')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState('')
  const [gearForm, setGearForm] = useState(() => emptyGear())
  const [loanForm, setLoanForm] = useState(() => emptyLoan())
  const [retForm, setRetForm] = useState(() => emptyReturn())
  const [claimForm, setClaimForm] = useState(() => emptyClaim())

  const [run, busy] = useAct()
  const params = useMemo(() => (plantId ? { plantId } : {}), [plantId])

  const stGears = useLoad(() => biz.get(ROOT + '/gears', params), [plantId, tick])
  const stLoans = useLoad(() => biz.get(ROOT + '/loans', params), [plantId, tick])
  const stReturns = useLoad(() => biz.get(ROOT + '/returns', params), [plantId, tick])
  const stClaims = useLoad(() => biz.get(ROOT + '/claims', params), [plantId, tick])

  const gears = stGears.data?.list || []
  const loans = stLoans.data?.list || []
  const returns = stReturns.data?.list || []
  const claims = stClaims.data?.list || []

  const plantNameById = useMemo(() => {
    const map = {}
    plants.forEach(p => { map[p.id] = p.shortName || p.name || `厂站#${p.id}` })
    return map
  }, [plants])

  const gearById = useMemo(() => {
    const map = {}
    gears.forEach(g => { map[g.id] = g })
    return map
  }, [gears])

  const loanById = useMemo(() => {
    const map = {}
    loans.forEach(l => { map[l.id] = l })
    return map
  }, [loans])

  const returnById = useMemo(() => {
    const map = {}
    returns.forEach(r => { map[r.id] = r })
    return map
  }, [returns])

  const claimedReturnIds = useMemo(
    () => new Set(claims.map(c => Number(c.returnCheckId)).filter(n => n > 0)),
    [claims],
  )

  const defaultPlantId = plantId || String(plants[0]?.id || '')
  const defaultBorrowerPlantId = String(plants[1]?.id || plants[0]?.id || '')
  const refresh = () => setTick(n => n + 1)
  const close = () => setModal('')

  useEffect(() => {
    if (!modal || plants.length === 0) return
    const pid = String(plantId || plants[0]?.id || '')
    const bpid = String(plants[1]?.id || plants[0]?.id || '')
    if (modal === 'gear' && !gearForm.plantId && pid) {
      setGearForm(f => (f.plantId ? f : { ...f, plantId: pid }))
    }
    if (modal === 'loan' && ((!loanForm.plantId && pid) || (!loanForm.borrowerPlantId && bpid))) {
      setLoanForm(f => ({
        ...f,
        plantId: f.plantId || pid,
        borrowerPlantId: f.borrowerPlantId || bpid,
      }))
    }
    if (modal === 'return' && !retForm.plantId && pid) {
      setRetForm(f => (f.plantId ? f : { ...f, plantId: pid }))
    }
    if (modal === 'claim' && !claimForm.plantId && pid) {
      setClaimForm(f => (f.plantId ? f : { ...f, plantId: pid }))
    }
  }, [modal, plants, plantId, gearForm.plantId, loanForm.plantId, loanForm.borrowerPlantId, retForm.plantId, claimForm.plantId])

  const submitAndRefresh = async (fn, okMsg) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      close()
      refresh()
    }
  }

  const lockedCount = gears.filter(g => g.status === '检定超期锁借').length
  const availableCount = gears.filter(g => g.status === '在库可借').length
  const pendingLoanCount = loans.filter(l => l.status === '待双签出库').length
  const pendingReturnCount = returns.filter(r => r.status === '待复核归库').length
  const pendingClaimCount = claims.filter(c => c.status === '待核销').length
  const firstErr = [stGears, stLoans, stReturns, stClaims].find(s => s.error)

  const plantGearOptions = pid => gears
    .filter(g => (!pid || String(g.plantId) === String(pid)) && g.status === '在库可借')
    .map(g => ({ v: String(g.id), n: `${g.gearCode} · ${g.gearName}（${g.category}）` }))

  const plantActiveLoanOptions = pid => loans
    .filter(l => (!pid || String(l.plantId) === String(pid)) && l.status === '出借中')
    .map(l => ({ v: String(l.id), n: `${l.loanNo} · ${gearById[l.gearId]?.gearName || `装备#${l.gearId}`}` }))

  const plantDamagedReturnOptions = pid => returns
    .filter(r => (!pid || String(r.plantId) === String(pid)) && r.status === '已办结' && !r.intact && !claimedReturnIds.has(Number(r.id)))
    .map(r => ({ v: String(r.id), n: `${r.checkNo} · ${gearById[r.gearId]?.gearName || `装备#${r.gearId}`}` }))

  const gearCols = [
    { k: 'gearCode', t: '装备编号', r: r => r.gearCode || '--' },
    { k: 'gearName', t: '装备名称', r: r => r.gearName || '--' },
    { k: 'category', t: '装备类别', r: r => r.category || '--' },
    { k: 'plantId', t: '归属厂站', r: r => plantNameById[r.plantId] || `厂站#${r.plantId ?? '--'}` },
    { k: 'inspectDueAt', t: '检定到期时间', r: r => fmtT(r.inspectDueAt) },
    { k: 'status', t: '当前状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '在库可借'
          ? (
            <Btn
              sm
              kind="pri"
              onClick={() => {
                setLoanForm(emptyLoan(String(r.plantId), String(r.id), defaultBorrowerPlantId))
                setModal('loan')
              }}
            >
              申请借用
            </Btn>
          )
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const loanCols = [
    { k: 'loanNo', t: '借用单号', r: r => r.loanNo || '--' },
    { k: 'gearId', t: '借用装备', r: r => gearById[r.gearId]?.gearName || `装备#${r.gearId ?? '--'}` },
    { k: 'borrowerPlantId', t: '借用厂站', r: r => plantNameById[r.borrowerPlantId] || `厂站#${r.borrowerPlantId ?? '--'}` },
    { k: 'purpose', t: '抢修/特检用途', r: r => r.purpose || '--' },
    { k: 'dueReturnAt', t: '预计归还时间', r: r => fmtT(r.dueReturnAt) },
    { k: 'borrower', t: '借用申请人', r: r => r.borrower || '--' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '出库时间', r: r => fmtT(r.approvedAt) },
    { k: 'returnedAt', t: '归还时间', r: r => fmtT(r.returnedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6 }}>
          {r.status === '待双签出库' && (
            <Btn
              sm
              kind="pri"
              loading={busy}
              onClick={() => submitAndRefresh(() => biz.put(`${ROOT}/loans/${r.id}/approve`, {}), '异人双签审批出库成功，装备已原子占库')}
            >
              双签出库
            </Btn>
          )}
          {r.status === '出借中' && (
            <Btn
              sm
              onClick={() => {
                setRetForm(emptyReturn(String(r.plantId), String(r.id)))
                setModal('return')
              }}
            >
              归还检验
            </Btn>
          )}
          {r.status === '已归还' && <span className="biz-muted">--</span>}
        </div>
      ),
    },
  ]

  const returnCols = [
    { k: 'checkNo', t: '验收单号', r: r => r.checkNo || '--' },
    { k: 'loanId', t: '关联借用单', r: r => loanById[r.loanId]?.loanNo || `借单#${r.loanId ?? '--'}` },
    { k: 'gearId', t: '归还装备', r: r => gearById[r.gearId]?.gearName || `装备#${r.gearId ?? '--'}` },
    { k: 'intact', t: '外观功能状态', r: r => <Tag c={r.intact ? 'green' : 'red'}>{r.intact ? '完好无损' : '存在损坏'}</Tag> },
    { k: 'damageNote', t: '损坏情况说明', r: r => r.damageNote || '--' },
    { k: 'inspector', t: '检验人', r: r => r.inspector || '--' },
    { k: 'checkedAt', t: '检验时间', r: r => fmtT(r.checkedAt) },
    { k: 'reviewer', t: '复核人', r: r => r.reviewer || '--' },
    { k: 'verifiedAt', t: '复核归库时间', r: r => fmtT(r.verifiedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6 }}>
          {r.status === '待复核归库' && (
            <Btn
              sm
              kind="pri"
              loading={busy}
              onClick={() => submitAndRefresh(() => biz.put(`${ROOT}/returns/${r.id}/verify`, {}), '归还复核归库已办结，装备状态已同步更新')}
            >
              复核归库
            </Btn>
          )}
          {r.status === '已办结' && !r.intact && !claimedReturnIds.has(Number(r.id)) && (
            <Btn
              sm
              onClick={() => {
                setClaimForm(emptyClaim(String(r.plantId), String(r.id)))
                setModal('claim')
              }}
            >
              发起定责
            </Btn>
          )}
          {r.status === '已办结' && !r.intact && claimedReturnIds.has(Number(r.id)) && (
            <span className="biz-muted">已发起定责</span>
          )}
          {r.status === '已办结' && r.intact && <span className="biz-muted">--</span>}
        </div>
      ),
    },
  ]

  const claimCols = [
    { k: 'claimNo', t: '定责单号', r: r => r.claimNo || '--' },
    { k: 'returnCheckId', t: '关联验收单', r: r => returnById[r.returnCheckId]?.checkNo || `验收#${r.returnCheckId ?? '--'}` },
    { k: 'gearId', t: '损坏装备', r: r => gearById[r.gearId]?.gearName || `装备#${r.gearId ?? '--'}` },
    { k: 'repairYuan', t: '维修定损金额(元)', num: true, r: r => safeAmount(r.repairYuan) },
    { k: 'liableUnit', t: '责任单位', r: r => r.liableUnit || '--' },
    { k: 'proposer', t: '定责提报人', r: r => r.proposer || '--' },
    { k: 'approver', t: '核销审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '核销时间', r: r => fmtT(r.approvedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '待核销'
          ? (
            <Btn
              sm
              kind="pri"
              loading={busy}
              onClick={() => submitAndRefresh(() => biz.put(`${ROOT}/claims/${r.id}/approve`, {}), '损坏定责赔偿异人双签核销成功')}
            >
              双签核销
            </Btn>
          )
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const submitGear = async () => {
    const pid = parseReqNum(gearForm.plantId)
    const dueIso = toIsoOrNull(gearForm.inspectDueAt)
    if (!Number.isInteger(pid) || pid <= 0) { toast.err('请选择归属厂站'); return }
    if (!dueIso) { toast.err('请填写有效的检定到期时间'); return }
    await submitAndRefresh(
      () => biz.post(ROOT + '/gears', {
        plantId: pid,
        gearCode: gearForm.gearCode.trim(),
        gearName: gearForm.gearName.trim(),
        category: gearForm.category,
        inspectDueAt: dueIso,
      }),
      '专用共享装备已登记入库',
    )
  }

  const submitLoan = async () => {
    const pid = parseReqNum(loanForm.plantId)
    const gid = parseReqNum(loanForm.gearId)
    const bpid = parseReqNum(loanForm.borrowerPlantId)
    const dueIso = toIsoOrNull(loanForm.dueReturnAt)
    if (!Number.isInteger(pid) || pid <= 0 || !Number.isInteger(gid) || gid <= 0) {
      toast.err('请选择归属厂站与在库可借装备')
      return
    }
    if (!Number.isInteger(bpid) || bpid <= 0) { toast.err('请选择借用厂站'); return }
    if (!dueIso) { toast.err('请填写有效的预计归还时间'); return }
    await submitAndRefresh(
      () => biz.post(ROOT + '/loans', {
        plantId: pid,
        gearId: gid,
        loanNo: loanForm.loanNo.trim(),
        borrowerPlantId: bpid,
        purpose: loanForm.purpose.trim(),
        dueReturnAt: dueIso,
      }),
      '跨厂装备借用申请已提交，等待异人双签出库',
    )
  }

  const submitReturn = async () => {
    const pid = parseReqNum(retForm.plantId)
    const lid = parseReqNum(retForm.loanId)
    if (!Number.isInteger(pid) || pid <= 0 || !Number.isInteger(lid) || lid <= 0) {
      toast.err('请选择归属厂站与出借中的借用单')
      return
    }
    if (!retForm.intact && !retForm.damageNote.trim()) {
      toast.err('装备存在损坏时必须填写损坏说明')
      return
    }
    await submitAndRefresh(
      () => biz.post(ROOT + '/returns', {
        plantId: pid,
        loanId: lid,
        checkNo: retForm.checkNo.trim(),
        intact: Boolean(retForm.intact),
        damageNote: retForm.damageNote.trim(),
      }),
      '归还验收单已登记，等待异人复核归库',
    )
  }

  const submitClaim = async () => {
    const pid = parseReqNum(claimForm.plantId)
    const rid = parseReqNum(claimForm.returnCheckId)
    const amount = parseReqNum(claimForm.repairYuan)
    if (!Number.isInteger(pid) || pid <= 0 || !Number.isInteger(rid) || rid <= 0) {
      toast.err('请选择归属厂站与已办结损坏归还单')
      return
    }
    if (!Number.isFinite(amount) || amount <= 0) {
      toast.err('维修定损金额必须为大于 0 的有效数值')
      return
    }
    await submitAndRefresh(
      () => biz.post(ROOT + '/claims', {
        plantId: pid,
        returnCheckId: rid,
        claimNo: claimForm.claimNo.trim(),
        repairYuan: amount,
        liableUnit: claimForm.liableUnit.trim(),
      }),
      '损坏定责赔偿单已提交，等待异人双签核销',
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">集团特检与抢修专用共享装备池管控</h2>
          <p className="biz-muted">专用装备检定超期自动锁借、跨厂借用并发原子占库双签、归还验收异人复核与损坏定责赔偿闭环</p>
        </div>
      </div>

      {firstErr && <div className="biz-alert biz-err">加载失败：{firstErr.error}</div>}

      <FilterBar right={<Btn sm kind="soft" onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="在库可借装备" v={availableCount} unit={`/${gears.length}台`} tone="green" />
        <Stat k="检定超期锁借" v={lockedCount} unit="台" tone={lockedCount ? 'red' : 'green'} />
        <Stat k="待双签出库借单" v={pendingLoanCount} unit="单" tone={pendingLoanCount ? 'orange' : 'blue'} />
        <Stat k="待复核归还 / 待核销" v={pendingReturnCount + pendingClaimCount} unit="单" tone={(pendingReturnCount + pendingClaimCount) ? 'orange' : 'green'} />
      </div>

      <Card>
        <Tabs
          items={[
            { k: 'gears', n: '共享装备池', c: gears.length },
            { k: 'loans', n: '跨厂借用双签', c: pendingLoanCount },
            { k: 'returns', n: '归还检验复核', c: pendingReturnCount },
            { k: 'claims', n: '损坏定责核销', c: pendingClaimCount },
          ]}
          value={tab}
          onChange={setTab}
        />

        {tab === 'gears' && (
          <Card
            title="特检与抢修专用共享装备台账"
            ext={<Btn kind="pri" onClick={() => { setGearForm(emptyGear(defaultPlantId)); setModal('gear') }}>+ 装备入库</Btn>}
          >
            <Table columns={gearCols} rows={gears} loading={stGears.loading} empty="暂无共享装备台账" />
          </Card>
        )}

        {tab === 'loans' && (
          <Card
            title="跨厂借用申请与原子占库双签单"
            ext={<Btn kind="pri" onClick={() => { setLoanForm(emptyLoan(defaultPlantId, '', defaultBorrowerPlantId)); setModal('loan') }}>+ 发起借用</Btn>}
          >
            <Table columns={loanCols} rows={loans} loading={stLoans.loading} empty="暂无装备借用单" />
          </Card>
        )}

        {tab === 'returns' && (
          <Card
            title="跨厂归还验收与异人复核归库单"
            ext={<Btn kind="pri" onClick={() => { setRetForm(emptyReturn(defaultPlantId, '')); setModal('return') }}>+ 登记归还检验</Btn>}
          >
            <Table columns={returnCols} rows={returns} loading={stReturns.loading} empty="暂无归还检验单" />
          </Card>
        )}

        {tab === 'claims' && (
          <Card
            title="归还损坏定责赔偿与核销单"
            ext={<Btn kind="pri" onClick={() => { setClaimForm(emptyClaim(defaultPlantId, '')); setModal('claim') }}>+ 提交损坏定责</Btn>}
          >
            <Table columns={claimCols} rows={claims} loading={stClaims.loading} empty="暂无损坏定责单" />
          </Card>
        )}
      </Card>

      {modal === 'gear' && (
        <Modal
          title="专用共享装备登记入库"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitGear}>保存入库</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={gearForm.plantId} onChange={v => setGearForm(f => ({ ...f, plantId: v }))} />
            </Field>
            <Field label="装备编号" req>
              <Input value={gearForm.gearCode} onChange={v => setGearForm(f => ({ ...f, gearCode: v }))} placeholder="如 EL-GR-01A" />
            </Field>
            <Field label="装备名称" req>
              <Input value={gearForm.gearName} onChange={v => setGearForm(f => ({ ...f, gearName: v }))} placeholder="如 1200m³/h大流量抢险泵车" />
            </Field>
            <Field label="装备类别" req>
              <Select value={gearForm.category} onChange={v => setGearForm(f => ({ ...f, category: v }))} options={CATEGORY_OPTIONS} />
            </Field>
            <Field label="检定到期时间" req hint="检定已超期的装备入库后将自动置为检定超期锁借">
              <Input type="datetime-local" value={gearForm.inspectDueAt} onChange={v => setGearForm(f => ({ ...f, inspectDueAt: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'loan' && (
        <Modal
          title="发起跨厂共享装备借用申请"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitLoan}>提交申请</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="装备归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={loanForm.plantId} onChange={v => setLoanForm(f => ({ ...f, plantId: v, gearId: '' }))} />
            </Field>
            <Field label="借用装备（在库可借）" req>
              <Select value={loanForm.gearId} onChange={v => setLoanForm(f => ({ ...f, gearId: v }))} all="请选择在库可借装备" options={plantGearOptions(loanForm.plantId)} />
            </Field>
            <Field label="借用单号" req>
              <Input value={loanForm.loanNo} onChange={v => setLoanForm(f => ({ ...f, loanNo: v }))} placeholder="如 EL-LN-202601" />
            </Field>
            <Field label="借用厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={loanForm.borrowerPlantId} onChange={v => setLoanForm(f => ({ ...f, borrowerPlantId: v }))} />
            </Field>
            <Field label="预计归还时间" req>
              <Input type="datetime-local" value={loanForm.dueReturnAt} onChange={v => setLoanForm(f => ({ ...f, dueReturnAt: v }))} />
            </Field>
            <Field label="抢修或特检用途说明" req full>
              <Area rows={3} value={loanForm.purpose} onChange={v => setLoanForm(f => ({ ...f, purpose: v }))} placeholder="填写跨厂支援工点、作业内容与安全措施" />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'return' && (
        <Modal
          title="登记跨厂归还验收单"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitReturn}>提交验收</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="装备归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={retForm.plantId} onChange={v => setRetForm(f => ({ ...f, plantId: v, loanId: '' }))} />
            </Field>
            <Field label="关联出借中借用单" req>
              <Select value={retForm.loanId} onChange={v => setRetForm(f => ({ ...f, loanId: v }))} all="请选择出借中的借用单" options={plantActiveLoanOptions(retForm.plantId)} />
            </Field>
            <Field label="验收单号" req>
              <Input value={retForm.checkNo} onChange={v => setRetForm(f => ({ ...f, checkNo: v }))} placeholder="如 EL-RT-202601" />
            </Field>
            <Field label="外观与功能完好判定" req>
              <Check checked={retForm.intact} onChange={v => setRetForm(f => ({ ...f, intact: v }))}>
                装备完好无损（取消勾选则需填写损坏说明）
              </Check>
            </Field>
            {!retForm.intact && (
              <Field label="损坏情况说明" req full>
                <Area rows={3} value={retForm.damageNote} onChange={v => setRetForm(f => ({ ...f, damageNote: v }))} placeholder="详细记录损坏部位、故障现象及停用处置建议" />
              </Field>
            )}
          </div>
        </Modal>
      )}

      {modal === 'claim' && (
        <Modal
          title="提交装备损坏定责赔偿单"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitClaim}>提交定责</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="装备归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={claimForm.plantId} onChange={v => setClaimForm(f => ({ ...f, plantId: v, returnCheckId: '' }))} />
            </Field>
            <Field label="损坏归还验收单（已办结）" req>
              <Select value={claimForm.returnCheckId} onChange={v => setClaimForm(f => ({ ...f, returnCheckId: v }))} all="请选择已办结的损坏验收单" options={plantDamagedReturnOptions(claimForm.plantId)} />
            </Field>
            <Field label="定责单号" req>
              <Input value={claimForm.claimNo} onChange={v => setClaimForm(f => ({ ...f, claimNo: v }))} placeholder="如 EL-CL-202601" />
            </Field>
            <Field label="维修定损金额(元)" req>
              <Input type="number" step="0.01" min="0.01" value={claimForm.repairYuan} onChange={v => setClaimForm(f => ({ ...f, repairYuan: v }))} placeholder="大于 0 的金额" />
            </Field>
            <Field label="责任单位" req full>
              <Input value={claimForm.liableUnit} onChange={v => setClaimForm(f => ({ ...f, liableUnit: v }))} placeholder="如 城东片区抢修维护中心" />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
