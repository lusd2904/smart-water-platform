// T49-04 排水管网清淤养护、第三方施工保护旁站沉降日志、雨污混错接改造、调蓄池/黑臭水体与易涝点一点一策/CSO溢流负荷
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, BizIcon, Tabs, Table, Card, Stat, Tag, Btn,
  Field, Input, Area, Select, Check, Modal, Drawer, FilterBar, Search, PlantSelect,
  Steps, BizChart, toast, fmtN, today,
} from './kit'
import { exportCsv } from './ReportMonthly'

const VALID_TABS = ['desilting', 'third-party', 'misconnections', 'storage-rivers', 'flood-cso']

const FAC_TYPE = {
  sewer_pipe: '污水管',
  rain_pipe: '雨水管',
  manhole: '检查井',
  gully: '雨水口',
}
const DESILT_ST = {
  planned: ['待实施', 'gray'],
  executing: ['清淤中', 'blue'],
  verified: ['已验收', 'green'],
}
const RISK_ST = {
  high: ['高风险', 'red'],
  medium: ['中风险', 'orange'],
  low: ['低风险', 'green'],
}
const PROT_ST = {
  reported: ['已申报', 'gray'],
  scheme_approved: ['方案已批', 'blue'],
  guardian_on_site: ['进场监护中', 'purple'],
  accepted: ['复测已验收', 'green'],
  suspended: ['已责令停工', 'red'],
}
const PROT_STEPS = [
  { n: '施工申报', sub: '受影响管线建档' },
  { n: '方案审批', sub: '异人审核与交底' },
  { n: '旁站监护', sub: '沉降监测留痕' },
  { n: '复测验收', sub: '沉降 ≤ 20mm' },
]
const MISCONN_TYPE = {
  sewage_to_rain: '污入雨',
  rain_to_sewage: '雨入污',
  illegal_direct: '直排河道',
}
const MISCONN_ST = {
  found: ['已排查', 'orange'],
  rectifying: ['改造中', 'blue'],
  verified: ['已销号', 'green'],
}
const STORAGE_MODE = {
  dry_standby: ['旱季空池待命', 'green'],
  rain_capture: ['降雨截流蓄水', 'blue'],
  post_drain_flush: ['雨后抽排冲洗', 'orange'],
}
const BO_GRADE = {
  clear: ['消除黑臭', 'green'],
  mild: ['轻度黑臭', 'orange'],
  severe: ['重度黑臭', 'red'],
}
const FLOOD_TYPE = {
  flood_point: '易涝积水点',
  cso_outfall: 'CSO 溢流口',
}
const RESP_ST = {
  standby: ['待命戒备', 'gray'],
  deployed: ['已前置布防', 'blue'],
  draining: ['强排/处置中', 'orange'],
  cleared: ['已退水/受控', 'green'],
}

function pickPlantId(a, b) {
  const raw = a || b
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : 0
}

function fmtVal(v, digits = 2, suffix = '') {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `${fmtN(v, digits)}${suffix}`
}

function stTag(map, key) {
  const item = map[key]
  if (!item) return <Tag c="gray">--</Tag>
  return <Tag c={item[1]} dot>{item[0]}</Tag>
}

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

function protStepIndex(stage) {
  if (stage === 'accepted') return 4
  if (stage === 'guardian_on_site') return 2
  if (stage === 'scheme_approved') return 1
  return 0
}

function wrapLabel(v, step = 7) {
  if (!v || v.length <= step) return v
  const parts = []
  for (let i = 0; i < v.length; i += step) parts.push(v.slice(i, i + step))
  return parts.slice(0, 2).join('\n')
}

