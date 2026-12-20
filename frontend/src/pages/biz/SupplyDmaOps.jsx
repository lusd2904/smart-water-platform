// T41-07 供水重型后台：DMA IWA 水平衡与 CJJ 92 修正台账 + 爆管关阀与复水门禁闭环
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Select, Check, PlantSelect, Search, Steps, BizChart, toast, fmtN, fmtT, thisMonth,
} from './kit'

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const PAGE_SIZE = 20

const GRADE_COLOR = {
  '一级(<=10%)': 'green',
  '二级(<=12%)': 'orange',
  '未达标': 'red',
}

const BURST_STATUS = {
  reported: ['red', '已接报'],
  valves_closed: ['orange', '已关阀'],
  repairing: ['blue', '抢修中'],
  flushed_tested: ['purple', '已冲洗复检'],
  reopened: ['green', '已复水闭环'],
}

const BURST_STEP_IDX = {
  reported: 0,
  valves_closed: 1,
  repairing: 2,
  flushed_tested: 3,
  reopened: 4,
}

function numOrNull(v) {
  if (v === '' || v == null) return null
  const n = Number(v)
  return Number.isFinite(n) ? n : null
}

function fmtDateTime(v) {
  if (!v || /^0001-/.test(String(v))) return '--'
  return fmtT(v)
}

// 前端实时预览计算 IWA 水平衡、NRW、CJJ 92 Rwl/Rn/Rbl 与 MNF 扣减（权威结果仍由服务端核算入库）
function previewCjj92(f) {
  const input = numOrNull(f.inputM3)
  const billed = numOrNull(f.authBilledM3)
  const unbilled = numOrNull(f.authUnbilledM3) ?? 0
  const apparent = numOrNull(f.apparentLossM3) ?? 0
  if (input == null || input <= 0 || billed == null || billed < 0) return null
  if (billed + unbilled > input + 1e-6) return { invalid: '计费水量与免费合法水量之和不能超过供水总量' }
  const gap = Math.max(0, input - billed - unbilled)
  if (apparent > gap + 1e-6) return { invalid: '表观漏失不能超过合法用水外的总漏损水量' }
  const realLoss = Math.max(0, gap - apparent)
  const nrw = ((input - billed) / input) * 100
  const rwl = ((input - billed - unbilled) / input) * 100
  const cM = numOrNull(f.corrMeterPct) ?? 0
  const cP = numOrNull(f.corrPipePct) ?? 0
  const cPr = numOrNull(f.corrPressurePct) ?? 0
  const cF = numOrNull(f.corrFrostPct) ?? 0
  const rn = cM + cP + cPr + cF
  const rbl = Math.max(0, rwl - rn)
  const grade = rbl <= 10 ? '一级(<=10%)' : rbl <= 12 ? '二级(<=12%)' : '未达标'
  const policyMet = rbl <= 9.0
  const mnfGross = numOrNull(f.mnfGrossM3h)
  const mnfLegal = numOrNull(f.mnfLegalNightM3h)
  const mnfSuspect = mnfGross != null && mnfLegal != null ? Math.max(0, mnfGross - mnfLegal) : null
  return { realLoss, nrw, rwl, rn, rbl, grade, policyMet, mnfSuspect }
}

export default function SupplyDmaOps({ embedded = false } = {}) {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('order.leak.handle') || can('order.dispatch.edit')
  const [qs, setQs] = useQS()
  const tabKey = embedded ? 'subTab' : 'tab'
  const tab = qs(tabKey) === 'burst' ? 'burst' : 'dma'
  const focusId = Number(qs('id')) || null

  return <>
    {!embedded && (
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">供水 DMA 水平衡与爆管关阀调度</h2>
          <div className="biz-page-s">CJJ 92-2016/2018 法定修正核算（独立保留 NRW 与 RBL）· MNF 夜间大户扣减 · 爆管关阀联动及 GB 5749 复水准入</div>
        </div>
      </div>
    )}

    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <Tabs
      value={tab}
      onChange={k => setQs({ [tabKey]: k })}
      items={[
        { k: 'dma', n: 'IWA 水平衡与 CJJ 92 修正台账', icon: 'chart' },
        { k: 'burst', n: '爆管关阀与复水门禁闭环', icon: 'alert' },
      ]}
    />

    {tab === 'dma' ? <DmaBalanceTab canEdit={canEdit} focusId={focusId} /> : <BurstValveTab canEdit={canEdit} focusId={focusId} />}
  </>
}

