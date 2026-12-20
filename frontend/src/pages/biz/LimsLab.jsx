import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, usePlants, BizIcon, Card, Stat, Tabs, Table, Drawer,
  Field, Input, Select, PlantSelect, Tag, Btn, Search, FilterBar, Steps,
  Loading, askText, fmtN, fmtT,
} from './kit'

const VALID_TABS = ['samples', 'worksheets', 'compare', 'hazwaste']

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const TABS = [
  { k: 'samples', n: '采样计划与留样条码' },
  { k: 'worksheets', n: '化验原始记录与三级审核' },
  { k: 'compare', n: '在线仪表人工比对' },
  { k: 'hazwaste', n: 'HW49 危废台账' },
]

const SAMPLE_TYPES = [
  { v: 'raw', n: '水源原水' },
  { v: 'finished', n: '出厂水' },
  { v: 'pipe', n: '管网水' },
  { v: 'terminal', n: '末梢水' },
  { v: 'wwtp_in', n: '污水进水' },
  { v: 'wwtp_out', n: '污水出水' },
]

const STD_OPTIONS = [
  { v: 'GB5749-2022', n: 'GB 5749-2022（生活饮用水）' },
  { v: 'GB18918-2002+2026', n: 'GB 18918-2002 + 2026 修改单' },
]

const SAMPLE_TYPE_LABEL = Object.fromEntries(SAMPLE_TYPES.map(x => [x.v, x.n]))

const STATUS_META = {
  planned: { t: '计划中', c: 'blue' },
  sampled: { t: '已采收', c: 'green' },
  testing: { t: '化验中', c: 'orange' },
  retained: { t: '留样中', c: 'purple' },
  disposed: { t: '已处置', c: 'gray' },
  draft: { t: '草稿待提交', c: 'blue' },
  reviewed: { t: '待复核', c: 'orange' },
  approved: { t: '待审签发布', c: 'purple' },
  published: { t: '已发布入账', c: 'green' },
  rejected: { t: '已退回', c: 'red' },
  stored: { t: '在库暂存', c: 'orange' },
  transferred: { t: '转运联单中', c: 'blue' },
}

const WF_STEPS = ['原始录入', '提交初审（质控门禁）', '异人复核', '审签发布入账']

function stepIndexOf(status) {
  if (status === 'reviewed') return 2
  if (status === 'approved') return 3
  if (status === 'published') return 4
  return 1
}

function statusTag(status) {
  const m = STATUS_META[status] || { t: status || '--', c: 'gray' }
  return <Tag c={m.c}>{m.t}</Tag>
}

function plantNameOf(plants, pid) {
  const p = (plants || []).find(x => x.id === pid)
  return p ? (p.shortName || p.name) : `厂站 #${pid}`
}

function numVal(v) {
  if (v === '' || v == null) return 0
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

export default function LimsLab() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('report.lab.edit') || can('report.env.approve')
  const canApprove = can('report.daily.approve') || can('report.env.approve')
  const [get, set] = useQS()
  const tabParam = get('tab')
  const tab = VALID_TABS.includes(tabParam) ? tabParam : 'samples'
  const focusId = Number(get('id')) || null
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [q, setQ] = useState('')
  const st = useLoad(() => biz.get('/t41-lims/' + tab, { plantId }), [tab, plantId])
  const rows = st.data || []

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h1>专业 LIMS 实验室化验全链闭环</h1>
          <p className="biz-muted">采样留样条码 → 原始记录自动计算 → RPD/加标质控硬门禁 → 三级异人审签 → 在线校准生单与 HW49 危废</p>
        </div>
        <PlantSelect value={plantId} onChange={setPlantId} plants={plants} />
      </div>

      {focusId > 0 && (
        <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <BizIcon n="pin" s={15} c="#1677ff" />
            当前定位单据 <b>#{focusId}</b>
          </span>
          <Btn sm icon="x" onClick={() => set({ id: '' })}>清除定位</Btn>
        </div>
      )}

      <Tabs items={TABS} value={tab} onChange={k => set({ tab: k })} />
      <FilterBar>
        <Search value={q} onChange={setQ} placeholder="按条码、点位、项目、仪表或批次搜索" />
        <Btn icon="refresh" onClick={st.reload}>刷新</Btn>
      </FilterBar>

      {st.loading && !st.data ? <Loading st={st} /> : (
        tab === 'samples' ? <SamplesPanel rows={rows} plants={plants} plantId={plantId} q={q} reload={st.reload} canEdit={canEdit} focusId={focusId} />
          : tab === 'worksheets' ? <WorksheetsPanel rows={rows} plants={plants} plantId={plantId} q={q} reload={st.reload} canEdit={canEdit} canApprove={canApprove} focusId={focusId} />
            : tab === 'compare' ? <ComparePanel rows={rows} plants={plants} plantId={plantId} q={q} reload={st.reload} canEdit={canEdit} focusId={focusId} />
              : <HazwastePanel rows={rows} plants={plants} plantId={plantId} q={q} reload={st.reload} canEdit={canEdit} canApprove={canApprove} focusId={focusId} />
      )}
    </div>
  )
}

