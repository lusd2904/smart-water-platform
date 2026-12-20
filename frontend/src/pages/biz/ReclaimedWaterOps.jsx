// T48-04：再生水（中水）产供销运营、回用率核算与大用户国标合同管理
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Table,
  Modal, Field, Input, Area, Select, PlantSelect, Search, FilterBar, BizChart, Loading,
  askText, fmtN, thisMonth, today, toast,
} from './kit'
import { exportCsv, NUM_STYLE } from './ReportMonthly'

const USAGE_OPTIONS = [
  { v: 'industrial_cooling', n: '工业冷却（GB/T 19923-2024）' },
  { v: 'municipal_misc', n: '城市杂用（GB/T 18920-2020）' },
  { v: 'landscape_env', n: '景观补水（GB/T 18921-2019）' },
]
const USAGE_TAG = {
  industrial_cooling: { n: '工业冷却', c: 'blue' },
  municipal_misc: { n: '城市杂用', c: 'green' },
  landscape_env: { n: '景观补水', c: 'purple' },
}
const CUST_STATUS = {
  active: { n: '正常供水', c: 'green' },
  suspended: { n: '暂停供水', c: 'orange' },
  expired: { n: '合同到期', c: 'gray' },
}
const LOG_STATUS = {
  draft: { n: '待结算', c: 'orange' },
  settled: { n: '已结算', c: 'green' },
}

const fmtVal = (v, dec = 2) => (v == null || v === '' || Number.isNaN(Number(v)) ? '--' : fmtN(v, dec))