export default function DrainageMaintEnvOps() {
  const { can } = useBiz() || { can: () => true }
  const canWrite = can('archive.household.edit') || can('safety.hazard.handle') || can('safety.hazard.accept')
  const canAccept = can('safety.hazard.accept') || can('archive.household.edit')
  const [get, set] = useQS()
  const rawTab = get('tab')
  const tab = VALID_TABS.includes(rawTab) ? rawTab : 'desilting'
  const focusId = Number(get('id')) || null
  const [plantId, setPlantId] = useState('')
  const [run, busy] = useAct()

  const ov = useLoad(() => biz.get('/t48-drain-hydro/overview', { plantId }), [plantId])
  const d = ov.data || {}
  const ds = d.desilting || {}
  const tp = d.thirdParty || {}
  const mc = d.misconnections || {}
  const sr = d.storageRivers || {}
  const fc = d.floodCso || {}
  const charts = d.charts || {}

  const progressOpt = useMemo(() => {
    const arr = charts.drainProgress || []
    if (!arr.length) return null
    return {
      legend: { top: 0, left: 'center' },
      grid: { left: 48, right: 20, top: 44, bottom: 32 },
      xAxis: { type: 'category', data: arr.map(x => x.name), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: { type: 'value', name: '件', minInterval: 1 },
      series: [
        { name: '已完成/受控', type: 'bar', stack: 's', barWidth: 28, data: arr.map(x => x.done), itemStyle: { color: '#10b981' } },
        { name: '推进/布防中', type: 'bar', stack: 's', barWidth: 28, data: arr.map(x => x.doing), itemStyle: { color: '#1677ff' } },
        { name: '待办/待命', type: 'bar', stack: 's', barWidth: 28, data: arr.map(x => x.todo), itemStyle: { color: '#f59e0b' } },
      ],
    }
  }, [charts.drainProgress])

  const riverOpt = useMemo(() => {
    const arr = charts.riverQuality || []
    if (!arr.length) return null
    return {
      legend: { top: 0, left: 'center' },
      grid: { left: 52, right: 56, top: 48, bottom: 42 },
      xAxis: {
        type: 'category',
        data: arr.map(x => x.name),
        axisLabel: { interval: 0, fontSize: 10, formatter: v => wrapLabel(v, 6) },
      },
      yAxis: [
        { type: 'value', name: '透明度(cm)' },
        { type: 'value', name: 'DO(mg/L)' },
      ],
      series: [
        {
          name: '透明度(cm)', type: 'bar', barWidth: 22,
          data: arr.map(x => ({
            value: x.transparencyCm,
            itemStyle: { color: x.grade === 'severe' ? '#ef4444' : x.grade === 'mild' ? '#f59e0b' : '#10b981' },
          })),
        },
        {
          name: '溶解氧 DO(mg/L)', type: 'line', yAxisIndex: 1, smooth: true,
          data: arr.map(x => x.doMgL),
          itemStyle: { color: '#0ea5e9' }, lineStyle: { width: 2.5 },
        },
      ],
    }
  }, [charts.riverQuality])

  const dsPending = (ds.planned ?? 0) + (ds.executing ?? 0)
  const tpPending = (tp.reported ?? 0) + (tp.activeGuard ?? 0) + (tp.suspended ?? 0)
  const mcPending = (mc.found ?? 0) + (mc.rectifying ?? 0)
  const fcAlert = (fc.floodDeployed ?? 0) + (fc.floodDraining ?? 0)

  return <div>
    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => set({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 12 }}>
      <Stat k="管网清淤完成率" v={fmtVal(ds.completePct, 1)} unit={ds.completePct != null ? '%' : ''} icon="pipe" tone="blue"
        sub={`淤泥合规处置 ${fmtVal(ds.sludgeM3, 1, ' m³')} · 共 ${fmtVal(ds.total, 0)} 单`} />
      <Stat k="在监第三方施工" v={fmtVal(tp.activeGuard, 0)} unit={tp.activeGuard != null ? '处' : ''} icon="shield" tone="purple"
        sub={`高风险 ${fmtVal(tp.highRisk, 0)} · 停工 ${fmtVal(tp.suspended, 0)} · 共 ${fmtVal(tp.total, 0)} 单`} />
      <Stat k="混错接整改销号率" v={fmtVal(mc.closePct, 1)} unit={mc.closePct != null ? '%' : ''} icon="drop" tone="aqua"
        sub={`日削减 COD ${fmtVal(mc.codReduceKgD, 1, ' kg/d')} · 共 ${fmtVal(mc.total, 0)} 处`} />
      <Stat k="调蓄池待命 / 在蓄" v={sr.tankTotal != null ? `${sr.tankStandby} / ${sr.tankCapture}` : '--'} unit="座" icon="layers" tone="orange"
        sub={`雨后冲洗中 ${fmtVal(sr.tankFlush, 0)} 座 · 池总计 ${fmtVal(sr.tankTotal, 0)} 座`} />
      <Stat k="黑臭水体消除率" v={fmtVal(sr.riverClearPct, 1)} unit={sr.riverClearPct != null ? '%' : ''} icon="wave"
        tone={sr.riverSevere > 0 ? 'red' : sr.riverMild > 0 ? 'orange' : 'green'}
        sub={`重度 ${fmtVal(sr.riverSevere, 0)} · 轻度 ${fmtVal(sr.riverMild, 0)} · 断面 ${fmtVal(sr.riverTotal, 0)} 个`} />
      <Stat k="易涝布防 / CSO COD 负荷" v={fc.total != null ? `${fc.floodDeployed + fc.floodDraining} / ${fmtVal(fc.totalCodLoadKg, 0)}` : '--'}
        unit="处 / kg" icon="cloudRain" tone={fc.floodDraining > 0 ? 'red' : 'blue'}
        sub={`前置泵车 ${fmtVal(fc.totalPumpM3H, 0, ' m³/h')} · 沙袋 ${fmtVal(fc.totalSandbags, 0)} 只`} />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card title="清淤、混错接、施工与易涝整改进度" icon="chart" sub="按闭环状态汇总">
        <BizChart option={progressOpt} height={240} />
      </Card>
      <Card title="河道断面透明度与溶解氧监测" icon="wave" sub="按住建部黑臭水体指南服务端自动分级">
        <BizChart option={riverOpt} height={240} />
      </Card>
    </div>

    <Tabs value={tab} onChange={k => set({ tab: k })} items={[
      { k: 'desilting', n: '管网清淤养护', icon: 'pipe', c: dsPending || undefined },
      { k: 'third-party', n: '第三方施工保护', icon: 'shield', c: tpPending || undefined },
      { k: 'misconnections', n: '雨污混错接改造', icon: 'drop', c: mcPending || undefined },
      { k: 'storage-rivers', n: '调蓄池三态与黑臭水体', icon: 'wave', c: sr.riverSevere || undefined },
      { k: 'flood-cso', n: '易涝点一点一策与 CSO 溢流负荷', icon: 'cloudRain', c: fcAlert || undefined },
    ]} />

    {tab === 'desilting' && (
      <DesiltingPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite} canAccept={canAccept}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
    {tab === 'third-party' && (
      <ThirdPartyPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite} canAccept={canAccept}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
    {tab === 'misconnections' && (
      <MisconnPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite} canAccept={canAccept}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
    {tab === 'storage-rivers' && (
      <StorageRiverPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite}
        focusId={focusId} run={run} busy={busy} onChanged={ov.reload} />
    )}
    {tab === 'flood-cso' && (
      <FloodCsoPane plantId={plantId} setPlantId={setPlantId} canWrite={canWrite}
        focusId={focusId} run={run} busy={busy} charts={charts} onChanged={ov.reload} />
    )}
  </div>
}

function DesiltingPane({ plantId, setPlantId, canWrite, canAccept, focusId, run, busy, onChanged }) {
  const [status, setStatus] = useState('')
  const [keyword, setKeyword] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [verifyRow, setVerifyRow] = useState(null)
  const [detailRow, setDetailRow] = useState(null)
  const [form, setForm] = useState({
    plantId: '', roadSection: '', facilityType: 'sewer_pipe', pipeDn: 'DN600',
    planLengthM: '', teamName: '姑苏管网养护一队', plannedDate: today(), note: '',
  })
  const [vf, setVf] = useState({ actualLengthM: '', sludgeM3: '', disposalVoucher: '', verifierName: '', note: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/desilting', { plantId, status, keyword }), [plantId, status, keyword])
  const det = useLoad(
    () => detailRow ? biz.get(`/t48-drain-hydro/desilting/${detailRow.id}/detail`) : Promise.resolve(null),
    [detailRow?.id]
  )
  const rows = sortFocusTop(q.data?.list || [], focusId)

  const handleExport = () => {
    exportCsv(
      `排水管网清淤养护台账_${today()}.csv`,
      ['单号', '路段/片区', '设施类型', '管径', '计划长度(m)', '实清长度(m)', '淤泥量(m³)', '处置联单号', '养护班组', '状态', '验收人'],
      rows.map(r => [
        r.orderCode, r.roadSection, FAC_TYPE[r.facilityType] || r.facilityType, r.pipeDn,
        r.planLengthM, r.actualLengthM, r.sludgeM3, r.disposalVoucher || '--', r.teamName,
        (DESILT_ST[r.status] || [r.status])[0], r.verifierName || '--',
      ])
    )
  }

  const submitCreate = () => {
    const planLen = Number(form.planLengthM)
    if (!form.roadSection.trim() || !Number.isFinite(planLen) || planLen <= 0) {
      return toast.err('请填写路段/片区及大于 0 的计划清淤长度')
    }
    run(() => biz.post('/t48-drain-hydro/desilting', {
      plantId: pickPlantId(form.plantId, plantId),
      roadSection: form.roadSection.trim(),
      facilityType: form.facilityType,
      pipeDn: form.pipeDn.trim(),
      planLengthM: planLen,
      teamName: form.teamName.trim(),
      plannedDate: form.plannedDate,
      note: form.note.trim(),
    }), '清淤养护计划已创建').then(r => {
      if (r) { setCreateOpen(false); q.reload(); onChanged() }
    })
  }

  const submitVerify = () => {
    if (!verifyRow) return
    const actLen = Number(vf.actualLengthM)
    const sludge = Number(vf.sludgeM3)
    if (!Number.isFinite(actLen) || actLen <= 0) return toast.err('实清长度必须大于 0 m')
    if (!Number.isFinite(sludge) || sludge < 0 || vf.sludgeM3 === '') return toast.err('请填写有效淤泥量')
    if (!vf.disposalVoucher.trim()) return toast.err('必须填写合规淤泥外运处置联单号')
    if (!vf.verifierName.trim()) return toast.err('验收人姓名不能为空')
    run(() => biz.post(`/t48-drain-hydro/desilting/${verifyRow.id}/verify`, {
      actualLengthM: actLen,
      sludgeM3: sludge,
      disposalVoucher: vf.disposalVoucher.trim(),
      verifierName: vf.verifierName.trim(),
      note: vf.note.trim(),
    }), '清淤养护与淤泥处置联单已验收').then(r => {
      if (r) { setVerifyRow(null); q.reload(); onChanged(); det.reload() }
    })
  }

  const detData = det.data || {}
  const detRec = detData.record || detailRow

  return <Card title="排水管网清淤养护计划与验收台账" icon="pipe" sub="点击行查看量化详情；验收强制核验合规淤泥外运处置联单号" ext={
    <div style={{ display: 'flex', gap: 8 }}>
      <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
      {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建清淤计划</Btn>}
    </div>
  }>
    <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
      <PlantSelect value={plantId} onChange={setPlantId} />
      <Select value={status} onChange={setStatus} all="全部状态" options={[
        { v: 'planned', n: '待实施' }, { v: 'executing', n: '清淤中' }, { v: 'verified', n: '已验收' },
      ]} />
      <Search value={keyword} onChange={setKeyword} placeholder="单号/路段/班组" />
    </FilterBar>
    {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
    <Table loading={q.loading} rows={rows} empty="暂无清淤养护记录" onRow={setDetailRow}
      rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
      columns={[
        { k: 'orderCode', t: '计划单号', w: 165, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.orderCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'roadSection', t: '路段 / 片区' },
        { k: 'facilityType', t: '设施类型', w: 92, r: r => FAC_TYPE[r.facilityType] || '--' },
        { k: 'pipeDn', t: '管径', w: 105, r: r => r.pipeDn || '--' },
        { k: 'planLengthM', t: '计划(m)', w: 88, num: true, r: r => fmtVal(r.planLengthM, 1) },
        { k: 'actualLengthM', t: '实清(m)', w: 88, num: true, r: r => fmtVal(r.actualLengthM, 1) },
        { k: 'sludgeM3', t: '淤泥(m³)', w: 88, num: true, r: r => fmtVal(r.sludgeM3, 1) },
        { k: 'disposalVoucher', t: '外运处置联单号', w: 155, r: r => r.disposalVoucher ? <Tag c="green">{r.disposalVoucher}</Tag> : <span className="biz-muted">--</span> },
        { k: 'status', t: '状态', w: 92, r: r => stTag(DESILT_ST, r.status) },
        { k: 'op', t: '操作', w: 105, fixed: 'right', r: r => <div onClick={e => e.stopPropagation()}>
          {r.status !== 'verified' && canAccept ? (
            <Btn sm kind="ok" onClick={() => {
              setVerifyRow(r)
              setVf({ actualLengthM: r.actualLengthM > 0 ? String(r.actualLengthM) : String(r.planLengthM || ''), sludgeM3: r.sludgeM3 > 0 ? String(r.sludgeM3) : '', disposalVoucher: r.disposalVoucher || '', verifierName: '', note: r.note || '' })
            }}>验收核销</Btn>
          ) : <span className="biz-muted">{r.verifierName || '--'}</span>}
        </div> },
      ]}
    />

    {detailRow && detRec && (
      <Drawer title={`清淤养护详情 · ${detRec.orderCode}`} width={720} onClose={() => setDetailRow(null)}
        sub={detRec.roadSection} ext={stTag(DESILT_ST, detRec.status)}>
        <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 14 }}>
          <Stat k="清淤完成度" v={fmtVal(detData.completePct, 1)} unit="%" icon="target" tone="blue"
            sub={`实清 ${fmtVal(detRec.actualLengthM, 1)} / 计划 ${fmtVal(detRec.planLengthM, 1)} m`} />
          <Stat k="百米产泥强度" v={fmtVal(detData.sludgePer100m, 2)} unit="m³/100m" icon="layers" tone="orange"
            sub={`总清出淤泥 ${fmtVal(detRec.sludgeM3, 1, ' m³')}`} />
          <Stat k="处置联单核验" v={detData.voucherBound ? '已闭环' : '待填报'} icon={detData.voucherBound ? 'checkCircle' : 'alert'}
            tone={detData.voucherBound ? 'green' : 'orange'} sub={detRec.disposalVoucher || '严禁无联单外运'} />
        </div>
        <div className="biz-grid2" style={{ gap: 10, marginBottom: 14 }}>
          <div><span className="biz-muted">所属片区/厂站：</span>{detRec.plantName || '--'}</div>
          <div><span className="biz-muted">设施类型 / 管径：</span>{FAC_TYPE[detRec.facilityType] || '--'} / {detRec.pipeDn || '--'}</div>
          <div><span className="biz-muted">养护班组：</span>{detRec.teamName || '--'}</div>
          <div><span className="biz-muted">计划 / 完工日期：</span>{detRec.plannedDate || '--'} / {detRec.completedDate || '--'}</div>
          <div><span className="biz-muted">外运处置联单号：</span>{detRec.disposalVoucher || '--'}</div>
          <div><span className="biz-muted">验收核销人：</span>{detRec.verifierName || '--'}</div>
        </div>
        <div className="biz-card" style={{ padding: 12, background: '#f8fafc', marginBottom: 14 }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>作业说明与复测结论</div>
          <div>{detRec.note || '暂无备注'}</div>
        </div>
        {detRec.status !== 'verified' && canAccept && (
          <Btn kind="ok" icon="check" onClick={() => {
            setVerifyRow(detRec)
            setVf({ actualLengthM: detRec.actualLengthM > 0 ? String(detRec.actualLengthM) : String(detRec.planLengthM || ''), sludgeM3: detRec.sludgeM3 > 0 ? String(detRec.sludgeM3) : '', disposalVoucher: detRec.disposalVoucher || '', verifierName: '', note: detRec.note || '' })
          }}>办理验收核销</Btn>
        )}
      </Drawer>
    )}

    {createOpen && (
      <Modal title="新建排水清淤养护计划" onClose={() => setCreateOpen(false)} footer={<>
        <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submitCreate}>保存计划</Btn>
      </>}>
        <div className="biz-form">
          <Field label="所属厂站"><PlantSelect value={form.plantId || plantId} onChange={v => setForm(s => ({ ...s, plantId: v }))} all="默认当前厂站" /></Field>
          <Field label="设施类型" req><Select value={form.facilityType} onChange={v => setForm(s => ({ ...s, facilityType: v }))} options={Object.entries(FAC_TYPE).map(([v, n]) => ({ v, n }))} /></Field>
          <Field label="路段 / 片区" req full><Input value={form.roadSection} onChange={v => setForm(s => ({ ...s, roadSection: v }))} placeholder="如：姑苏区干将东路污水干管段" /></Field>
          <Field label="管径"><Input value={form.pipeDn} onChange={v => setForm(s => ({ ...s, pipeDn: v }))} placeholder="如：DN800" /></Field>
          <Field label="计划清淤长度(m)" req><Input type="number" value={form.planLengthM} onChange={v => setForm(s => ({ ...s, planLengthM: v }))} /></Field>
          <Field label="养护班组"><Input value={form.teamName} onChange={v => setForm(s => ({ ...s, teamName: v }))} /></Field>
          <Field label="计划日期"><Input type="date" value={form.plannedDate} onChange={v => setForm(s => ({ ...s, plannedDate: v }))} /></Field>
          <Field label="备注" full><Area value={form.note} onChange={v => setForm(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}

    {verifyRow && (
      <Modal title={`清淤验收 · ${verifyRow.orderCode}`} onClose={() => setVerifyRow(null)} footer={<>
        <Btn onClick={() => setVerifyRow(null)}>取消</Btn>
        <Btn kind="ok" loading={busy} onClick={submitVerify}>确认验收</Btn>
      </>}>
        <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
          验收门禁：必须录入真实实清长度、淤泥量、合规外运处置联单号及验收人姓名。
        </div>
        <div className="biz-form">
          <Field label="实清长度(m)" req><Input type="number" value={vf.actualLengthM} onChange={v => setVf(s => ({ ...s, actualLengthM: v }))} /></Field>
          <Field label="清出淤泥量(m³)" req><Input type="number" value={vf.sludgeM3} onChange={v => setVf(s => ({ ...s, sludgeM3: v }))} /></Field>
          <Field label="淤泥外运处置联单号" req full><Input value={vf.disposalVoucher} onChange={v => setVf(s => ({ ...s, disposalVoucher: v }))} placeholder="如：SZ-SL-202612-0501" /></Field>
          <Field label="验收人姓名" req full><Input value={vf.verifierName} onChange={v => setVf(s => ({ ...s, verifierName: v }))} /></Field>
          <Field label="验收说明" full><Area value={vf.note} onChange={v => setVf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}
  </Card>
}

function ThirdPartyPane({ plantId, setPlantId, canWrite, canAccept, focusId, run, busy, onChanged }) {
  const [stage, setStage] = useState('')
  const [keyword, setKeyword] = useState('')
  const [selected, setSelected] = useState(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [modalMode, setModalMode] = useState('') // approve|guard|checkin|accept|suspend
  const [cf, setCf] = useState({
    plantId: '', projectName: '', constructorOrg: '', affectedPipeDesc: '',
    distanceToPipeM: '', riskLevel: 'high', applicantName: '', note: '',
  })
  const [af, setAf] = useState({
    protSchemeNo: '', briefingRecord: '', approverName: '', guardianName: '',
    settlementMm: '', pipeIntact: true, photoVoucherNo: '', suspendReason: '', note: '',
  })

  const q = useLoad(() => biz.get('/t48-drain-hydro/third-party', { plantId, stage, keyword }), [plantId, stage, keyword])
  const det = useLoad(
    () => selected ? biz.get(`/t48-drain-hydro/third-party/${selected.id}/detail`) : Promise.resolve(null),
    [selected?.id]
  )
  const rows = sortFocusTop(q.data?.list || [], focusId)
  const detData = det.data || {}
  const detRec = detData.record || selected
  const tpLogs = detData.logs || []

  const settlementChartOpt = useMemo(() => {
    if (!tpLogs.length) return null
    return {
      legend: { top: 0, left: 'center' },
      grid: { left: 52, right: 26, top: 44, bottom: 38 },
      xAxis: {
        type: 'category',
        data: tpLogs.map(lg => (lg.checkinDate || '').slice(5)),
        axisLabel: { interval: 0, fontSize: 10 },
      },
      yAxis: { type: 'value', name: '沉降(mm)', max: v => Math.max(24, Math.ceil(v.max + 4)) },
      series: [
        {
          name: '实测管线沉降(mm)', type: 'line', smooth: true,
          symbolSize: 8,
          data: tpLogs.map(lg => ({
            value: lg.settlementMm,
            itemStyle: { color: lg.settlementMm > 20 ? '#ef4444' : lg.settlementMm >= 15 ? '#f59e0b' : '#1677ff' },
          })),
          lineStyle: { color: '#1677ff', width: 2.5 },
          areaStyle: { color: 'rgba(22,119,255,0.08)' },
          markLine: {
            silent: true,
            symbol: 'none',
            lineStyle: { color: '#ef4444', type: 'dashed', width: 2 },
            label: { formatter: '安全红线 20mm', color: '#ef4444', position: 'insideEndTop' },
            data: [{ yAxis: 20 }],
          },
        },
      ],
    }
  }, [tpLogs])

  const handleExport = () => {
    exportCsv(
      `第三方施工保护台账_${today()}.csv`,
      ['保护单号', '工程名称', '施工单位', '净距(m)', '风险等级', '保护方案号', '监护人', '签到次数', '最新沉降(mm)', '阶段', '联动工单'],
      rows.map(r => [
        r.protCode, r.projectName, r.constructorOrg, r.distanceToPipeM,
        (RISK_ST[r.riskLevel] || [r.riskLevel])[0], r.protSchemeNo || '--',
        r.guardianName || '--', r.checkinCount, r.settlementMm,
        (PROT_ST[r.stage] || [r.stage])[0], r.workOrderCode || '--',
      ])
    )
  }

  const submitCreate = () => {
    if (!cf.projectName.trim() || !cf.constructorOrg.trim() || !cf.affectedPipeDesc.trim()) {
      return toast.err('工程名称、施工单位和受影响管线说明必填')
    }
    run(() => biz.post('/t48-drain-hydro/third-party', {
      plantId: pickPlantId(cf.plantId, plantId),
      projectName: cf.projectName.trim(),
      constructorOrg: cf.constructorOrg.trim(),
      affectedPipeDesc: cf.affectedPipeDesc.trim(),
      distanceToPipeM: Number(cf.distanceToPipeM),
      riskLevel: cf.riskLevel,
      applicantName: cf.applicantName.trim(),
      note: cf.note.trim(),
    }), '第三方施工保护已申报').then(r => {
      if (r) { setCreateOpen(false); q.reload(); onChanged() }
    })
  }

  const openAction = (row, mode) => {
    setSelected(row)
    setModalMode(mode)
    setAf({
      protSchemeNo: row.protSchemeNo || '',
      briefingRecord: row.briefingRecord || '',
      approverName: '',
      guardianName: row.guardianName || '',
      settlementMm: row.settlementMm > 0 ? String(row.settlementMm) : '',
      pipeIntact: true,
      photoVoucherNo: '',
      suspendReason: '',
      note: '',
    })
  }

  const submitAction = () => {
    if (!selected) return
    const base = `/t48-drain-hydro/third-party/${selected.id}`
    let req
    let okMsg
    if (modalMode === 'approve') {
      if (!af.protSchemeNo.trim() || !af.briefingRecord.trim()) return toast.err('方案编号与交底记录必填')
      req = () => biz.post(`${base}/approve-scheme`, {
        protSchemeNo: af.protSchemeNo.trim(),
        briefingRecord: af.briefingRecord.trim(),
        approverName: af.approverName.trim(),
        note: af.note.trim(),
      })
      okMsg = '保护方案已审批通过'
    } else if (modalMode === 'guard') {
      if (!af.guardianName.trim()) return toast.err('旁站监护人姓名必填')
      req = () => biz.post(`${base}/start-guard`, { guardianName: af.guardianName.trim(), note: af.note.trim() })
      okMsg = '已登记进场旁站监护'
    } else if (modalMode === 'checkin') {
      const body = {
        guardianName: af.guardianName.trim(),
        pipeIntact: af.pipeIntact,
        photoVoucherNo: af.photoVoucherNo.trim(),
        findingNote: af.note.trim(),
      }
      if (af.settlementMm !== '') {
        const mm = Number(af.settlementMm)
        if (!Number.isFinite(mm) || mm < 0) return toast.err('请填写有效管线沉降量(mm)')
        body.settlementMm = mm
      }
      req = () => biz.post(`${base}/checkin`, body)
      okMsg = '旁站签到与沉降监测日志已录入'
    } else if (modalMode === 'accept') {
      const mm = Number(af.settlementMm)
      if (af.settlementMm === '' || !Number.isFinite(mm) || mm < 0) return toast.err('请填写有效沉降量(mm)')
      req = () => biz.post(`${base}/accept`, { settlementMm: mm, note: af.note.trim() })
      okMsg = '完工复测验收通过'
    } else if (modalMode === 'suspend') {
      if (!af.suspendReason.trim()) return toast.err('停工原因必填')
      req = () => biz.post(`${base}/suspend`, { suspendReason: af.suspendReason.trim(), createWorkOrder: true })
      okMsg = '已责令停工并生成巡查执法工单'
    }
    if (!req) return
    run(req, okMsg).then(r => {
      if (r) {
        if (r.overLimit) {
          toast.err(r.warning || '实测管线沉降超过 20.0mm 安全红线，请立即责令停工整改！')
        }
        setModalMode('')
        const updated = r.record || r
        setSelected(updated)
        q.reload()
        det.reload()
        onChanged()
      }
    })
  }

  return <Card title="第三方施工保护四步受控审批" icon="shield" sub="点击行打开抽屉查看沉降观测曲线与历次旁站签到子表" ext={
    <div style={{ display: 'flex', gap: 8 }}>
      <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
      {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>申报施工保护</Btn>}
    </div>
  }>
    <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
      <PlantSelect value={plantId} onChange={setPlantId} />
      <Select value={stage} onChange={setStage} all="全部阶段" options={Object.entries(PROT_ST).map(([v, x]) => ({ v, n: x[0] }))} />
      <Search value={keyword} onChange={setKeyword} placeholder="单号/工程名/施工单位" />
    </FilterBar>
    {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
    <Table loading={q.loading} rows={rows} empty="暂无第三方施工保护单" onRow={setSelected}
      rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
      columns={[
        { k: 'protCode', t: '保护单号', w: 160, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.protCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'projectName', t: '工程名称' },
        { k: 'constructorOrg', t: '施工单位', w: 170 },
        { k: 'distanceToPipeM', t: '净距(m)', w: 80, num: true, r: r => fmtVal(r.distanceToPipeM, 1) },
        { k: 'riskLevel', t: '风险', w: 82, r: r => stTag(RISK_ST, r.riskLevel) },
        { k: 'checkinCount', t: '签到(次)', w: 82, num: true, r: r => fmtVal(r.checkinCount, 0) },
        {
          k: 'settlementMm', t: '最新沉降(mm)', w: 112, num: true,
          r: r => r.settlementMm > 0 ? <Tag c={r.settlementMm > 20 ? 'red' : r.settlementMm >= 15 ? 'orange' : 'green'}>{fmtVal(r.settlementMm, 1)}</Tag> : '--',
        },
        { k: 'stage', t: '当前阶段', w: 112, r: r => stTag(PROT_ST, r.stage) },
        { k: 'op', t: '快捷处置', w: 185, fixed: 'right', r: r => (
          <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
            {r.stage === 'reported' && canAccept && <Btn sm kind="pri" onClick={() => openAction(r, 'approve')}>审批方案</Btn>}
            {r.stage === 'scheme_approved' && canWrite && <Btn sm kind="pri" onClick={() => openAction(r, 'guard')}>进场监护</Btn>}
            {r.stage === 'guardian_on_site' && canWrite && <Btn sm onClick={() => openAction(r, 'checkin')}>签到测沉降</Btn>}
            {r.stage === 'guardian_on_site' && canAccept && <Btn sm kind="ok" onClick={() => openAction(r, 'accept')}>验收</Btn>}
            {r.stage !== 'accepted' && r.stage !== 'suspended' && canAccept && <Btn sm kind="danger" icon="flag" onClick={() => openAction(r, 'suspend')}>停工</Btn>}
          </div>
        ) },
      ]}
    />

    {selected && !modalMode && detRec && (
      <Drawer title={`第三方施工保护详情 · ${detRec.protCode}`} width={800} onClose={() => setSelected(null)}
        sub={`${detRec.projectName} · ${detRec.constructorOrg}`}
        ext={stTag(PROT_ST, detRec.stage)}>
        <div style={{ marginBottom: 16 }}>
          <Steps items={PROT_STEPS} cur={protStepIndex(detRec.stage)} finished={detRec.stage === 'accepted'} />
        </div>
        {detRec.stage === 'suspended' && (
          <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
            <b>已责令停工整改：</b>{detRec.suspendReason || '--'}
            {detRec.workOrderCode && <span style={{ marginLeft: 8 }}>（联动执法工单：{detRec.workOrderCode}）</span>}
          </div>
        )}
        {detData.overLimitCount > 0 && detRec.stage !== 'suspended' && (
          <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
            <BizIcon n="alert" s={14} c="#ef4444" /> 监测历史存在 {detData.overLimitCount} 次超过 20.0mm 安全红线记录，请立即核查停工整改！
          </div>
        )}
        <div className="biz-grid2" style={{ gap: 10, marginBottom: 14 }}>
          <div><span className="biz-muted">受影响管线：</span>{detRec.affectedPipeDesc || '--'}</div>
          <div><span className="biz-muted">距管线净距：</span>{fmtVal(detRec.distanceToPipeM, 2, ' m')}</div>
          <div><span className="biz-muted">保护方案编号：</span>{detRec.protSchemeNo || '--'}</div>
          <div><span className="biz-muted">申报 / 审批人：</span>{detRec.applicantName || '--'} / {detRec.approverName || '--'}</div>
          <div><span className="biz-muted">旁站监护人：</span>{detRec.guardianName || '--'}</div>
          <div><span className="biz-muted">历史最大沉降：</span>{fmtVal(detData.maxSettlement, 1, ' mm')}（红线 20.0 mm）</div>
        </div>
        <div className="biz-card" style={{ padding: 12, background: '#f8fafc', marginBottom: 14 }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>管线现场交底确认记录</div>
          <div>{detRec.briefingRecord || '尚未完成交底记录'}</div>
        </div>

        <Card title="管线沉降观测趋势（含 20mm 安全红线预警）" icon="trendUp" style={{ marginBottom: 14 }}
          sub={`累计签到 ${fmtVal(detRec.checkinCount, 0)} 次 · 最新沉降 ${fmtVal(detRec.settlementMm, 1, ' mm')}`}>
          {settlementChartOpt ? <BizChart option={settlementChartOpt} height={210} /> : <div className="biz-muted">暂无沉降监测点位记录</div>}
        </Card>

        <Card title="历次旁站监护签到与管线沉降日志" icon="list" style={{ marginBottom: 14 }} ext={
          detRec.stage === 'guardian_on_site' && canWrite
            ? <Btn sm kind="pri" icon="plus" onClick={() => openAction(detRec, 'checkin')}>登记旁站签到与沉降测值</Btn>
            : null
        }>
          <Table loading={det.loading} rows={tpLogs} empty="暂无旁站监护签到日志"
            columns={[
              { k: 'logCode', t: '日志编号', w: 140 },
              { k: 'checkinDate', t: '监测时间', w: 135 },
              { k: 'guardianName', t: '监护人', w: 80 },
              {
                k: 'settlementMm', t: '沉降(mm)', w: 92, num: true,
                r: r => <Tag c={r.settlementMm > 20 ? 'red' : r.settlementMm >= 15 ? 'orange' : 'green'}>{fmtVal(r.settlementMm, 1)}</Tag>,
              },
              { k: 'pipeIntact', t: '外观/CCTV', w: 92, r: r => r.pipeIntact ? <Tag c="green">完好</Tag> : <Tag c="red">异常</Tag> },
              { k: 'photoVoucherNo', t: '影像编号', w: 108, r: r => r.photoVoucherNo || '--' },
              { k: 'findingNote', t: '巡查发现与处置备注' },
            ]}
          />
        </Card>

        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
          {detRec.stage === 'reported' && canAccept && <Btn kind="pri" onClick={() => openAction(detRec, 'approve')}>审批保护方案</Btn>}
          {detRec.stage === 'scheme_approved' && canWrite && <Btn kind="pri" onClick={() => openAction(detRec, 'guard')}>登记进场监护</Btn>}
          {detRec.stage === 'guardian_on_site' && canWrite && <Btn kind="pri" icon="check" onClick={() => openAction(detRec, 'checkin')}>登记旁站签到与沉降测值</Btn>}
          {detRec.stage === 'guardian_on_site' && canAccept && <Btn kind="ok" onClick={() => openAction(detRec, 'accept')}>完工复测验收</Btn>}
          {detRec.stage !== 'accepted' && detRec.stage !== 'suspended' && canAccept && <Btn kind="danger" icon="flag" onClick={() => openAction(detRec, 'suspend')}>责令停工整改</Btn>}
        </div>
      </Drawer>
    )}

    {createOpen && (
      <Modal title="申报第三方施工保护" onClose={() => setCreateOpen(false)} footer={<>
        <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={submitCreate}>提交申报</Btn>
      </>}>
        <div className="biz-form">
          <Field label="所属厂站"><PlantSelect value={cf.plantId || plantId} onChange={v => setCf(s => ({ ...s, plantId: v }))} all="默认当前厂站" /></Field>
          <Field label="风险等级"><Select value={cf.riskLevel} onChange={v => setCf(s => ({ ...s, riskLevel: v }))} options={Object.entries(RISK_ST).map(([v, x]) => ({ v, n: x[0] }))} /></Field>
          <Field label="工程名称" req full><Input value={cf.projectName} onChange={v => setCf(s => ({ ...s, projectName: v }))} /></Field>
          <Field label="施工单位" req full><Input value={cf.constructorOrg} onChange={v => setCf(s => ({ ...s, constructorOrg: v }))} /></Field>
          <Field label="受影响管线说明" req full><Input value={cf.affectedPipeDesc} onChange={v => setCf(s => ({ ...s, affectedPipeDesc: v }))} placeholder="管径、埋深及相对位置" /></Field>
          <Field label="距管线净距(m)"><Input type="number" value={cf.distanceToPipeM} onChange={v => setCf(s => ({ ...s, distanceToPipeM: v }))} /></Field>
          <Field label="申报人"><Input value={cf.applicantName} onChange={v => setCf(s => ({ ...s, applicantName: v }))} placeholder="默认当前登录人" /></Field>
        </div>
      </Modal>
    )}

    {modalMode && selected && (
      <Modal title={{
        approve: '审批保护方案（禁同人审批）',
        guard: '登记进场旁站监护',
        checkin: '登记旁站签到与沉降测值（自动同步主表）',
        accept: '完工复测验收（限沉降 ≤ 20mm）',
        suspend: '责令停工整改（联动生成巡查工单）',
      }[modalMode]} onClose={() => setModalMode('')} footer={<>
        <Btn onClick={() => setModalMode('')}>取消</Btn>
        <Btn kind={modalMode === 'suspend' ? 'danger' : modalMode === 'accept' ? 'ok' : 'pri'} loading={busy} onClick={submitAction}>确认提交</Btn>
      </>}>
        <div className="biz-form">
          {modalMode === 'approve' && <>
            <Field label="保护方案编号" req full><Input value={af.protSchemeNo} onChange={v => setAf(s => ({ ...s, protSchemeNo: v }))} placeholder="如：BH-2026-GS021" /></Field>
            <Field label="现场交底确认记录" req full><Area value={af.briefingRecord} onChange={v => setAf(s => ({ ...s, briefingRecord: v }))} rows={3} /></Field>
            <Field label="审批人姓名" full hint={`不得与申报人「${selected.applicantName}」为同一人`}><Input value={af.approverName} onChange={v => setAf(s => ({ ...s, approverName: v }))} placeholder="默认当前登录人" /></Field>
          </>}
          {modalMode === 'guard' && <>
            <Field label="现场旁站监护人" req full><Input value={af.guardianName} onChange={v => setAf(s => ({ ...s, guardianName: v }))} /></Field>
            <Field label="备注" full><Area value={af.note} onChange={v => setAf(s => ({ ...s, note: v }))} rows={2} /></Field>
          </>}
          {modalMode === 'checkin' && <>
            <div className="biz-full biz-alert biz-warn">提交后将写入旁站日志子表并自动刷新主表签到次数与最新沉降值；若沉降 &gt; 20.0mm 将返回超限告警！</div>
            <Field label="旁站监护人"><Input value={af.guardianName} onChange={v => setAf(s => ({ ...s, guardianName: v }))} placeholder={selected.guardianName || ''} /></Field>
            <Field label="实测管线沉降(mm)"><Input type="number" step="0.1" value={af.settlementMm} onChange={v => setAf(s => ({ ...s, settlementMm: v }))} placeholder="如：10.5" /></Field>
            <Field label="现场影像编号"><Input value={af.photoVoucherNo} onChange={v => setAf(s => ({ ...s, photoVoucherNo: v }))} placeholder="如：IMG-TP1-05" /></Field>
            <div style={{ display: 'flex', alignItems: 'center', paddingTop: 22 }}>
              <Check checked={af.pipeIntact} onChange={v => setAf(s => ({ ...s, pipeIntact: v }))}>管线外观 / CCTV 复核完好</Check>
            </div>
            <Field label="旁站巡查发现" full><Area value={af.note} onChange={v => setAf(s => ({ ...s, note: v }))} rows={2} placeholder="记录支护、降水及管周土体变化情况" /></Field>
          </>}
          {modalMode === 'accept' && <>
            <div className="biz-full biz-alert biz-warn">当前累计签到：{fmtVal(selected.checkinCount, 0, ' 次')}；沉降超 20mm 系统将硬拦截禁止验收。</div>
            <Field label="完工复测沉降量(mm)" req full><Input type="number" value={af.settlementMm} onChange={v => setAf(s => ({ ...s, settlementMm: v }))} /></Field>
            <Field label="验收备注" full><Area value={af.note} onChange={v => setAf(s => ({ ...s, note: v }))} rows={2} /></Field>
          </>}
          {modalMode === 'suspend' && <>
            <div className="biz-full biz-alert biz-err">提交后将置为停工红牌状态，并在事务内自动创建巡查执法工单。</div>
            <Field label="责令停工原因" req full><Area value={af.suspendReason} onChange={v => setAf(s => ({ ...s, suspendReason: v }))} rows={3} /></Field>
          </>}
        </div>
      </Modal>
    )}
  </Card>
}

function MisconnPane({ plantId, setPlantId, canWrite, canAccept, focusId, run, busy, onChanged }) {
  const [status, setStatus] = useState('')
  const [keyword, setKeyword] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [verifyRow, setVerifyRow] = useState(null)
  const [rectifyRow, setRectifyRow] = useState(null)
  const [detailRow, setDetailRow] = useState(null)
  const [cf, setCf] = useState({
    plantId: '', districtName: '姑苏区', addressDesc: '', misconnType: 'sewage_to_rain',
    sourceUnit: '', estLeakM3D: '', estCodReduceKgD: '', note: '',
  })
  const [rf, setRf] = useState({ designPlan: '', rectifyUnit: '', note: '' })
  const [vf, setVf] = useState({ waterTestPassed: false, verifierName: '', note: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/misconnections', { plantId, status, keyword }), [plantId, status, keyword])
  const det = useLoad(
    () => detailRow ? biz.get(`/t48-drain-hydro/misconnections/${detailRow.id}/detail`) : Promise.resolve(null),
    [detailRow?.id]
  )
  const rows = sortFocusTop(q.data?.list || [], focusId)
  const detData = det.data || {}
  const detRec = detData.record || detailRow

  const handleExport = () => {
    exportCsv(
      `雨污混错接排查改造台账_${today()}.csv`,
      ['编号', '行政区', '位置', '类型', '涉事单位', '日错接量(m³/d)', '日削减COD(kg/d)', '通水试验', '状态', '验收人'],
      rows.map(r => [
        r.caseCode, r.districtName, r.addressDesc, MISCONN_TYPE[r.misconnType] || r.misconnType,
        r.sourceUnit, r.estLeakM3D, r.estCodReduceKgD, r.waterTestPassed ? '合格' : '未通过',
        (MISCONN_ST[r.status] || [r.status])[0], r.verifierName || '--',
      ])
    )
  }

  return <Card title="雨污混错接排查溯源与工程改造闭环" icon="drop" sub="点击行查看年削减效益；须完成通水/闭水试验合格方可销号" ext={
    <div style={{ display: 'flex', gap: 8 }}>
      <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
      {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>登记混错接</Btn>}
    </div>
  }>
    <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
      <PlantSelect value={plantId} onChange={setPlantId} />
      <Select value={status} onChange={setStatus} all="全部状态" options={Object.entries(MISCONN_ST).map(([v, x]) => ({ v, n: x[0] }))} />
      <Search value={keyword} onChange={setKeyword} placeholder="编号/位置/涉事单位" />
    </FilterBar>
    {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
    <Table loading={q.loading} rows={rows} empty="暂无雨污混错接记录" onRow={setDetailRow}
      rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
      columns={[
        { k: 'caseCode', t: '案件编号', w: 160, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.caseCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
        { k: 'districtName', t: '区域', w: 90 },
        { k: 'addressDesc', t: '位置描述' },
        { k: 'misconnType', t: '类型', w: 96, r: r => <Tag c={r.misconnType === 'illegal_direct' ? 'red' : 'orange'}>{MISCONN_TYPE[r.misconnType] || '--'}</Tag> },
        { k: 'sourceUnit', t: '涉事单位', w: 155 },
        { k: 'estCodReduceKgD', t: 'COD削减(kg/d)', w: 118, num: true, r: r => fmtVal(r.estCodReduceKgD, 1) },
        { k: 'waterTestPassed', t: '通水试验', w: 90, r: r => r.waterTestPassed ? <Tag c="green">合格</Tag> : <Tag c="gray">未验</Tag> },
        { k: 'status', t: '状态', w: 88, r: r => stTag(MISCONN_ST, r.status) },
        { k: 'op', t: '操作', w: 115, fixed: 'right', r: r => <div onClick={e => e.stopPropagation()}>
          {r.status === 'found' && canWrite && <Btn sm kind="pri" onClick={() => { setRectifyRow(r); setRf({ designPlan: r.designPlan || '', rectifyUnit: r.rectifyUnit || '', note: r.note || '' }) }}>启动改造</Btn>}
          {r.status === 'rectifying' && canAccept && <Btn sm kind="ok" onClick={() => { setVerifyRow(r); setVf({ waterTestPassed: !!r.waterTestPassed, verifierName: '', note: r.note || '' }) }}>验收销号</Btn>}
          {r.status === 'verified' && <span className="biz-muted">{r.verifierName || '--'}</span>}
        </div> },
      ]}
    />

    {detailRow && detRec && (
      <Drawer title={`雨污混错接溯源详情 · ${detRec.caseCode}`} width={720} onClose={() => setDetailRow(null)}
        sub={`${detRec.districtName} · ${detRec.sourceUnit}`} ext={stTag(MISCONN_ST, detRec.status)}>
        <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 14 }}>
          <Stat k="年化错接水量削减" v={fmtVal(detData.annualLeakM3, 0)} unit="m³/年" icon="drop" tone="blue"
            sub={`日错接量 ${fmtVal(detRec.estLeakM3D, 1, ' m³/d')}`} />
          <Stat k="年化 COD 减排" v={fmtVal(detData.annualCodReduceT, 2)} unit="t/年" icon="leaf" tone="green"
            sub={`日削减 ${fmtVal(detRec.estCodReduceKgD, 1, ' kg/d')}`} />
          <Stat k="通水/闭水试验" v={detRec.waterTestPassed ? '检测合格' : '尚未通过'} icon={detRec.waterTestPassed ? 'checkCircle' : 'clock'}
            tone={detRec.waterTestPassed ? 'green' : 'orange'} sub="销号必填硬门禁" />
        </div>
        <div className="biz-grid2" style={{ gap: 10, marginBottom: 14 }}>
          <div><span className="biz-muted">问题位置：</span>{detRec.addressDesc || '--'}</div>
          <div><span className="biz-muted">混错接类型：</span>{MISCONN_TYPE[detRec.misconnType] || '--'}</div>
          <div><span className="biz-muted">涉事单位：</span>{detRec.sourceUnit || '--'}</div>
          <div><span className="biz-muted">施工改造单位：</span>{detRec.rectifyUnit || '--'}</div>
          <div><span className="biz-muted">验收销号人：</span>{detRec.verifierName || '--'}</div>
          <div><span className="biz-muted">所属厂站：</span>{detRec.plantName || '--'}</div>
        </div>
        <div className="biz-card" style={{ padding: 12, background: '#f8fafc', marginBottom: 12 }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>工程改造设计方案</div>
          <div>{detRec.designPlan || '尚未编制改造方案'}</div>
        </div>
        <div className="biz-card" style={{ padding: 12, background: '#f8fafc' }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>排查溯源与复核记录</div>
          <div>{detRec.note || '暂无备注'}</div>
        </div>
      </Drawer>
    )}

    {createOpen && (
      <Modal title="登记雨污混错接排查记录" onClose={() => setCreateOpen(false)} footer={<>
        <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          if (!cf.addressDesc.trim() || !cf.sourceUnit.trim()) return toast.err('位置描述与涉事单位必填')
          run(() => biz.post('/t48-drain-hydro/misconnections', {
            plantId: pickPlantId(cf.plantId, plantId),
            districtName: cf.districtName.trim(),
            addressDesc: cf.addressDesc.trim(),
            misconnType: cf.misconnType,
            sourceUnit: cf.sourceUnit.trim(),
            estLeakM3D: Number(cf.estLeakM3D),
            estCodReduceKgD: Number(cf.estCodReduceKgD),
            note: cf.note.trim(),
          }), '混错接问题已登记').then(r => { if (r) { setCreateOpen(false); q.reload(); onChanged() } })
        }}>保存</Btn>
      </>}>
        <div className="biz-form">
          <Field label="所属厂站"><PlantSelect value={cf.plantId || plantId} onChange={v => setCf(s => ({ ...s, plantId: v }))} all="默认当前厂站" /></Field>
          <Field label="混错接类型" req><Select value={cf.misconnType} onChange={v => setCf(s => ({ ...s, misconnType: v }))} options={Object.entries(MISCONN_TYPE).map(([v, n]) => ({ v, n }))} /></Field>
          <Field label="行政区"><Input value={cf.districtName} onChange={v => setCf(s => ({ ...s, districtName: v }))} /></Field>
          <Field label="涉事单位" req><Input value={cf.sourceUnit} onChange={v => setCf(s => ({ ...s, sourceUnit: v }))} /></Field>
          <Field label="位置描述" req full><Input value={cf.addressDesc} onChange={v => setCf(s => ({ ...s, addressDesc: v }))} /></Field>
          <Field label="日错接水量(m³/d)"><Input type="number" value={cf.estLeakM3D} onChange={v => setCf(s => ({ ...s, estLeakM3D: v }))} /></Field>
          <Field label="日削减COD(kg/d)"><Input type="number" value={cf.estCodReduceKgD} onChange={v => setCf(s => ({ ...s, estCodReduceKgD: v }))} /></Field>
        </div>
      </Modal>
    )}

    {rectifyRow && (
      <Modal title={`启动改造 · ${rectifyRow.caseCode}`} onClose={() => setRectifyRow(null)} footer={<>
        <Btn onClick={() => setRectifyRow(null)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => run(() => biz.post(`/t48-drain-hydro/misconnections/${rectifyRow.id}/start-rectify`, rf), '已启动工程改造').then(r => { if (r) { setRectifyRow(null); q.reload(); onChanged() } })}>确认启动</Btn>
      </>}>
        <div className="biz-form">
          <Field label="改造方案" full><Area value={rf.designPlan} onChange={v => setRf(s => ({ ...s, designPlan: v }))} rows={3} /></Field>
          <Field label="施工改造单位" full><Input value={rf.rectifyUnit} onChange={v => setRf(s => ({ ...s, rectifyUnit: v }))} /></Field>
        </div>
      </Modal>
    )}

    {verifyRow && (
      <Modal title={`混错接销号验收 · ${verifyRow.caseCode}`} onClose={() => setVerifyRow(null)} footer={<>
        <Btn onClick={() => setVerifyRow(null)}>取消</Btn>
        <Btn kind="ok" loading={busy} onClick={() => {
          if (!vf.waterTestPassed) return toast.err('必须勾选通水/闭水试验合格方可销号')
          if (!vf.verifierName.trim()) return toast.err('验收人姓名不能为空')
          run(() => biz.post(`/t48-drain-hydro/misconnections/${verifyRow.id}/verify`, vf), '已完成验收销号').then(r => { if (r) { setVerifyRow(null); q.reload(); onChanged() } })
        }}>确认销号</Btn>
      </>}>
        <div className="biz-form">
          <div className="biz-full">
            <Check checked={vf.waterTestPassed} onChange={v => setVf(s => ({ ...s, waterTestPassed: v }))}>
              已完成通水 / 闭水试验且检测合格（必填硬门禁）
            </Check>
          </div>
          <Field label="验收人姓名" req full><Input value={vf.verifierName} onChange={v => setVf(s => ({ ...s, verifierName: v }))} /></Field>
          <Field label="复核备注" full><Area value={vf.note} onChange={v => setVf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}
  </Card>
}

function StorageRiverPane({ plantId, setPlantId, canWrite, focusId, run, busy, onChanged }) {
  const [kind, setKind] = useState('')
  const [modeRow, setModeRow] = useState(null)
  const [sampleRow, setSampleRow] = useState(null)
  const [detailRow, setDetailRow] = useState(null)
  const [mf, setMf] = useState({ storageMode: 'post_drain_flush', currentVolM3: '', flushCompleted: false, note: '' })
  const [sf, setSf] = useState({ transparencyCm: '', doMgL: '', nh3nMgL: '', orpMv: '', note: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/storage-rivers', { plantId, recordKind: kind }), [plantId, kind])
  const det = useLoad(
    () => detailRow ? biz.get(`/t48-drain-hydro/storage-rivers/${detailRow.id}/detail`) : Promise.resolve(null),
    [detailRow?.id]
  )
  const rows = sortFocusTop(q.data?.list || [], focusId)
  const tanks = rows.filter(r => r.recordKind === 'storage_tank')
  const rivers = rows.filter(r => r.recordKind === 'black_odorous_river')
  const detData = det.data || {}
  const detRec = detData.record || detailRow

  const handleExport = () => {
    exportCsv(
      `调蓄池与黑臭水体台账_${today()}.csv`,
      ['编码', '类型', '名称', '有效容积(m³)', '当前蓄水(m³)', '模式', '透明度(cm)', 'DO(mg/L)', '氨氮(mg/L)', 'ORP(mV)', '黑臭等级'],
      rows.map(r => [
        r.recordCode, r.recordKind === 'storage_tank' ? '调蓄池' : '河道断面', r.assetName,
        r.recordKind === 'storage_tank' ? r.designVolM3 : '--',
        r.recordKind === 'storage_tank' ? r.currentVolM3 : '--',
        r.recordKind === 'storage_tank' ? (STORAGE_MODE[r.storageMode] || [r.storageMode])[0] : '--',
        r.recordKind === 'black_odorous_river' ? r.transparencyCm : '--',
        r.recordKind === 'black_odorous_river' ? r.doMgL : '--',
        r.recordKind === 'black_odorous_river' ? r.nh3nMgL : '--',
        r.recordKind === 'black_odorous_river' ? r.orpMv : '--',
        r.recordKind === 'black_odorous_river' ? (BO_GRADE[r.blackOdorGrade] || [r.blackOdorGrade])[0] : '--',
      ])
    )
  }

  return <>
    <FilterBar right={<div style={{ display: 'flex', gap: 8 }}>
      <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
      <Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>
    </div>}>
      <PlantSelect value={plantId} onChange={setPlantId} />
      <Select value={kind} onChange={setKind} all="全部类型" options={[
        { v: 'storage_tank', n: '初期雨水调蓄池' }, { v: 'black_odorous_river', n: '黑臭水体监测断面' },
      ]} />
    </FilterBar>

    {(kind === '' || kind === 'storage_tank') && (
      <Card title="调蓄池三态运行调度台账" icon="layers" sub="点击行查看库容占比与三态切换安全锁规则；切回待命须余水 ≤ 5%" style={{ marginBottom: 12 }}>
        <Table loading={q.loading} rows={tanks} empty="暂无调蓄池记录" onRow={setDetailRow}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          columns={[
            { k: 'recordCode', t: '设施编号', w: 155, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.recordCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'assetName', t: '调蓄池名称' },
            { k: 'designVolM3', t: '有效容积(m³)', w: 115, num: true, r: r => fmtVal(r.designVolM3, 0) },
            { k: 'currentVolM3', t: '当前蓄水(m³)', w: 115, num: true, r: r => fmtVal(r.currentVolM3, 0) },
            { k: 'ratio', t: '库容占比', w: 96, num: true, r: r => r.designVolM3 > 0 ? `${fmtN(r.currentVolM3 * 100 / r.designVolM3, 1)}%` : '--' },
            { k: 'flushCompleted', t: '雨后冲洗', w: 90, r: r => r.flushCompleted ? <Tag c="green">已完成</Tag> : <Tag c="orange">未完成</Tag> },
            { k: 'storageMode', t: '当前模式', w: 125, r: r => stTag(STORAGE_MODE, r.storageMode) },
            { k: 'op', t: '操作', w: 100, fixed: 'right', r: r => <div onClick={e => e.stopPropagation()}>
              {canWrite ? (
                <Btn sm kind="pri" onClick={() => {
                  setModeRow(r)
                  setMf({ storageMode: r.storageMode, currentVolM3: String(r.currentVolM3), flushCompleted: !!r.flushCompleted, note: '' })
                }}>切换模式</Btn>
              ) : <span className="biz-muted">--</span>}
            </div> },
          ]}
        />
      </Card>
    )}

    {(kind === '' || kind === 'black_odorous_river') && (
      <Card title="城市黑臭水体长制久清监测评估" icon="wave" sub="点击行对照住建部《城市黑臭水体整治工作指南》四项国标阈值明细">
        <Table loading={q.loading} rows={rivers} empty="暂无黑臭水体监测断面" onRow={setDetailRow}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          columns={[
            { k: 'recordCode', t: '断面编号', w: 155, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.recordCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'assetName', t: '河道监测断面' },
            { k: 'transparencyCm', t: '透明度(cm)', w: 102, num: true, r: r => fmtVal(r.transparencyCm, 1) },
            { k: 'doMgL', t: 'DO(mg/L)', w: 92, num: true, r: r => fmtVal(r.doMgL, 2) },
            { k: 'nh3nMgL', t: '氨氮(mg/L)', w: 100, num: true, r: r => fmtVal(r.nh3nMgL, 2) },
            { k: 'orpMv', t: 'ORP(mV)', w: 92, num: true, r: r => fmtVal(r.orpMv, 0) },
            { k: 'blackOdorGrade', t: '黑臭等级', w: 108, r: r => stTag(BO_GRADE, r.blackOdorGrade) },
            { k: 'sampleDate', t: '采样日期', w: 105, r: r => r.sampleDate || '--' },
            { k: 'op', t: '操作', w: 100, fixed: 'right', r: r => <div onClick={e => e.stopPropagation()}>
              {canWrite ? (
                <Btn sm kind="pri" onClick={() => {
                  setSampleRow(r)
                  setSf({ transparencyCm: String(r.transparencyCm), doMgL: String(r.doMgL), nh3nMgL: String(r.nh3nMgL), orpMv: String(r.orpMv), note: '' })
                }}>录入采样</Btn>
              ) : <span className="biz-muted">--</span>}
            </div> },
          ]}
        />
      </Card>
    )}

    {detailRow && detRec && (
      <Drawer width={760} onClose={() => setDetailRow(null)}
        title={detRec.recordKind === 'storage_tank' ? `调蓄池详情与三态安全锁 · ${detRec.recordCode}` : `黑臭水体国标阈值核验 · ${detRec.recordCode}`}
        sub={detRec.assetName}
        ext={detRec.recordKind === 'storage_tank' ? stTag(STORAGE_MODE, detRec.storageMode) : stTag(BO_GRADE, detRec.blackOdorGrade)}>
        {detRec.recordKind === 'storage_tank' ? <>
          <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 14 }}>
            <Stat k="当前库容占比" v={fmtVal(detData.fillRatioPct, 1)} unit="%" icon="layers"
              tone={detData.fillRatioPct > 70 ? 'red' : detData.fillRatioPct > 5 ? 'orange' : 'green'}
              sub={`当前 ${fmtVal(detRec.currentVolM3, 0)} / ${fmtVal(detRec.designVolM3, 0)} m³`} />
            <Stat k="可用调蓄余量" v={fmtVal(detData.remainCapM3, 0)} unit="m³" icon="drop" tone="blue"
              sub={`待命上限(5%) ${fmtVal(detData.emptyLimitM3, 0, ' m³')}`} />
            <Stat k="雨后冲洗状态" v={detRec.flushCompleted ? '已完成' : '待冲洗'} icon={detRec.flushCompleted ? 'checkCircle' : 'alert'}
              tone={detRec.flushCompleted ? 'green' : 'orange'} sub={`最近调度：${detRec.sampleDate || '--'}`} />
          </div>
          <div style={{ marginBottom: 14 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 6 }}>
              <span className="biz-muted">调蓄库容实时占用条（虚线位 5% 为空池待命阈值）</span>
              <b>{fmtVal(detData.fillRatioPct, 1, '%')}</b>
            </div>
            <div style={{ position: 'relative', height: 18, borderRadius: 9, background: '#e2e8f0', overflow: 'hidden' }}>
              <div style={{ width: `${Math.min(100, Math.max(0, Number.isFinite(Number(detData.fillRatioPct)) ? Number(detData.fillRatioPct) : 0))}%`, height: '100%', background: detRec.storageMode === 'rain_capture' ? '#1677ff' : detRec.storageMode === 'post_drain_flush' ? '#f59e0b' : '#10b981' }} />
              <div style={{ position: 'absolute', left: '5%', top: 0, bottom: 0, width: 2, background: '#ef4444' }} />
            </div>
          </div>
          <Card title="三态切换安全锁规则" icon="lock" style={{ marginBottom: 14 }}>
            <Table rows={detData.stateRules || []} rowKey="mode" empty="暂无规则"
              columns={[
                { k: 'name', t: '运行模式', w: 140, r: r => <Tag c={r.mode === detRec.storageMode ? 'blue' : 'gray'} dot={r.mode === detRec.storageMode}>{r.name}</Tag> },
                { k: 'rule', t: '安全切换门禁要求' },
              ]}
            />
          </Card>
          <div className="biz-card" style={{ padding: 12, background: '#f8fafc' }}>
            <div className="biz-muted" style={{ marginBottom: 4 }}>运行调度备注（责任人：{detRec.operatorName || '--'}）</div>
            <div>{detRec.note || '暂无备注'}</div>
          </div>
        </> : <>
          <div className="biz-alert" style={{ marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
            评估依据：{detData.standardRef || '住建部《城市黑臭水体整治工作指南》'}（任一项达轻/重度即由服务端严格判定，防止人工美化分级）
          </div>
          <Card title="四项水质实测指标 vs 国标阈值对照表" icon="flask" style={{ marginBottom: 14 }}>
            <Table rows={detData.thresholds || []} rowKey="metric" empty="暂无指标明细"
              columns={[
                { k: 'metric', t: '监测指标', w: 155 },
                { k: 'value', t: '实测值', w: 105, num: true, r: r => <b>{fmtVal(r.value, 2)} {r.unit}</b> },
                { k: 'clearRule', t: '消除黑臭', w: 96 },
                { k: 'mildRule', t: '轻度黑臭', w: 105 },
                { k: 'severeRule', t: '重度黑臭', w: 96 },
                { k: 'grade', t: '单项判定', w: 105, r: r => stTag(BO_GRADE, r.grade) },
              ]}
            />
          </Card>
          <div className="biz-card" style={{ padding: 12, background: '#f8fafc' }}>
            <div className="biz-muted" style={{ marginBottom: 4 }}>采样日期：{detRec.sampleDate || '--'} · 采样员：{detRec.operatorName || '--'}</div>
            <div>{detRec.note || '暂无备注'}</div>
          </div>
        </>}
      </Drawer>
    )}

    {modeRow && (
      <Modal title={`切换调蓄池模式 · ${modeRow.assetName}`} onClose={() => setModeRow(null)} footer={<>
        <Btn onClick={() => setModeRow(null)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          const vol = Number(mf.currentVolM3)
          if (mf.currentVolM3 === '' || !Number.isFinite(vol) || vol < 0) return toast.err('请输入有效当前蓄水量')
          run(() => biz.post(`/t48-drain-hydro/storage-rivers/${modeRow.id}/switch-mode`, {
            storageMode: mf.storageMode,
            currentVolM3: vol,
            flushCompleted: mf.flushCompleted,
            note: mf.note.trim(),
          }), '调蓄池运行模式已更新').then(r => { if (r) { setModeRow(null); q.reload(); onChanged(); det.reload() } })
        }}>确认切换</Btn>
      </>}>
        <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
          有效容积 {fmtVal(modeRow.designVolM3, 0, ' m³')}；切回空池待命阈值 ≤ {fmtVal(modeRow.designVolM3 * 0.05, 0, ' m³')}（5%）。
        </div>
        <div className="biz-form">
          <Field label="目标运行模式" req><Select value={mf.storageMode} onChange={v => setMf(s => ({ ...s, storageMode: v }))} options={Object.entries(STORAGE_MODE).map(([v, x]) => ({ v, n: x[0] }))} /></Field>
          <Field label="当前蓄水量(m³)" req><Input type="number" value={mf.currentVolM3} onChange={v => setMf(s => ({ ...s, currentVolM3: v }))} /></Field>
          <div className="biz-full"><Check checked={mf.flushCompleted} onChange={v => setMf(s => ({ ...s, flushCompleted: v }))}>雨后清淤与门式冲洗已完成</Check></div>
          <Field label="调度说明" full><Area value={mf.note} onChange={v => setMf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}

    {sampleRow && (
      <Modal title={`河道水质采样评估 · ${sampleRow.assetName}`} onClose={() => setSampleRow(null)} footer={<>
        <Btn onClick={() => setSampleRow(null)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          if (sf.transparencyCm === '' || sf.doMgL === '' || sf.nh3nMgL === '' || sf.orpMv === '') {
            return toast.err('请完整填写四项监测指标')
          }
          run(() => biz.post(`/t48-drain-hydro/storage-rivers/${sampleRow.id}/sample`, {
            transparencyCm: Number(sf.transparencyCm),
            doMgL: Number(sf.doMgL),
            nh3nMgL: Number(sf.nh3nMgL),
            orpMv: Number(sf.orpMv),
            note: sf.note.trim(),
          }), '采样结果已录入并由服务端重新分级').then(r => { if (r) { setSampleRow(null); q.reload(); onChanged(); det.reload() } })
        }}>提交并判定</Btn>
      </>}>
        <div className="biz-form">
          <Field label="透明度(cm)" req><Input type="number" value={sf.transparencyCm} onChange={v => setSf(s => ({ ...s, transparencyCm: v }))} /></Field>
          <Field label="溶解氧 DO(mg/L)" req><Input type="number" value={sf.doMgL} onChange={v => setSf(s => ({ ...s, doMgL: v }))} /></Field>
          <Field label="氨氮 NH3-N(mg/L)" req><Input type="number" value={sf.nh3nMgL} onChange={v => setSf(s => ({ ...s, nh3nMgL: v }))} /></Field>
          <Field label="氧化还原电位 ORP(mV)" req><Input type="number" value={sf.orpMv} onChange={v => setSf(s => ({ ...s, orpMv: v }))} /></Field>
          <Field label="采样说明" full><Area value={sf.note} onChange={v => setSf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}
  </>
}

function FloodCsoPane({ plantId, setPlantId, canWrite, focusId, run, busy, charts, onChanged }) {
  const [recordType, setRecordType] = useState('')
  const [respSt, setRespSt] = useState('')
  const [keyword, setKeyword] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [deployRow, setDeployRow] = useState(null)
  const [eventRow, setEventRow] = useState(null)
  const [detailRow, setDetailRow] = useState(null)

  const [cf, setCf] = useState({
    plantId: '', recordType: 'flood_point', pointName: '', districtName: '姑苏区',
    elevationM: '', warnDepthCm: '15', maxHistDepthCm: '', mobilePumpM3H: '', sandbagCount: '',
    dutyLeader: '', onePointPlan: '', note: '',
  })
  const [df, setDf] = useState({ dutyLeader: '', onePointPlan: '', mobilePumpM3H: '', sandbagCount: '', responseStatus: 'deployed', note: '' })
  const [ef, setEf] = useState({ rainfallMm: '', overflowMin: '', overflowVolM3: '', overflowCodMgL: '', responseStatus: 'draining', note: '' })

  const q = useLoad(() => biz.get('/t48-drain-hydro/flood-cso', { plantId, recordType, responseStatus: respSt, keyword }), [plantId, recordType, respSt, keyword])
  const det = useLoad(
    () => detailRow ? biz.get(`/t48-drain-hydro/flood-cso/${detailRow.id}/detail`) : Promise.resolve(null),
    [detailRow?.id]
  )
  const rows = sortFocusTop(q.data?.list || [], focusId)
  const detData = det.data || {}
  const detRec = detData.record || detailRow

  const csoChartOpt = useMemo(() => {
    const arr = (charts.floodCsoStat || []).filter(x => x.type === 'cso_outfall')
    if (!arr.length) return null
    return {
      legend: { top: 0, left: 'center' },
      grid: { left: 54, right: 54, top: 44, bottom: 42 },
      xAxis: {
        type: 'category',
        data: arr.map(x => x.name),
        axisLabel: { interval: 0, fontSize: 10, formatter: v => wrapLabel(v, 7) },
      },
      yAxis: [
        { type: 'value', name: 'COD负荷(kg)' },
        { type: 'value', name: '溢流量(m³)' },
      ],
      series: [
        { name: 'COD 污染负荷(kg)', type: 'bar', barWidth: 26, data: arr.map(x => x.codLoadKg), itemStyle: { color: '#ef4444' } },
        { name: '溢流总量(m³)', type: 'line', yAxisIndex: 1, smooth: true, data: arr.map(x => x.overflowVolM3), itemStyle: { color: '#1677ff' }, lineStyle: { width: 2.5 } },
      ],
    }
  }, [charts.floodCsoStat])

  const pumpChartOpt = useMemo(() => {
    const arr = (charts.floodCsoStat || []).filter(x => x.type === 'flood_point')
    if (!arr.length) return null
    return {
      legend: { top: 0, left: 'center' },
      grid: { left: 54, right: 54, top: 44, bottom: 42 },
      xAxis: {
        type: 'category',
        data: arr.map(x => x.name),
        axisLabel: { interval: 0, fontSize: 10, formatter: v => wrapLabel(v, 7) },
      },
      yAxis: [
        { type: 'value', name: '排涝能力(m³/h)' },
        { type: 'value', name: '历史积水(cm)' },
      ],
      series: [
        { name: '前置泵车能力(m³/h)', type: 'bar', barWidth: 26, data: arr.map(x => x.pumpM3H), itemStyle: { color: '#0ea5e9' } },
        { name: '历史最大积水(cm)', type: 'line', yAxisIndex: 1, smooth: true, data: arr.map(x => x.maxDepthCm), itemStyle: { color: '#f59e0b' }, lineStyle: { width: 2.5 } },
      ],
    }
  }, [charts.floodCsoStat])

  const handleExport = () => {
    exportCsv(
      `易涝点一点一策与CSO溢流负荷_${today()}.csv`,
      ['编号', '类型', '点位名称', '行政区', '高程(m)', '预警水深(cm)', '泵车能力(m³/h)', '沙袋(只)', '包保责任人', '降雨量(mm)', '溢流历时(min)', '溢流量(m³)', 'COD(mg/L)', 'COD负荷(kg)', '响应状态'],
      rows.map(r => [
        r.recordCode, FLOOD_TYPE[r.recordType] || r.recordType, r.pointName, r.districtName,
        r.elevationM, r.warnDepthCm, r.mobilePumpM3H, r.sandbagCount, r.dutyLeader || '--',
        r.rainfallMm, r.overflowMin, r.overflowVolM3, r.overflowCodMgL, r.codLoadKg,
        (RESP_ST[r.responseStatus] || [r.responseStatus])[0],
      ])
    )
  }

  return <>
    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card title="CSO 合流制溢流口 COD 负荷与溢流量" icon="alert" sub="COD负荷(kg) = 溢流量 × 实测COD ÷ 1000">
        <BizChart option={csoChartOpt} height={225} />
      </Card>
      <Card title="易涝点移动泵车排涝能力与历史积水深度" icon="cloudRain" sub="重点下穿立交“一点一策”物资核查">
        <BizChart option={pumpChartOpt} height={225} />
      </Card>
    </div>

    <Card title="易涝积水点“一点一策”防汛布防与 CSO 溢流污染负荷台账" icon="cloudRain"
      sub="点击行查看完整“一点一策”预案、物资清单及 CSO 污染负荷推导" ext={
        <div style={{ display: 'flex', gap: 8 }}>
          <Btn sm icon="file" onClick={handleExport}>导出 CSV</Btn>
          {canWrite && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>登记点位</Btn>}
        </div>
      }>
      <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>}>
        <PlantSelect value={plantId} onChange={setPlantId} />
        <Select value={recordType} onChange={setRecordType} all="全部类型" options={Object.entries(FLOOD_TYPE).map(([v, n]) => ({ v, n }))} />
        <Select value={respSt} onChange={setRespSt} all="全部状态" options={Object.entries(RESP_ST).map(([v, x]) => ({ v, n: x[0] }))} />
        <Search value={keyword} onChange={setKeyword} placeholder="编号/点位/区域/责任人" />
      </FilterBar>
      {q.error && !q.data && <div className="biz-alert biz-err">加载失败：{q.error}</div>}
      <Table loading={q.loading} rows={rows} empty="暂无易涝点或 CSO 溢流口记录" onRow={setDetailRow}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        columns={[
          { k: 'recordCode', t: '点位编号', w: 138, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.recordCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'recordType', t: '类型', w: 102, r: r => <Tag c={r.recordType === 'cso_outfall' ? 'purple' : 'blue'}>{FLOOD_TYPE[r.recordType] || '--'}</Tag> },
          { k: 'pointName', t: '易涝点 / 溢流口名称' },
          { k: 'districtName', t: '区域', w: 80 },
          { k: 'dutyLeader', t: '包保人', w: 78, r: r => r.dutyLeader || '--' },
          {
            k: 'resource', t: '泵车(m³/h) / 沙袋', w: 130, num: true,
            r: r => r.recordType === 'flood_point' ? `${fmtVal(r.mobilePumpM3H, 0)} / ${fmtVal(r.sandbagCount, 0)}` : `沙袋 ${fmtVal(r.sandbagCount, 0)}`,
          },
          { k: 'overflowVolM3', t: '溢流量(m³)', w: 96, num: true, r: r => r.recordType === 'cso_outfall' ? fmtVal(r.overflowVolM3, 0) : '--' },
          { k: 'codLoadKg', t: 'COD负荷(kg)', w: 106, num: true, r: r => r.recordType === 'cso_outfall' ? <Tag c={r.codLoadKg > 1000 ? 'red' : 'orange'}>{fmtVal(r.codLoadKg, 1)}</Tag> : '--' },
          { k: 'responseStatus', t: '响应状态', w: 108, r: r => stTag(RESP_ST, r.responseStatus) },
          { k: 'op', t: '操作', w: 120, fixed: 'right', r: r => <div onClick={e => e.stopPropagation()}>
            {canWrite && r.recordType === 'flood_point' && (
              <Btn sm kind="pri" onClick={() => {
                setDeployRow(r)
                setDf({
                  dutyLeader: r.dutyLeader || '',
                  onePointPlan: r.onePointPlan || '',
                  mobilePumpM3H: String(r.mobilePumpM3H),
                  sandbagCount: String(r.sandbagCount),
                  responseStatus: 'deployed',
                  note: r.note || '',
                })
              }}>防汛布防</Btn>
            )}
            {canWrite && r.recordType === 'cso_outfall' && (
              <Btn sm kind="danger" onClick={() => {
                setEventRow(r)
                setEf({
                  rainfallMm: String(r.rainfallMm),
                  overflowMin: String(r.overflowMin),
                  overflowVolM3: String(r.overflowVolM3),
                  overflowCodMgL: String(r.overflowCodMgL),
                  responseStatus: r.responseStatus || 'draining',
                  note: '',
                })
              }}>登记溢流</Btn>
            )}
          </div> },
        ]}
      />
    </Card>

    {detailRow && detRec && (
      <Drawer width={760} onClose={() => setDetailRow(null)}
        title={detRec.recordType === 'flood_point' ? `易涝点“一点一策” · ${detRec.recordCode}` : `CSO 合流制溢流口 · ${detRec.recordCode}`}
        sub={`${detRec.pointName} · ${detRec.districtName}`}
        ext={stTag(RESP_ST, detRec.responseStatus)}>
        <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 14 }}>
          {detRec.recordType === 'flood_point' ? <>
            <Stat k="预警 / 历史最大水深" v={`${fmtVal(detRec.warnDepthCm, 0)} / ${fmtVal(detRec.maxHistDepthCm, 0)}`} unit="cm" icon="gauge" tone="orange"
              sub={`路面/堰顶高程 ${fmtVal(detRec.elevationM, 2, ' m')}`} />
            <Stat k="前置移动泵车排涝能力" v={fmtVal(detRec.mobilePumpM3H, 0)} unit="m³/h" icon="pump" tone="blue"
              sub={`最近响应/演练 ${detRec.lastDrillOrEventDate || '--'}`} />
            <Stat k="前置防汛沙袋" v={fmtVal(detRec.sandbagCount, 0)} unit="只" icon="shield" tone="green"
              sub={`包保责任人：${detRec.dutyLeader || '--'}`} />
          </> : <>
            <Stat k="场次降雨量 / 历时" v={`${fmtVal(detRec.rainfallMm, 1)} / ${fmtVal(detRec.overflowMin, 0)}`} unit="mm/min" icon="cloudRain" tone="blue"
              sub={`最近溢流日期 ${detRec.lastDrillOrEventDate || '--'}`} />
            <Stat k="溢流总量 / 实测 COD" v={`${fmtVal(detRec.overflowVolM3, 0)} / ${fmtVal(detRec.overflowCodMgL, 0)}`} unit="m³ / mg/L" icon="drop" tone="orange"
              sub={`堰顶高程 ${fmtVal(detRec.elevationM, 2, ' m')}`} />
            <Stat k="服务端精算 COD 负荷" v={fmtVal(detRec.codLoadKg, 2)} unit="kg" icon="alert" tone="red"
              sub={`包保责任人：${detRec.dutyLeader || '--'}`} />
          </>}
        </div>

        <Card title="“一点一策”防汛排涝与溢流管控方案要点" icon="book" style={{ marginBottom: 14 }}>
          <div style={{ lineHeight: 1.75 }}>{detRec.onePointPlan || '尚未编制一点一策处置方案'}</div>
        </Card>

        {detRec.recordType === 'cso_outfall' && (
          <div className="biz-alert biz-warn" style={{ marginBottom: 14 }}>
            <div><b>污染负荷核算公式：</b>{detData.codFormula || 'COD 负荷(kg) = 溢流总量(m³) × 溢流实测 COD(mg/L) ÷ 1000'}</div>
            <div style={{ marginTop: 4 }}><b>本次推导结果：</b>{detData.calcPreview || '--'}</div>
          </div>
        )}

        <div className="biz-card" style={{ padding: 12, background: '#f8fafc', marginBottom: 14 }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>运行备注</div>
          <div>{detRec.note || '暂无备注'}</div>
        </div>
      </Drawer>
    )}

    {createOpen && (
      <Modal title="登记易涝积水点或 CSO 溢流口" onClose={() => setCreateOpen(false)} footer={<>
        <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          if (!cf.pointName.trim()) return toast.err('点位名称必填')
          run(() => biz.post('/t48-drain-hydro/flood-cso', {
            plantId: pickPlantId(cf.plantId, plantId),
            recordType: cf.recordType,
            pointName: cf.pointName.trim(),
            districtName: cf.districtName.trim(),
            elevationM: Number(cf.elevationM),
            warnDepthCm: Number(cf.warnDepthCm),
            maxHistDepthCm: Number(cf.maxHistDepthCm),
            mobilePumpM3H: Number(cf.mobilePumpM3H),
            sandbagCount: Number.isFinite(parseInt(cf.sandbagCount, 10)) ? Math.max(0, parseInt(cf.sandbagCount, 10)) : 0,
            dutyLeader: cf.dutyLeader.trim(),
            onePointPlan: cf.onePointPlan.trim(),
            note: cf.note.trim(),
          }), '点位已登记').then(r => { if (r) { setCreateOpen(false); q.reload(); onChanged() } })
        }}>保存</Btn>
      </>}>
        <div className="biz-form">
          <Field label="所属厂站"><PlantSelect value={cf.plantId || plantId} onChange={v => setCf(s => ({ ...s, plantId: v }))} all="默认当前厂站" /></Field>
          <Field label="点位类型" req><Select value={cf.recordType} onChange={v => setCf(s => ({ ...s, recordType: v }))} options={Object.entries(FLOOD_TYPE).map(([v, n]) => ({ v, n }))} /></Field>
          <Field label="点位名称" req full><Input value={cf.pointName} onChange={v => setCf(s => ({ ...s, pointName: v }))} placeholder="如：火车站北广场下穿立交" /></Field>
          <Field label="行政区"><Input value={cf.districtName} onChange={v => setCf(s => ({ ...s, districtName: v }))} /></Field>
          <Field label="路面/堰顶高程(m)"><Input type="number" step="0.01" value={cf.elevationM} onChange={v => setCf(s => ({ ...s, elevationM: v }))} /></Field>
          <Field label="积水预警水深(cm)"><Input type="number" value={cf.warnDepthCm} onChange={v => setCf(s => ({ ...s, warnDepthCm: v }))} /></Field>
          <Field label="历史最大积水(cm)"><Input type="number" value={cf.maxHistDepthCm} onChange={v => setCf(s => ({ ...s, maxHistDepthCm: v }))} /></Field>
          <Field label="移动泵车能力(m³/h)"><Input type="number" value={cf.mobilePumpM3H} onChange={v => setCf(s => ({ ...s, mobilePumpM3H: v }))} /></Field>
          <Field label="前置沙袋数量"><Input type="number" value={cf.sandbagCount} onChange={v => setCf(s => ({ ...s, sandbagCount: v }))} /></Field>
          <Field label="包保责任人" full><Input value={cf.dutyLeader} onChange={v => setCf(s => ({ ...s, dutyLeader: v }))} /></Field>
          <Field label="一点一策处置方案要点" full><Area value={cf.onePointPlan} onChange={v => setCf(s => ({ ...s, onePointPlan: v }))} rows={3} /></Field>
        </div>
      </Modal>
    )}

    {deployRow && (
      <Modal title={`一点一策防汛布防 · ${deployRow.pointName}`} onClose={() => setDeployRow(null)} footer={<>
        <Btn onClick={() => setDeployRow(null)}>取消</Btn>
        <Btn kind="pri" loading={busy} onClick={() => {
          if (!df.dutyLeader.trim() || !df.onePointPlan.trim()) return toast.err('包保责任人与一点一策处置方案必填')
          run(() => biz.post(`/t48-drain-hydro/flood-cso/${deployRow.id}/deploy`, {
            dutyLeader: df.dutyLeader.trim(),
            onePointPlan: df.onePointPlan.trim(),
            mobilePumpM3H: df.mobilePumpM3H === '' ? undefined : Number(df.mobilePumpM3H),
            sandbagCount: df.sandbagCount === '' ? undefined : parseInt(df.sandbagCount, 10),
            responseStatus: df.responseStatus,
            note: df.note.trim(),
          }), '防汛布防指令已下达').then(r => { if (r) { setDeployRow(null); q.reload(); onChanged(); det.reload() } })
        }}>确认布防</Btn>
      </>}>
        <div className="biz-form">
          <Field label="响应状态" req><Select value={df.responseStatus} onChange={v => setDf(s => ({ ...s, responseStatus: v }))} options={Object.entries(RESP_ST).map(([v, x]) => ({ v, n: x[0] }))} /></Field>
          <Field label="包保责任人" req><Input value={df.dutyLeader} onChange={v => setDf(s => ({ ...s, dutyLeader: v }))} /></Field>
          <Field label="移动泵车能力(m³/h)"><Input type="number" value={df.mobilePumpM3H} onChange={v => setDf(s => ({ ...s, mobilePumpM3H: v }))} /></Field>
          <Field label="前置沙袋(只)"><Input type="number" value={df.sandbagCount} onChange={v => setDf(s => ({ ...s, sandbagCount: v }))} /></Field>
          <Field label="一点一策处置方案要点" req full><Area value={df.onePointPlan} onChange={v => setDf(s => ({ ...s, onePointPlan: v }))} rows={3} /></Field>
          <Field label="补充说明" full><Area value={df.note} onChange={v => setDf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}

    {eventRow && (
      <Modal title={`登记 CSO 溢流事件 · ${eventRow.pointName}`} onClose={() => setEventRow(null)} footer={<>
        <Btn onClick={() => setEventRow(null)}>取消</Btn>
        <Btn kind="danger" loading={busy} onClick={() => {
          const vol = Number(ef.overflowVolM3)
          const cod = Number(ef.overflowCodMgL)
          if (ef.overflowVolM3 === '' || ef.overflowCodMgL === '' || !Number.isFinite(vol) || !Number.isFinite(cod) || vol < 0 || cod < 0) {
            return toast.err('溢流总量与实测 COD 浓度必须为非负数')
          }
          run(() => biz.post(`/t48-drain-hydro/flood-cso/${eventRow.id}/record-event`, {
            rainfallMm: ef.rainfallMm === '' ? undefined : Number(ef.rainfallMm),
            overflowMin: ef.overflowMin === '' ? undefined : Number(ef.overflowMin),
            overflowVolM3: vol,
            overflowCodMgL: cod,
            responseStatus: ef.responseStatus,
            note: ef.note.trim(),
          }), '已登记溢流事件并由服务端重算 COD 污染负荷').then(r => { if (r) { setEventRow(null); q.reload(); onChanged(); det.reload() } })
        }}>提交并精算</Btn>
      </>}>
        <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
          预览 COD 污染负荷：{ef.overflowVolM3 !== '' && ef.overflowCodMgL !== '' ? fmtVal(Number(ef.overflowVolM3) * Number(ef.overflowCodMgL) / 1000, 2, ' kg') : '--'}（最终以服务端精算值为准）
        </div>
        <div className="biz-form">
          <Field label="场次降雨量(mm)"><Input type="number" step="0.1" value={ef.rainfallMm} onChange={v => setEf(s => ({ ...s, rainfallMm: v }))} /></Field>
          <Field label="溢流历时(min)"><Input type="number" value={ef.overflowMin} onChange={v => setEf(s => ({ ...s, overflowMin: v }))} /></Field>
          <Field label="溢流总量(m³)" req><Input type="number" value={ef.overflowVolM3} onChange={v => setEf(s => ({ ...s, overflowVolM3: v }))} /></Field>
          <Field label="溢流实测 COD(mg/L)" req><Input type="number" value={ef.overflowCodMgL} onChange={v => setEf(s => ({ ...s, overflowCodMgL: v }))} /></Field>
          <Field label="当前响应状态" full><Select value={ef.responseStatus} onChange={v => setEf(s => ({ ...s, responseStatus: v }))} options={Object.entries(RESP_ST).map(([v, x]) => ({ v, n: x[0] }))} /></Field>
          <Field label="备注" full><Area value={ef.note} onChange={v => setEf(s => ({ ...s, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}
  </>
}