function SamplesPanel({ rows, plants, plantId, q, reload, canEdit, focusId }) {
  const [run, busy] = useAct()
  const [open, setOpen] = useState(false)
  const defaultPid = plantId || (plants[0]?.id ? String(plants[0].id) : '')
  const [form, setForm] = useState({
    plantId: defaultPid,
    sampleType: 'finished',
    stdCode: 'GB5749-2022',
    barcode: '',
    pointName: '',
    collector: '',
    retainLocation: '',
  })

  const filtered = useMemo(() => sortFocusTop(rows.filter(x => !q || [
    x.barcode, x.pointName, SAMPLE_TYPE_LABEL[x.sampleType], x.stdCode, x.collector,
  ].join(' ').toLowerCase().includes(q.toLowerCase())), focusId), [rows, q, focusId])

  const openNew = () => {
    setForm({
      plantId: plantId || (plants[0]?.id ? String(plants[0].id) : ''),
      sampleType: 'finished',
      stdCode: 'GB5749-2022',
      barcode: 'LIMS-' + new Date().toISOString().slice(0, 10).replace(/-/g, '') + '-' + String(rows.length + 1).padStart(3, '0'),
      pointName: '',
      collector: '',
      retainLocation: '留样室冷藏柜 A',
    })
    setOpen(true)
  }

  return (
    <>
      <div className="biz-stat-grid">
        <Stat k="采样计划数" v={rows.length} tone="blue" />
        <Stat k="待采样" v={rows.filter(x => x.status === 'planned').length} tone="orange" />
        <Stat k="留样监控中" v={rows.filter(x => x.status === 'retained' || x.status === 'sampled').length} tone="purple" />
        <Stat k="已处置留样" v={rows.filter(x => x.status === 'disposed').length} tone="gray" />
      </div>

      <Card title="采样计划与留样条码台账" ext={canEdit ? <Btn kind="pri" icon="plus" onClick={openNew}>新建采样单</Btn> : null}>
        <Table
          rows={filtered}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无符合条件的采样单"
          columns={[
            { k: 'barcode', t: '留样条码', r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.barcode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'plantId', t: '所属厂站', r: r => plantNameOf(plants, r.plantId) },
            { k: 'sampleType', t: '水样类型', r: r => SAMPLE_TYPE_LABEL[r.sampleType] || r.sampleType },
            { k: 'stdCode', t: '执行标准' },
            { k: 'pointName', t: '采样点位' },
            { k: 'collector', t: '采样人' },
            { k: 'sampledAt', t: '采收时间', r: r => fmtT(r.sampledAt) },
            { k: 'retainLocation', t: '留样柜位' },
            { k: 'status', t: '状态', r: r => statusTag(r.status) },
            {
              k: 'op',
              t: '操作',
              r: r => r.status === 'planned' ? (
                canEdit ? (
                  <Btn sm kind="ok" loading={busy} onClick={() => run(() => biz.post(`/t41-lims/samples/${r.id}/collect`, {}), '采收状态已确认').then(ok => ok && reload())}>
                    确认采收
                  </Btn>
                ) : <span className="biz-muted">只读</span>
              ) : <span className="biz-muted">已采收归档</span>,
            },
          ]}
        />
      </Card>

      {open && (
        <Drawer
          title="新建采样计划与留样条码"
          onClose={() => setOpen(false)}
          footer={
            <>
              <Btn onClick={() => setOpen(false)}>取消</Btn>
              <Btn
                kind="pri"
                loading={busy}
                onClick={() => run(
                  () => biz.post('/t41-lims/samples', { ...form, plantId: Number(form.plantId) }),
                  '采样单已保存',
                ).then(ok => { if (ok) { setOpen(false); reload() } })}
              >
                保存采样单
              </Btn>
            </>
          }
        >
          <Field label="所属厂站" req>
            <PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => setForm({ ...form, plantId: v })} />
          </Field>
          <Field label="留样条码" req>
            <Input value={form.barcode} onChange={v => setForm({ ...form, barcode: v })} placeholder="如 LIMS-20261218-001" />
          </Field>
          <Field label="水样类型" req>
            <Select value={form.sampleType} onChange={v => setForm({ ...form, sampleType: v })} options={SAMPLE_TYPES} />
          </Field>
          <Field label="执行标准" req>
            <Select value={form.stdCode} onChange={v => setForm({ ...form, stdCode: v })} options={STD_OPTIONS} />
          </Field>
          <Field label="采样点位" req>
            <Input value={form.pointName} onChange={v => setForm({ ...form, pointName: v })} placeholder="如 清水池总出口" />
          </Field>
          <Field label="采样人">
            <Input value={form.collector} onChange={v => setForm({ ...form, collector: v })} placeholder="请输入采样人员姓名" />
          </Field>
          <Field label="留样柜位">
            <Input value={form.retainLocation} onChange={v => setForm({ ...form, retainLocation: v })} placeholder="如 留样柜A-01" />
          </Field>
        </Drawer>
      )}
    </>
  )
}