export default function ReclaimedWaterOps() {
  const { can } = useBiz() || { can: () => true }
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const [run, busy] = useAct()

  const tab = qs('tab') === 'customers' ? 'customers' : 'logs'
  const focusId = qs('id') ? Number(qs('id')) : null

  const [plantId, setPlantId] = useState(qs('plantId'))
  const [period, setPeriod] = useState(qs('period') || thisMonth())
  const [statusFilter, setStatusFilter] = useState('')
  const [usageFilter, setUsageFilter] = useState('')
  const [keyword, setKeyword] = useState('')

  const [custDlg, setCustDlg] = useState(null)
  const [logDlg, setLogDlg] = useState(null)

  const canEdit = can('report.daily.edit')
  const canSettle = can('finance.approve') || can('report.daily.approve')

  const ovSt = useLoad(() => biz.get('/t48-wwtp/overview', { plantId, period }), [plantId, period])
  const logsSt = useLoad(() => biz.get('/t48-wwtp/reclaimed-logs', { plantId, status: tab === 'logs' ? statusFilter : '', keyword: tab === 'logs' ? keyword : '' }), [plantId, statusFilter, keyword, tab])
  const custsSt = useLoad(() => biz.get('/t48-wwtp/reclaimed-customers', { plantId, usageCategory: usageFilter, status: tab === 'customers' ? statusFilter : '', keyword: tab === 'customers' ? keyword : '' }), [plantId, usageFilter, statusFilter, keyword, tab])

  const ov = ovSt.data
  const logRows = logsSt.data?.list ?? []
  const custRows = custsSt.data?.list ?? []

  const reloadAll = () => {
    ovSt.reload()
    logsSt.reload()
    custsSt.reload()
  }

  const plantOption = useMemo(() => {
    const s = ov?.reclaimedPlantSeries ?? []
    if (!s.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', data: ['外供量 (万m³)', '厂内自用 (万m³)', '回用率 (%)'] },
      grid: { left: 52, right: 56, top: 50, bottom: 28 },
      xAxis: { type: 'category', data: s.map(x => x.plantName || `厂站${x.plantId}`) },
      yAxis: [
        { type: 'value', name: '水量 万m³' },
        { type: 'value', name: '回用率 %' },
      ],
      series: [
        { name: '外供量 (万m³)', type: 'bar', stack: 'vol', data: s.map(x => x.suppliedWan ?? null), itemStyle: { color: '#1677ff' } },
        { name: '厂内自用 (万m³)', type: 'bar', stack: 'vol', data: s.map(x => x.selfUsedWan ?? null), itemStyle: { color: '#0ea5e9' } },
        { name: '回用率 (%)', type: 'line', yAxisIndex: 1, smooth: true, data: s.map(x => x.reuseRatePct ?? null), itemStyle: { color: '#10b981' } },
      ],
    }
  }, [ov])

  const usageOption = useMemo(() => {
    const s = ov?.reclaimedUsageSeries ?? []
    if (!s.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', data: ['销售收入 (万元)', '外供水量 (万m³)'] },
      grid: { left: 54, right: 56, top: 50, bottom: 28 },
      xAxis: { type: 'category', data: s.map(x => x.name) },
      yAxis: [
        { type: 'value', name: '收入 万元' },
        { type: 'value', name: '水量 万m³' },
      ],
      series: [
        { name: '销售收入 (万元)', type: 'bar', data: s.map(x => x.revenueWan ?? null), itemStyle: { color: '#8b5cf6' } },
        { name: '外供水量 (万m³)', type: 'bar', yAxisIndex: 1, data: s.map(x => x.volumeWan ?? null), itemStyle: { color: '#14b8a6' } },
      ],
    }
  }, [ov])

  const exportCurrent = () => {
    if (tab === 'logs') {
      exportCsv(
        `再生水产供销与水质结算_${today()}.csv`,
        ['台账编号', '厂站', '大用户', '月份', '处理总量(万m³)', '产水量(万m³)', '外供量(万m³)', '厂内自用(万m³)', '回用率(%)', '浊度(NTU)', '余氯(mg/L)', 'BOD5(mg/L)', '氨氮(mg/L)', '水质判定', '单价(元/m³)', '收入(万元)', '节水效益(万元)', '状态', '说明'],
        logRows.map(r => [r.logCode, r.plantName, r.customerName, r.period, r.wwtpTreatedWanM3, r.producedWanM3, r.suppliedWanM3, r.selfUsedWanM3, r.reuseRatePct, r.turbidityNtu, r.residualChlorine, r.bod5MgL, r.nh3nMgL, r.qualityPass ? '达标' : '不达标', r.unitPriceYuan, r.revenueWan, r.freshWaterSavedWan, r.statusName, r.qualityNote])
      )
    } else {
      exportCsv(
        `再生水大用户国标合同_${today()}.csv`,
        ['用户编码', '供水厂站', '用户名称', '用途分类', '执行国标', '合同编号', '年签约量(万m³)', '单价(元/m³)', '管径', '联系人', '状态'],
        custRows.map(r => [r.customerCode, r.plantName, r.customerName, r.usageName, r.waterStandard, r.contractNo, r.annualQuotaWanM3, r.unitPriceYuan, r.pipelineDn, r.contactName, r.statusName])
      )
    }
  }

  const doSettle = async row => {
    let note = row.qualityNote ?? ''
    if (!row.qualityPass) {
      const inp = await askText(`水质不达标结算说明 · ${row.logCode}`, {
        required: true,
        danger: true,
        placeholder: '水质综合判定未达标，请填写异常处置与用户确认说明后方可结算',
        okText: '确认结算',
      })
      if (inp == null) return
      note = inp
    }
    const ok = await run(() => biz.post(`/t48-wwtp/reclaimed-logs/${row.id}/settle`, { qualityNote: note }), `台账 ${row.logCode} 已完成结算`)
    if (ok) reloadAll()
  }

  const submitCustomer = async () => {
    if (!custDlg.plantId || !custDlg.customerName.trim()) {
      return toast.err('请选择供水厂站并填写用户名称')
    }
    const ok = await run(() => biz.post('/t48-wwtp/reclaimed-customers', {
      plantId: Number(custDlg.plantId),
      customerName: custDlg.customerName,
      usageCategory: custDlg.usageCategory,
      contractNo: custDlg.contractNo,
      annualQuotaWanM3: Number(custDlg.annualQuotaWanM3),
      unitPriceYuan: Number(custDlg.unitPriceYuan),
      pipelineDn: custDlg.pipelineDn,
      contactName: custDlg.contactName,
      note: custDlg.note,
    }), '再生水大用户合同已登记')
    if (ok) { setCustDlg(null); reloadAll() }
  }

  const submitLog = async () => {
    if (!logDlg.plantId) return toast.err('请选择厂站')
    const prod = Number(logDlg.producedWanM3)
    const treated = Number(logDlg.wwtpTreatedWanM3)
    const sup = Number(logDlg.suppliedWanM3)
    const self = Number(logDlg.selfUsedWanM3)
    if (prod > treated) return toast.err('水量守恒拦截：再生水产水量不得大于同期处理总量')
    if (sup + self > prod) return toast.err('产销倒挂拦截：外供量与厂内自用量之和不得大于产水量')
    const ok = await run(() => biz.post('/t48-wwtp/reclaimed-logs', {
      plantId: Number(logDlg.plantId),
      customerId: logDlg.customerId ? Number(logDlg.customerId) : 0,
      customerName: logDlg.customerName,
      period: logDlg.period,
      wwtpTreatedWanM3: treated,
      producedWanM3: prod,
      suppliedWanM3: sup,
      selfUsedWanM3: self,
      turbidityNtu: Number(logDlg.turbidityNtu),
      residualChlorine: Number(logDlg.residualChlorine),
      bod5MgL: Number(logDlg.bod5MgL),
      nh3nMgL: Number(logDlg.nh3nMgL),
      unitPriceYuan: Number(logDlg.unitPriceYuan),
      qualityNote: logDlg.qualityNote,
    }), '再生水产供销月度台账已登记')
    if (ok) { setLogDlg(null); reloadAll() }
  }

  const logCols = [
    { k: 'logCode', t: '台账编号', w: 146, r: r => <b style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.logCode}</b> },
    { k: 'plantName', t: '厂站', w: 96, r: r => <span style={{ whiteSpace: 'nowrap' }}>{r.plantName}</span> },
    { k: 'customerName', t: '大用户', w: 160, r: r => <div>{r.customerName}{r.usageName && <div className="biz-muted" style={{ fontSize: 12 }}>{r.usageName}</div>}</div> },
    { k: 'period', t: '月份', w: 86, r: r => <span style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.period}</span> },
    { k: 'vols', t: '产 / 外供 / 自用(万m³)', w: 162, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.producedWanM3, 1)} / <b>{fmtVal(r.suppliedWanM3, 1)}</b> / {fmtVal(r.selfUsedWanM3, 1)}</span> },
    { k: 'reuseRatePct', t: '回用率', w: 82, num: true, r: r => <b style={{ ...NUM_STYLE, color: '#047857' }}>{r.reuseRatePct != null ? `${fmtN(r.reuseRatePct, 1)}%` : '--'}</b> },
    { k: 'quality', t: '浊度/余氯/BOD5/氨氮', w: 156, num: true, r: r => <span style={{ ...NUM_STYLE, fontSize: 12 }}>{fmtVal(r.turbidityNtu, 1)} / {fmtVal(r.residualChlorine, 2)} / {fmtVal(r.bod5MgL, 1)} / {fmtVal(r.nh3nMgL, 1)}</span> },
    { k: 'qualityPass', t: '水质判定', w: 94, r: r => r.qualityPass ? <Tag c="green" icon="checkCircle">达标</Tag> : <Tag c="red" icon="xCircle">不达标</Tag> },
    { k: 'revenueWan', t: '收入(万元)', w: 96, num: true, r: r => <b style={NUM_STYLE}>{fmtVal(r.revenueWan)}</b> },
    { k: 'freshWaterSavedWan', t: '节水效益', w: 96, num: true, r: r => <span style={{ ...NUM_STYLE, color: '#0284c7' }}>{fmtVal(r.freshWaterSavedWan)}</span> },
    { k: 'status', t: '状态', w: 82, r: r => { const m = LOG_STATUS[r.status]; return <Tag c={m?.c ?? 'gray'}>{m?.n ?? r.statusName ?? '--'}</Tag> } },
    {
      k: 'op', t: '操作', w: 112, fixed: 'right',
      r: r => r.status === 'draft' && canSettle
        ? <Btn sm kind={r.qualityPass ? 'ok' : 'danger'} disabled={busy} onClick={() => doSettle(r)}>结算外供</Btn>
        : <span className="biz-muted">{r.status === 'settled' ? '已结清' : '--'}</span>,
    },
  ]

  const custCols = [
    { k: 'customerCode', t: '用户编码', w: 135, r: r => <b style={NUM_STYLE}>{r.customerCode}</b> },
    { k: 'plantName', t: '供水厂站', w: 100 },
    { k: 'customerName', t: '大用户名称', w: 185, r: r => <b>{r.customerName}</b> },
    { k: 'usageCategory', t: '用途分类', w: 100, r: r => { const m = USAGE_TAG[r.usageCategory]; return <Tag c={m?.c ?? 'blue'}>{m?.n ?? r.usageName ?? '--'}</Tag> } },
    { k: 'waterStandard', t: '执行现行国标', w: 195 },
    { k: 'contractNo', t: '合同编号', w: 135, r: r => <span style={NUM_STYLE}>{r.contractNo ?? '--'}</span> },
    { k: 'annualQuotaWanM3', t: '年签约量(万m³)', w: 120, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.annualQuotaWanM3, 1)}</span> },
    { k: 'unitPriceYuan', t: '单价(元/m³)', w: 100, num: true, r: r => <b style={NUM_STYLE}>{fmtVal(r.unitPriceYuan)}</b> },
    { k: 'pipelineDn', t: '专线管径', w: 92 },
    { k: 'contactName', t: '联系人', w: 88 },
    { k: 'status', t: '状态', w: 92, r: r => { const m = CUST_STATUS[r.status]; return <Tag c={m?.c ?? 'gray'}>{m?.n ?? r.statusName ?? '--'}</Tag> } },
  ]

  const handleSelectCustInLog = cid => {
    const cu = custRows.find(x => String(x.id) === String(cid))
    setLogDlg(x => ({
      ...x,
      customerId: cid,
      customerName: cu?.customerName ?? x.customerName,
      unitPriceYuan: cu?.unitPriceYuan != null ? String(cu.unitPriceYuan) : x.unitPriceYuan,
    }))
  }

  return <>
    {focusId != null && <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 12 }}>
      <span>当前已按单据 ID <b>#{focusId}</b> 定位高亮对应记录</span>
      <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
    </div>}

    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(4, minmax(0, 1fr))' }}>
      <Stat k="综合再生水回用率" v={ov?.reuseRatePct != null ? fmtN(ov.reuseRatePct, 1) : '--'} unit={ov?.reuseRatePct != null ? '%' : ''}
        icon="wave" tone="aqua" sub={`产出 ${ov?.reclaimedProducedWan != null ? `${fmtN(ov.reclaimedProducedWan, 1)} 万m³` : '--'}`} />
      <Stat k="累计外供 / 厂内自用" v={ov?.reclaimedSuppliedWan != null ? fmtN(ov.reclaimedSuppliedWan, 1) : '--'} unit="万m³"
        icon="drop" tone="blue" sub={`厂内自用 ${ov?.reclaimedSelfUsedWan != null ? `${fmtN(ov.reclaimedSelfUsedWan, 1)} 万m³` : '--'}`} />
      <Stat k="再生水销售收入" v={ov?.reclaimedRevenueWan != null ? fmtN(ov.reclaimedRevenueWan, 2) : '--'} unit="万元"
        icon="money" tone="green" sub="外供销量 × 合同结算单价" />
      <Stat k="替代自来水节水效益" v={ov?.freshWaterSavedWan != null ? fmtN(ov.freshWaterSavedWan, 2) : '--'} unit="万元"
        icon="leaf" tone="purple" sub="按苏州非居民水价 4.10 元/m³ 测算" />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 14 }}>
      <Card title="各厂再生水回用率与外供量对比" icon="factory" sub="外供销售量 + 厂内回用量">
        <BizChart option={plantOption} height={240} />
      </Card>
      <Card title="工业 / 市政 / 景观用途收入构成" icon="chart" sub="按执行国标大用户分类汇总">
        <BizChart option={usageOption} height={240} />
      </Card>
    </div>

    <Tabs value={tab} onChange={t => { setQs({ tab: t, id: '' }); setStatusFilter(''); setKeyword('') }} items={[
      { k: 'logs', n: '再生水产供销与水质结算台账', icon: 'drop', c: logRows.length },
      { k: 'customers', n: '再生水大用户与现行国标合同', icon: 'users', c: custRows.length },
    ]} />

    <Card flush>
      <div style={{ padding: '12px 16px 0' }}>
        <FilterBar right={<>
          <Btn sm icon="refresh" onClick={reloadAll}>刷新</Btn>
          <Btn sm icon="file" onClick={exportCurrent}>导出 CSV</Btn>
          {tab === 'logs' && canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setLogDlg({
            plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
            customerId: custRows[0] ? String(custRows[0].id) : '',
            customerName: custRows[0]?.customerName ?? '',
            period: thisMonth(),
            wwtpTreatedWanM3: '', producedWanM3: '', suppliedWanM3: '', selfUsedWanM3: '',
            turbidityNtu: '2.0', residualChlorine: '0.35', bod5MgL: '4.5', nh3nMgL: '1.0',
            unitPriceYuan: custRows[0]?.unitPriceYuan != null ? String(custRows[0].unitPriceYuan) : '1.80',
            qualityNote: '',
          })}>登记产供销台账</Btn>}
          {tab === 'customers' && canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setCustDlg({
            plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
            customerName: '', usageCategory: 'industrial_cooling', contractNo: '',
            annualQuotaWanM3: '', unitPriceYuan: '1.85', pipelineDn: 'DN400', contactName: '', note: '',
          })}>新增大用户合同</Btn>}
        </>}>
          <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
          <Input type="month" value={period} onChange={v => v && setPeriod(v)} style={{ width: 145 }} />
          {tab === 'customers' && <Select value={usageFilter} onChange={setUsageFilter} all="全部用途" options={Object.entries(USAGE_TAG).map(([v, x]) => ({ v, n: x.n }))} style={{ width: 120 }} />}
          <Select value={statusFilter} onChange={setStatusFilter} all="全部状态"
            options={Object.entries(tab === 'logs' ? LOG_STATUS : CUST_STATUS).map(([v, x]) => ({ v, n: x.n }))} style={{ width: 120 }} />
          <Search value={keyword} onChange={setKeyword} placeholder="编号 / 用户 / 合同号" />
        </FilterBar>
      </div>

      {tab === 'logs'
        ? (logsSt.loading && !logRows.length ? <Loading st={logsSt} /> : <Table columns={logCols} rows={logRows} selected={focusId} empty="暂无再生水产供销记录" loading={logsSt.loading} />)
        : (custsSt.loading && !custRows.length ? <Loading st={custsSt} /> : <Table columns={custCols} rows={custRows} selected={focusId} empty="暂无再生水大用户档案" loading={custsSt.loading} />)}
    </Card>

    {custDlg && <Modal title="新增再生水大用户与国标合同" onClose={() => setCustDlg(null)} width={600} footer={<>
      <Btn onClick={() => setCustDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitCustomer}>保存合同</Btn>
    </>}>
      <div className="biz-grid2">
        <Field label="供水厂站" req><PlantSelect plants={plants} all={false} value={custDlg.plantId} onChange={v => setCustDlg(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="大用户名称" req><Input value={custDlg.customerName} onChange={v => setCustDlg(x => ({ ...x, customerName: v }))} placeholder="如 华能苏州热电厂" /></Field>
        <Field label="用途分类（自动映射国标）" req full><Select value={custDlg.usageCategory} onChange={v => setCustDlg(x => ({ ...x, usageCategory: v }))} options={USAGE_OPTIONS} /></Field>
        <Field label="合同编号"><Input value={custDlg.contractNo} onChange={v => setCustDlg(x => ({ ...x, contractNo: v }))} placeholder="如 HT-RC-2026-052" /></Field>
        <Field label="年签约供水量 (万m³)" req><Input type="number" step="1" value={custDlg.annualQuotaWanM3} onChange={v => setCustDlg(x => ({ ...x, annualQuotaWanM3: v }))} /></Field>
        <Field label="再生水单价 (元/m³)" req><Input type="number" step="0.01" value={custDlg.unitPriceYuan} onChange={v => setCustDlg(x => ({ ...x, unitPriceYuan: v }))} /></Field>
        <Field label="专线管径"><Input value={custDlg.pipelineDn} onChange={v => setCustDlg(x => ({ ...x, pipelineDn: v }))} placeholder="如 DN500" /></Field>
        <Field label="联系人"><Input value={custDlg.contactName} onChange={v => setCustDlg(x => ({ ...x, contactName: v }))} /></Field>
        <Field label="备注说明" full><Area value={custDlg.note} onChange={v => setCustDlg(x => ({ ...x, note: v }))} /></Field>
      </div>
    </Modal>}

    {logDlg && <Modal title="登记再生水产供销月度台账" onClose={() => setLogDlg(null)} width={640} footer={<>
      <Btn onClick={() => setLogDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitLog}>提交核算</Btn>
    </>}>
      <div className="biz-grid2">
        <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={logDlg.plantId} onChange={v => setLogDlg(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="统计月份" req><Input type="month" value={logDlg.period} onChange={v => setLogDlg(x => ({ ...x, period: v }))} /></Field>
        <Field label="关联大用户"><Select value={logDlg.customerId} onChange={handleSelectCustInLog} all="手工填写用户名称" options={custRows.map(c => ({ v: String(c.id), n: `${c.customerName} (${c.unitPriceYuan}元/m³)` }))} /></Field>
        <Field label="用户名称" req><Input value={logDlg.customerName} onChange={v => setLogDlg(x => ({ ...x, customerName: v }))} /></Field>
        <Field label="同期污水处理总量 (万m³)" req><Input type="number" step="0.1" value={logDlg.wwtpTreatedWanM3} onChange={v => setLogDlg(x => ({ ...x, wwtpTreatedWanM3: v }))} /></Field>
        <Field label="再生水产出量 (万m³)" req><Input type="number" step="0.1" value={logDlg.producedWanM3} onChange={v => setLogDlg(x => ({ ...x, producedWanM3: v }))} /></Field>
        <Field label="外供销售量 (万m³)" req><Input type="number" step="0.1" value={logDlg.suppliedWanM3} onChange={v => setLogDlg(x => ({ ...x, suppliedWanM3: v }))} /></Field>
        <Field label="厂内回用自用量 (万m³)"><Input type="number" step="0.1" value={logDlg.selfUsedWanM3} onChange={v => setLogDlg(x => ({ ...x, selfUsedWanM3: v }))} /></Field>
        <Field label="浊度 (NTU，≤5)"><Input type="number" step="0.1" value={logDlg.turbidityNtu} onChange={v => setLogDlg(x => ({ ...x, turbidityNtu: v }))} /></Field>
        <Field label="管网末梢余氯 (mg/L，≥0.2)"><Input type="number" step="0.01" value={logDlg.residualChlorine} onChange={v => setLogDlg(x => ({ ...x, residualChlorine: v }))} /></Field>
        <Field label="BOD5 (mg/L，≤10)"><Input type="number" step="0.1" value={logDlg.bod5MgL} onChange={v => setLogDlg(x => ({ ...x, bod5MgL: v }))} /></Field>
        <Field label="氨氮 (mg/L，≤5)"><Input type="number" step="0.1" value={logDlg.nh3nMgL} onChange={v => setLogDlg(x => ({ ...x, nh3nMgL: v }))} /></Field>
        <Field label="结算单价 (元/m³)" req><Input type="number" step="0.01" value={logDlg.unitPriceYuan} onChange={v => setLogDlg(x => ({ ...x, unitPriceYuan: v }))} /></Field>
        <Field label="水质说明 / 备注"><Input value={logDlg.qualityNote} onChange={v => setLogDlg(x => ({ ...x, qualityNote: v }))} placeholder="水质不达标时结算必填说明" /></Field>
      </div>
    </Modal>}
  </>
}
