// T44-02：外委运维合同自动取证扣款与农村供排长效考核闭环
import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Drawer, Modal,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar,
  BizChart, toast, fmtN, fmtT, thisMonth,
} from './kit'

const PAGE_SIZE = 10

const DEDUCT_STATUS_META = {
  draft: ['gray', '待提交'],
  submitted: ['blue', '待审批'],
  approved: ['orange', '待付款'],
  paid: ['green', '已付款锁账'],
}

const FAC_STATUS_META = {
  normal: ['green', '达标正常'],
  warn: ['orange', '预警关注'],
  rectifying: ['red', '整改督办中'],
}

const SUB_STATUS_META = {
  draft: ['gray', '待现场核验'],
  verified: ['blue', '已核验待发放'],
  issued: ['green', '已核销发放'],
}

function safeNum(val, fallback = 0) {
  const n = Number(val)
  return Number.isFinite(n) ? n : fallback
}

function parseEvidence(raw) {
  if (!raw) return null
  try {
    return typeof raw === 'string' ? JSON.parse(raw) : raw
  } catch {
    return null
  }
}

export default function AssessContractRural() {
  const [qs, setQs] = useQS()
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('assess.contract.edit') || can('assess.score') || can('finance.edit')
  const canApprove = can('assess.score') || can('finance.approve')
  const rawTab = qs('tab')
  const tab = rawTab === 'rural' ? 'rural' : rawTab === 'contracts' ? 'contracts' : 'deductions'
  const focusId = Number(qs('id')) || null
  const initContractId = qs('contractId') || ''

  return <>
    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">外委合同、自动取证扣款与农村供排长效考核</h2>
        <div className="biz-page-s">
          外委运维合同台账一键关联 · LIMS/特检锁/质量锁/96xxx热线/工单/交接班六维自动取证 · 申诉批文与异人审批付款锁账硬门禁 · 农村供水/农污三率考核与核验发放闭环
        </div>
      </div>
    </div>

    <Tabs
      value={tab}
      onChange={k => setQs({ tab: k, id: '' })}
      items={[
        { k: 'deductions', n: '外委运维合同自动取证扣款', icon: 'clipboard' },
        { k: 'contracts', n: '外委合同台账', icon: 'file' },
        { k: 'rural', n: '农村供排“三率”与管护补贴', icon: 'drop' },
      ]}
    />

    {focusId && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
        <span>已通过深链定位到记录 <b>#{focusId}</b>，对应表格行已高亮显示。</span>
        <Btn sm onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    {tab === 'deductions' && <ContractDeductionTab canEdit={canEdit} canApprove={canApprove} focusId={focusId} initContractId={initContractId} />}
    {tab === 'contracts' && <ContractsLedgerTab focusId={focusId} onPickForDeduct={id => setQs({ tab: 'deductions', contractId: String(id), id: '' })} />}
    {tab === 'rural' && <RuralAssessTab canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
  </>
}

// ---------------------------------------------------------------- Tab 1：外委运维合同自动取证扣款

function ContractDeductionTab({ canEdit, canApprove, focusId, initContractId }) {
  const [plantId, setPlantId] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [calcContractId, setCalcContractId] = useState(initContractId || '')
  const [calcMonth, setCalcMonth] = useState(() => thisMonth())
  const [calcBaseFee, setCalcBaseFee] = useState('')
  const [evidenceTarget, setEvidenceTarget] = useState(null)
  const [appealTarget, setAppealTarget] = useState(null)
  const [appealForm, setAppealForm] = useState({ appealNote: '', appealAdjustYuan: '0', approvalDocNo: '' })
  const [appealErr, setAppealErr] = useState('')
  const [actionErr, setActionErr] = useState('')
  const [run, busy] = useAct()

  const contractsSt = useLoad(() => biz.get('/t44-assess/contracts', { plantId }), [plantId])
  const legacyContractsSt = useLoad(() => biz.get('/assess/contracts', { plantId }).catch(() => null), [plantId])
  const contracts = contractsSt.data?.list ?? []
  const legacyContracts = legacyContractsSt.data?.list ?? []
  const contractMap = useMemo(() => {
    const m = new Map()
    legacyContracts.forEach(c => m.set(String(c.id), c))
    return m
  }, [legacyContracts])

  useEffect(() => {
    if (initContractId) {
      setCalcContractId(String(initContractId))
    } else if (!calcContractId && contracts.length > 0) {
      setCalcContractId(String(contracts[0].id))
    }
  }, [contracts, calcContractId, initContractId])

  const listSt = useLoad(
    () => biz.get('/t44-assess/deductions', { plantId, status: statusFilter, kw, page, size: PAGE_SIZE }),
    [plantId, statusFilter, kw, page],
  )
  const rows = listSt.data?.list ?? []
  const total = listSt.data?.total ?? 0
  const sum = listSt.data?.summary ?? {}

  const selectedContract = useMemo(
    () => contracts.find(c => String(c.id) === String(calcContractId)) ?? null,
    [contracts, calcContractId],
  )
  const selectedLegacy = useMemo(
    () => contractMap.get(String(calcContractId)) ?? selectedContract ?? null,
    [contractMap, calcContractId, selectedContract],
  )

  const chartOpt = useMemo(() => {
    if (!rows.length) return null
    const sample = rows.slice(0, 8).reverse()
    return {
      tooltip: { trigger: 'axis' },
      legend: { data: ['应扣金额(元)', '实付金额(元)'] },
      grid: { left: 60, right: 20, top: 38, bottom: 32 },
      xAxis: { type: 'category', data: sample.map(r => `${r.contractName?.slice(0, 8) ?? r.deductCode}(${r.month})`) },
      yAxis: { type: 'value', name: '金额(元)' },
      series: [
        {
          name: '应扣金额(元)',
          type: 'bar',
          barMaxWidth: 24,
          data: sample.map(r => safeNum(r.deductionYuan)),
          itemStyle: { color: '#ef4444' },
        },
        {
          name: '实付金额(元)',
          type: 'bar',
          barMaxWidth: 24,
          data: sample.map(r => safeNum(r.payableYuan)),
          itemStyle: { color: '#10b981' },
        },
      ],
    }
  }, [rows])

  const triggerCalculate = () => {
    const cid = Number(calcContractId)
    if (!cid) {
      toast.err('请先选择需要自动取证的外委运维合同')
      return
    }
    const baseFee = calcBaseFee.trim() === '' ? 0 : safeNum(calcBaseFee, -1)
    if (baseFee < 0) {
      toast.err('月度基数费用不能为负')
      return
    }
    setActionErr('')
    run(async () => {
      const r = await biz.post('/t44-assess/deductions/calculate', {
        contractId: cid,
        month: calcMonth,
        monthlyBaseFeeYuan: baseFee,
      })
      toast.ok(`已完成取证测算：累计扣分 ${fmtN(r?.deduction?.totalDeductPoints, 1)} 分，应扣 ${fmtN(r?.deduction?.deductionYuan)} 元`)
      if (r?.deduction) {
        setEvidenceTarget(r.deduction)
      }
      listSt.reload()
      return r
    })
  }

  const openAppeal = row => {
    setAppealTarget(row)
    setAppealErr('')
    setAppealForm({
      appealNote: row.appealNote ?? '',
      appealAdjustYuan: String(row.appealAdjustYuan ?? 0),
      approvalDocNo: row.approvalDocNo ?? '',
    })
  }

  const submitAppeal = async () => {
    if (!appealTarget) return
    setAppealErr('')
    try {
      await biz.post(`/t44-assess/deductions/${appealTarget.id}/appeal`, {
        appealNote: appealForm.appealNote,
        appealAdjustYuan: safeNum(appealForm.appealAdjustYuan, 0),
        approvalDocNo: appealForm.approvalDocNo,
      })
      toast.ok('申诉调减已保存并重算应付金额')
      setAppealTarget(null)
      listSt.reload()
    } catch (e) {
      const msg = e?.message ?? '申诉校验未通过'
      setAppealErr(msg)
      toast.err(msg)
    }
  }

  const doFlowAction = async (row, act, okMsg) => {
    setActionErr('')
    try {
      await biz.post(`/t44-assess/deductions/${row.id}/${act}`, {})
      toast.ok(okMsg)
      listSt.reload()
    } catch (e) {
      const msg = e?.message ?? '流程流转被拦截'
      setActionErr(msg)
      toast.err(msg)
    }
  }

  const evDetail = useMemo(() => parseEvidence(evidenceTarget?.autoEvidenceJson), [evidenceTarget])
  const halfLimit = appealTarget ? safeNum(appealTarget.deductionYuan) * 0.5 : 0
  const overHalf = appealTarget && safeNum(appealTarget.deductionYuan) > 0 && safeNum(appealForm.appealAdjustYuan) > halfLimit

  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="外委扣款结算单" v={fmtN(sum.total ?? total, 0)} unit="份" sub={`待处理 ${sum.pendingCount ?? 0} · 已锁账 ${sum.paidCount ?? 0}`} icon="clipboard" tone="blue" />
      <Stat k="累计自动扣款额" v={fmtN(sum.totalDeduct ?? 0)} unit="元" sub="基于六张跨模块客观表取证" icon="alert" tone="red" />
      <Stat k="累计申诉调减额" v={fmtN(sum.totalAdjust ?? 0)} unit="元" sub="超 50% 须凭集团批文放行" icon="shield" tone="orange" />
      <Stat k="累计核定实付额" v={fmtN(sum.totalPayable ?? 0)} unit="元" sub="付款确认后永久锁账防篡改" icon="checkCircle" tone="green" />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card
        title="外委合同跨模块自动取证测算"
        sub="自动检索 LIMS超标、特检锁票、数据质量锁、热线督办、超期工单与交接班超时"
        icon="play"
      >
        <div className="biz-form">
          <Field label="关联既有外委合同" req full>
            <Select
              value={calcContractId}
              onChange={setCalcContractId}
              all="请选择既有外委合同（选中自动填充编号/名称/承包商）"
              options={contracts.map(c => ({ v: String(c.id), n: `${c.code ? c.code + ' · ' : ''}${c.name} · ${c.vendor} (${c.plantName ?? ''})` }))}
            />
          </Field>
          {selectedLegacy && (
            <div className="biz-full" style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 8, padding: '8px 10px', background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 6, fontSize: 12 }}>
              <div><span className="biz-muted">合同编号：</span><b>{selectedLegacy.code || '--'}</b></div>
              <div><span className="biz-muted">合同名称：</span><b>{selectedLegacy.name || '--'}</b></div>
              <div><span className="biz-muted">承包商：</span><b>{selectedLegacy.vendor || '--'}</b></div>
            </div>
          )}
          <Field label="考核核算月份" req>
            <Input type="month" value={calcMonth} onChange={setCalcMonth} />
          </Field>
          <Field label="月度基数覆盖（元，选填）" hint={selectedContract ? `默认按合同折算：${fmtN(selectedContract.monthlyBaseFeeYuan)} 元/月` : '留空按合同总额折算'}>
            <Input type="number" value={calcBaseFee} onChange={setCalcBaseFee} placeholder={selectedContract ? String(selectedContract.monthlyBaseFeeYuan) : '自动折算'} />
          </Field>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 12, gap: 10 }}>
          <span className="biz-muted" style={{ fontSize: 12 }}>
            单分扣款阶梯：0~10分按0.5%/分，10~25分按0.8%/分，超25分按1.2%/分，封顶不超过月度基数。
          </span>
          {canEdit && <Btn kind="pri" icon="play" loading={busy} onClick={triggerCalculate}>一键自动取证测算</Btn>}
        </div>
      </Card>

      <Card title="外委结算应扣与实付对比" sub="近 8 笔结算单应扣金额（红）与核定实付（绿）对照" icon="chart">
        <BizChart option={chartOpt} height={225} />
      </Card>
    </div>

    {actionErr && (
      <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
        <b>硬门禁拦截（HTTP 400）：</b>{actionErr}
      </div>
    )}

    <Card
      title="外委运维合同扣款结算单台账"
      sub="严格流转：待提交 (draft) → 待审批 (submitted) → 异人审批 (approved) → 付款锁账 (paid)"
      icon="book"
    >
      <FilterBar right={<Btn sm icon="refresh" onClick={listSt.reload}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        <Select
          value={statusFilter}
          onChange={v => { setStatusFilter(v); setPage(1) }}
          all="全部结算状态"
          options={[
            { v: 'draft', n: '待提交 (draft)' },
            { v: 'submitted', n: '待审批 (submitted)' },
            { v: 'approved', n: '待付款 (approved)' },
            { v: 'paid', n: '已付款锁账 (paid)' },
          ]}
        />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="结算单号/合同/外委单位" />
      </FilterBar>

      <Table
        loading={listSt.loading}
        rows={rows}
        selected={focusId}
        empty="暂无扣款结算单，请选择上方外委合同点击「一键自动取证测算」"
        columns={[
          { k: 'deductCode', t: '结算单号', w: 165 },
          { k: 'plantName', t: '厂站', w: 96 },
          { k: 'contractName', t: '合同名称', w: 175 },
          { k: 'vendor', t: '外委单位', w: 165 },
          { k: 'month', t: '月份', w: 84 },
          { k: 'monthlyBaseFeeYuan', t: '月度基数', num: true, w: 105, r: r => `${fmtN(r.monthlyBaseFeeYuan)} 元` },
          { k: 'totalDeductPoints', t: '扣分', num: true, w: 72, r: r => <Tag c={safeNum(r.totalDeductPoints) > 0 ? 'red' : 'green'}>{fmtN(r.totalDeductPoints, 1)} 分</Tag> },
          { k: 'deductionYuan', t: '应扣款', num: true, w: 100, r: r => <span style={{ color: '#ef4444', fontWeight: 600 }}>{fmtN(r.deductionYuan)} 元</span> },
          { k: 'appealAdjustYuan', t: '申诉调减', num: true, w: 100, r: r => safeNum(r.appealAdjustYuan) > 0 ? <Tag c="orange">{fmtN(r.appealAdjustYuan)} 元</Tag> : <span className="biz-muted">0</span> },
          { k: 'payableYuan', t: '核定实付', num: true, w: 110, r: r => <span style={{ color: '#10b981', fontWeight: 600 }}>{fmtN(r.payableYuan)} 元</span> },
          { k: 'status', t: '状态', w: 112, r: r => { const m = DEDUCT_STATUS_META[r.status] ?? ['gray', r.status]; return <Tag c={m[0]} dot>{m[1]}</Tag> } },
          {
            k: 'op', t: '闭环操作', w: 265,
            r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
              <Btn sm kind="soft" onClick={() => setEvidenceTarget(r)}>取证明细</Btn>
              {canEdit && (r.status === 'draft' || r.status === 'submitted') && (
                <Btn sm kind="soft" onClick={() => openAppeal(r)}>申诉调减</Btn>
              )}
              {canEdit && r.status === 'draft' && (
                <Btn sm kind="pri" onClick={() => doFlowAction(r, 'submit', '已提交审批')}>提交审批</Btn>
              )}
              {canApprove && r.status === 'submitted' && (
                <Btn sm kind="ok" onClick={() => doFlowAction(r, 'approve', '审批通过，已进入待付款')}>审批通过</Btn>
              )}
              {canApprove && r.status === 'approved' && (
                <Btn sm kind="pri" onClick={() => doFlowAction(r, 'pay', '已确认付款并锁账')}>付款锁账</Btn>
              )}
              {r.status === 'paid' && (
                <Tag c="green" icon="lock">已锁账</Tag>
              )}
            </div>,
          },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
    </Card>

    {evidenceTarget && (
      <Drawer
        title={`自动取证扣分证据链 · ${evidenceTarget.deductCode}`}
        sub={`${evidenceTarget.contractName} · ${evidenceTarget.vendor} · ${evidenceTarget.month}`}
        onClose={() => setEvidenceTarget(null)}
        width={680}
      >
        <div className="biz-alert" style={{ marginBottom: 12 }}>
          <b>阶梯扣款算式：</b>{evDetail?.formulaDesc ?? '按累计扣分分三档阶梯折算扣款'}
          <div style={{ marginTop: 4 }}>
            月度基数 <b>{fmtN(evidenceTarget.monthlyBaseFeeYuan)}</b> 元 · 累计扣分 <b>{fmtN(evidenceTarget.totalDeductPoints, 1)}</b> 分 ·
            应扣 <b>{fmtN(evidenceTarget.deductionYuan)}</b> 元 · 调减 <b>{fmtN(evidenceTarget.appealAdjustYuan)}</b> 元 ·
            应付 <b>{fmtN(evidenceTarget.payableYuan)}</b> 元
          </div>
        </div>

        {evidenceTarget.appealNote && (
          <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
            <b>申诉记录：</b>{evidenceTarget.appealNote}
            {evidenceTarget.approvalDocNo ? `（集团批文号：${evidenceTarget.approvalDocNo}）` : ''}
          </div>
        )}

        <Table
          rows={evDetail?.items ?? []}
          rowKey="key"
          empty="无分项取证数据"
          columns={[
            { k: 'name', t: '取证维度', w: 170 },
            { k: 'tableName', t: '来源物理表', w: 155 },
            { k: 'unitPoints', t: '单次扣分', num: true, w: 80 },
            { k: 'count', t: '命中次数', num: true, w: 80, r: r => r.count > 0 ? <Tag c="red">{r.count} 次</Tag> : <Tag c="green">0</Tag> },
            { k: 'points', t: '小计扣分', num: true, w: 80 },
            { k: 'deductYuan', t: '折算扣款', num: true, w: 100, r: r => `${fmtN(r.deductYuan)} 元` },
          ]}
        />

        <div style={{ marginTop: 14 }}>
          <div style={{ fontWeight: 600, fontSize: 13, marginBottom: 8 }}>客观违约取证样本明细</div>
          {(evDetail?.items ?? []).filter(it => (it.samples ?? []).length > 0).map(it => (
            <div key={it.key} style={{ marginBottom: 10, padding: '8px 10px', background: '#f8fafc', borderRadius: 6, border: '1px solid #e2e8f0' }}>
              <div style={{ fontWeight: 600, fontSize: 12, marginBottom: 4 }}>{it.name}（{it.tableName}）</div>
              {it.samples.map((sp, idx) => (
                <div key={sp.code ?? idx} style={{ fontSize: 12, color: '#475569', padding: '2px 0' }}>
                  <Tag c="red">{sp.code}</Tag> {sp.summary} <span className="biz-muted">({sp.time})</span>
                </div>
              ))}
            </div>
          ))}
          {!(evDetail?.items ?? []).some(it => (it.samples ?? []).length > 0) && (
            <div className="biz-muted" style={{ fontSize: 12 }}>本期无具体明细样本或为演示汇总取证记录。</div>
          )}
        </div>
      </Drawer>
    )}

    {appealTarget && (
      <Modal
        title={`扣款申诉调减 · ${appealTarget.deductCode}`}
        onClose={() => { setAppealTarget(null); setAppealErr('') }}
        width={560}
        footer={<>
          <Btn onClick={() => { setAppealTarget(null); setAppealErr('') }}>取消</Btn>
          <Btn kind="pri" onClick={submitAppeal}>提交申诉调减</Btn>
        </>}
      >
        <div className="biz-alert" style={{ marginBottom: 12 }}>
          当前应扣款 <b>{fmtN(appealTarget.deductionYuan)}</b> 元（50% 阈值为 <b>{fmtN(halfLimit)}</b> 元）。
          若申诉减免金额超过应扣款 50%，必须填写集团审批批文号，否则后端将触发 HTTP 400 硬门禁拒绝。
        </div>
        {appealErr && (
          <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
            <b>硬门禁拒绝（HTTP 400）：</b>{appealErr}
          </div>
        )}
        <div className="biz-form biz-one">
          <Field label="申请调减金额（元）" req>
            <Input type="number" value={appealForm.appealAdjustYuan} onChange={v => setAppealForm(x => ({ ...x, appealAdjustYuan: v }))} />
          </Field>
          <Field label={overHalf ? '集团审批批文号（超 50% 必填）' : '集团审批批文号（超 50% 时必填）'} req={!!overHalf}>
            <Input
              value={appealForm.approvalDocNo}
              onChange={v => setAppealForm(x => ({ ...x, approvalDocNo: v }))}
              placeholder="例如：JT-KH-2026-088"
            />
          </Field>
          <Field label="申诉理由与举证说明" req>
            <Area
              rows={3}
              value={appealForm.appealNote}
              onChange={v => setAppealForm(x => ({ ...x, appealNote: v }))}
              placeholder="说明客观不可抗力因素或补充举证材料"
            />
          </Field>
        </div>
      </Modal>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 2：既有外委合同台账（收口自原 assess/contracts）

function ContractsLedgerTab({ focusId, onPickForDeduct }) {
  const [plantId, setPlantId] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const st = useLoad(() => biz.get('/assess/contracts', { plantId, status, kw }), [plantId, status, kw])
  const list = st.data?.list || []
  const stats = st.data?.stats || {}
  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="履约中合同" v={st.data ? (stats.active ?? '--') : '--'} unit="份" icon="file" tone="blue" />
      <Stat k="即将到期 / 已到期" v={st.data ? (stats.expiring ?? '--') : '--'} unit="份" icon="alert" tone={(stats.expiring ?? 0) > 0 ? 'orange' : 'green'} />
      <Stat k="在履约合同总额" v={st.data && stats.amount != null ? fmtN(stats.amount, 2) : '--'} unit="万元" icon="money" tone="aqua" />
    </div>
    <Card
      flush
      title="外委运维合同台账"
      sub="数据来源：GET /api/biz/assess/contracts（可一键关联进入扣款测算）"
      icon="file"
      ext={<Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>}
    >
      <FilterBar>
        <PlantSelect value={plantId} onChange={setPlantId} />
        <Select value={status} onChange={setStatus} all="全部状态" options={[{ v: 'active', n: '履约中' }, { v: 'terminated', n: '已终止' }]} />
        <Search value={kw} onChange={setKw} placeholder="合同编号 / 名称 / 承包商" />
      </FilterBar>
      <Table
        loading={st.loading}
        rows={list}
        selected={focusId}
        empty="暂无外委运维合同"
        columns={[
          { k: 'code', t: '合同编号', w: 145, r: r => <b>{r.code || '--'}</b> },
          { k: 'name', t: '合同名称', w: 200 },
          { k: 'plantName', t: '所属厂站', w: 110, r: r => r.plantName || '--' },
          { k: 'vendor', t: '承包商 / 外委单位', w: 170, r: r => r.vendor || '--' },
          { k: 'contact', t: '联系人 / 电话', w: 140, r: r => <div><div>{r.contact || '--'}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.phone || '--'}</div></div> },
          { k: 'period', t: '合同期限', w: 175, r: r => <span>{r.startDay || '--'} ~ {r.endDay || '--'}</span> },
          { k: 'days', t: '距到期', w: 96, num: true, r: r => r.status === 'terminated' ? <span className="biz-muted">--</span> : r.days < 0 ? <Tag c="red">过期 {Math.abs(r.days)} 天</Tag> : `${r.days ?? '--'} 天` },
          { k: 'amount', t: '合同额(万元)', w: 108, num: true, r: r => r.amount == null ? '--' : fmtN(r.amount, 2) },
          { k: 'last', t: '最近考核', w: 125, r: r => r.lastTotal == null ? <span className="biz-muted">未评分</span> : <Tag c={r.lastGrade === '不合格' ? 'red' : r.lastGrade === '优秀' ? 'green' : 'blue'}>{r.lastMonth} · {fmtN(r.lastTotal, 1)}</Tag> },
          { k: 'statusName', t: '状态', w: 96, r: r => <Tag c={r.statusName === '履约中' ? 'green' : r.statusName === '即将到期' ? 'orange' : r.statusName === '已到期' ? 'red' : 'gray'} dot>{r.statusName || r.status || '--'}</Tag> },
          {
            k: 'op', t: '联动操作', w: 120, fixed: 'right',
            r: r => <Btn sm kind="pri" onClick={() => onPickForDeduct(r.id)}>取证扣款</Btn>,
          },
        ]}
      />
    </Card>
  </>
}

// ---------------------------------------------------------------- Tab 3：农村供排“三率”与管护补贴

function RuralAssessTab({ canEdit, canApprove, focusId }) {
  const [plantId, setPlantId] = useState('')
  const [category, setCategory] = useState('')
  const [scaleType, setScaleType] = useState('')
  const [kw, setKw] = useState('')
  const [facPage, setFacPage] = useState(1)
  const [subPage, setSubPage] = useState(1)
  const [subMonth, setSubMonth] = useState(() => thisMonth())
  const [calcFacId, setCalcFacId] = useState('')
  const [editingFac, setEditingFac] = useState(null)
  const [subErr, setSubErr] = useState('')
  const [run, busy] = useAct()

  const facSt = useLoad(
    () => biz.get('/t44-assess/rural/facilities', { plantId, category, scaleType, kw, page: facPage, size: PAGE_SIZE }),
    [plantId, category, scaleType, kw, facPage],
  )
  const facRows = facSt.data?.list ?? []
  const facTotal = facSt.data?.total ?? 0
  const facSum = facSt.data?.summary ?? {}

  const subSt = useLoad(
    () => biz.get('/t44-assess/rural/subsidies', { plantId, page: subPage, size: PAGE_SIZE }),
    [plantId, subPage],
  )
  const subRows = subSt.data?.list ?? []
  const subTotal = subSt.data?.total ?? 0
  const subSum = subSt.data?.summary ?? {}

  useEffect(() => {
    if (!calcFacId && facRows.length > 0) {
      setCalcFacId(String(facRows[0].id))
    }
  }, [facRows, calcFacId])

  const threeRateChart = useMemo(() => {
    if (!facRows.length) return null
    const sample = facRows.slice(0, 8)
    return {
      tooltip: { trigger: 'axis' },
      legend: { data: ['运行率(%)', '水质达标率(%)', '巡检覆盖率(%)'] },
      grid: { left: 48, right: 20, top: 38, bottom: 32 },
      xAxis: { type: 'category', data: sample.map(f => `${f.townName}-${f.villageName}`.slice(0, 10)) },
      yAxis: { type: 'value', name: '%', min: 60, max: 100 },
      series: [
        { name: '运行率(%)', type: 'bar', data: sample.map(f => safeNum(f.runRatePct)), itemStyle: { color: '#1677ff' } },
        { name: '水质达标率(%)', type: 'bar', data: sample.map(f => safeNum(f.qualityPassPct)), itemStyle: { color: '#10b981' } },
        { name: '巡检覆盖率(%)', type: 'bar', data: sample.map(f => safeNum(f.inspectCoverPct)), itemStyle: { color: '#0ea5e9' } },
      ],
    }
  }, [facRows])

  const openCreateFac = () => {
    setEditingFac({
      plantId: plantId || '',
      townName: '',
      villageName: '',
      category: '农村供水',
      scaleType: '千吨万人',
      keeperName: '',
      keeperPhone: '',
      runRatePct: '96.5',
      qualityPassPct: '95.0',
      inspectCoverPct: '94.0',
      feeCollectRatePct: '90.0',
      monthlySubsidyBaseYuan: '12000',
    })
  }

  const openEditFac = row => {
    setEditingFac({
      id: row.id,
      plantId: String(row.plantId),
      townName: row.townName,
      villageName: row.villageName,
      category: row.category,
      scaleType: row.scaleType,
      keeperName: row.keeperName,
      keeperPhone: row.keeperPhone,
      runRatePct: String(row.runRatePct),
      qualityPassPct: String(row.qualityPassPct),
      inspectCoverPct: String(row.inspectCoverPct),
      feeCollectRatePct: String(row.feeCollectRatePct),
      monthlySubsidyBaseYuan: String(row.monthlySubsidyBaseYuan),
    })
  }

  const saveFacility = () => {
    if (!editingFac) return
    const payload = {
      plantId: Number(editingFac.plantId),
      townName: editingFac.townName,
      villageName: editingFac.villageName,
      category: editingFac.category,
      scaleType: editingFac.scaleType,
      keeperName: editingFac.keeperName,
      keeperPhone: editingFac.keeperPhone,
      runRatePct: safeNum(editingFac.runRatePct),
      qualityPassPct: safeNum(editingFac.qualityPassPct),
      inspectCoverPct: safeNum(editingFac.inspectCoverPct),
      feeCollectRatePct: safeNum(editingFac.feeCollectRatePct),
      monthlySubsidyBaseYuan: safeNum(editingFac.monthlySubsidyBaseYuan),
    }
    run(async () => {
      if (editingFac.id) {
        await biz.put(`/t44-assess/rural/facilities/${editingFac.id}`, payload)
      } else {
        await biz.post('/t44-assess/rural/facilities', payload)
      }
      setEditingFac(null)
      facSt.reload()
    }, editingFac.id ? '管护站“三率”指标已更新' : '已新增农村供排管护站')
  }

  const calcSubsidy = targetFacId => {
    const fid = Number(targetFacId ?? calcFacId)
    if (!fid) {
      toast.err('请选择需要核算补贴的农村管护站')
      return
    }
    setSubErr('')
    run(async () => {
      const r = await biz.post('/t44-assess/rural/subsidies/calculate', { facilityId: fid, month: subMonth })
      toast.ok(`已生成补贴核销单 ${r?.subsidyCode ?? ''}：核减 ${fmtN(r?.penaltyRatioPct, 0)}%，实发 ${fmtN(r?.finalPayYuan)} 元`)
      subSt.reload()
      return r
    })
  }

  const doSubsidyAction = async (row, act, okMsg) => {
    setSubErr('')
    try {
      await biz.post(`/t44-assess/rural/subsidies/${row.id}/${act}`, {})
      toast.ok(okMsg)
      subSt.reload()
    } catch (e) {
      const msg = e?.message ?? '补贴门禁拦截'
      setSubErr(msg)
      toast.err(msg)
    }
  }

  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="纳管农水/农污站" v={fmtN(facSum.total ?? facTotal, 0)} unit="座" sub={`供水 ${facSum.supplyCount ?? 0} · 农污 ${facSum.sewageCount ?? 0}`} icon="home" tone="blue" />
      <Stat k="平均设备运行率" v={fmtN(facSum.avgRunRate ?? 0, 1)} unit="%" sub="低于 90% 触发补贴核减" icon="zap" tone={safeNum(facSum.avgRunRate) >= 90 ? 'green' : 'orange'} />
      <Stat k="平均水质达标率" v={fmtN(facSum.avgQualityPass ?? 0, 1)} unit="%" sub="低于 85% 触发 20%~30% 核减" icon="drop" tone={safeNum(facSum.avgQualityPass) >= 85 ? 'aqua' : 'red'} />
      <Stat k="核定实发管护补贴" v={fmtN(subSum.totalPay ?? 0)} unit="元" sub={`低达标核减 ${subSum.penaltyCount ?? 0} 笔 · 已发 ${subSum.issuedCount ?? 0} 笔`} icon="checkCircle" tone="green" />
    </div>

    <Card title="农村供排管护站“三率”对比监控" sub="运行率、水质达标率、巡检覆盖率实时对比" icon="chart" style={{ marginBottom: 12 }}>
      <BizChart option={threeRateChart} height={220} />
    </Card>

    <Card
      title="农村供水 / 农村污水长效管护站台账"
      sub="覆盖千吨万人、千人以下供水工程及分散微动力农污站"
      icon="list"
      style={{ marginBottom: 12 }}
    >
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={facSt.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={openCreateFac}>新增管护站</Btn>}
      </>}>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setFacPage(1); setSubPage(1) }} />
        <Select
          value={category}
          onChange={v => { setCategory(v); setFacPage(1) }}
          all="全部类别"
          options={['农村供水', '农村污水']}
        />
        <Select
          value={scaleType}
          onChange={v => { setScaleType(v); setFacPage(1) }}
          all="全部规模"
          options={['千吨万人', '千人以下', '分散微动力']}
        />
        <Search value={kw} onChange={v => { setKw(v); setFacPage(1) }} placeholder="镇街/行政村/管护员" />
      </FilterBar>

      <Table
        loading={facSt.loading}
        rows={facRows}
        selected={focusId}
        empty="暂无农村管护站台账"
        columns={[
          { k: 'facilityCode', t: '站点编码', w: 150 },
          { k: 'plantName', t: '归属厂站', w: 96 },
          { k: 'townName', t: '镇街', w: 86 },
          { k: 'villageName', t: '行政村/站点', w: 145 },
          { k: 'category', t: '类别', w: 88, r: r => <Tag c={r.category === '农村供水' ? 'blue' : 'aqua'}>{r.category}</Tag> },
          { k: 'scaleType', t: '规模类型', w: 100 },
          { k: 'keeperName', t: '管护员', w: 80 },
          { k: 'runRatePct', t: '运行率', num: true, w: 82, r: r => <span style={{ color: safeNum(r.runRatePct) < 90 ? '#ef4444' : undefined, fontWeight: 600 }}>{fmtN(r.runRatePct, 1)}%</span> },
          { k: 'qualityPassPct', t: '水质达标', num: true, w: 86, r: r => <span style={{ color: safeNum(r.qualityPassPct) < 85 ? '#ef4444' : undefined, fontWeight: 600 }}>{fmtN(r.qualityPassPct, 1)}%</span> },
          { k: 'inspectCoverPct', t: '巡检覆盖', num: true, w: 86, r: r => `${fmtN(r.inspectCoverPct, 1)}%` },
          { k: 'feeCollectRatePct', t: '水费收缴', num: true, w: 86, r: r => `${fmtN(r.feeCollectRatePct, 1)}%` },
          { k: 'monthlySubsidyBaseYuan', t: '月补贴基数', num: true, w: 100, r: r => `${fmtN(r.monthlySubsidyBaseYuan)} 元` },
          { k: 'status', t: '状态', w: 105, r: r => { const m = FAC_STATUS_META[r.status] ?? ['gray', r.status]; return <Tag c={m[0]} dot>{m[1]}</Tag> } },
          {
            k: 'op', t: '操作', w: 175,
            r: r => canEdit ? <div style={{ display: 'flex', gap: 6 }}>
              <Btn sm kind="soft" onClick={() => openEditFac(r)}>更新三率</Btn>
              <Btn sm kind="pri" loading={busy} onClick={() => calcSubsidy(r.id)}>核算补贴</Btn>
            </div> : <span className="biz-muted">只读</span>,
          },
        ]}
      />
      <Pager page={facPage} size={PAGE_SIZE} total={facTotal} onChange={setFacPage} />
    </Card>

    <Card
      title="农村管护月度补贴核销闭环"
      sub="水质达标率 < 85% 或运行率 < 90% 或存在未闭环农村故障时自动触发 20%~30% 核减；必须先完成现场核验验收方可发放"
      icon="shield"
    >
      <FilterBar right={<Btn sm icon="refresh" onClick={subSt.reload}>刷新</Btn>}>
        <Select
          value={calcFacId}
          onChange={setCalcFacId}
          all="选择测算管护站"
          options={facRows.map(f => ({ v: String(f.id), n: `${f.townName}-${f.villageName} (${f.category})` }))}
        />
        <Input type="month" value={subMonth} onChange={setSubMonth} style={{ width: 145 }} />
        {canEdit && <Btn kind="pri" icon="play" loading={busy} onClick={() => calcSubsidy()}>测算生成核销单</Btn>}
      </FilterBar>

      {subErr && (
        <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>
          <b>补贴发放硬门禁拦截（HTTP 400）：</b>{subErr}
        </div>
      )}

      <Table
        loading={subSt.loading}
        rows={subRows}
        selected={focusId}
        empty="暂无农村补贴核销单"
        columns={[
          { k: 'subsidyCode', t: '核销单号', w: 165 },
          { k: 'facilityName', t: '管护站点', w: 165 },
          { k: 'month', t: '考核月份', w: 84 },
          { k: 'keeperName', t: '管护员', w: 78 },
          { k: 'runRatePct', t: '运行率', num: true, w: 76, r: r => `${fmtN(r.runRatePct, 1)}%` },
          { k: 'qualityPassPct', t: '水质达标', num: true, w: 84, r: r => <span style={{ color: safeNum(r.qualityPassPct) < 85 ? '#ef4444' : undefined }}>{fmtN(r.qualityPassPct, 1)}%</span> },
          { k: 'unclosedFaultCount', t: '未闭环故障', num: true, w: 92, r: r => r.unclosedFaultCount > 0 ? <Tag c="red">{r.unclosedFaultCount} 起</Tag> : <Tag c="green">0</Tag> },
          { k: 'baseYuan', t: '补贴基数', num: true, w: 96, r: r => `${fmtN(r.baseYuan)} 元` },
          {
            k: 'penaltyRatioPct', t: '核减比例', num: true, w: 92,
            r: r => safeNum(r.penaltyRatioPct) > 0
              ? <Tag c="red" dot>核减 {fmtN(r.penaltyRatioPct, 0)}%</Tag>
              : <Tag c="green">全额 0%</Tag>,
          },
          { k: 'finalPayYuan', t: '核定实发', num: true, w: 100, r: r => <span style={{ fontWeight: 600, color: '#10b981' }}>{fmtN(r.finalPayYuan)} 元</span> },
          { k: 'verified', t: '核验状态', w: 120, r: r => r.verified ? <Tag c="green">已核验 ({r.verifiedBy})</Tag> : <Tag c="red">未核验</Tag> },
          { k: 'status', t: '单据状态', w: 112, r: r => { const m = SUB_STATUS_META[r.status] ?? ['gray', r.status]; return <Tag c={m[0]} dot>{m[1]}</Tag> } },
          {
            k: 'op', t: '核验发放门禁', w: 195,
            r: r => <div style={{ display: 'flex', gap: 6 }}>
              {canApprove && r.status === 'draft' && (
                <Btn sm kind="pri" onClick={() => doSubsidyAction(r, 'verify', '现场核验验收已通过')}>核验验收</Btn>
              )}
              {canApprove && r.status !== 'issued' && (
                <Btn sm kind={r.verified ? 'ok' : 'danger'} onClick={() => doSubsidyAction(r, 'issue', '管护补贴已核销发放')}>
                  {r.verified ? '发放补贴' : '发放(门禁校验)'}
                </Btn>
              )}
              {r.status === 'issued' && (
                <span className="biz-muted">{fmtT(r.issuedAt)}</span>
              )}
            </div>,
          },
        ]}
      />
      <Pager page={subPage} size={PAGE_SIZE} total={subTotal} onChange={setSubPage} />
    </Card>

    {editingFac && (
      <Modal
        title={editingFac.id ? '更新农村管护站“三率”与台账' : '新增农村供排长效管护站'}
        onClose={() => setEditingFac(null)}
        width={620}
        footer={<>
          <Btn onClick={() => setEditingFac(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={saveFacility}>保存台账</Btn>
        </>}
      >
        <div className="biz-form">
          <Field label="归属水厂" req>
            <PlantSelect all="请选择归属水厂" value={editingFac.plantId} onChange={v => setEditingFac(x => ({ ...x, plantId: v }))} disabled={!!editingFac.id} />
          </Field>
          <Field label="设施类别" req>
            <Select value={editingFac.category} onChange={v => setEditingFac(x => ({ ...x, category: v }))} options={['农村供水', '农村污水']} />
          </Field>
          <Field label="所属镇街" req>
            <Input value={editingFac.townName} onChange={v => setEditingFac(x => ({ ...x, townName: v }))} placeholder="如：东山镇" />
          </Field>
          <Field label="行政村 / 站点名称" req>
            <Input value={editingFac.villageName} onChange={v => setEditingFac(x => ({ ...x, villageName: v }))} placeholder="如：太湖联村水厂" />
          </Field>
          <Field label="规模分类" req>
            <Select value={editingFac.scaleType} onChange={v => setEditingFac(x => ({ ...x, scaleType: v }))} options={['千吨万人', '千人以下', '分散微动力']} />
          </Field>
          <Field label="月度补贴基数（元）" req>
            <Input type="number" value={editingFac.monthlySubsidyBaseYuan} onChange={v => setEditingFac(x => ({ ...x, monthlySubsidyBaseYuan: v }))} />
          </Field>
          <Field label="管护员姓名">
            <Input value={editingFac.keeperName} onChange={v => setEditingFac(x => ({ ...x, keeperName: v }))} />
          </Field>
          <Field label="管护员电话">
            <Input value={editingFac.keeperPhone} onChange={v => setEditingFac(x => ({ ...x, keeperPhone: v }))} />
          </Field>
          <Field label="设备运行率（%）" req>
            <Input type="number" value={editingFac.runRatePct} onChange={v => setEditingFac(x => ({ ...x, runRatePct: v }))} />
          </Field>
          <Field label="水质达标率（%）" req>
            <Input type="number" value={editingFac.qualityPassPct} onChange={v => setEditingFac(x => ({ ...x, qualityPassPct: v }))} />
          </Field>
          <Field label="巡检覆盖率（%）" req>
            <Input type="number" value={editingFac.inspectCoverPct} onChange={v => setEditingFac(x => ({ ...x, inspectCoverPct: v }))} />
          </Field>
          <Field label="水费收缴率（%）" req>
            <Input type="number" value={editingFac.feeCollectRatePct} onChange={v => setEditingFac(x => ({ ...x, feeCollectRatePct: v }))} />
          </Field>
        </div>
      </Modal>
    )}
  </>
}
