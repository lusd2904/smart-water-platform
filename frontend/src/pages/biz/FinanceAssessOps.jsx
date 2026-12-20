// 按效业财与 EAM：水费结算、峰谷平电费、多表绩效取数、特种设备三模预防性维护扫描。
import { useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, BizIcon, Card, Stat, Tag, Btn, Loading, Table, Drawer, Field, Input, Select, PlantSelect,
  Tabs, fmtN, fmtT, thisMonth,
} from './kit'

const VALID_TABS = ['settle', 'power', 'assess', 'pm']

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const SETTLE_NAME = { draft: '草稿', confirmed: '已确认', settled: '已办结' }
const BILL_NAME = { draft: '草稿', checked: '已对账' }
const EQUIP_NAME = { valid: '有效', expiring: '临期', expired: '超期' }
const EQUIP_COLOR = { valid: 'green', expiring: 'orange', expired: 'red' }
const SPEC = ['压力容器', '起重机械', '锅炉管道', '防爆电气'].map(v => ({ v, n: v }))
const PM_KIND = { special: '特种设备', device: '关键设备', plan: '维保计划' }

function numOrNull(s) {
  if (s == null || String(s).trim() === '') return null
  const n = Number(s)
  return Number.isFinite(n) ? n : null
}

function rateText(v) {
  if (v == null || v === '') return '缺测'
  const n = Number(v)
  if (!Number.isFinite(n)) return '缺测'
  return n.toFixed(2) + '%'
}

function dayText(v) {
  if (!v) return '--'
  const s = String(v)
  return s.length >= 10 ? s.slice(0, 10) : fmtT(v)
}

function previewFee(volume, price, factor, penalty) {
  const vol = numOrNull(volume)
  const p = numOrNull(price)
  const f = numOrNull(factor)
  const pen = numOrNull(penalty)
  if (vol == null || p == null || f == null || pen == null) return null
  if (vol <= 0 || p < 0 || f <= 0 || f > 2 || pen < 0) return null
  return (vol * 10000 * p * f - pen) / 10000
}

function previewPower(form) {
  const peak = numOrNull(form.peakKwh)
  const flat = numOrNull(form.flatKwh)
  const valley = numOrNull(form.valleyKwh)
  const peakFee = numOrNull(form.peakFeeYuan)
  const flatFee = numOrNull(form.flatFeeYuan)
  const valleyFee = numOrNull(form.valleyFeeYuan)
  const water = numOrNull(form.waterVolumeWanT)
  if ([peak, flat, valley, peakFee, flatFee, valleyFee, water].some(v => v == null)) return null
  if ([peak, flat, valley, peakFee, flatFee, valleyFee].some(v => v < 0) || water <= 0) return null
  const totalKwh = peak + flat + valley
  const totalFee = peakFee + flatFee + valleyFee
  const tons = water * 10000
  return { totalKwh, totalFee, unitKwh: totalKwh / tons, unitCost: totalFee / tons }
}

export default function FinanceAssessOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('finance.edit') || can('finance.approve') || can('assess.score')
  const canApprove = can('finance.approve') || can('assess.score')
  const [get, set] = useQS()
  const tabParam = get('tab')
  const tab = VALID_TABS.includes(tabParam) ? tabParam : 'settle'
  const focusId = Number(get('id')) || null
  return <>
    <div className="biz-alert">实付水费、吨水电耗和绩效得分都在服务端核算。缺测项显示「缺测」，不按 0 分计入。预防性维护扫描对已有进行中保养工单的目标只跳过、不重复发单。</div>
    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => set({ id: '' })}>清除定位</Btn>
      </div>
    )}
    <Tabs value={tab} onChange={k => set({ tab: k })} items={[
      { k: 'settle', n: '按效水费结算', icon: 'clipboard' },
      { k: 'power', n: '峰谷平电费与吨水电耗', icon: 'zap' },
      { k: 'assess', n: '多表绩效自动取数', icon: 'chart' },
      { k: 'pm', n: '特种设备与 PM 扫描', icon: 'wrench' },
    ]} />
    {tab === 'settle' && <SettlePane canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'power' && <PowerPane canEdit={canEdit} canApprove={canApprove} focusId={focusId} />}
    {tab === 'assess' && <AssessPane canApprove={canApprove} />}
    {tab === 'pm' && <PmPane canEdit={canEdit} focusId={focusId} />}
  </>
}