function previewCalc(f) {
  const dil = numVal(f.dilution) || 1
  const base = (numVal(f.titrationVol) !== 0 || numVal(f.blankVol) !== 0 || numVal(f.factor) !== 0)
    ? (numVal(f.titrationVol) - numVal(f.blankVol)) * numVal(f.factor) * dil
    : numVal(f.absorbance) * dil
  const pA = numVal(f.parallelA)
  const pB = numVal(f.parallelB)
  let calc = base
  let rpd = null
  if (pA !== 0 && pB !== 0) {
    calc = (pA + pB) / 2
    if (calc !== 0) rpd = Math.abs(pA - pB) / calc * 100
  }
  const sp = numVal(f.spikeAdded)
  const rec = sp > 0 ? (calc / sp * 100) : null
  return { calc, rpd, rec }
}

function WorksheetsPanel({ rows, plants, plantId, q, reload, canEdit, canApprove, focusId }) {
  const [run, busy] = useAct()
  const [open, setOpen] = useState(false)
  const [detail, setDetail] = useState(null)
  const [form, setForm] = useState({
    plantId: plantId || (plants[0]?.id ? String(plants[0].id) : ''),
    itemName: '化学需氧量(COD)',
    itemCode: 'COD',
    methodCode: 'HJ 828-2017',
    unit: 'mg/L',
    titrationVol: '24.5',
    blankVol: '19.5',
    factor: '4.0',
    absorbance: '',
    dilution: '1',
    parallelA: '19.6',
    parallelB: '20.4',
    spikeAdded: '21.0',
    gbDailyLimit: '50',
    gbInstLimit: '60',
    corpInnerLimit: '30',
  })

  const filtered = useMemo(() => sortFocusTop(rows.filter(x => !q || [
    x.itemName, x.itemCode, x.methodCode, x.analyst, x.reviewer, x.approver,
  ].join(' ').toLowerCase().includes(q.toLowerCase())), focusId), [rows, q, focusId])

  const live = useMemo(() => previewCalc(form), [form])

  const openNew = () => {
    setForm(prev => ({
      ...prev,
      plantId: plantId || (plants[0]?.id ? String(plants[0].id) : ''),
    }))
    setOpen(true)
  }

  const doReject = async row => {
    const reason = await askText('请输入退回原因（将退回原始录入修改）', { required: true, danger: true, okText: '确认退回' })
    if (!reason) return
    const ok = await run(() => biz.post(`/t41-lims/worksheets/${row.id}/reject`, { reason }), '已退回化验记录')
    if (ok) reload()
  }

  return (
    <>
      <div className="biz-stat-grid">
        <Stat k="化验原始记录" v={rows.length} tone="blue" />
        <Stat k="待复核/审签" v={rows.filter(x => x.status === 'reviewed' || x.status === 'approved').length} tone="orange" />
        <Stat k="已发布入台账" v={rows.filter(x => x.status === 'published').length} tone="green" />
        <Stat k="三轨超限/退回" v={rows.filter(x => x.trackVerdict === '超限' || x.status === 'rejected').length} tone="red" />
      </div>

      <Card
        title="化验原始测定与质控三级审核台账"
        sub="硬门禁：平行样 RPD > 10% 或加标回收率超出 80%~120% 拒绝提交初审；复核/发布防同人"
        ext={canEdit ? <Btn kind="pri" icon="plus" onClick={openNew}>新增原始测定</Btn> : null}
      >
        <Table
          rows={filtered}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无化验原始记录"
          onRow={r => setDetail(r)}
          columns={[
            { k: 'plantId', t: '厂站', r: r => plantNameOf(plants, r.plantId) },
            { k: 'itemName', t: '检测项目', r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.itemName} <span className="biz-muted">({r.itemCode})</span></span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'methodCode', t: '检验方法' },
            { k: 'calcResult', t: '测定值', num: true, r: r => `${fmtN(r.calcResult, 3)} ${r.unit || ''}` },
            {
              k: 'rpdPct',
              t: '平行样 RPD',
              num: true,
              r: r => <Tag c={r.rpdPct > 10 ? 'red' : 'green'}>{fmtN(r.rpdPct, 2)}%</Tag>,
            },
            {
              k: 'recoveryPct',
              t: '加标回收率',
              num: true,
              r: r => r.spikeAdded ? <Tag c={(r.recoveryPct < 80 || r.recoveryPct > 120) ? 'red' : 'green'}>{fmtN(r.recoveryPct, 1)}%</Tag> : '--',
            },
            { k: 'trackVerdict', t: '三轨判定', r: r => <Tag c={r.trackVerdict === '超限' ? 'red' : 'green'}>{r.trackVerdict || '--'}</Tag> },
            { k: 'status', t: '审核阶段', r: r => statusTag(r.status) },
            { k: 'analyst', t: '录入/复核/审签', r: r => `${r.analyst || '--'} / ${r.reviewer || '--'} / ${r.approver || '--'}` },
            {
              k: 'op',
              t: '流程操作',
              r: r => {
                const showSubmit = canEdit && (r.status === 'draft' || r.status === 'rejected')
                const showReview = canApprove && r.status === 'reviewed'
                const showPublish = canApprove && r.status === 'approved'
                const showReject = canApprove && r.status !== 'published' && r.status !== 'rejected'
                if (r.status === 'published') return <span className="biz-muted">台账 #{r.labRecordId || '--'}</span>
                if (!showSubmit && !showReview && !showPublish && !showReject) {
                  return <span className="biz-muted">只读</span>
                }
                return (
                  <div className="biz-row-ops" onClick={e => e.stopPropagation()}>
                    {showSubmit && (
                      <Btn sm kind="pri" loading={busy} onClick={() => run(() => biz.post(`/t41-lims/worksheets/${r.id}/submit`, {}), '质控通过，已提交初审').then(ok => ok && reload())}>
                        提交初审
                      </Btn>
                    )}
                    {showReview && (
                      <Btn sm kind="ok" loading={busy} onClick={() => run(() => biz.post(`/t41-lims/worksheets/${r.id}/review`, {}), '异人复核通过').then(ok => ok && reload())}>
                        复核通过
                      </Btn>
                    )}
                    {showPublish && (
                      <Btn sm kind="pri" loading={busy} onClick={() => run(() => biz.post(`/t41-lims/worksheets/${r.id}/publish`, {}), '已审签发布并回写正式化验台账').then(ok => ok && reload())}>
                        审签发布
                      </Btn>
                    )}
                    {showReject && (
                      <Btn sm kind="danger" loading={busy} onClick={() => doReject(r)}>退回</Btn>
                    )}
                  </div>
                )
              },
            },
          ]}
        />
      </Card>

      {detail && (
        <Drawer title={`化验原始记录详情 · ${detail.itemName}`} onClose={() => setDetail(null)}>
          <Steps items={WF_STEPS} cur={stepIndexOf(detail.status)} finished={detail.status === 'published'} />
          <div className="biz-kv-grid" style={{ marginTop: 16 }}>
            <div><span className="biz-muted">所属厂站：</span>{plantNameOf(plants, detail.plantId)}</div>
            <div><span className="biz-muted">检测方法：</span>{detail.methodCode}</div>
            <div><span className="biz-muted">滴定体积 / 空白 / 系数：</span>{fmtN(detail.titrationVol)} / {fmtN(detail.blankVol)} / {fmtN(detail.factor)}</div>
            <div><span className="biz-muted">吸光度 / 稀释倍数：</span>{fmtN(detail.absorbance, 3)} / {fmtN(detail.dilution, 1)}</div>
            <div><span className="biz-muted">平行样 A / B：</span>{fmtN(detail.parallelA, 3)} / {fmtN(detail.parallelB, 3)}</div>
            <div><span className="biz-muted">计算结果 / RPD：</span><b>{fmtN(detail.calcResult, 3)} {detail.unit}</b>（RPD {fmtN(detail.rpdPct, 2)}%）</div>
            <div><span className="biz-muted">加标回收：</span>{detail.spikeAdded ? `${fmtN(detail.recoveryPct, 1)}%` : '未加标'}</div>
            <div><span className="biz-muted">三轨限值（日均/瞬时/内控）：</span>{fmtN(detail.gbDailyLimit)} / {fmtN(detail.gbInstLimit)} / {fmtN(detail.corpInnerLimit)}</div>
            <div><span className="biz-muted">三级签名：</span>录入 {detail.analyst || '--'} → 复核 {detail.reviewer || '--'} → 发布 {detail.approver || '--'}</div>
            {detail.rejectReason && <div><span className="biz-muted">退回说明：</span><span style={{ color: '#ef4444' }}>{detail.rejectReason}</span></div>}
          </div>
        </Drawer>
      )}

      {open && (
        <Drawer
          title="录入化验原始测定与质控数据"
          onClose={() => setOpen(false)}
          footer={
            <>
              <Btn onClick={() => setOpen(false)}>取消</Btn>
              <Btn
                kind="pri"
                loading={busy}
                onClick={() => run(
                  () => biz.post('/t41-lims/worksheets', {
                    plantId: Number(form.plantId),
                    itemName: form.itemName,
                    itemCode: form.itemCode,
                    methodCode: form.methodCode,
                    unit: form.unit,
                    titrationVol: numVal(form.titrationVol),
                    blankVol: numVal(form.blankVol),
                    factor: numVal(form.factor),
                    absorbance: numVal(form.absorbance),
                    dilution: numVal(form.dilution) || 1,
                    parallelA: numVal(form.parallelA),
                    parallelB: numVal(form.parallelB),
                    spikeAdded: numVal(form.spikeAdded),
                    gbDailyLimit: numVal(form.gbDailyLimit),
                    gbInstLimit: numVal(form.gbInstLimit),
                    corpInnerLimit: numVal(form.corpInnerLimit),
                  }),
                  '原始记录已保存，服务端已完成公式核定',
                ).then(ok => { if (ok) { setOpen(false); reload() } })}
              >
                保存原始记录
              </Btn>
            </>
          }
        >
          <div className="biz-alert" style={{ marginBottom: 12 }}>
            实时公式预览：测定结果 <b>{fmtN(live.calc, 3)} {form.unit}</b>
            {' · '}RPD <b>{live.rpd != null ? `${fmtN(live.rpd, 2)}%` : '--'}</b>
            {' · '}回收率 <b>{live.rec != null ? `${fmtN(live.rec, 1)}%` : '--'}</b>
          </div>
          <Field label="所属厂站" req>
            <PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => setForm({ ...form, plantId: v })} />
          </Field>
          <Field label="检测项目" req><Input value={form.itemName} onChange={v => setForm({ ...form, itemName: v })} /></Field>
          <Field label="指标编码" req><Input value={form.itemCode} onChange={v => setForm({ ...form, itemCode: v })} /></Field>
          <Field label="国标方法"><Input value={form.methodCode} onChange={v => setForm({ ...form, methodCode: v })} /></Field>
          <Field label="计量单位"><Input value={form.unit} onChange={v => setForm({ ...form, unit: v })} /></Field>
          <Field label="滴定体积 (mL)"><Input type="number" value={form.titrationVol} onChange={v => setForm({ ...form, titrationVol: v })} /></Field>
          <Field label="空白体积 (mL)"><Input type="number" value={form.blankVol} onChange={v => setForm({ ...form, blankVol: v })} /></Field>
          <Field label="换算系数 / 稀释倍数">
            <div style={{ display: 'flex', gap: 8 }}>
              <Input type="number" value={form.factor} onChange={v => setForm({ ...form, factor: v })} placeholder="系数" />
              <Input type="number" value={form.dilution} onChange={v => setForm({ ...form, dilution: v })} placeholder="稀释倍数" />
            </div>
          </Field>
          <Field label="平行样 A / B">
            <div style={{ display: 'flex', gap: 8 }}>
              <Input type="number" value={form.parallelA} onChange={v => setForm({ ...form, parallelA: v })} placeholder="平行样 A" />
              <Input type="number" value={form.parallelB} onChange={v => setForm({ ...form, parallelB: v })} placeholder="平行样 B" />
            </div>
          </Field>
          <Field label="加标理论值（用于计算回收率）"><Input type="number" value={form.spikeAdded} onChange={v => setForm({ ...form, spikeAdded: v })} /></Field>
          <Field label="三轨限值：国标日均 / 瞬时 / 企标内控">
            <div style={{ display: 'flex', gap: 8 }}>
              <Input type="number" value={form.gbDailyLimit} onChange={v => setForm({ ...form, gbDailyLimit: v })} placeholder="国标日均" />
              <Input type="number" value={form.gbInstLimit} onChange={v => setForm({ ...form, gbInstLimit: v })} placeholder="修改单瞬时" />
              <Input type="number" value={form.corpInnerLimit} onChange={v => setForm({ ...form, corpInnerLimit: v })} placeholder="企标内控" />
            </div>
          </Field>
        </Drawer>
      )}
    </>
  )
}

