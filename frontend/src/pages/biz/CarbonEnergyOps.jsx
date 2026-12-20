// T45-02：水务双碳排放核算（直接+间接-绿电抵扣）、碳中和资产台账与技改 MRV 闭环
import React, { useEffect, useMemo, useState } from 'react'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Drawer, Modal,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar,
  BizChart, toast, fmtN, fmtT, thisMonth,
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

const PAGE_SIZE = 10
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const INV_STATUS_META = {
  draft: ['gray', '草稿待提交'],
  submitted: ['blue', '已提交待签发'],
  certified: ['green', '已核证签发'],
}

const FACTOR_STATUS_META = {
  draft: ['orange', '草稿待锁定'],
  locked: ['green', '已锁定生效'],
  deprecated: ['gray', '已废止归档'],
}

const FACTOR_CATS = [
  { v: 'grid_power', n: '外购电网电力' },
  { v: 'ch4_cod', n: '生物处理甲烷(CH4/COD)' },
  { v: 'n2o_tn', n: '生物脱氮氧化亚氮(N2O/TN)' },
  { v: 'chem_pac', n: '絮凝剂 PAC' },
  { v: 'chem_pam', n: '助凝剂 PAM' },
  { v: 'chem_carbon', n: '外加碳源(乙酸钠)' },
  { v: 'chem_naocl', n: '消毒剂次氯酸钠' },
]

const GREEN_SOURCE_META = {
  pv: ['blue', '分布式光伏'],
  biogas_chp: ['purple', '沼气热电联产 CHP'],
  heat_pump: ['green', '污水源热泵'],
}

const GREEN_SOURCE_OPTS = [
  { v: 'pv', n: '分布式光伏' },
  { v: 'biogas_chp', n: '沼气热电联产 CHP' },
  { v: 'heat_pump', n: '污水源热泵' },
]

const GREEN_STATUS_META = {
  draft: ['orange', '待核证'],
  verified: ['green', '已核证可抵扣'],
}

const PROJ_CATS = ['精准曝气', '高效磁悬浮风机', '光伏扩建', '泵组变频', '热泵余热']

const PROJ_STATUS_META = {
  planned: ['gray', '规划立项'],
  implementing: ['blue', '实施建设中'],
  verifying: ['orange', 'MRV核验中'],
  verified: ['green', '已核验确认'],
}

function fmtOpt(v, dec = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), dec)
}

function parseSnapshot(raw) {
  if (!raw) return null
  try {
    return typeof raw === 'string' ? JSON.parse(raw) : raw
  } catch {
    return null
  }
}

function parseOptionalNum(raw) {
  const s = String(raw ?? '').trim()
  if (s === '') return undefined
  const n = Number(s)
  return Number.isFinite(n) ? n : NaN
}

export default function CarbonEnergyOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('finance.edit') || can('finance.approve') || can('assess.score')
  const canApprove = can('finance.approve') || can('assess.score')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const validTabs = ['inventories', 'green', 'factors', 'projects']
  const tab = validTabs.includes(rawTab) ? rawTab : 'inventories'
  const focusId = Number(qs('id')) || null

  return <>
    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">水务双碳排放核算与技改 MRV 闭环</h2>
        <div className="biz-page-s">
          直接(CH4/N2O) + 间接(外购电/四类药剂) - 已核证绿电抵扣 · 因子版本锁定与派生 · 异人核证签发 · 物理发电上限校验 · 节能技改 MRV 核验
        </div>
      </div>
    </div>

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
      onChange={k => setQs({ tab: k })}
      items={[
        { k: 'inventories', n: '月度碳盘查与碳中和率', icon: 'chart' },
        { k: 'green', n: '绿电/沼气/热泵核证抵扣', icon: 'leaf' },
        { k: 'factors', n: '排放因子版本库（锁定与派生）', icon: 'shield' },
        { k: 'projects', n: '节能降碳技改 MRV 核验', icon: 'zap' },
      ]}
    />

    {tab === 'inventories' && <InventoryTab canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'green' && <GreenEnergyTab canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'factors' && <FactorTab canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'projects' && <ProjectMrvTab canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
  </>
}

// ---------------------------------------------------------------- Tab 1：月度碳盘查与碳中和率