function SettlePane({ canEdit, canApprove, focusId }) {
  const list = useLoad(() => biz.get('/t41-group/settlements'), [])
  const [creating, setCreating] = useState(false)
  const [run, busy] = useAct()
  const rows = list.data?.list || []
  const advance = row => {
    const next = row.status === 'draft' ? 'confirmed' : row.status === 'confirmed' ? 'settled' : ''
    if (!next) return
    run(() => biz.put(`/t41-group/settlements/${row.id}`, { status: next }).then(() => list.reload()), next === 'confirmed' ? '结算单已确认' : '结算单已办结')
  }
  return <>
    <div className="biz-alert biz-warn">{list.data?.formula || '实付万元 = (处理水量万吨 × 10000 × 基准单价 × 水质绩效系数 − 扣款) / 10000'}</div>
    {!list.data ? <Loading st={list} /> : <Card flush title="按效水费结算单" sub="处理量 × 单价 × 绩效系数 − 扣款" ext={canEdit ? <Btn kind="pri" onClick={() => setCreating(true)}>+ 生成结算单</Btn> : null}>
      <Table rows={sortFocusTop(rows, focusId)} rowClass={row => focusId > 0 && Number(row.id) === focusId ? 'biz-row-on' : undefined} empty="还没有结算单" columns={[
        { k: 'settleCode', t: '结算单号', w: 185, r: row => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{row.settleCode}</span><FocusBadge id={row.id} focusId={focusId} /></div> },
        { k: 'periodMonth', t: '月份', w: 90 },
        { k: 'volumeWanT', t: '处理水量', w: 110, num: true, r: row => `${fmtN(row.volumeWanT, 4)} 万吨` },
        { k: 'basePriceYuan', t: '基准单价', w: 100, num: true, r: row => `${fmtN(row.basePriceYuan, 4)} 元/吨` },
        { k: 'qualityFactor', t: '绩效系数', w: 90, num: true, r: row => fmtN(row.qualityFactor, 4) },
        { k: 'penaltyYuan', t: '扣款', w: 100, num: true, r: row => `${fmtN(row.penaltyYuan)} 元` },
        { k: 'totalFeeWan', t: '实付', w: 110, num: true, r: row => `${fmtN(row.totalFeeWan, 4)} 万元` },
        { k: 'status', t: '状态', w: 90, r: row => <Tag c={row.status === 'settled' ? 'green' : row.status === 'confirmed' ? 'blue' : 'gray'}>{SETTLE_NAME[row.status] || row.status}</Tag> },
        { k: 'op', t: '办理', w: 110, r: row => row.status === 'settled' ? <span className="biz-muted">{row.confirmer || '已办结'}</span> : (canApprove ? <Btn sm kind="pri" disabled={busy} onClick={e => { e.stopPropagation(); advance(row) }}>{row.status === 'draft' ? '确认' : '办结'}</Btn> : <span className="biz-muted">只读</span>) },
      ]} />
    </Card>}
    {creating && canEdit && <SettleForm onClose={() => setCreating(false)} onDone={() => { setCreating(false); list.reload() }} />}
  </>
}