function ComparePanel({ rows, plants, plantId, q, reload, canEdit, focusId }) {
  const [run, busy] = useAct()
  const [open, setOpen] = useState(false)
  const [form, setForm] = useState({
    plantId: plantId || (plants[0]?.id ? String(plants[0].id) : ''),
    instrumentName: '出水在线 COD 分析仪 #1',
    itemName: 'COD',
    onlineVal: '32.5',
    labVal: '25.0',
    thresholdPct: '10',
  })

  const filtered = useMemo(() => sortFocusTop(rows.filter(x => !q || [
    x.instrumentName, x.itemName, x.workOrderCode, x.creator,
  ].join(' ').toLowerCase().includes(q.toLowerCase())), focusId), [rows, q, focusId])

  return (
    <>
      <div className="biz-stat-grid">
        <Stat k="比对记录总数" v={rows.length} tone="blue" />
        <Stat k="比对超差仪器" v={rows.filter(x => x.isOverDiff).length} tone="red" />
        <Stat k="已下发校准工单" v={rows.filter(x => !!x.workOrderCode).length} tone="green" />
      </div>

      <Card
        title="在线监测仪表手工比对与自动派修"
        ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setOpen(true)}>新增手工比对</Btn> : null}
      >
        <Table
          rows={filtered}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无仪表比对记录"
          columns={[
            { k: 'plantId', t: '厂站', r: r => plantNameOf(plants, r.plantId) },
            { k: 'instrumentName', t: '在线仪表名称', r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.instrumentName}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'itemName', t: '比对因子' },
            { k: 'onlineVal', t: '在线示值', num: true, r: r => fmtN(r.onlineVal, 3) },
            { k: 'labVal', t: '实验实测', num: true, r: r => fmtN(r.labVal, 3) },
            {
              k: 'relErrorPct',
              t: '相对误差',
              num: true,
              r: r => <Tag c={r.isOverDiff ? 'red' : 'green'}>{fmtN(r.relErrorPct, 2)}%</Tag>,
            },
            { k: 'thresholdPct', t: '允许误差上限', num: true, r: r => `${fmtN(r.thresholdPct, 1)}%` },
            { k: 'compareAt', t: '比对时间', r: r => fmtT(r.compareAt) },
            {
              k: 'op',
              t: '校准联动',
              r: r => r.workOrderCode
                ? <Tag c="blue">已派修 {r.workOrderCode}</Tag>
                : r.isOverDiff
                  ? (canEdit
                    ? <Btn sm kind="danger" loading={busy} onClick={() => run(() => biz.post(`/t41-lims/compare/${r.id}/to-wo`, {}), '已生成仪表校准维修工单').then(ok => ok && reload())}>超差派单校准</Btn>
                    : <span className="biz-muted">只读</span>)
                  : <span className="biz-muted">比对合格</span>,
            },
          ]}
        />
      </Card>

      {open && (
        <Drawer
          title="新增在线仪表手工比对记录"
          onClose={() => setOpen(false)}
          footer={
            <>
              <Btn onClick={() => setOpen(false)}>取消</Btn>
              <Btn
                kind="pri"
                loading={busy}
                onClick={() => run(
                  () => biz.post('/t41-lims/compare', {
                    plantId: Number(form.plantId),
                    instrumentName: form.instrumentName,
                    itemName: form.itemName,
                    onlineVal: numVal(form.onlineVal),
                    labVal: numVal(form.labVal),
                    thresholdPct: numVal(form.thresholdPct) || 10,
                  }),
                  '比对记录已保存',
                ).then(ok => { if (ok) { setOpen(false); reload() } })}
              >
                保存比对结果
              </Btn>
            </>
          }
        >
          <Field label="所属厂站" req>
            <PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => setForm({ ...form, plantId: v })} />
          </Field>
          <Field label="在线仪表名称" req><Input value={form.instrumentName} onChange={v => setForm({ ...form, instrumentName: v })} /></Field>
          <Field label="监测因子" req><Input value={form.itemName} onChange={v => setForm({ ...form, itemName: v })} /></Field>
          <Field label="在线仪表实时示值" req><Input type="number" value={form.onlineVal} onChange={v => setForm({ ...form, onlineVal: v })} /></Field>
          <Field label="实验室国标实测值" req><Input type="number" value={form.labVal} onChange={v => setForm({ ...form, labVal: v })} /></Field>
          <Field label="允许相对误差阈值 (%)"><Input type="number" value={form.thresholdPct} onChange={v => setForm({ ...form, thresholdPct: v })} /></Field>
        </Drawer>
      )}
    </>
  )
}