// ---------------------------------------------------------------- Tab 1：IWA 水平衡与 CJJ 92 修正台账
function DmaBalanceTab({ canEdit, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [periodMonth, setPeriodMonth] = useState('')
  const [grade, setGrade] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [editing, setEditing] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t41-supply/dma-balances', { plantId, periodMonth, grade, kw, page, size: PAGE_SIZE }),
    [plantId, periodMonth, grade, kw, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0
  const sum = st.data?.summary || {}

  const chartOpt = useMemo(() => {
    if (!rows.length) return null
    const items = rows.slice(0, 12)
    return {
      tooltip: { trigger: 'axis' },
      legend: { data: ['NRW 产销差(%)', 'RWL 基本漏损率(%)', 'RBL 修正漏损率(%)'] },
      grid: { left: 52, right: 24, top: 38, bottom: 38, containLabel: true },
      xAxis: { type: 'category', data: items.map(x => x.dmaName || x.dmaCode), axisLabel: { rotate: items.length > 6 ? 18 : 0 } },
      yAxis: { type: 'value', name: '%', axisLabel: { formatter: '{value}%' } },
      series: [
        { name: 'NRW 产销差(%)', type: 'bar', barMaxWidth: 18, itemStyle: { color: '#94a3b8' }, data: items.map(x => x.rawLossPct) },
        { name: 'RWL 基本漏损率(%)', type: 'bar', barMaxWidth: 18, itemStyle: { color: '#0ea5e9' }, data: items.map(x => x.basicLeakPct) },
        {
          name: 'RBL 修正漏损率(%)', type: 'bar', barMaxWidth: 18, itemStyle: { color: '#1677ff' },
          data: items.map(x => x.correctedRblPct),
          markLine: {
            symbol: 'none',
            data: [
              { yAxis: 9, name: '建办城〔2022〕2号 ≤9%', lineStyle: { color: '#10b981', type: 'dashed', width: 2 }, label: { formatter: '≤9% 政策标线' } },
              { yAxis: 10, name: 'CJJ 92 一级 ≤10%', lineStyle: { color: '#f59e0b', type: 'dotted', width: 1.5 }, label: { formatter: '≤10% 一级' } },
            ],
          },
        },
      ],
    }
  }, [rows])

  const triggerLeak = row => {
    if (row.leakTaskTriggered) return
    if (!window.confirm(`确认为「${row.dmaName}」下发夜间 MNF 检漏工单？（疑似漏失 ${fmtN(row.mnfSuspectLeakM3h, 2)} m³/h）`)) return
    run(() => biz.post(`/t41-supply/dma-balances/${row.id}/trigger-leak`, {}), '已生成夜间检漏工单').then(r => r && st.reload())
  }

  const openCreate = () => {
    setEditing({
      id: null,
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      dmaCode: '',
      dmaName: '',
      periodMonth: periodMonth || thisMonth(),
      inputM3: '',
      authBilledM3: '',
      authUnbilledM3: '',
      apparentLossM3: '',
      corrMeterPct: '0.8',
      corrPipePct: '0.5',
      corrPressurePct: '0.4',
      corrFrostPct: '0',
      mnfGrossM3h: '',
      mnfLegalNightM3h: '',
      note: '',
    })
  }

  const openEdit = row => {
    setEditing({
      id: row.id,
      plantId: String(row.plantId),
      dmaCode: row.dmaCode,
      dmaName: row.dmaName,
      periodMonth: row.periodMonth,
      inputM3: String(row.inputM3),
      authBilledM3: String(row.authBilledM3),
      authUnbilledM3: String(row.authUnbilledM3),
      apparentLossM3: String(row.apparentLossM3),
      corrMeterPct: String(row.corrMeterPct),
      corrPipePct: String(row.corrPipePct),
      corrPressurePct: String(row.corrPressurePct),
      corrFrostPct: String(row.corrFrostPct),
      mnfGrossM3h: String(row.mnfGrossM3h),
      mnfLegalNightM3h: String(row.mnfLegalNightM3h),
      note: row.note || '',
    })
  }

  const cols = [
    { k: 'periodMonth', t: '核算月份', w: 92 },
    { k: 'dma', t: 'DMA 分区', r: r => <div><div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><b>{r.dmaName}</b><FocusBadge id={r.id} focusId={focusId} /></div><div className="biz-muted" style={{ fontSize: 12 }}>{r.dmaCode}{r.plantName ? ` · ${r.plantName}` : ''}</div></div> },
    { k: 'inputM3', t: '供水总量(m³)', num: true, r: r => fmtN(r.inputM3, 1) },
    { k: 'authBilledM3', t: '计费水量(m³)', num: true, r: r => fmtN(r.authBilledM3, 1) },
    { k: 'authUnbilledM3', t: '免费合法(m³)', num: true, r: r => fmtN(r.authUnbilledM3, 1) },
    { k: 'lossVol', t: '表观 / 真实漏失(m³)', num: true, r: r => <span>{fmtN(r.apparentLossM3, 1)} / <b>{fmtN(r.realLossM3, 1)}</b></span> },
    { k: 'rawLossPct', t: 'NRW 产销差', num: true, r: r => <Tag c="gray">{fmtN(r.rawLossPct, 2)}%</Tag> },
    { k: 'basicLeakPct', t: 'RWL 基本漏损', num: true, r: r => `${fmtN(r.basicLeakPct, 2)}%` },
    { k: 'totalCorrPct', t: 'Rn 修正合计', num: true, r: r => <span title={`抄表${fmtN(r.corrMeterPct, 2)} + 管长${fmtN(r.corrPipePct, 2)} + 压力${fmtN(r.corrPressurePct, 2)} + 冻土${fmtN(r.corrFrostPct, 2)}`}>{fmtN(r.totalCorrPct, 2)}%</span> },
    { k: 'correctedRblPct', t: 'RBL 修正漏损', num: true, r: r => <b style={{ color: r.policyTargetMet ? '#047857' : '#dc2626' }}>{fmtN(r.correctedRblPct, 2)}%</b> },
    { k: 'cjjGrade', t: 'CJJ92 / ≤9%标线', r: r => <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap' }}>
      <Tag c={GRADE_COLOR[r.cjjGrade] || 'gray'}>{r.cjjGrade}</Tag>
      <Tag c={r.policyTargetMet ? 'green' : 'red'}>{r.policyTargetMet ? '≤9%达标' : '>9%超标'}</Tag>
    </div> },
    { k: 'mnf', t: 'MNF 扣大户疑似漏失', num: true, r: r => <div>
      <b>{fmtN(r.mnfSuspectLeakM3h, 2)} m³/h</b>
      <div className="biz-muted" style={{ fontSize: 11.5 }}>毛 {fmtN(r.mnfGrossM3h, 1)} − 合法 {fmtN(r.mnfLegalNightM3h, 1)}</div>
    </div> },
    { k: 'op', t: '操作', fixed: 'right', r: r => (
      !canEdit ? (r.leakTaskTriggered ? <Tag c="blue">已派检漏</Tag> : <span className="biz-muted">只读</span>) : (
        <div style={{ display: 'flex', gap: 6 }}>
          <Btn sm onClick={() => openEdit(r)}>参数修正</Btn>
          {r.leakTaskTriggered
            ? <Tag c="blue">已派检漏</Tag>
            : <Btn sm kind="soft" disabled={busy || r.mnfSuspectLeakM3h <= 0} onClick={() => triggerLeak(r)}>下发检漏</Btn>}
        </div>
      )
    ) },
  ]

  return <>
    <div className="biz-stats">
      <Stat k="综合供水总量" icon="drop" tone="blue" v={sum.totalInputM3 != null ? fmtN(sum.totalInputM3, 0) : '--'} unit={sum.totalInputM3 != null ? 'm³' : ''} sub={`核算分区 ${sum.totalCount ?? 0} 个`} />
      <Stat k="加权 NRW (产销差)" icon="activity" tone="gray" v={sum.avgRawLossPct != null ? fmtN(sum.avgRawLossPct, 2) : '--'} unit={sum.avgRawLossPct != null ? '%' : ''} sub="独立口径：(供水−计费)÷供水" />
      <Stat k="加权 RBL (CJJ 92修正)" icon="checkCircle" tone={sum.weightedPolicyTarget ? 'green' : 'orange'}
        v={sum.avgCorrectedRblPct != null ? fmtN(sum.avgCorrectedRblPct, 2) : '--'} unit={sum.avgCorrectedRblPct != null ? '%' : ''}
        color={sum.weightedPolicyTarget == null ? undefined : (sum.weightedPolicyTarget ? '#047857' : '#d97706')}
        sub={sum.avgBasicLeakPct != null ? `RWL ${fmtN(sum.avgBasicLeakPct, 2)}% − Rn ${fmtN(sum.avgTotalCorrPct, 2)}%` : '暂无数据'} />
      <Stat k="≤9% 政策达标分区" icon="shield" tone="green" v={sum.totalCount ? `${sum.policyMetCount ?? 0} / ${sum.totalCount}` : '--'} sub="建办城〔2022〕2号控制目标" />
      <Stat k="MNF 扣减后疑似漏失" icon="alert" tone={(sum.suspectMnfCount ?? 0) > 0 ? 'red' : 'green'}
        v={sum.totalMnfSuspectM3h != null ? fmtN(sum.totalMnfSuspectM3h, 2) : '--'} unit={sum.totalMnfSuspectM3h != null ? 'm³/h' : ''}
        sub={`存在夜间漏失分区 ${sum.suspectMnfCount ?? 0} 个`} />
    </div>

    <div className="biz-alert">
      <b>核算口径声明：</b>严格按 <b>IWA 水平衡</b> 与 <b>CJJ 92-2016/2018</b> 独立核算两笔账 —— 产销差率 <code>NRW=(供水−计费)/供水</code>，基本漏损率 <code>RWL=(供水−计费−免费合法)/供水</code>，修正漏损率 <code>RBL=RWL−(抄表到户+单位管长+年均压力+最大冻土)</code>，并核验建办城〔2022〕2号 <b>≤9.0%</b> 达标线。
    </div>

    {chartOpt && <Card title="DMA 产销差 NRW vs 基本漏损 RWL vs CJJ 92 修正漏损 RBL（含 ≤9% 政策标线）" icon="chart">
      <BizChart option={chartOpt} height={240} />
    </Card>}

    <Card title="DMA IWA 水平衡与 CJJ 92 修正台账" icon="db" ext={<>
      <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
      {canEdit && <Btn sm kind="pri" icon="plus" onClick={openCreate}>新增水平衡核算</Btn>}
    </>}>
      <div className="biz-bar biz-filter">
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        <Input type="month" style={{ width: 150 }} value={periodMonth} onChange={v => { setPeriodMonth(v); setPage(1) }} title="按核算月份筛选" />
        <Select value={grade} onChange={v => { setGrade(v); setPage(1) }} all="全部等级" options={['一级(<=10%)', '二级(<=12%)', '未达标']} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="DMA编码 / 名称" />
        {(plantId || periodMonth || grade || kw) && <Btn sm onClick={() => { setPlantId(''); setPeriodMonth(''); setGrade(''); setKw(''); setPage(1) }}>清除</Btn>}
      </div>
      {st.loading && !rows.length ? <Loading st={st} /> : <>
        <Table columns={cols} rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无 DMA 水平衡记录" emptyAct={canEdit ? <Btn sm kind="pri" onClick={openCreate}>立即新增核算</Btn> : undefined} />
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </>}
    </Card>

    {editing && <DmaEditDrawer
      init={editing}
      plants={plants}
      busy={busy}
      onClose={() => setEditing(null)}
      onSave={payload => {
        const req = editing.id
          ? biz.put(`/t41-supply/dma-balances/${editing.id}`, payload)
          : biz.post('/t41-supply/dma-balances', payload)
        run(() => req, editing.id ? '水平衡与 CJJ 92 修正参数已重算更新' : 'DMA 水平衡记录已核算入库')
          .then(res => { if (res) { setEditing(null); st.reload() } })
      }}
    />}
  </>
}

function DmaEditDrawer({ init, plants, busy, onClose, onSave }) {
  const [f, setF] = useState(init)
  const set = (k, v) => setF(prev => ({ ...prev, [k]: v }))
  const pv = useMemo(() => previewCjj92(f), [f])

  const submit = () => {
    if (!f.dmaCode.trim() || !f.dmaName.trim()) {
      toast.err('请填写 DMA 编码与名称')
      return
    }
    if (!pv || pv.invalid) {
      toast.err(pv?.invalid || '请填写有效的供水总量与计费水量')
      return
    }
    onSave({
      plantId: Number(f.plantId),
      dmaCode: f.dmaCode.trim(),
      dmaName: f.dmaName.trim(),
      periodMonth: f.periodMonth.trim(),
      inputM3: Number(f.inputM3),
      authBilledM3: Number(f.authBilledM3),
      authUnbilledM3: numOrNull(f.authUnbilledM3) ?? 0,
      apparentLossM3: numOrNull(f.apparentLossM3) ?? 0,
      corrMeterPct: numOrNull(f.corrMeterPct) ?? 0,
      corrPipePct: numOrNull(f.corrPipePct) ?? 0,
      corrPressurePct: numOrNull(f.corrPressurePct) ?? 0,
      corrFrostPct: numOrNull(f.corrFrostPct) ?? 0,
      mnfGrossM3h: numOrNull(f.mnfGrossM3h) ?? 0,
      mnfLegalNightM3h: numOrNull(f.mnfLegalNightM3h) ?? 0,
      note: f.note.trim(),
    })
  }

  return <Drawer
    title={f.id ? `CJJ 92 参数修正：${f.dmaName}` : '新增 DMA IWA 水平衡核算'}
    sub="输入水量与 4 项法定修正参数，系统实时预览并在服务端权威入库"
    width={720}
    onClose={onClose}
    footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submit}>保存并服务端重算</Btn>
    </>}
  >
    <div className="biz-form">
      <Field label="所属厂站" req><PlantSelect value={f.plantId} onChange={v => set('plantId', v)} all={false} plants={plants} /></Field>
      <Field label="核算月份" req><Input type="month" value={f.periodMonth} onChange={v => set('periodMonth', v)} /></Field>
      <Field label="DMA 分区编码" req><Input value={f.dmaCode} onChange={v => set('dmaCode', v)} placeholder="如 T41-DMA-01" /></Field>
      <Field label="DMA 分区名称" req><Input value={f.dmaName} onChange={v => set('dmaName', v)} placeholder="如 中心城区DMA" /></Field>
      <Field label="供水总量 Input (m³)" req><Input type="number" step="0.1" value={f.inputM3} onChange={v => set('inputM3', v)} /></Field>
      <Field label="计费水量 Auth Billed (m³)" req><Input type="number" step="0.1" value={f.authBilledM3} onChange={v => set('authBilledM3', v)} /></Field>
      <Field label="免费合法水量 Auth Unbilled (m³)" hint="消防/绿化/管网冲洗计量"><Input type="number" step="0.1" value={f.authUnbilledM3} onChange={v => set('authUnbilledM3', v)} /></Field>
      <Field label="表观漏失 Apparent Loss (m³)" hint="水表误差/估抄差"><Input type="number" step="0.1" value={f.apparentLossM3} onChange={v => set('apparentLossM3', v)} /></Field>
    </div>

    <div style={{ marginTop: 16, marginBottom: 8, fontWeight: 600 }}>CJJ 92-2016/2018 四项法定修正参数（%）与夜间 MNF 基线</div>
    <div className="biz-form">
      <Field label="抄表到户修正 (%)"><Input type="number" step="0.1" value={f.corrMeterPct} onChange={v => set('corrMeterPct', v)} /></Field>
      <Field label="单位管长修正 (%)"><Input type="number" step="0.1" value={f.corrPipePct} onChange={v => set('corrPipePct', v)} /></Field>
      <Field label="年均压力修正 (%)"><Input type="number" step="0.1" value={f.corrPressurePct} onChange={v => set('corrPressurePct', v)} /></Field>
      <Field label="最大冻土修正 (%)"><Input type="number" step="0.1" value={f.corrFrostPct} onChange={v => set('corrFrostPct', v)} /></Field>
      <Field label="夜间最小流量 MNF (m³/h)"><Input type="number" step="0.1" value={f.mnfGrossM3h} onChange={v => set('mnfGrossM3h', v)} /></Field>
      <Field label="合法夜间大户基线 (m³/h)"><Input type="number" step="0.1" value={f.mnfLegalNightM3h} onChange={v => set('mnfLegalNightM3h', v)} /></Field>
      <Field label="备注说明" full><Input value={f.note} onChange={v => set('note', v)} placeholder="选填" /></Field>
    </div>

    <div className={'biz-alert' + (pv?.invalid ? ' biz-err' : '')} style={{ marginTop: 16 }}>
      {!pv ? '输入供水总量与计费水量后显示 CJJ 92 实时预览'
        : pv.invalid ? pv.invalid
          : <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 8 }}>
              <div>真实漏失：<b>{fmtN(pv.realLoss, 1)} m³</b></div>
              <div>NRW 产销差：<b>{fmtN(pv.nrw, 2)}%</b></div>
              <div>RWL 基本漏损：<b>{fmtN(pv.rwl, 2)}%</b></div>
              <div>四项修正 Rn：<b>{fmtN(pv.rn, 2)}%</b></div>
              <div>RBL 修正漏损：<b>{fmtN(pv.rbl, 2)}%</b></div>
              <div>判定：<b>{pv.grade}</b> · {pv.policyMet ? '≤9% 达标' : '>9% 未达标'}</div>
              <div style={{ gridColumn: '1 / -1' }}>MNF 扣减合法夜间大户后疑似漏失：<b>{pv.mnfSuspect == null ? '--' : `${fmtN(pv.mnfSuspect, 2)} m³/h`}</b></div>
            </div>}
    </div>
  </Drawer>
}