function SettleForm({ onClose, onDone }) {
  const [run, busy] = useAct()
  const [f, setF] = useState({ plantId: '', periodMonth: thisMonth(), volumeWanT: '', basePriceYuan: '', qualityFactor: '1', penaltyYuan: '' })
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const fee = previewFee(f.volumeWanT, f.basePriceYuan, f.qualityFactor, f.penaltyYuan)
  const save = () => {
    const volumeWanT = numOrNull(f.volumeWanT)
    const basePriceYuan = numOrNull(f.basePriceYuan)
    const qualityFactor = numOrNull(f.qualityFactor)
    const penaltyYuan = numOrNull(f.penaltyYuan)
    if (!f.plantId || volumeWanT == null || basePriceYuan == null || qualityFactor == null || penaltyYuan == null) {
      return
    }
    run(() => biz.post('/t41-group/settlements', {
      plantId: Number(f.plantId), periodMonth: f.periodMonth,
      volumeWanT, basePriceYuan, qualityFactor, penaltyYuan,
    }).then(onDone), '结算单已生成，实付由服务端核算')
  }
  return <Drawer title="生成按效水费结算" sub="总额不由页面提交" onClose={onClose} width={560} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" disabled={busy || fee == null} onClick={save}>生成</Btn>
  </>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
      <Field label="结算月份" req hint="YYYY-MM，留空则由服务端取当前月"><Input value={f.periodMonth} onChange={v => set('periodMonth', v)} placeholder="2026-12" /></Field>
      <Field label="处理水量（万吨）" req><Input value={f.volumeWanT} onChange={v => set('volumeWanT', v)} /></Field>
      <Field label="基准单价（元/吨）" req><Input value={f.basePriceYuan} onChange={v => set('basePriceYuan', v)} /></Field>
      <Field label="水质绩效系数" req hint="0 到 2 之间，不含 0"><Input value={f.qualityFactor} onChange={v => set('qualityFactor', v)} /></Field>
      <Field label="考核扣款（元）" req><Input value={f.penaltyYuan} onChange={v => set('penaltyYuan', v)} /></Field>
      <Field label="预计实付（万元）" full hint="仅供核对，入库以服务端核算为准">{fee == null ? '待填齐水量、单价、系数和扣款' : fmtN(fee, 4)}</Field>
    </div>
  </Drawer>
}

function PowerPane({ canEdit, canApprove, focusId }) {
  const list = useLoad(() => biz.get('/t41-group/power-bills'), [])
  const [creating, setCreating] = useState(false)
  const [run, busy] = useAct()
  const rows = list.data?.list || []
  const check = row => run(() => biz.put(`/t41-group/power-bills/${row.id}`, {}).then(() => list.reload()), '电费已对账')
  return <>
    <div className="biz-alert biz-warn">{list.data?.formula || '吨水电耗 = 峰谷平电量合计 / (处理水量万吨 × 10000)'}</div>
    {!list.data ? <Loading st={list} /> : <Card flush title="峰谷平电费对账" sub="处理水量为 0 时拒绝入库，避免把缺测写成 0" ext={canEdit ? <Btn kind="pri" onClick={() => setCreating(true)}>+ 登记电费</Btn> : null}>
      <Table rows={sortFocusTop(rows, focusId)} rowClass={row => focusId > 0 && Number(row.id) === focusId ? 'biz-row-on' : undefined} empty="还没有电费单" columns={[
        { k: 'periodMonth', t: '月份', w: 140, r: row => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{row.periodMonth}</span><FocusBadge id={row.id} focusId={focusId} /></div> },
        { k: 'peakKwh', t: '峰电量', w: 90, num: true, r: row => fmtN(row.peakKwh, 1) },
        { k: 'flatKwh', t: '平电量', w: 90, num: true, r: row => fmtN(row.flatKwh, 1) },
        { k: 'valleyKwh', t: '谷电量', w: 90, num: true, r: row => fmtN(row.valleyKwh, 1) },
        { k: 'totalKwh', t: '合计电量', w: 100, num: true, r: row => fmtN(row.totalKwh, 1) },
        { k: 'totalFeeYuan', t: '合计电费', w: 110, num: true, r: row => `${fmtN(row.totalFeeYuan)} 元` },
        { k: 'waterVolumeWanT', t: '处理水量', w: 100, num: true, r: row => `${fmtN(row.waterVolumeWanT, 4)} 万吨` },
        { k: 'unitKwhPerT', t: '吨水电耗', w: 110, num: true, r: row => row.unitKwhPerT == null ? '缺测' : `${fmtN(row.unitKwhPerT, 4)} kWh/t` },
        { k: 'unitCostYuanPerT', t: '吨水费用', w: 110, num: true, r: row => row.unitCostYuanPerT == null ? '缺测' : `${fmtN(row.unitCostYuanPerT, 4)} 元/t` },
        { k: 'status', t: '状态', w: 90, r: row => <Tag c={row.status === 'checked' ? 'green' : 'gray'}>{BILL_NAME[row.status] || row.status}</Tag> },
        { k: 'op', t: '办理', w: 90, r: row => row.status === 'checked' ? <span className="biz-muted">已对账</span> : (canApprove ? <Btn sm kind="pri" disabled={busy} onClick={e => { e.stopPropagation(); check(row) }}>对账</Btn> : <span className="biz-muted">只读</span>) },
      ]} />
    </Card>}
    {creating && canEdit && <PowerForm onClose={() => setCreating(false)} onDone={() => { setCreating(false); list.reload() }} />}
  </>
}