function HazwastePanel({ rows, plants, plantId, q, reload, canEdit, canApprove, focusId }) {
  const [run, busy] = useAct()
  const [open, setOpen] = useState(false)
  const [form, setForm] = useState({
    plantId: plantId || (plants[0]?.id ? String(plants[0].id) : ''),
    batchNo: 'HW49-' + new Date().toISOString().slice(0, 10).replace(/-/g, '') + '-' + String(rows.length + 1).padStart(2, '0'),
    wasteCode: 'HW49',
    chemicalName: 'COD 重铬酸钾废液',
    weightKg: '15.5',
    storageZone: '危废暂存间 A 区',
    disposalUnit: '市危废集中处置中心',
  })

  const filtered = useMemo(() => sortFocusTop(rows.filter(x => !q || [
    x.batchNo, x.chemicalName, x.wasteCode, x.manifestNo, x.disposalUnit,
  ].join(' ').toLowerCase().includes(q.toLowerCase())), focusId), [rows, q, focusId])

  const advance = async r => {
    const nextStatus = r.status === 'stored' ? 'transferred' : 'disposed'
    const manifestNo = r.manifestNo || (nextStatus === 'transferred' ? await askText('请输入危险废物转移联单编号', { required: true, okText: '确认转运' }) : r.manifestNo)
    if (nextStatus === 'transferred' && !manifestNo) return
    const ok = await run(() => biz.put(`/t41-lims/hazwaste/${r.id}`, { ...r, status: nextStatus, manifestNo }), '危废台账状态已更新')
    if (ok) reload()
  }

  return (
    <>
      <div className="biz-stat-grid">
        <Stat k="危废批次" v={rows.length} tone="blue" />
        <Stat k="在库暂存 (kg)" v={fmtN(rows.filter(x => x.status === 'stored').reduce((a, b) => a + (Number.isFinite(b.weightKg) ? b.weightKg : 0), 0), 1)} tone="orange" />
        <Stat k="已转运/处置" v={rows.filter(x => x.status !== 'stored').length} tone="green" />
      </div>

      <Card title="HW49 实验室危废暂存与合规转运台账" ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setOpen(true)}>入库登记</Btn> : null}>
        <Table
          rows={filtered}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无危废暂存记录"
          columns={[
            { k: 'batchNo', t: '批次编号', r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.batchNo}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'plantId', t: '厂站', r: r => plantNameOf(plants, r.plantId) },
            { k: 'wasteCode', t: '危废代码' },
            { k: 'chemicalName', t: '废液名称与成分' },
            { k: 'weightKg', t: '重量 (kg)', num: true, r: r => fmtN(r.weightKg, 2) },
            { k: 'storageZone', t: '暂存区域' },
            { k: 'manifestNo', t: '转移联单号', r: r => r.manifestNo || '--' },
            { k: 'disposalUnit', t: '接收处置单位' },
            { k: 'status', t: '状态', r: r => statusTag(r.status) },
            {
              k: 'op',
              t: '操作',
              r: r => r.status !== 'disposed' ? (
                (r.status === 'stored' ? canEdit : canApprove) ? (
                  <Btn sm kind="ok" loading={busy} onClick={() => advance(r)}>
                    {r.status === 'stored' ? '填报联单转运' : '确认处置销号'}
                  </Btn>
                ) : <span className="biz-muted">只读</span>
              ) : <span className="biz-muted">已销号</span>,
            },
          ]}
        />
      </Card>

      {open && (
        <Drawer
          title="实验室 HW49 危废入库登记"
          onClose={() => setOpen(false)}
          footer={
            <>
              <Btn onClick={() => setOpen(false)}>取消</Btn>
              <Btn
                kind="pri"
                loading={busy}
                onClick={() => run(
                  () => biz.post('/t41-lims/hazwaste', {
                    ...form,
                    plantId: Number(form.plantId),
                    weightKg: numVal(form.weightKg),
                  }),
                  '危废入库记录已保存',
                ).then(ok => { if (ok) { setOpen(false); reload() } })}
              >
                保存入库
              </Btn>
            </>
          }
        >
          <Field label="所属厂站" req>
            <PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => setForm({ ...form, plantId: v })} />
          </Field>
          <Field label="危废批次号" req><Input value={form.batchNo} onChange={v => setForm({ ...form, batchNo: v })} /></Field>
          <Field label="危废代码"><Input value={form.wasteCode} onChange={v => setForm({ ...form, wasteCode: v })} /></Field>
          <Field label="废液名称与成分" req><Input value={form.chemicalName} onChange={v => setForm({ ...form, chemicalName: v })} /></Field>
          <Field label="暂存重量 (kg)" req><Input type="number" value={form.weightKg} onChange={v => setForm({ ...form, weightKg: v })} /></Field>
          <Field label="暂存间位置"><Input value={form.storageZone} onChange={v => setForm({ ...form, storageZone: v })} /></Field>
          <Field label="合同处置单位"><Input value={form.disposalUnit} onChange={v => setForm({ ...form, disposalUnit: v })} /></Field>
        </Drawer>
      )}
    </>
  )
}