// ---------------------------------------------------------------- Tab 2：爆管关阀与复水门禁闭环
function BurstValveTab({ canEdit, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [detail, setDetail] = useState(null)
  const [gateModal, setGateModal] = useState(null) // { mode: 'flush'|'reopen', item }
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t41-supply/bursts', { plantId, status, kw, page, size: PAGE_SIZE }),
    [plantId, status, kw, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0
  const counts = st.data?.counts || {}

  const closeValves = item => {
    if (!window.confirm(`确认对「${item.location}」执行关阀隔离？系统将在事务内同步生成抢修工单并发布停水公告。`)) return
    run(() => biz.post(`/t41-supply/bursts/${item.id}/close-valves`, {}), '关阀确认完成，已联动生成抢修工单与停水公告')
      .then(res => {
        if (res) {
          if (detail?.id === item.id && res.burst) setDetail(res.burst)
          st.reload()
        }
      })
  }

  const startRepair = item => {
    run(() => biz.post(`/t41-supply/bursts/${item.id}/repair`, {}), '已转入抢修施工状态')
      .then(res => {
        if (res) {
          if (detail?.id === item.id) setDetail(res)
          st.reload()
        }
      })
  }

  const cols = [
    { k: 'eventCode', t: '事件编号', w: 170, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><b>{r.eventCode}</b><FocusBadge id={r.id} focusId={focusId} /></div> },
    { k: 'location', t: '爆管点位 / 管径', r: r => <div><b>{r.location}</b><div className="biz-muted" style={{ fontSize: 12 }}>DN{r.pipeDnMm} · {r.plantName || `厂站#${r.plantId}`} · 影响 {r.affectedHouseholds} 户</div></div> },
    { k: 'valveList', t: '关阀清单', r: r => <span className="biz-muted">{r.valveList}</span> },
    { k: 'link', t: '联动工单 / 停水公告', r: r => <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
      {r.workOrderCode ? <Tag c="blue">工单 {r.workOrderCode}</Tag> : <span className="biz-muted">工单 --</span>}
      {r.noticeCode ? <Tag c="orange">公告 {r.noticeCode}</Tag> : <span className="biz-muted">公告 --</span>}
    </div> },
    { k: 'gate', t: '复水 GB 5749 门禁', r: r => <div style={{ fontSize: 12 }}>
      <div>冲洗：{r.flushedConfirmed ? <Tag c="green">已确认</Tag> : <Tag c="gray">未确认</Tag>}</div>
      <div className="biz-muted" style={{ marginTop: 3 }}>
        浊度 {r.reopenTurbidityNtu == null ? '--' : `${fmtN(r.reopenTurbidityNtu, 2)} NTU`} · 余氯 {r.reopenChlorineMgL == null ? '--' : `${fmtN(r.reopenChlorineMgL, 2)} mg/L`}
      </div>
    </div> },
    { k: 'status', t: '状态', w: 110, r: r => <Tag c={BURST_STATUS[r.status]?.[0] || 'gray'} dot>{BURST_STATUS[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', fixed: 'right', r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
      <Btn sm onClick={() => setDetail(r)}>详情</Btn>
      {canEdit && r.status === 'reported' && <Btn sm kind="pri" disabled={busy} onClick={() => closeValves(r)}>确认关阀</Btn>}
      {canEdit && r.status === 'valves_closed' && <Btn sm kind="soft" disabled={busy} onClick={() => startRepair(r)}>开始抢修</Btn>}
      {canEdit && (r.status === 'valves_closed' || r.status === 'repairing' || r.status === 'flushed_tested') && <>
        <Btn sm kind="soft" onClick={() => setGateModal({ mode: 'flush', item: r })}>冲洗复检</Btn>
        <Btn sm kind="ok" onClick={() => setGateModal({ mode: 'reopen', item: r })}>复水通水</Btn>
      </>}
    </div> },
  ]

  return <>
    <div className="biz-stats">
      <Stat k="已接报待关阀" icon="alert" tone={(counts.reported ?? 0) > 0 ? 'red' : 'gray'} v={counts.reported ?? 0} unit="起" onClick={() => { setStatus('reported'); setPage(1) }} />
      <Stat k="已关阀处置中" icon="wrench" tone="orange" v={(counts.valves_closed ?? 0) + (counts.repairing ?? 0)} unit="起" sub={`已关阀 ${counts.valves_closed ?? 0} · 抢修 ${counts.repairing ?? 0}`} />
      <Stat k="已冲洗复检待通水" icon="flask" tone="purple" v={counts.flushed_tested ?? 0} unit="起" onClick={() => { setStatus('flushed_tested'); setPage(1) }} />
      <Stat k="已复水闭环" icon="checkCircle" tone="green" v={counts.reopened ?? 0} unit="起" onClick={() => { setStatus('reopened'); setPage(1) }} />
    </div>

    <div className="biz-alert biz-warn">
      <b>GB 5749-2022 复水硬门禁：</b>爆管抢修后必须先完成<b>管道冲洗排放确认</b>，且实测末梢<b>浑浊度 ≤ 1.0 NTU</b>、<b>游离余氯 ≥ 0.05 mg/L</b>，服务端校验通过后方可复水通水；未达标将直接返回 HTTP 400 拦截。
    </div>

    <Card title="爆管关阀与复水闭环台账" icon="wrench" ext={<>
      <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
      {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setCreating(true)}>登记爆管事件</Btn>}
    </>}>
      <div className="biz-bar biz-filter">
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        {[['', '全部'], ['reported', '已接报'], ['valves_closed', '已关阀'], ['repairing', '抢修中'], ['flushed_tested', '已冲洗复检'], ['reopened', '已复水']].map(([k, n]) => (
          <button key={k || 'all'} type="button" className={'biz-chip-f' + (status === k ? ' biz-on' : '')}
            onClick={() => { setStatus(k); setPage(1) }}>
            {n}{k && counts[k] != null ? <b>{counts[k]}</b> : null}
          </button>
        ))}
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编号 / 点位 / 阀门 / 工单" />
      </div>
      {st.loading && !rows.length ? <Loading st={st} /> : <>
        <Table columns={cols} rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无爆管关阀记录" emptyAct={canEdit ? <Btn sm kind="pri" onClick={() => setCreating(true)}>登记爆管事件</Btn> : undefined} />
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </>}
    </Card>

    {creating && <BurstCreateModal
      plants={plants}
      defaultPlantId={plantId}
      busy={busy}
      onClose={() => setCreating(false)}
      onSave={payload => run(() => biz.post('/t41-supply/bursts', payload), '爆管事件已登记')
        .then(res => { if (res) { setCreating(false); st.reload() } })}
    />}

    {detail && <Drawer
      title={`爆管关阀闭环：${detail.eventCode}`}
      sub={`${detail.location} · DN${detail.pipeDnMm}`}
      width={660}
      onClose={() => setDetail(null)}
      footer={<>
        {canEdit && detail.status === 'reported' && <Btn kind="pri" loading={busy} onClick={() => closeValves(detail)}>确认关阀（生工单+停水公告）</Btn>}
        {canEdit && detail.status === 'valves_closed' && <Btn kind="soft" loading={busy} onClick={() => startRepair(detail)}>开始抢修</Btn>}
        {canEdit && (detail.status === 'valves_closed' || detail.status === 'repairing' || detail.status === 'flushed_tested') && <>
          <Btn kind="soft" onClick={() => setGateModal({ mode: 'flush', item: detail })}>冲洗与水质复检</Btn>
          <Btn kind="ok" onClick={() => setGateModal({ mode: 'reopen', item: detail })}>复水通水</Btn>
        </>}
        <Btn onClick={() => setDetail(null)}>关闭</Btn>
      </>}
    >
      <Steps
        items={[{ n: '接报登记' }, { n: '关阀联动工单公告' }, { n: '抢修施工' }, { n: '冲洗与GB5749复检' }, { n: '复水通水闭环' }]}
        cur={BURST_STEP_IDX[detail.status] ?? 0}
        finished={detail.status === 'reopened'}
      />
      <dl className="biz-desc">
        <div><dt>所属厂站</dt><dd>{detail.plantName || `厂站#${detail.plantId}`}</dd></div>
        <div><dt>当前状态</dt><dd><Tag c={BURST_STATUS[detail.status]?.[0] || 'gray'}>{BURST_STATUS[detail.status]?.[1] || detail.status}</Tag></dd></div>
        <div><dt>管径 / 影响</dt><dd>DN{detail.pipeDnMm} · 约 {detail.affectedHouseholds} 户 · 预计 {fmtN(detail.outageHours, 1)} h</dd></div>
        <div><dt>关阀清单</dt><dd>{detail.valveList}</dd></div>
        <div><dt>抢修工单</dt><dd>{detail.workOrderCode ? <Tag c="blue">{detail.workOrderCode}</Tag> : '--'}</dd></div>
        <div><dt>停水公告</dt><dd>{detail.noticeCode ? <Tag c="orange">{detail.noticeCode}</Tag> : '--'}</dd></div>
        <div><dt>冲洗确认</dt><dd>{detail.flushedConfirmed ? <Tag c="green">已冲洗排放确认</Tag> : <Tag c="red">尚未确认冲洗</Tag>}</dd></div>
        <div><dt>复检实测</dt><dd>浊度 {detail.reopenTurbidityNtu == null ? '--' : `${fmtN(detail.reopenTurbidityNtu, 2)} NTU`} · 余氯 {detail.reopenChlorineMgL == null ? '--' : `${fmtN(detail.reopenChlorineMgL, 2)} mg/L`}</dd></div>
        <div><dt>检测员/时间</dt><dd>{detail.tester || '--'} · {fmtDateTime(detail.testedAt)}</dd></div>
        <div><dt>复水时间</dt><dd>{fmtDateTime(detail.reopenedAt)}</dd></div>
      </dl>
    </Drawer>}

    {gateModal && <BurstGateModal
      mode={gateModal.mode}
      item={gateModal.item}
      busy={busy}
      onClose={() => setGateModal(null)}
      onSubmit={(endpoint, payload, okMsg) => run(() => biz.post(endpoint, payload), okMsg)
        .then(res => {
          if (res) {
            setGateModal(null)
            const updated = res.burst || res
            if (detail?.id === updated.id) setDetail(updated)
            st.reload()
          }
        })}
    />}
  </>
}

function BurstCreateModal({ plants, defaultPlantId, busy, onClose, onSave }) {
  const [f, setF] = useState({
    plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    location: '',
    pipeDnMm: '300',
    valveList: '',
    affectedHouseholds: '500',
    outageHours: '4',
  })
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const submit = () => {
    if (!f.location.trim() || !f.valveList.trim() || Number(f.pipeDnMm) <= 0) {
      toast.err('请填写爆管点位、有效管径与需关闭阀门清单')
      return
    }
    onSave({
      plantId: Number(f.plantId),
      location: f.location.trim(),
      pipeDnMm: Number(f.pipeDnMm),
      valveList: f.valveList.trim(),
      affectedHouseholds: Number(f.affectedHouseholds),
      outageHours: Number(f.outageHours),
    })
  }
  return <Modal title="登记突发爆管关阀事件" onClose={onClose} width={580} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>登记事件</Btn>
  </>}>
    <div className="biz-form">
      <Field label="所属厂站" req><PlantSelect value={f.plantId} onChange={v => set('plantId', v)} all={false} plants={plants} /></Field>
      <Field label="管径 DN (mm)" req><Input type="number" value={f.pipeDnMm} onChange={v => set('pipeDnMm', v)} /></Field>
      <Field label="爆管位置描述" req full><Input value={f.location} onChange={v => set('location', v)} placeholder="如 人民路与干将路交叉口供水干管" /></Field>
      <Field label="需关闭阀门清单" req full><Input value={f.valveList} onChange={v => set('valveList', v)} placeholder="如 V-RM-101, V-RM-102, V-GJ-08" /></Field>
      <Field label="预计影响户数"><Input type="number" value={f.affectedHouseholds} onChange={v => set('affectedHouseholds', v)} /></Field>
      <Field label="预计停水时长 (h)"><Input type="number" step="0.5" value={f.outageHours} onChange={v => set('outageHours', v)} /></Field>
    </div>
  </Modal>
}

function BurstGateModal({ mode, item, busy, onClose, onSubmit }) {
  const [flushed, setFlushed] = useState(!!item.flushedConfirmed)
  const [turb, setTurb] = useState(item.reopenTurbidityNtu != null ? String(item.reopenTurbidityNtu) : '')
  const [cl, setCl] = useState(item.reopenChlorineMgL != null ? String(item.reopenChlorineMgL) : '')
  const [tester, setTester] = useState(item.tester || '')

  const turbNum = numOrNull(turb)
  const clNum = numOrNull(cl)
  const pass = flushed && turbNum != null && turbNum >= 0 && turbNum <= 1.0 && clNum != null && clNum >= 0.05

  const handleSubmit = () => {
    const payload = { flushedConfirmed: flushed }
    if (turbNum != null) payload.reopenTurbidityNtu = turbNum
    if (clNum != null) payload.reopenChlorineMgL = clNum
    if (tester.trim()) payload.tester = tester.trim()

    if (mode === 'flush') {
      if (turbNum == null || clNum == null) {
        toast.err('请录入末梢浑浊度与余氯实测值')
        return
      }
      onSubmit(`/t41-supply/bursts/${item.id}/flush-test`, payload, '已保存冲洗与末梢水质复检记录')
      return
    }
    // 复水通水准入：允许提交到服务端验证硬门禁，门禁拦截将返回 HTTP 400 并通过 toast 提示
    onSubmit(`/t41-supply/bursts/${item.id}/reopen`, payload, 'GB 5749 复水门禁校验通过，已复水通水')
  }

  return <Modal
    title={mode === 'flush' ? `冲洗与末梢复检：${item.eventCode}` : `复水通水 GB 5749 门禁核验：${item.eventCode}`}
    onClose={onClose}
    width={540}
    footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind={mode === 'flush' ? 'pri' : 'ok'} loading={busy} onClick={handleSubmit}>
        {mode === 'flush' ? '保存复检结果' : '确认复水通水'}
      </Btn>
    </>}
  >
    <div className={'biz-alert ' + (pass ? '' : 'biz-err')}>
      {pass
        ? '已满足复水准入条件：冲洗已确认，末梢浊度 ≤ 1.0 NTU 且游离余氯 ≥ 0.05 mg/L。'
        : '当前未满足 GB 5749 复水准入条件（需确认冲洗 + 浊度 ≤ 1.0 NTU + 余氯 ≥ 0.05 mg/L），直接申请复水将被服务端拦截。'}
    </div>
    <div className="biz-form biz-one">
      <Field label="管道冲洗排放确认" req>
        <Check checked={flushed} onChange={setFlushed}>已完成管段冲洗排放且感官无异常浑浊</Check>
      </Field>
      <Field label="末梢浑浊度 (NTU)" req hint="GB 5749-2022 限值 ≤ 1.0 NTU">
        <Input type="number" step="0.01" bad={turbNum != null && turbNum > 1.0} value={turb} onChange={setTurb} placeholder="实测 NTU（未测留空）" />
      </Field>
      <Field label="末梢游离余氯 (mg/L)" req hint="GB 5749-2022 末梢限值 ≥ 0.05 mg/L">
        <Input type="number" step="0.01" bad={clNum != null && clNum < 0.05} value={cl} onChange={setCl} placeholder="实测 mg/L（未测留空）" />
      </Field>
      <Field label="水质检测员"><Input value={tester} onChange={setTester} placeholder="留空默认当前操作人" /></Field>
    </div>
  </Modal>
}