function PowerForm({ onClose, onDone }) {
  const [run, busy] = useAct()
  const [f, setF] = useState({
    plantId: '', periodMonth: thisMonth(),
    peakKwh: '', flatKwh: '', valleyKwh: '',
    peakFeeYuan: '', flatFeeYuan: '', valleyFeeYuan: '',
    waterVolumeWanT: '',
  })
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const preview = previewPower(f)
  const save = () => {
    if (!f.plantId || !preview) return
    const body = { plantId: Number(f.plantId), periodMonth: f.periodMonth }
    ;['peakKwh', 'flatKwh', 'valleyKwh', 'peakFeeYuan', 'flatFeeYuan', 'valleyFeeYuan', 'waterVolumeWanT'].forEach(k => { body[k] = numOrNull(f[k]) })
    run(() => biz.post('/t41-group/power-bills', body).then(onDone), '电费已登记，吨水电耗由服务端核算')
  }
  return <Drawer title="登记峰谷平电费" sub="吨水电耗不由页面提交" onClose={onClose} width={640} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" disabled={busy || !preview || !f.plantId} onClick={save}>登记</Btn>
  </>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
      <Field label="月份" req><Input value={f.periodMonth} onChange={v => set('periodMonth', v)} placeholder="2026-12" /></Field>
      <Field label="峰电量（kWh）" req><Input value={f.peakKwh} onChange={v => set('peakKwh', v)} /></Field>
      <Field label="平电量（kWh）" req><Input value={f.flatKwh} onChange={v => set('flatKwh', v)} /></Field>
      <Field label="谷电量（kWh）" req><Input value={f.valleyKwh} onChange={v => set('valleyKwh', v)} /></Field>
      <Field label="峰电费（元）" req><Input value={f.peakFeeYuan} onChange={v => set('peakFeeYuan', v)} /></Field>
      <Field label="平电费（元）" req><Input value={f.flatFeeYuan} onChange={v => set('flatFeeYuan', v)} /></Field>
      <Field label="谷电费（元）" req><Input value={f.valleyFeeYuan} onChange={v => set('valleyFeeYuan', v)} /></Field>
      <Field label="处理水量（万吨）" req hint="必须大于 0"><Input value={f.waterVolumeWanT} onChange={v => set('waterVolumeWanT', v)} /></Field>
      <Field label="预计吨水电耗" full hint="仅供核对">
        {preview == null ? '待填齐电量、电费和处理水量' : `${fmtN(preview.unitKwh, 4)} kWh/t，吨水费用 ${fmtN(preview.unitCost, 4)} 元/t`}
      </Field>
    </div>
  </Drawer>
}

function AssessPane({ canApprove }) {
  const board = useLoad(() => biz.get('/t41-group/assess-autofill'), [])
  const [run, busy] = useAct()
  const refresh = () => run(() => biz.post('/t41-group/assess-autofill', {}).then(() => board.reload()), '已按当前库表重新取数')
  const plants = board.data?.plants || []
  return <>
    <div className="biz-alert">{board.data?.basis || '工单闭环、报警响应与闭环、水质合格、吨水电耗五项加权。缺测不按 0 分。'}</div>
    {!board.data ? <Loading st={board} /> : <>
      <Card title="多表绩效自动取数" sub="工单、报警、化验、电费四张表" icon="chart" ext={canApprove ? <Btn kind="pri" disabled={busy} onClick={refresh}>重新取数</Btn> : null}>
        {!plants.length && <div className="biz-muted">当前账号没有可考核厂站。</div>}
        {plants.map(p => <PlantScore key={p.plantId} plant={p} />)}
      </Card>
    </>}
  </>
}