function InventoryTab({ canEdit, canApprove, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [month, setMonth] = useState(() => thisMonth())
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [calcOpen, setCalcOpen] = useState(false)
  const [snapTarget, setSnapTarget] = useState(null)
  const [calcErr, setCalcErr] = useState('')
  const [calcForm, setCalcForm] = useState({
    plantId: '',
    month: thisMonth(),
    inflowWanM3: '',
    powerKwh: '',
    codRemovedT: '',
    tnRemovedT: '',
    pacKg: '',
    pamKg: '',
    carbonKg: '',
    naoclKg: '',
  })
  const [run, busy] = useAct()

  useEffect(() => {
    if (!calcForm.plantId && plants.length > 0) {
      setCalcForm(f => ({ ...f, plantId: String(plants[0].id) }))
    }
  }, [plants, calcForm.plantId])

  const ovSt = useLoad(() => biz.get('/t45-carbon/overview', { month, plantId }), [month, plantId])
  const ov = ovSt.data
  const sum = ov?.summary ?? {}
  const stStruct = ov?.structure
  const ranking = ov?.plantRanking ?? []
  const trend = ov?.monthlyTrend ?? []

  const listSt = useLoad(
    () => biz.get('/t45-carbon/inventories', { plantId, month: '', status: statusFilter, kw, page, size: PAGE_SIZE }),
    [plantId, statusFilter, kw, page],
  )
  const rows = listSt.data?.list ?? []
  const total = listSt.data?.total ?? 0

  const barOpt = useMemo(() => {
    if (!stStruct) return null
    const vals = [stStruct.directCh4, stStruct.directN2o, stStruct.indirectPower, stStruct.indirectChem, stStruct.greenOffset]
    if (vals.every(v => v == null || Number(v) === 0)) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      grid: { left: 56, right: 20, top: 28, bottom: 32 },
      xAxis: { type: 'category', data: ['直接CH4', '直接N2O', '间接电力', '间接药剂', '绿电抵扣'] },
      yAxis: { type: 'value', name: 'tCO2e' },
      series: [{
        name: '碳排放量',
        type: 'bar',
        barMaxWidth: 44,
        data: [
          { value: stStruct.directCh4, itemStyle: { color: '#f59e0b' } },
          { value: stStruct.directN2o, itemStyle: { color: '#ef4444' } },
          { value: stStruct.indirectPower, itemStyle: { color: '#1677ff' } },
          { value: stStruct.indirectChem, itemStyle: { color: '#8b5cf6' } },
          { value: stStruct.greenOffset, itemStyle: { color: '#10b981' } },
        ],
      }],
    }
  }, [stStruct])

  const pieOpt = useMemo(() => {
    if (!stStruct) return null
    const items = [
      { name: '直接 CH4', value: stStruct.directCh4 },
      { name: '直接 N2O', value: stStruct.directN2o },
      { name: '间接电力', value: stStruct.indirectPower },
      { name: '间接药剂', value: stStruct.indirectChem },
    ].filter(x => x.value != null && Number(x.value) > 0)
    if (!items.length) return null
    return {
      tooltip: { trigger: 'item', formatter: '{b}: {c} tCO2e ({d}%)' },
      legend: { bottom: 0, top: undefined, right: 'center' },
      series: [{
        type: 'pie',
        radius: ['42%', '70%'],
        center: ['50%', '45%'],
        label: { formatter: '{b}\n{d}%', fontSize: 12 },
        data: items,
      }],
    }
  }, [stStruct])

  const trendOpt = useMemo(() => {
    if (!trend.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { data: ['总排放', '绿电抵扣', '净排放'] },
      grid: { left: 56, right: 20, top: 36, bottom: 28 },
      xAxis: { type: 'category', data: trend.map(t => t.month) },
      yAxis: { type: 'value', name: 'tCO2e' },
      series: [
        { name: '总排放', type: 'bar', barMaxWidth: 26, data: trend.map(t => t.grossTco2e) },
        { name: '绿电抵扣', type: 'bar', barMaxWidth: 26, data: trend.map(t => t.greenOffsetTco2e), itemStyle: { color: '#10b981' } },
        { name: '净排放', type: 'line', smooth: true, data: trend.map(t => t.netTco2e), itemStyle: { color: '#ef4444' } },
      ],
    }
  }, [trend])

  const openCalc = () => {
    setCalcErr('')
    setCalcForm(f => ({ ...f, plantId: plantId || (plants[0] ? String(plants[0].id) : ''), month }))
    setCalcOpen(true)
  }

  const doCalculate = () => {
    setCalcErr('')
    const pid = Number(calcForm.plantId)
    if (!pid) return setCalcErr('请选择核算厂站')
    if (!/^\d{4}-\d{2}$/.test(calcForm.month.trim())) return setCalcErr('月份格式须为 YYYY-MM')

    const body = { plantId: pid, month: calcForm.month.trim() }
    const fields = ['inflowWanM3', 'powerKwh', 'codRemovedT', 'tnRemovedT', 'pacKg', 'pamKg', 'carbonKg', 'naoclKg']
    for (const k of fields) {
      const val = parseOptionalNum(calcForm[k])
      if (Number.isNaN(val)) return setCalcErr(`字段 ${k} 请输入合法数字`)
      if (val !== undefined) {
        if (val < 0) return setCalcErr(`字段 ${k} 不能为负数`)
        body[k] = val
      }
    }
    run(() => biz.post('/t45-carbon/inventories/calculate', body), '月度碳盘查核算完成')
      .then(res => {
        if (res) {
          setCalcOpen(false)
          setMonth(body.month)
          ovSt.reload()
          listSt.reload()
        }
      })
  }

  const doSubmit = r => {
    run(() => biz.post(`/t45-carbon/inventories/${r.id}/submit`, {}), `盘查单 ${r.invCode} 已提交复核签发`)
      .then(res => { if (res) { ovSt.reload(); listSt.reload() } })
  }

  const doCertify = r => {
    run(() => biz.post(`/t45-carbon/inventories/${r.id}/certify`, {}), `盘查单 ${r.invCode} 已核证签发`)
      .then(res => { if (res) { ovSt.reload(); listSt.reload() } })
  }

  const handleExportCsv = () => {
    if (!rows.length) return toast.err('当前无数据可导出')
    exportCsv(
      `月度碳盘查核算单_${month}.csv`,
      ['盘查单号', '厂站', '月份', '处理水量(万m³)', '直接CH4(tCO2e)', '直接N2O(tCO2e)', '间接电力(tCO2e)', '间接药剂(tCO2e)', '总排放(tCO2e)', '绿电抵扣(tCO2e)', '净排放(tCO2e)', '吨水强度(kgCO2e/m³)', '碳中和率(%)', '状态', '提交人', '签发人'],
      rows.map(r => [
        r.invCode, r.plantName ?? r.plantId, r.month, r.inflowWanM3,
        r.directCh4Tco2e, r.directN2oTco2e, r.indirectPowerTco2e, r.indirectChemTco2e,
        r.grossTco2e, r.greenOffsetTco2e, r.netTco2e, r.intensityKgPerM3, r.neutralityPct,
        r.statusName ?? r.status, r.submittedBy ?? '', r.certifiedBy ?? '',
      ]),
    )
    toast.ok('CSV 导出已开始')
  }

  const snap = snapTarget ? parseSnapshot(snapTarget.factorSnapshotJson) : null

  return <>
    <FilterBar
      right={<>
        <Btn icon="file" onClick={handleExportCsv}>导出 CSV</Btn>
        <Btn icon="refresh" onClick={() => { ovSt.reload(); listSt.reload() }}>刷新</Btn>
        {canEdit && <Btn kind="pri" icon="plus" onClick={openCalc}>一键月度碳核算</Btn>}
      </>}
    >
      <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} plants={plants} />
      <Input type="month" value={month} onChange={setMonth} style={{ width: 150 }} />
      <Select
        value={statusFilter}
        onChange={v => { setStatusFilter(v); setPage(1) }}
        all="全部状态"
        options={[
          { v: 'draft', n: '草稿待提交' },
          { v: 'submitted', n: '已提交待签发' },
          { v: 'certified', n: '已核证签发' },
        ]}
      />
      <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="搜索单号/提交人/签发人" />
    </FilterBar>

    <div className="biz-stats" style={{ marginBottom: 14 }}>
      <Stat k={`${month} 总排放`} v={fmtOpt(sum.grossTco2e, 2)} unit="tCO2e" tone="orange" icon="chart" sub={`盘查单 ${sum.inventoryCount ?? '--'} 份 · 已签发 ${sum.certifiedCount ?? '--'}`} />
      <Stat k="已核证绿电抵扣" v={fmtOpt(sum.greenOffsetTco2e, 2)} unit="tCO2e" tone="green" icon="leaf" sub={`已核证台账 ${sum.verifiedGreenCount ?? '--'} 条`} />
      <Stat k="净排放量" v={fmtOpt(sum.netTco2e, 2)} unit="tCO2e" tone="red" icon="alert" sub="总排放 - 已核证绿电抵扣" />
      <Stat k="平均碳中和率" v={fmtOpt(sum.avgNeutralityPct, 2)} unit="%" tone="aqua" icon="shield" sub={`已锁定因子 ${sum.lockedFactorCount ?? '--'} 项`} />
      <Stat k="吨水碳排强度" v={fmtOpt(sum.avgIntensityKgPerM3, 4)} unit="kg/m³" tone="blue" icon="drop" sub={`技改已核验年减排 ${fmtOpt(sum.verifiedReduceTco2eYr, 1)} t`} />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 14 }}>
      <Card title={`${month} 分项排放与绿电抵扣`} icon="chart">
        <BizChart option={barOpt} height={260} />
      </Card>
      <Card title={`${month} 排放结构占比`} icon="chart">
        <BizChart option={pieOpt} height={260} />
      </Card>
    </div>

    <div className="biz-grid2" style={{ marginBottom: 14 }}>
      <Card title="近 6 个月碳排放与抵扣趋势" icon="chart">
        <BizChart option={trendOpt} height={240} />
      </Card>
      <Card title={`${month} 各厂站碳中和率对标排行`} flush>
        <Table
          rows={ranking}
          rowKey="plantId"
          empty="所选月份暂无厂站核算记录"
          columns={[
            { k: 'plantName', t: '厂站', r: r => r.plantName || `厂站#${r.plantId}` },
            { k: 'grossTco2e', t: '总排放(t)', num: true, r: r => <span style={NUM_STYLE}>{fmtOpt(r.grossTco2e, 1)}</span> },
            { k: 'greenOffsetTco2e', t: '抵扣(t)', num: true, r: r => <span style={{ ...NUM_STYLE, color: '#059669' }}>{fmtOpt(r.greenOffsetTco2e, 1)}</span> },
            { k: 'intensityKgPerM3', t: '强度(kg/m³)', num: true, r: r => <span style={NUM_STYLE}>{fmtOpt(r.intensityKgPerM3, 3)}</span> },
            { k: 'neutralityPct', t: '碳中和率', num: true, r: r => <Tag c={Number(r.neutralityPct) >= 20 ? 'green' : 'blue'}>{fmtOpt(r.neutralityPct, 1)}%</Tag> },
          ]}
        />
      </Card>
    </div>

    <Card title="月度碳盘查核算单台账" flush>
      <Table
        rows={sortFocusTop(rows, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        loading={listSt.loading}
        empty="暂无月度碳盘查报告，可点击右上角一键核算"
        columns={[
          { k: 'invCode', t: '盘查单号', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span style={NUM_STYLE}>{r.invCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'plantName', t: '厂站', r: r => r.plantName || `厂站#${r.plantId}` },
          { k: 'month', t: '月份', w: 88 },
          { k: 'grossTco2e', t: '总排放(t)', num: true, r: r => <span style={NUM_STYLE}>{fmtOpt(r.grossTco2e, 2)}</span> },
          { k: 'greenOffsetTco2e', t: '绿电抵扣(t)', num: true, r: r => <span style={{ ...NUM_STYLE, color: '#059669' }}>{fmtOpt(r.greenOffsetTco2e, 2)}</span> },
          { k: 'netTco2e', t: '净排放(t)', num: true, r: r => <span style={{ ...NUM_STYLE, fontWeight: 600 }}>{fmtOpt(r.netTco2e, 2)}</span> },
          { k: 'intensityKgPerM3', t: '吨水强度', num: true, r: r => <span style={NUM_STYLE}>{fmtOpt(r.intensityKgPerM3, 4)}</span> },
          { k: 'neutralityPct', t: '碳中和率', num: true, r: r => <span style={NUM_STYLE}>{fmtOpt(r.neutralityPct, 2)}%</span> },
          {
            k: 'status', t: '状态', w: 112,
            r: r => {
              const [c, label] = INV_STATUS_META[r.status] || ['gray', r.statusName || r.status]
              return <Tag c={c} dot>{label}</Tag>
            },
          },
          {
            k: 'op', t: '操作', w: 210, fixed: 'right',
            r: r => (
              <div style={{ display: 'flex', gap: 6, flexWrap: 'nowrap' }}>
                <Btn sm onClick={() => setSnapTarget(r)}>口径快照</Btn>
                {canEdit && r.status === 'draft' && <Btn sm kind="pri" loading={busy} onClick={() => doSubmit(r)}>提交</Btn>}
                {canApprove && r.status === 'submitted' && <Btn sm kind="ok" loading={busy} onClick={() => doCertify(r)}>异人签发</Btn>}
              </div>
            ),
          },
        ]}
      />
      <div style={{ padding: '10px 16px' }}>
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </div>
    </Card>

    {calcOpen && (
      <Modal
        title="一键月度碳盘查核算"
        width={620}
        onClose={() => setCalcOpen(false)}
        footer={<>
          <Btn onClick={() => setCalcOpen(false)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={doCalculate}>执行核算</Btn>
        </>}
      >
        <div className="biz-alert" style={{ marginBottom: 12 }}>
          核算时强制采用当前已锁定（locked）的 7 类碳排放因子，并<strong>仅抵扣已核证（verified）的绿电台账</strong>。进水量/电耗/四类药剂留空时自动尝试读取运行月报与药剂对账表。
        </div>
        {calcErr && <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>{calcErr}</div>}
        <div className="biz-form">
          <Field label="核算厂站" req>
            <PlantSelect value={calcForm.plantId} onChange={v => setCalcForm(f => ({ ...f, plantId: v }))} all={false} plants={plants} />
          </Field>
          <Field label="核算月份" req>
            <Input type="month" value={calcForm.month} onChange={v => setCalcForm(f => ({ ...f, month: v }))} />
          </Field>
          <Field label="处理水量 (万m³)" hint="留空则从月报自动读取">
            <Input type="number" step="0.01" value={calcForm.inflowWanM3} onChange={v => setCalcForm(f => ({ ...f, inflowWanM3: v }))} />
          </Field>
          <Field label="外购电耗 (kWh)" hint="留空则从月报自动读取">
            <Input type="number" step="1" value={calcForm.powerKwh} onChange={v => setCalcForm(f => ({ ...f, powerKwh: v }))} />
          </Field>
          <Field label="COD 削减量 (t)">
            <Input type="number" step="0.1" value={calcForm.codRemovedT} onChange={v => setCalcForm(f => ({ ...f, codRemovedT: v }))} />
          </Field>
          <Field label="TN 削减量 (t)">
            <Input type="number" step="0.1" value={calcForm.tnRemovedT} onChange={v => setCalcForm(f => ({ ...f, tnRemovedT: v }))} />
          </Field>
          <Field label="PAC 消耗 (kg)">
            <Input type="number" step="0.1" value={calcForm.pacKg} onChange={v => setCalcForm(f => ({ ...f, pacKg: v }))} />
          </Field>
          <Field label="PAM 消耗 (kg)">
            <Input type="number" step="0.1" value={calcForm.pamKg} onChange={v => setCalcForm(f => ({ ...f, pamKg: v }))} />
          </Field>
          <Field label="碳源乙酸钠消耗 (kg)">
            <Input type="number" step="0.1" value={calcForm.carbonKg} onChange={v => setCalcForm(f => ({ ...f, carbonKg: v }))} />
          </Field>
          <Field label="次氯酸钠消耗 (kg)">
            <Input type="number" step="0.1" value={calcForm.naoclKg} onChange={v => setCalcForm(f => ({ ...f, naoclKg: v }))} />
          </Field>
        </div>
      </Modal>
    )}

    {snapTarget && (
      <Drawer
        title={`核算口径快照 · ${snapTarget.invCode}`}
        sub={`${snapTarget.plantName || ''} · ${snapTarget.month} · 提交人：${snapTarget.submittedBy || '--'} · 签发人：${snapTarget.certifiedBy || '--'}`}
        width={680}
        onClose={() => setSnapTarget(null)}
      >
        <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 14 }}>
          <Stat k="总排放" v={fmtOpt(snapTarget.grossTco2e, 2)} unit="tCO2e" />
          <Stat k="绿电抵扣" v={fmtOpt(snapTarget.greenOffsetTco2e, 2)} unit="tCO2e" color="#059669" />
          <Stat k="净排放" v={fmtOpt(snapTarget.netTco2e, 2)} unit="tCO2e" color="#dc2626" />
        </div>
        {!snap ? (
          <div className="biz-alert biz-warn">未找到有效的口径快照 JSON。</div>
        ) : <>
          <Card title="公式与溯源" style={{ marginBottom: 12 }}>
            <div style={{ fontSize: 13, lineHeight: 1.7 }}>
              <div><strong>核算公式：</strong>{snap.formulaDesc || '--'}</div>
              <div><strong>数据来源：</strong>{(snap.dataSources || []).join('、') || '--'}</div>
              <div><strong>核算时间：</strong>{snap.calculatedAt || '--'}</div>
              <div><strong>签发时间：</strong>{fmtT(snapTarget.certifiedAt)}</div>
            </div>
          </Card>

          <Card title="四类药剂间接排放明细 (tCO2e)" style={{ marginBottom: 12 }} flush>
            <Table
              rowKey="k"
              rows={[
                { k: 'PAC', name: '聚合氯化铝 PAC', qty: snapTarget.pacKg, val: snap.chemDetail?.pacTco2e },
                { k: 'PAM', name: '阳离子聚丙烯酰胺 PAM', qty: snapTarget.pamKg, val: snap.chemDetail?.pamTco2e },
                { k: 'CARBON', name: '外加碳源(乙酸钠)', qty: snapTarget.carbonKg, val: snap.chemDetail?.carbonTco2e },
                { k: 'NAOCL', name: '消毒剂次氯酸钠', qty: snapTarget.naoclKg, val: snap.chemDetail?.naoclTco2e },
              ]}
              columns={[
                { k: 'name', t: '药剂' },
                { k: 'qty', t: '投加量(kg)', num: true, r: r => fmtOpt(r.qty, 2) },
                { k: 'val', t: '排放量(tCO2e)', num: true, r: r => fmtOpt(r.val, 4) },
              ]}
            />
          </Card>

          <Card title="锁定排放因子快照" style={{ marginBottom: 12 }} flush>
            <Table
              rowKey="category"
              rows={Object.values(snap.factors || {})}
              columns={[
                { k: 'factorCode', t: '因子编码' },
                { k: 'versionTag', t: '版本', w: 78 },
                { k: 'value', t: '因子值', num: true, r: r => <span style={NUM_STYLE}>{fmtOpt(r.value, 4)} {r.unit}</span> },
                { k: 'sourceDoc', t: '依据文件' },
              ]}
            />
          </Card>

          <Card title="计入抵扣的已核证绿电台账" flush>
            <Table
              rowKey="ledgerCode"
              rows={snap.greenLedgers || []}
              empty="本期无已核证可抵扣绿电记录"
              columns={[
                { k: 'ledgerCode', t: '台账编号' },
                { k: 'sourceType', t: '类型', r: r => (GREEN_SOURCE_META[r.sourceType]?.[1]) || r.sourceType },
                { k: 'generatedKwh', t: '电量(kWh)', num: true, r: r => fmtOpt(r.generatedKwh, 1) },
                { k: 'avoidedTco2e', t: '抵扣(tCO2e)', num: true, r: r => fmtOpt(r.avoidedTco2e, 4) },
                { k: 'certNo', t: '绿证编号' },
              ]}
            />
          </Card>
        </>}
      </Drawer>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 2：绿电/沼气/热泵核证抵扣

function GreenEnergyTab({ canEdit, canApprove, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [month, setMonth] = useState('')
  const [sourceType, setSourceType] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [verifyTarget, setVerifyTarget] = useState(null)
  const [certNoInput, setCertNoInput] = useState('')
  const [formErr, setFormErr] = useState('')
  const [form, setForm] = useState({
    plantId: '',
    month: thisMonth(),
    sourceType: 'pv',
    installedKw: '',
    generatedKwh: '',
    certNo: '',
  })
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t45-carbon/green-energy', { plantId, month, sourceType, status: statusFilter, page, size: PAGE_SIZE }),
    [plantId, month, sourceType, statusFilter, page],
  )
  const rows = st.data?.list ?? []
  const total = st.data?.total ?? 0

  const maxLimitHint = useMemo(() => {
    const kw = Number(form.installedKw)
    if (!Number.isFinite(kw) || kw <= 0) return null
    return kw * 24 * 31
  }, [form.installedKw])

  const openCreate = () => {
    setFormErr('')
    setForm({
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      month: month || thisMonth(),
      sourceType: 'pv',
      installedKw: '',
      generatedKwh: '',
      certNo: '',
    })
    setCreateOpen(true)
  }

  const doCreate = () => {
    setFormErr('')
    const pid = Number(form.plantId)
    const installedKw = Number(form.installedKw)
    const generatedKwh = Number(form.generatedKwh)
    if (!pid) return setFormErr('请选择厂站')
    if (!Number.isFinite(installedKw) || installedKw <= 0) return setFormErr('装机容量须大于 0 kW')
    if (!Number.isFinite(generatedKwh) || generatedKwh <= 0) return setFormErr('月发电/供能量须大于 0 kWh')
    if (generatedKwh > installedKw * 24 * 31) {
      return setFormErr(`月发电量超出物理上限 ${fmtN(installedKw * 24 * 31, 0)} kWh`)
    }
    run(() => biz.post('/t45-carbon/green-energy', {
      plantId: pid,
      month: form.month,
      sourceType: form.sourceType,
      installedKw,
      generatedKwh,
      certNo: form.certNo.trim(),
    }), '绿电台账登记成功，待核证后方可抵扣')
      .then(res => { if (res) { setCreateOpen(false); st.reload() } })
  }

  const openVerify = r => {
    setVerifyTarget(r)
    setCertNoInput(r.certNo || '')
  }

  const doVerify = () => {
    if (!verifyTarget) return
    if (!certNoInput.trim()) return toast.err('核证须填写非空绿证编号')
    run(() => biz.post(`/t45-carbon/green-energy/${verifyTarget.id}/verify`, { certNo: certNoInput.trim() }), '绿电核证签发成功，已具备抵扣资格')
      .then(res => { if (res) { setVerifyTarget(null); st.reload() } })
  }

  return <>
    <FilterBar
      right={<>
        <Btn icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn kind="pri" icon="plus" onClick={openCreate}>登记绿电/热泵台账</Btn>}
      </>}
    >
      <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} plants={plants} />
      <Input type="month" value={month} onChange={v => { setMonth(v); setPage(1) }} style={{ width: 150 }} />
      <Select value={sourceType} onChange={v => { setSourceType(v); setPage(1) }} all="全部能源类型" options={GREEN_SOURCE_OPTS} />
      <Select value={statusFilter} onChange={v => { setStatusFilter(v); setPage(1) }} all="全部状态" options={[{ v: 'draft', n: '待核证' }, { v: 'verified', n: '已核证可抵扣' }]} />
    </FilterBar>

    <div className="biz-alert" style={{ marginBottom: 12 }}>
      硬门禁说明：系统按 <strong>装机容量(kW) × 24h × 31天</strong> 强制校验物理发电上限；<strong>未核证(draft)</strong> 记录严禁计入碳盘查净排放抵扣。
    </div>

    <Card title="分布式光伏 / 沼气 CHP / 污水源热泵核证抵扣台账" flush>
      <Table
        rows={sortFocusTop(rows, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        loading={st.loading}
        empty="暂无绿电台账记录"
        columns={[
          { k: 'ledgerCode', t: '台账编号', w: 175, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span style={NUM_STYLE}>{r.ledgerCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'plantName', t: '厂站', r: r => r.plantName || `厂站#${r.plantId}` },
          { k: 'month', t: '月份', w: 86 },
          {
            k: 'sourceType', t: '能源类型', w: 140,
            r: r => {
              const [c, label] = GREEN_SOURCE_META[r.sourceType] || ['gray', r.sourceTypeName || r.sourceType]
              return <Tag c={c}>{label}</Tag>
            },
          },
          { k: 'installedKw', t: '装机(kW)', num: true, r: r => <span style={NUM_STYLE}>{fmtOpt(r.installedKw, 1)}</span> },
          { k: 'generatedKwh', t: '月发电(kWh)', num: true, r: r => <span style={NUM_STYLE}>{fmtOpt(r.generatedKwh, 1)}</span> },
          { k: 'maxPossibleKwh', t: '物理上限(kWh)', num: true, r: r => <span className="biz-muted" style={NUM_STYLE}>{fmtOpt(r.maxPossibleKwh, 0)}</span> },
          { k: 'avoidedTco2e', t: '减排抵扣(tCO2e)', num: true, r: r => <span style={{ ...NUM_STYLE, color: '#059669', fontWeight: 600 }}>{fmtOpt(r.avoidedTco2e, 4)}</span> },
          { k: 'certNo', t: '绿证/核证编号', r: r => r.certNo || <span className="biz-muted">--</span> },
          {
            k: 'status', t: '状态', w: 118,
            r: r => {
              const [c, label] = GREEN_STATUS_META[r.status] || ['gray', r.statusName || r.status]
              return <Tag c={c} dot>{label}</Tag>
            },
          },
          {
            k: 'op', t: '操作', w: 100, fixed: 'right',
            r: r => r.status === 'draft'
              ? (canApprove
                ? <Btn sm kind="ok" loading={busy} onClick={() => openVerify(r)}>核证签发</Btn>
                : <span className="biz-muted">只读</span>)
              : <span className="biz-muted">{r.verifiedBy || '已核证'}</span>,
          },
        ]}
      />
      <div style={{ padding: '10px 16px' }}>
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </div>
    </Card>

    {createOpen && (
      <Modal
        title="登记绿电 / 沼气 CHP / 热泵台账"
        width={540}
        onClose={() => setCreateOpen(false)}
        footer={<>
          <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={doCreate}>提交登记</Btn>
        </>}
      >
        {formErr && <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>{formErr}</div>}
        <div className="biz-form">
          <Field label="所属厂站" req>
            <PlantSelect value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} plants={plants} />
          </Field>
          <Field label="统计月份" req>
            <Input type="month" value={form.month} onChange={v => setForm(f => ({ ...f, month: v }))} />
          </Field>
          <Field label="能源类型" req>
            <Select value={form.sourceType} onChange={v => setForm(f => ({ ...f, sourceType: v }))} options={GREEN_SOURCE_OPTS} />
          </Field>
          <Field label="装机容量 (kW)" req>
            <Input type="number" step="1" value={form.installedKw} onChange={v => setForm(f => ({ ...f, installedKw: v }))} />
          </Field>
          <Field label="月发电/等效供能 (kWh)" req hint={maxLimitHint != null ? `物理上限 ${fmtN(maxLimitHint, 0)} kWh` : '填装机容量后自动计算物理上限'}>
            <Input type="number" step="0.1" value={form.generatedKwh} onChange={v => setForm(f => ({ ...f, generatedKwh: v }))} />
          </Field>
          <Field label="绿证/核证编号" hint="核证签发前必填">
            <Input value={form.certNo} onChange={v => setForm(f => ({ ...f, certNo: v }))} placeholder="如 SZ-GEC-2026-0108" />
          </Field>
        </div>
      </Modal>
    )}

    {verifyTarget && (
      <Modal
        title={`绿电核证签发 · ${verifyTarget.ledgerCode}`}
        width={480}
        onClose={() => setVerifyTarget(null)}
        footer={<>
          <Btn onClick={() => setVerifyTarget(null)}>取消</Btn>
          <Btn kind="ok" loading={busy} onClick={doVerify}>确认核证</Btn>
        </>}
      >
        <div style={{ fontSize: 13, marginBottom: 12, lineHeight: 1.7 }}>
          <div>厂站：{verifyTarget.plantName || verifyTarget.plantId} · 月份：{verifyTarget.month}</div>
          <div>发电量：{fmtOpt(verifyTarget.generatedKwh, 1)} kWh / 物理上限 {fmtOpt(verifyTarget.maxPossibleKwh, 0)} kWh</div>
          <div>预期抵扣：{fmtOpt(verifyTarget.avoidedTco2e, 4)} tCO2e</div>
        </div>
        <Field label="绿证/核证编号 (CertNo)" req>
          <Input value={certNoInput} onChange={setCertNoInput} placeholder="必填，如 SZ-GEC-2026-XXXX" />
        </Field>
      </Modal>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 3：排放因子版本库（锁定与派生）

function FactorTab({ canEdit, canApprove, focusId }) {
  const [catFilter, setCatFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [dlg, setDlg] = useState(null) // { mode: 'create'|'edit'|'fork', row }
  const [form, setForm] = useState({ factorCode: '', versionTag: '', category: 'grid_power', name: '', value: '', unit: 'kgCO2e/kWh', sourceDoc: '' })
  const [formErr, setFormErr] = useState('')
  const [run, busy] = useAct()

  const st = useLoad(() => biz.get('/t45-carbon/factors', { category: catFilter, status: statusFilter, kw }), [catFilter, statusFilter, kw])
  const rows = st.data?.list ?? []

  const openCreate = () => {
    setFormErr('')
    setForm({ factorCode: '', versionTag: 'v2026.1', category: 'grid_power', name: '', value: '', unit: 'kgCO2e/kWh', sourceDoc: '' })
    setDlg({ mode: 'create', row: null })
  }

  const openEdit = r => {
    setFormErr('')
    setForm({
      factorCode: r.factorCode,
      versionTag: r.versionTag,
      category: r.category,
      name: r.name,
      value: String(r.value),
      unit: r.unit,
      sourceDoc: r.sourceDoc || '',
    })
    setDlg({ mode: 'edit', row: r })
  }

  const openFork = r => {
    setFormErr('')
    setForm({
      factorCode: r.factorCode,
      versionTag: '',
      category: r.category,
      name: r.name,
      value: String(r.value),
      unit: r.unit,
      sourceDoc: r.sourceDoc || '',
    })
    setDlg({ mode: 'fork', row: r })
  }

  const submitDlg = () => {
    setFormErr('')
    const val = Number(form.value)
    if (!Number.isFinite(val) || val < 0) return setFormErr('因子数值须为非负有效数字')
    if (dlg.mode === 'create') {
      if (!form.factorCode.trim() || !form.versionTag.trim() || !form.name.trim()) {
        return setFormErr('因子编码、版本号与名称均为必填')
      }
      run(() => biz.post('/t45-carbon/factors', {
        factorCode: form.factorCode.trim(),
        versionTag: form.versionTag.trim(),
        category: form.category,
        name: form.name.trim(),
        value: val,
        unit: form.unit.trim(),
        sourceDoc: form.sourceDoc.trim(),
      }), '新建排放因子草稿成功').then(res => { if (res) { setDlg(null); st.reload() } })
    } else if (dlg.mode === 'edit') {
      run(() => biz.put(`/t45-carbon/factors/${dlg.row.id}`, {
        versionTag: form.versionTag.trim(),
        name: form.name.trim(),
        value: val,
        unit: form.unit.trim(),
        sourceDoc: form.sourceDoc.trim(),
      }), '草稿因子已更新').then(res => { if (res) { setDlg(null); st.reload() } })
    } else if (dlg.mode === 'fork') {
      run(() => biz.post(`/t45-carbon/factors/${dlg.row.id}/fork`, {
        versionTag: form.versionTag.trim(),
        name: form.name.trim(),
        value: val,
        sourceDoc: form.sourceDoc.trim(),
      }), '已派生新草稿版本').then(res => { if (res) { setDlg(null); st.reload() } })
    }
  }

  const doLock = r => {
    if (!window.confirm(`确定锁定 ${r.factorCode} (${r.versionTag})？锁定后同编码原生效版本将自动废止归档。`)) return
    run(() => biz.post(`/t45-carbon/factors/${r.id}/lock`, {}), `因子 ${r.factorCode} ${r.versionTag} 已锁定生效`)
      .then(res => { if (res) st.reload() })
  }

  return <>
    <FilterBar
      right={<>
        <Btn icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn kind="pri" icon="plus" onClick={openCreate}>新建因子草稿</Btn>}
      </>}
    >
      <Select value={catFilter} onChange={setCatFilter} all="全部因子类别" options={FACTOR_CATS} />
      <Select
        value={statusFilter}
        onChange={setStatusFilter}
        all="全部状态"
        options={[
          { v: 'locked', n: '已锁定生效' },
          { v: 'draft', n: '草稿待锁定' },
          { v: 'deprecated', n: '已废止归档' },
        ]}
      />
      <Search value={kw} onChange={setKw} placeholder="搜索编码/名称/依据文件" />
    </FilterBar>

    <div className="biz-alert" style={{ marginBottom: 12 }}>
      版本控制硬门禁：<strong>已锁定(locked)</strong> 或 <strong>已废止(deprecated)</strong> 因子禁止直接修改，必须点击「派生新版」创建草稿并经锁定事务原子切换生效版本。
    </div>

    <Card title={`碳排放因子版本库（生效中 ${st.data?.lockedCount ?? '--'} 项）`} flush>
      <Table
        rows={sortFocusTop(rows, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        loading={st.loading}
        empty="暂无排放因子记录"
        columns={[
          { k: 'factorCode', t: '因子编码', w: 165, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span style={NUM_STYLE}>{r.factorCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'versionTag', t: '版本', w: 80, r: r => <Tag c={r.status === 'locked' ? 'green' : 'gray'}>{r.versionTag}</Tag> },
          { k: 'categoryName', t: '类别', w: 150 },
          { k: 'name', t: '名称' },
          { k: 'value', t: '因子值', num: true, w: 140, r: r => <span style={{ ...NUM_STYLE, fontWeight: 600 }}>{fmtOpt(r.value, 4)}</span> },
          { k: 'unit', t: '单位', w: 110 },
          { k: 'sourceDoc', t: '依据文件' },
          {
            k: 'status', t: '状态', w: 108,
            r: r => {
              const [c, label] = FACTOR_STATUS_META[r.status] || ['gray', r.statusName || r.status]
              return <Tag c={c} dot>{label}</Tag>
            },
          },
          {
            k: 'op', t: '操作', w: 195, fixed: 'right',
            r: r => (!canEdit && !(canApprove && r.status === 'draft')) ? (
              <span className="biz-muted">只读</span>
            ) : (
              <div style={{ display: 'flex', gap: 6, flexWrap: 'nowrap' }}>
                {canEdit && r.status === 'draft' && <Btn sm onClick={() => openEdit(r)}>编辑</Btn>}
                {canApprove && r.status === 'draft' && <Btn sm kind="ok" loading={busy} onClick={() => doLock(r)}>锁定生效</Btn>}
                {canEdit && <Btn sm onClick={() => openFork(r)}>派生新版</Btn>}
              </div>
            ),
          },
        ]}
      />
    </Card>

    {dlg && (
      <Modal
        title={dlg.mode === 'create' ? '新建碳排放因子草稿' : dlg.mode === 'edit' ? `编辑草稿因子 · ${dlg.row.factorCode}` : `派生新版本 · ${dlg.row.factorCode}`}
        width={540}
        onClose={() => setDlg(null)}
        footer={<>
          <Btn onClick={() => setDlg(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitDlg}>保存</Btn>
        </>}
      >
        {formErr && <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>{formErr}</div>}
        <div className="biz-form">
          <Field label="因子编码" req>
            <Input value={form.factorCode} disabled={dlg.mode !== 'create'} onChange={v => setForm(f => ({ ...f, factorCode: v }))} placeholder="如 EF-GRID-EC" />
          </Field>
          <Field label="版本号" req={dlg.mode !== 'fork'} hint={dlg.mode === 'fork' ? '留空自动递增版本号' : ''}>
            <Input value={form.versionTag} onChange={v => setForm(f => ({ ...f, versionTag: v }))} placeholder="如 v2026.1" />
          </Field>
          <Field label="因子类别" req>
            <Select value={form.category} disabled={dlg.mode !== 'create'} onChange={v => setForm(f => ({ ...f, category: v }))} options={FACTOR_CATS} />
          </Field>
          <Field label="排放因子值" req>
            <Input type="number" step="0.0001" value={form.value} onChange={v => setForm(f => ({ ...f, value: v }))} />
          </Field>
          <Field label="单位">
            <Input value={form.unit} disabled={dlg.mode === 'fork'} onChange={v => setForm(f => ({ ...f, unit: v }))} />
          </Field>
          <Field label="名称" req full>
            <Input value={form.name} onChange={v => setForm(f => ({ ...f, name: v }))} />
          </Field>
          <Field label="权威依据文件" full>
            <Input value={form.sourceDoc} onChange={v => setForm(f => ({ ...f, sourceDoc: v }))} placeholder="如 2024国家电网华东区域排放因子公告 / IPCC 2019" />
          </Field>
        </div>
      </Modal>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 4：节能降碳技改 MRV 核验

function ProjectMrvTab({ canEdit, canApprove, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [catFilter, setCatFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [mrvTarget, setMrvTarget] = useState(null)
  const [formErr, setFormErr] = useState('')
  const [form, setForm] = useState({
    plantId: '',
    projName: '',
    category: PROJ_CATS[0],
    investWan: '',
    expectedSaveKwhYr: '',
    expectedReduceTco2eYr: '',
    mrvBasis: '',
  })
  const [mrvForm, setMrvForm] = useState({ actualSaveKwhYr: '', actualReduceTco2eYr: '', mrvBasis: '' })
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t45-carbon/projects', { plantId, category: catFilter, status: statusFilter, kw, page, size: PAGE_SIZE }),
    [plantId, catFilter, statusFilter, kw, page],
  )
  const rows = st.data?.list ?? []
  const total = st.data?.total ?? 0

  const openCreate = () => {
    setFormErr('')
    setForm({
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      projName: '',
      category: PROJ_CATS[0],
      investWan: '',
      expectedSaveKwhYr: '',
      expectedReduceTco2eYr: '',
      mrvBasis: '',
    })
    setCreateOpen(true)
  }

  const doCreate = () => {
    setFormErr('')
    const pid = Number(form.plantId)
    if (!pid) return setFormErr('请选择厂站')
    if (!form.projName.trim()) return setFormErr('请填写技改项目名称')
    const investWan = parseOptionalNum(form.investWan)
    const expectedSaveKwhYr = parseOptionalNum(form.expectedSaveKwhYr)
    const expectedReduceTco2eYr = parseOptionalNum(form.expectedReduceTco2eYr)
    if (Number.isNaN(investWan) || (investWan != null && investWan < 0)) return setFormErr('投资额须为非负数字')
    if (Number.isNaN(expectedSaveKwhYr) || (expectedSaveKwhYr != null && expectedSaveKwhYr < 0)) return setFormErr('预期年节电量须为非负数字')
    if (Number.isNaN(expectedReduceTco2eYr) || (expectedReduceTco2eYr != null && expectedReduceTco2eYr < 0)) return setFormErr('预期年减排量须为非负数字')
    run(() => biz.post('/t45-carbon/projects', {
      plantId: pid,
      projName: form.projName.trim(),
      category: form.category,
      investWan: investWan ?? undefined,
      expectedSaveKwhYr: expectedSaveKwhYr ?? undefined,
      expectedReduceTco2eYr: expectedReduceTco2eYr ?? undefined,
      mrvBasis: form.mrvBasis.trim(),
    }), '技改项目已立项').then(res => { if (res) { setCreateOpen(false); st.reload() } })
  }

  const doAdvance = r => {
    run(() => biz.post(`/t45-carbon/projects/${r.id}/advance`, {}), `项目 ${r.projCode} 已推进至下一阶段`)
      .then(res => { if (res) st.reload() })
  }

  const openMrv = r => {
    setMrvTarget(r)
    setMrvForm({
      actualSaveKwhYr: r.actualSaveKwhYr > 0 ? String(r.actualSaveKwhYr) : '',
      actualReduceTco2eYr: r.actualReduceTco2eYr > 0 ? String(r.actualReduceTco2eYr) : '',
      mrvBasis: r.mrvBasis || '',
    })
  }

  const doMrvVerify = () => {
    if (!mrvTarget) return
    const red = Number(mrvForm.actualReduceTco2eYr)
    if (!mrvForm.mrvBasis.trim()) return toast.err('MRV核验依据不能为空')
    if (!Number.isFinite(red) || red <= 0) return toast.err('实测年减排量须大于 0 tCO2e/yr')
    const save = parseOptionalNum(mrvForm.actualSaveKwhYr)
    run(() => biz.post(`/t45-carbon/projects/${mrvTarget.id}/mrv-verify`, {
      actualSaveKwhYr: save === undefined || Number.isNaN(save) ? undefined : save,
      actualReduceTco2eYr: red,
      mrvBasis: mrvForm.mrvBasis.trim(),
    }), 'MRV 核验确认完成').then(res => { if (res) { setMrvTarget(null); st.reload() } })
  }

  return <>
    <FilterBar
      right={<>
        <Btn icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn kind="pri" icon="plus" onClick={openCreate}>新增技改项目</Btn>}
      </>}
    >
      <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} plants={plants} />
      <Select value={catFilter} onChange={v => { setCatFilter(v); setPage(1) }} all="全部技改类别" options={PROJ_CATS} />
      <Select
        value={statusFilter}
        onChange={v => { setStatusFilter(v); setPage(1) }}
        all="全部阶段"
        options={[
          { v: 'planned', n: '规划立项' },
          { v: 'implementing', n: '实施建设中' },
          { v: 'verifying', n: 'MRV核验中' },
          { v: 'verified', n: '已核验确认' },
        ]}
      />
      <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="搜索项目编号/名称/依据" />
    </FilterBar>

    <Card title="节能降碳技改项目与 MRV（测量-报告-核证）台账" flush>
      <Table
        rows={sortFocusTop(rows, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        loading={st.loading}
        empty="暂无节能降碳技改项目"
        columns={[
          { k: 'projCode', t: '项目编号', w: 165, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span style={NUM_STYLE}>{r.projCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'plantName', t: '厂站', w: 110, r: r => r.plantName || `厂站#${r.plantId}` },
          { k: 'projName', t: '项目名称' },
          { k: 'category', t: '类别', w: 118, r: r => <Tag c="blue">{r.category}</Tag> },
          { k: 'investWan', t: '投资(万元)', num: true, r: r => <span style={NUM_STYLE}>{fmtOpt(r.investWan, 1)}</span> },
          { k: 'expectedReduceTco2eYr', t: '预期减排(t/yr)', num: true, r: r => <span style={NUM_STYLE}>{fmtOpt(r.expectedReduceTco2eYr, 1)}</span> },
          { k: 'actualReduceTco2eYr', t: '实测减排(t/yr)', num: true, r: r => r.status === 'verified' || r.actualReduceTco2eYr > 0 ? <span style={{ ...NUM_STYLE, color: '#059669', fontWeight: 600 }}>{fmtOpt(r.actualReduceTco2eYr, 1)}</span> : <span className="biz-muted">--</span> },
          {
            k: 'status', t: '状态', w: 110,
            r: r => {
              const [c, label] = PROJ_STATUS_META[r.status] || ['gray', r.statusName || r.status]
              return <Tag c={c} dot>{label}</Tag>
            },
          },
          {
            k: 'op', t: '操作', w: 145, fixed: 'right',
            r: r => {
              if (r.status === 'verified') return <span className="biz-muted">{r.verifiedBy || '已核验'}</span>
              const showAdv = canEdit && (r.status === 'planned' || r.status === 'implementing')
              const showMrv = canApprove && r.status === 'verifying'
              if (!showAdv && !showMrv) return <span className="biz-muted">只读</span>
              return (
                <div style={{ display: 'flex', gap: 6, flexWrap: 'nowrap' }}>
                  {showAdv && <Btn sm kind="pri" loading={busy} onClick={() => doAdvance(r)}>推进阶段</Btn>}
                  {showMrv && <Btn sm kind="ok" loading={busy} onClick={() => openMrv(r)}>MRV 核验</Btn>}
                </div>
              )
            },
          },
        ]}
      />
      <div style={{ padding: '10px 16px' }}>
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </div>
    </Card>

    {createOpen && (
      <Modal
        title="新增节能降碳技改项目"
        width={560}
        onClose={() => setCreateOpen(false)}
        footer={<>
          <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={doCreate}>提交立项</Btn>
        </>}
      >
        {formErr && <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>{formErr}</div>}
        <div className="biz-form">
          <Field label="所属厂站" req>
            <PlantSelect value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} plants={plants} />
          </Field>
          <Field label="技改类别" req>
            <Select value={form.category} onChange={v => setForm(f => ({ ...f, category: v }))} options={PROJ_CATS} />
          </Field>
          <Field label="项目名称" req full>
            <Input value={form.projName} onChange={v => setForm(f => ({ ...f, projName: v }))} />
          </Field>
          <Field label="投资额 (万元)">
            <Input type="number" step="0.1" value={form.investWan} onChange={v => setForm(f => ({ ...f, investWan: v }))} />
          </Field>
          <Field label="预期年节电量 (kWh/yr)">
            <Input type="number" step="100" value={form.expectedSaveKwhYr} onChange={v => setForm(f => ({ ...f, expectedSaveKwhYr: v }))} />
          </Field>
          <Field label="预期年减排量 (tCO2e/yr)">
            <Input type="number" step="0.1" value={form.expectedReduceTco2eYr} onChange={v => setForm(f => ({ ...f, expectedReduceTco2eYr: v }))} />
          </Field>
          <Field label="MRV 监测方案备注" full>
            <Area value={form.mrvBasis} onChange={v => setForm(f => ({ ...f, mrvBasis: v }))} rows={2} placeholder="可预先记录基准线与监测仪表范围" />
          </Field>
        </div>
      </Modal>
    )}

    {mrvTarget && (
      <Modal
        title={`MRV 核验确认 · ${mrvTarget.projCode}`}
        width={520}
        onClose={() => setMrvTarget(null)}
        footer={<>
          <Btn onClick={() => setMrvTarget(null)}>取消</Btn>
          <Btn kind="ok" loading={busy} onClick={doMrvVerify}>确认核验通过</Btn>
        </>}
      >
        <div className="biz-alert" style={{ marginBottom: 12 }}>
          项目：<strong>{mrvTarget.projName}</strong>。硬门禁要求填写非空 MRV 核验依据且实测年减排量 &gt; 0。
        </div>
        <div className="biz-form">
          <Field label="实测年节电量 (kWh/yr)">
            <Input type="number" step="100" value={mrvForm.actualSaveKwhYr} onChange={v => setMrvForm(f => ({ ...f, actualSaveKwhYr: v }))} />
          </Field>
          <Field label="实测年减排量 (tCO2e/yr)" req>
            <Input type="number" step="0.1" value={mrvForm.actualReduceTco2eYr} onChange={v => setMrvForm(f => ({ ...f, actualReduceTco2eYr: v }))} />
          </Field>
          <Field label="MRV 核验依据与报告编号" req full>
            <Area value={mrvForm.mrvBasis} onChange={v => setMrvForm(f => ({ ...f, mrvBasis: v }))} rows={3} placeholder="如：依据 GB/T 28750 节能量测量与验证技术通则，附第三方报告编号" />
          </Field>
        </div>
      </Modal>
    )}
  </>
}