function PlantScore({ plant }) {
  const wo = plant.workOrders || {}
  const al = plant.alarms || {}
  const lab = plant.lab || {}
  const power = plant.power || {}
  return <div style={{ marginBottom: 16 }}>
    <div className="biz-stats">
      <Stat k={plant.plantName || `厂站 ${plant.plantId}`} v={plant.score == null ? '缺测' : fmtN(plant.score)} unit={plant.score == null ? '' : '分'} icon="chart" tone="blue" />
      <Stat k="工单闭环" v={rateText(wo.closeRate)} sub={wo.total == null ? '缺测' : `${wo.closed}/${wo.total}`} icon="clipboard" tone="aqua" />
      <Stat k="报警响应" v={rateText(al.responseRate)} sub={al.total == null ? '缺测' : `${al.responded}/${al.total}`} icon="alert" tone="orange" />
      <Stat k="报警闭环" v={rateText(al.closeRate)} sub={al.total == null ? '缺测' : `${al.closed}/${al.total}`} icon="checkCircle" tone="purple" />
      <Stat k="水质合格" v={rateText(lab.passRate)} sub={lab.assessable == null ? '缺测' : `${lab.passed}/${lab.assessable}`} icon="drop" tone="green" />
      <Stat k="吨水电耗" v={power.avgUnitKwhPerT == null ? '缺测' : fmtN(power.avgUnitKwhPerT, 4)} unit={power.avgUnitKwhPerT == null ? '' : 'kWh/t'} sub={power.score == null ? '得分缺测' : `得分 ${fmtN(power.score)}`} icon="zap" tone="red" />
    </div>
    <Table rows={plant.parts || []} rowKey="name" empty="没有评分分项" columns={[
      { k: 'name', t: '分项', w: 160 },
      { k: 'weight', t: '权重', w: 80, num: true, r: row => fmtN(row.weight, 0) },
      { k: 'rate', t: '取值', w: 120, num: true, r: row => rateText(row.rate) },
      { k: 'used', t: '是否计入', w: 100, r: row => row.used ? <Tag c="green">已计入</Tag> : <Tag c="gray">缺测跳过</Tag> },
    ]} />
  </div>
}

function PmPane({ canEdit, focusId }) {
  const list = useLoad(() => biz.get('/t41-group/special-equips'), [])
  const [creating, setCreating] = useState(false)
  const [scan, setScan] = useState(null)
  const [run, busy] = useAct()
  const rows = list.data?.list || []
  const due = rows.filter(r => r.status === 'expiring' || r.status === 'expired').length
  const runScan = () => run(async () => {
    const data = await biz.post('/t41-group/pm-scan', {})
    setScan(data)
    list.reload()
  }, '预防性维护扫描已完成')
  return <>
    <div className="biz-alert biz-warn">扫描三类目标：临期或超期特种设备、运行满 4000 小时的关键设备、已到期的维保计划。已有进行中保养工单的目标记入跳过，连续扫描不会重复发单。</div>
    {!list.data ? <Loading st={list} /> : <>
      <div className="biz-stats">
        <Stat k="特种设备" v={rows.length} unit="台" icon="wrench" tone="blue" />
        <Stat k="临期或超期" v={due} unit="台" icon="alert" tone="orange" />
        <Stat k="本次新发工单" v={scan ? scan.createdCount : '--'} unit={scan ? '张' : ''} icon="clipboard" tone="green" />
        <Stat k="本次跳过" v={scan ? scan.skippedCount : '--'} unit={scan ? '张' : ''} icon="checkCircle" tone="gray" />
      </div>
      <Card flush title="特种设备定检台账" ext={canEdit ? <>
        <Btn disabled={busy} onClick={runScan}>一键运行 PM 扫描</Btn>
        <Btn kind="pri" onClick={() => setCreating(true)}>+ 登记设备</Btn>
      </> : <span className="biz-muted">只读</span>}>
        <Table rows={sortFocusTop(rows, focusId)} rowClass={row => focusId > 0 && Number(row.id) === focusId ? 'biz-row-on' : undefined} empty="还没有特种设备" columns={[
          { k: 'equipCode', t: '设备编号', w: 165, r: row => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{row.equipCode}</span><FocusBadge id={row.id} focusId={focusId} /></div> },
          { k: 'equipName', t: '名称', w: 160 },
          { k: 'specCategory', t: '类别', w: 110 },
          { k: 'certNo', t: '证书号', w: 140 },
          { k: 'nextInspectAt', t: '下次定检', w: 120, r: row => dayText(row.nextInspectAt) },
          { k: 'inspectOrg', t: '检验机构', w: 140 },
          { k: 'status', t: '状态', w: 90, r: row => <Tag c={EQUIP_COLOR[row.status] || 'gray'} dot>{EQUIP_NAME[row.status] || row.status}</Tag> },
          { k: 'lastPmOrderCode', t: '最近保养工单', w: 150, r: row => row.lastPmOrderCode || '--' },
        ]} />
      </Card>
      {scan && <ScanResult scan={scan} />}
    </>}
    {creating && canEdit && <EquipForm onClose={() => setCreating(false)} onDone={() => { setCreating(false); list.reload() }} />}
  </>
}

function ScanResult({ scan }) {
  const scanned = scan.scanned || {}
  return <Card title="本次扫描结果" sub={scanned.planTable ? '已读取维保计划表' : '维保计划表不存在，已跳过该来源'} icon="wrench">
    <div className="biz-muted" style={{ marginBottom: 8 }}>
      命中特种设备 {scanned.special ?? '--'} 台、关键设备 {scanned.device ?? '--'} 台、到期计划 {scanned.plan ?? '--'} 条。新生成 {scan.createdCount} 张，跳过 {scan.skippedCount} 张。
    </div>
    <Table rows={scan.created || []} rowKey="code" empty="没有新生成的保养工单" columns={[
      { k: 'code', t: '工单号', w: 160 },
      { k: 'kind', t: '来源', w: 110, r: row => PM_KIND[row.kind] || row.kind },
      { k: 'title', t: '标题', w: 280 },
      { k: 'mark', t: '结果', w: 90, r: () => <Tag c="green">新生成</Tag> },
    ]} />
    <Table rows={scan.skipped || []} rowKey="code" empty="没有跳过的目标" columns={[
      { k: 'code', t: '已有工单', w: 160 },
      { k: 'kind', t: '来源', w: 110, r: row => PM_KIND[row.kind] || row.kind },
      { k: 'title', t: '标题', w: 240 },
      { k: 'reason', t: '原因', w: 180, r: row => row.reason || '已有进行中保养工单' },
    ]} />
  </Card>
}

function EquipForm({ onClose, onDone }) {
  const [run, busy] = useAct()
  const [f, setF] = useState({
    plantId: '', equipCode: '', equipName: '', specCategory: '压力容器',
    certNo: '', lastInspectAt: '', nextInspectAt: '', inspectOrg: '',
  })
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const ready = f.plantId && f.equipCode.trim() && f.equipName.trim() && f.specCategory && f.nextInspectAt.trim()
  const save = () => {
    if (!ready) return
    run(() => biz.post('/t41-group/special-equips', {
      plantId: Number(f.plantId),
      equipCode: f.equipCode.trim(),
      equipName: f.equipName.trim(),
      specCategory: f.specCategory,
      certNo: f.certNo.trim(),
      lastInspectAt: f.lastInspectAt.trim(),
      nextInspectAt: f.nextInspectAt.trim(),
      inspectOrg: f.inspectOrg.trim(),
    }).then(onDone), '特种设备已登记')
  }
  return <Drawer title="登记特种设备" onClose={onClose} width={560} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" disabled={busy || !ready} onClick={save}>保存</Btn>
  </>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
      <Field label="类别" req><Select value={f.specCategory} onChange={v => set('specCategory', v)} options={SPEC} /></Field>
      <Field label="设备编号" req><Input value={f.equipCode} onChange={v => set('equipCode', v)} /></Field>
      <Field label="设备名称" req><Input value={f.equipName} onChange={v => set('equipName', v)} /></Field>
      <Field label="证书号"><Input value={f.certNo} onChange={v => set('certNo', v)} /></Field>
      <Field label="检验机构"><Input value={f.inspectOrg} onChange={v => set('inspectOrg', v)} /></Field>
      <Field label="上次定检" hint="YYYY-MM-DD，可空"><Input value={f.lastInspectAt} onChange={v => set('lastInspectAt', v)} placeholder="2026-01-15" /></Field>
      <Field label="下次定检" req hint="YYYY-MM-DD"><Input value={f.nextInspectAt} onChange={v => set('nextInspectAt', v)} placeholder="2026-12-31" /></Field>
    </div>
  </Drawer>
}
