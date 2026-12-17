// 运维考核：外委合同台账、考核指标（集团下发 / 本级维护）、月度考核评分（扣分须说明、得分率趋势）
import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Chart } from '../../components/ui'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, Search, Check, fmtN, fmtT, today, thisMonth, prevMonth, toast, light,
} from './kit'
import { Staff, Shifts, Certs } from './AssessStaff'

export default function Assess({ sub }) {
  if (sub === 'staff') return <><div className="biz-alert biz-warn">特种作业证重点关注：电工、有限空间、化验及危化证到期前 30 天红标，已过期标红；可从证书临期卡片进入状态筛选。</div><Staff /></>
  if (sub === 'shifts') return <Shifts />
  if (sub === 'certs') return <><div className="biz-alert biz-warn">电工、有限空间、化验及危化特种作业证：30 天内到期与已过期均红标，可按证书类型和状态筛选。</div><Certs /></>
  if (sub === 'indicators') return <Indicators />
  if (sub === 'score') return <Scores />
  return <Contracts />
}

export const gradeColor = { 优秀: 'green', 良好: 'blue', 合格: 'orange', 不合格: 'red' }
const GradeTag = ({ g }) => g && g !== '-' ? <Tag c={gradeColor[g] || 'gray'}>{g}</Tag> : <span className="biz-muted">--</span>
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const pctColor = p => p == null ? undefined : p >= 90 ? '#047857' : p >= 80 ? '#1677ff' : p >= 60 ? '#d97706' : '#dc2626'
const pctTag = p => p == null ? 'gray' : p >= 90 ? 'green' : p >= 80 ? 'blue' : p >= 60 ? 'orange' : 'red'
const pctBarColor = p => p >= 90 ? '#10b981' : p >= 80 ? '#1677ff' : p >= 60 ? '#f59e0b' : '#ef4444'
const csvVal = v => (v == null || v === '' || (typeof v === 'number' && !Number.isFinite(v)) ? '--' : v)
const csvNum = (v, n = 1) => (v == null || v === '' || !Number.isFinite(Number(v)) ? '--' : Number(v).toFixed(n))
const contractStateLabel = c => c.status !== 'active' ? (c.statusName || '已终止') : c.days < 0 ? '已到期' : c.days <= 30 ? `${c.days}天后到期` : (c.statusName || '履约中')
const isUnmetScore = x => {
  const full = Number(x?.fullScore), total = Number(x?.total)
  if (!(full > 0) || !Number.isFinite(total)) return false
  return total * 100 / full < 85 || total < full
}

async function loadAllAssessScores(params = {}) {
  const first = await biz.get('/assess/scores', { ...params, page: 1, size: 200 })
  const list = [...(first?.list || [])]
  const total = Number(first?.total || list.length)
  for (let p = 2; list.length < total && p <= 10; p += 1) {
    const next = await biz.get('/assess/scores', { ...params, page: p, size: 200 })
    const rows = next?.list || []
    if (!rows.length) break
    list.push(...rows)
  }
  return list
}

function ScoreMeter({ pct, label }) {
  const safe = Math.max(0, Math.min(100, Number(pct) || 0))
  const c = pctBarColor(safe)
  return <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
    <div style={{ flex: 1, height: 6, borderRadius: 3, background: '#eef2f6', overflow: 'hidden' }}>
      <div style={{ width: `${safe}%`, height: '100%', background: c, borderRadius: 3 }} />
    </div>
    {label != null && <span style={{ ...NUM_STYLE, fontSize: 12, fontWeight: 600, color: pctColor(safe), minWidth: 48, textAlign: 'right' }}>{label}</span>}
  </div>
}

// 合同状态：已终止 / 已到期 / 即将到期（30 天内）/ 履约中
function ContractState({ c }) {
  if (c.status !== 'active') return <Tag c="gray">{c.statusName || '已终止'}</Tag>
  if (c.days < 0) return <Tag c="red">已到期</Tag>
  if (c.days <= 30) return <Tag c="orange">{c.days} 天后到期</Tag>
  return <Tag c="green">{c.statusName || '履约中'}</Tag>
}

// ---------------------------------------------------------------- 外委合同
function Contracts() {
  const go = useNavigate()
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), status = qs('status'), kw = qs('kw'), qual = qs('qual')
  const st = useLoad(() => biz.get('/assess/contracts', { plantId, status, kw }), [plantId, status, kw])
  const [edit, setEdit] = useState(null)
  const editable = can('assess.contract.edit')
  const d = st.data
  const allContracts = d?.list || []
  const scoredContracts = allContracts.filter(c => c.lastTotal != null)
  const avgLast = scoredContracts.length ? scoredContracts.reduce((a, c) => a + Number(c.lastTotal || 0), 0) / scoredContracts.length : null
  const unmetContracts = allContracts.filter(c => c.lastTotal != null && Number(c.lastTotal) < 85)
  const shown = qual === 'unmet' ? unmetContracts : allContracts
  const exportContracts = () => {
    if (!shown.length) return
    exportCsv(
      `外委运维合同台账_${today()}.csv`,
      ['合同编号', '合同名称', '厂站', '运维单位', '联系人', '联系电话', '开始日期', '结束日期', '金额(万元)', '距到期天数', '状态', '最近考核月份', '最近考核得分', '最近考核等级', '运维范围', '备注'],
      shown.map(c => [
        csvVal(c.code), csvVal(c.name), csvVal(c.plantName), csvVal(c.vendor), csvVal(c.contact), csvVal(c.phone),
        csvVal(c.startDay), csvVal(c.endDay), csvNum(c.amount, 2),
        c.status === 'active' && c.endDay ? c.days : '--',
        contractStateLabel(c),
        csvVal(c.lastMonth), csvNum(c.lastTotal, 1), csvVal(c.lastGrade),
        csvVal(c.scope), csvVal(c.remark),
      ])
    )
    toast.ok(`已导出 ${shown.length} 条外委合同`)
  }
  return <>
    {d && <div className="biz-stats">
      <Stat k="履约中合同" v={d.stats?.active} unit="份" icon="clipboard" tone="blue" color="#1677ff" onClick={() => setQs({ status: 'active' })} />
      <Stat k="30 天内到期" v={d.stats?.expiring} unit="份" icon="clock" tone={d.stats?.expiring ? 'orange' : 'green'} color={d.stats?.expiring ? '#ea580c' : '#16a34a'} />
      <Stat k="履约中合同金额" v={fmtN(d.stats?.amount)} unit="万元" icon="chart" tone="aqua" />
      <Stat k="最近考核均分" v={avgLast == null ? '--' : fmtN(avgLast, 1)} unit={avgLast == null ? '' : '分'} icon="checkCircle" tone={avgLast == null ? 'gray' : avgLast >= 80 ? 'green' : avgLast >= 60 ? 'orange' : 'red'} color={pctColor(avgLast)} />
      <Stat k="合同总数" v={d.list?.length} unit="份" icon="folder" tone="gray" onClick={() => setQs({ status: '', qual: '' })} />
    </div>}
    <Card flush title="外委运维合同" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />
      <Select value={status} onChange={v => setQs({ status: v })} all="全部状态" options={[{ v: 'active', n: '履约中' }, { v: 'terminated', n: '已终止' }]} />
      <Btn sm kind={qual !== 'unmet' ? 'pri' : undefined} onClick={() => setQs({ qual: '' })}>全部 ({allContracts.length})</Btn>
      <Btn sm kind={qual === 'unmet' ? 'pri' : undefined} onClick={() => setQs({ qual: 'unmet' })}>未达标(&lt;85) ({unmetContracts.length})</Btn>
      <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="编号/名称/单位" />
      <Btn sm icon="file" disabled={!shown.length} onClick={exportContracts}>导出 CSV</Btn>
      {editable && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增合同</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={shown} empty="暂无合同" rowClass={c => c.status === 'active' && c.days < 0 && 'biz-row-over'} columns={[
        { k: 'code', t: '合同编号', w: 130, r: c => <span style={NUM_STYLE}>{c.code}</span> },
        { k: 'name', t: '合同名称', w: 190 },
        { k: 'plantName', t: '厂站', w: 130 },
        { k: 'vendor', t: '运维单位', w: 150 },
        { k: 'period', t: '合同期', w: 185, r: c => <span style={NUM_STYLE}>{c.startDay || '--'} ~ {c.endDay || '--'}</span> },
        { k: 'amount', t: '金额（万元）', w: 115, num: true, r: c => <span style={NUM_STYLE}>{fmtN(c.amount)}</span> },
        { k: 'status', t: '状态', w: 110, r: c => <ContractState c={c} /> },
        { k: 'last', t: '最近考核', w: 195, r: c => c.lastMonth ? <span style={NUM_STYLE}>{c.lastMonth} · <b style={{ color: c.lastGrade === '不合格' ? '#dc2626' : c.lastGrade === '优秀' ? '#047857' : undefined }}>{fmtN(c.lastTotal, 1)}</b> 分 <GradeTag g={c.lastGrade} /></span> : <span className="biz-muted">未考核</span> },
        { k: 'op', t: '操作', w: 130, r: c => <span style={{ display: 'flex', gap: 6 }}>
          <Btn sm kind="link" onClick={() => setEdit({ ...c, _view: !editable })}>{editable ? '编辑' : '查看'}</Btn>
          <a onClick={() => go(`/biz/assess/score?contractId=${c.id}`)}>考核记录</a>
        </span> },
      ]} />}
    </Card>
    {edit && <ContractEdit c={edit} onClose={() => setEdit(null)} onDone={() => { setEdit(null); st.reload() }} />}
  </>
}

function ContractEdit({ c, onClose, onDone }) {
  const plants = usePlants()
  const ro = !!c._view
  const [f, setF] = useState({
    plantId: c.plantId ? String(c.plantId) : '', name: c.name || '', vendor: c.vendor || '', contact: c.contact || '', phone: c.phone || '',
    scope: c.scope || '', startDay: c.startDay || '', endDay: c.endDay || '', amount: c.amount == null ? '' : String(c.amount),
    status: c.status || 'active', remark: c.remark || '',
  })
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const b = k => ({ value: f[k], disabled: ro, onChange: v => setF(x => ({ ...x, [k]: v })) })
  const submit = () => {
    if (!f.plantId || !f.name.trim() || !f.vendor.trim()) return window.alert('厂站、合同名称、运维单位必填')
    if (!f.startDay || !f.endDay) return window.alert('请填写合同起止日期')
    if (f.endDay < f.startDay) return window.alert('结束日期不能早于开始日期')
    const amount = f.amount === '' ? 0 : Number(f.amount)
    if (isNaN(amount) || amount < 0) return window.alert('合同金额应为不小于 0 的数字')
    const body = { ...f, plantId: Number(f.plantId), amount }
    run(() => c.id ? biz.put(`/assess/contracts/${c.id}`, body) : biz.post('/assess/contracts', body), '合同已保存').then(r => r && onDone())
  }
  return <Modal title={ro ? `合同 ${c.code}` : c.id ? `编辑合同 ${c.code}` : '新增外委合同'} width={680} onClose={onClose}
    footer={ro ? <Btn onClick={onClose}>关闭</Btn> : <><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect plants={plants} all={false} {...b('plantId')} /></Field>
      <Field label="合同名称" req><Input {...b('name')} /></Field>
      <Field label="运维单位" req><Input {...b('vendor')} /></Field>
      <Field label="金额（万元）"><Input type="number" min="0" step="any" {...b('amount')} /></Field>
      <Field label="联系人"><Input {...b('contact')} /></Field>
      <Field label="联系电话"><Input {...b('phone')} /></Field>
      <Field label="开始日期" req><Input type="date" {...b('startDay')} /></Field>
      <Field label="结束日期" req><Input type="date" {...b('endDay')} /></Field>
      {c.id && <Field label="状态"><Select {...b('status')} options={[{ v: 'active', n: '履约中' }, { v: 'terminated', n: '已终止' }]} /></Field>}
      <Field label="运维范围" full><Area {...b('scope')} placeholder="运维内容、考核范围" /></Field>
      <Field label="备注" full><Input {...b('remark')} /></Field>
    </div>
    {c.creator && <div className="biz-muted" style={{ marginTop: 10 }}>录入人：{c.creator}</div>}
  </Modal>
}

// ---------------------------------------------------------------- 考核指标
function Indicators() {
  const { can } = useBiz()
  const st = useLoad(() => biz.get('/assess/indicators'), [])
  const [edit, setEdit] = useState(null)
  const editable = can('assess.indicator.edit')
  const d = st.data
  const byCat = useMemo(() => {
    const m = {}; (d?.list || []).filter(x => x.enabled).forEach(x => { m[x.category] = (m[x.category] || 0) + x.weight }); return Object.entries(m)
  }, [d])
  const cats = useMemo(() => [...new Set((d?.list || []).map(x => x.category).filter(Boolean))], [d])
  const fullOk = d ? Math.abs(d.fullScore - 100) <= 0.001 : true
  const catChart = useMemo(() => {
    if (!byCat.length) return null
    const sorted = [...byCat].sort((a, b) => a[1] - b[1])
    return light({
      animation: false,
      grid: { left: 86, right: 48, top: 14, bottom: 24 },
      xAxis: { type: 'value', name: '分', min: 0, max: Math.max(40, ...sorted.map(([, v]) => Math.ceil(v / 10) * 10)) },
      yAxis: { type: 'category', data: sorted.map(([k]) => k) },
      series: [{
        name: '权重分值', type: 'bar', barMaxWidth: 18,
        itemStyle: { borderRadius: [0, 4, 4, 0], color: fullOk ? '#1677ff' : '#f59e0b' },
        label: { show: true, position: 'right', formatter: '{c} 分', fontFamily: 'DIN Alternate, Roboto Mono, monospace', color: '#0f172a' },
        data: sorted.map(([, v]) => Number(v.toFixed(1))),
      }],
    })
  }, [byCat, fullOk])
  const exportIndicators = () => {
    const list = d?.list || []
    if (!list.length) return
    const full = Number(d?.fullScore || 0)
    exportCsv(
      `考核指标权重台账_${today()}.csv`,
      ['序号', '类别', '指标名称', '分值', '占启用满分比(%)', '评分方法', '维护组织', '状态', '权限'],
      list.map(x => [
        csvVal(x.sort),
        csvVal(x.category),
        csvVal(x.name),
        csvNum(x.weight, 1),
        x.enabled && full > 0 ? (Number(x.weight) * 100 / full).toFixed(1) : '--',
        csvVal(x.method),
        csvVal(x.orgName),
        x.enabled ? '启用' : '停用',
        x.writable ? '可编辑' : '上级下发',
      ])
    )
    toast.ok(`已导出 ${list.length} 条考核指标`)
  }
  return <>
    {d && <div className="biz-stats">
      <Stat k="启用指标满分合计" v={fmtN(d.fullScore, 1)} unit="分" icon="checkCircle" tone={fullOk ? 'green' : 'red'} color={fullOk ? '#16a34a' : '#dc2626'} sub={fullOk ? '满分口径已对齐 100 分' : '建议调整权重至 100 分'} />
      <Stat k="启用指标" v={(d.list || []).filter(x => x.enabled).length} unit="项" icon="clipboard" tone="blue" />
      {byCat.slice(0, 4).map(([k, v]) => <Stat key={k} k={k} v={fmtN(v, 1)} unit="分" sub={`占比 ${d.fullScore > 0 ? fmtN(v * 100 / d.fullScore, 1) : 0}%`} />)}
    </div>}
    {d && !fullOk && <div className="biz-alert biz-warn">启用指标权重合计为 {fmtN(d.fullScore, 1)} 分，建议调整为 100 分，便于得分率与等级换算。</div>}
    {catChart && <Card title="考核维度权重构成" sub="启用指标按维度汇总（满分基准 100 分）">
      <div className="biz-chart" style={{ height: Math.max(150, byCat.length * 32 + 36) }}><Chart option={catChart} /></div>
    </Card>}
    <Card flush title="考核指标" ext={<>
      <span className="biz-muted">月度考核按启用指标逐项打分；上级下发的指标只读</span>
      <Btn sm icon="file" disabled={!d?.list?.length} onClick={exportIndicators}>导出 CSV</Btn>
      {editable && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增指标</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={d.list} empty="尚未配置考核指标" columns={[
        { k: 'sort', t: '序号', w: 60, num: true, r: x => <span style={NUM_STYLE}>{x.sort ?? '--'}</span> },
        { k: 'category', t: '类别', w: 110, r: x => <Tag c="blue">{x.category}</Tag> },
        { k: 'name', t: '指标名称', w: 190 },
        { k: 'weight', t: '分值', w: 80, num: true, r: x => <b style={NUM_STYLE}>{fmtN(x.weight, 1)}</b> },
        { k: 'method', t: '评分方法', r: x => <span style={{ whiteSpace: 'pre-wrap' }}>{x.method}</span> },
        { k: 'orgName', t: '维护组织', w: 140 },
        { k: 'enabled', t: '状态', w: 76, r: x => x.enabled ? <Tag c="green">启用</Tag> : <Tag c="gray">停用</Tag> },
        { k: 'op', t: '操作', w: 90, r: x => editable && (x.writable ? <Btn sm kind="link" onClick={() => setEdit(x)}>编辑</Btn> : <span className="biz-muted">上级下发</span>) },
      ]} />}
    </Card>
    {edit && <IndEdit x={edit} cats={cats} onClose={() => setEdit(null)} onDone={() => { setEdit(null); st.reload() }} />}
  </>
}

function IndEdit({ x, cats, onClose, onDone }) {
  const [f, setF] = useState({ category: x.category || cats[0] || '', name: x.name || '', weight: x.weight == null ? '' : String(x.weight), method: x.method || '', sort: String(x.sort ?? 0), enabled: x.enabled ?? true })
  const [run, busy] = useAct()
  const b = k => ({ value: f[k], onChange: v => setF(s => ({ ...s, [k]: v })) })
  const submit = () => {
    if (!f.category.trim() || !f.name.trim()) return window.alert('类别和指标名称必填')
    const weight = Number(f.weight), sort = Number(f.sort) || 0
    if (!(weight > 0) || weight > 100) return window.alert('分值应大于 0 且不超过 100')
    const body = { ...f, category: f.category.trim(), name: f.name.trim(), weight, sort }
    run(() => x.id ? biz.put(`/assess/indicators/${x.id}`, body) : biz.post('/assess/indicators', body), '指标已保存').then(r => r && onDone())
  }
  return <Modal title={x.id ? '编辑考核指标' : '新增考核指标'} width={560} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="类别" req hint="可选已有类别或直接输入"><Input list="biz-ind-cats" {...b('category')} /><datalist id="biz-ind-cats">{cats.map(c => <option key={c} value={c} />)}</datalist></Field>
      <Field label="指标名称" req><Input {...b('name')} /></Field>
      <Field label="分值" req><Input type="number" min="0" step="any" {...b('weight')} /></Field>
      <Field label="排序"><Input type="number" {...b('sort')} /></Field>
      <Field label="评分方法" full><Area {...b('method')} placeholder="扣分规则，如：出水超标一次扣 2 分，扣完为止" /></Field>
      <Field full><Check checked={f.enabled} onChange={v => setF(s => ({ ...s, enabled: v }))}>启用</Check></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- 月度考核
function Scores() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const month = qs('month'), plantId = qs('plantId'), contractId = qs('contractId'), id = qs('id'), qual = qs('qual')
  const [page, setPage] = useState(1)
  const [form, setForm] = useState(null)
  const [exporting, setExporting] = useState(false)
  const cts = useLoad(() => biz.get('/assess/contracts'), [])
  const st = useLoad(() => biz.get('/assess/scores', { month, plantId, contractId, page, size: 20 }), [month, plantId, contractId, page])
  const allSt = useLoad(() => loadAllAssessScores({ month, plantId, contractId }), [month, plantId, contractId])
  const tr = useLoad(() => biz.get('/assess/scores/trend', { plantId, contractId }), [plantId, contractId])
  const d = st.data
  const contracts = cts.data?.list || []
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { st.reload(); allSt.reload(); tr.reload(); cts.reload() }
  const chart = useMemo(() => {
    const t = tr.data
    if (!t?.months?.length) return null
    return light({
      animation: false,
      legend: { data: ['得分率', '考核数'] },
      grid: { left: 48, right: 44, top: 38, bottom: 28 },
      xAxis: { type: 'category', data: t.months },
      yAxis: [{ type: 'value', name: '%', min: 0, max: 100 }, { type: 'value', name: '份', minInterval: 1, splitLine: { show: false } }],
      series: [
        {
          name: '得分率', type: 'line', smooth: true, connectNulls: true, data: t.avgPct,
          label: { show: true, color: '#1677ff', fontFamily: 'DIN Alternate, Roboto Mono, monospace', formatter: p => p.value == null ? '' : `${p.value}%` },
          markLine: {
            silent: true, symbol: 'none', label: { fontSize: 11 },
            data: [
              { yAxis: 80, lineStyle: { color: '#10b981', type: 'dashed' }, label: { formatter: '达标 80%', color: '#047857' } },
              { yAxis: 60, lineStyle: { color: '#ef4444', type: 'dashed' }, label: { formatter: '合格 60%', color: '#dc2626' } },
            ],
          },
        },
        { name: '考核数', type: 'bar', yAxisIndex: 1, barWidth: 18, itemStyle: { color: '#bfd6f6', borderRadius: [4, 4, 0, 0] }, data: t.count },
      ],
    })
  }, [tr.data])

  const plantCards = useMemo(() => {
    const rows = d?.list || []
    const map = new Map()
    rows.forEach(x => {
      if (!(x.fullScore > 0)) return
      const key = String(x.plantId || x.plantName || x.id)
      const pct = x.total * 100 / x.fullScore
      const cur = map.get(key) || { plantId: x.plantId, plantName: x.plantName || '未命名厂站', count: 0, pctSum: 0, totalSum: 0, fullSum: 0, fail: 0, good: 0 }
      cur.count += 1
      cur.pctSum += pct
      cur.totalSum += x.total
      cur.fullSum += x.fullScore
      if (pct >= 80) cur.good += 1
      if (pct < 60) cur.fail += 1
      map.set(key, cur)
    })
    if (!map.size && !month && contracts.length) {
      contracts.filter(c => c.status === 'active' && c.lastTotal != null).forEach(c => {
        const key = String(c.plantId || c.plantName || c.id)
        const cur = map.get(key) || { plantId: c.plantId, plantName: c.plantName || '未命名厂站', count: 0, pctSum: 0, totalSum: 0, fullSum: 0, fail: 0, good: 0 }
        cur.count += 1
        cur.pctSum += Number(c.lastTotal || 0)
        cur.totalSum += Number(c.lastTotal || 0)
        cur.fullSum += 100
        if (c.lastTotal >= 80) cur.good += 1
        if (c.lastTotal < 60) cur.fail += 1
        map.set(key, cur)
      })
    }
    return [...map.values()].map(p => ({
      ...p,
      avgPct: Number((p.pctSum / p.count).toFixed(1)),
      avgTotal: p.totalSum / p.count,
      avgFull: p.fullSum / p.count,
    })).sort((a, b) => b.avgPct - a.avgPct)
  }, [d, month, contracts])

  const rankChart = useMemo(() => {
    if (!plantCards.length) return null
    const asc = [...plantCards].slice(0, 10).reverse()
    return light({
      animation: false,
      grid: { left: 112, right: 56, top: 18, bottom: 26 },
      xAxis: { type: 'value', min: 0, max: 100, name: '%', axisLabel: { formatter: '{value}%' } },
      yAxis: { type: 'category', data: asc.map(x => x.plantName) },
      series: [{
        name: '考核得分率', type: 'bar', barMaxWidth: 18,
        data: asc.map(x => ({
          value: x.avgPct,
          itemStyle: { color: pctBarColor(x.avgPct), borderRadius: [0, 4, 4, 0] },
        })),
        label: { show: true, position: 'right', formatter: '{c}%', fontFamily: 'DIN Alternate, Roboto Mono, monospace', color: '#0f172a' },
        markLine: {
          silent: true, symbol: 'none', label: { fontSize: 11 },
          data: [
            { xAxis: 80, lineStyle: { color: '#10b981', type: 'dashed' }, label: { formatter: '80%', color: '#047857' } },
            { xAxis: 60, lineStyle: { color: '#ef4444', type: 'dashed' }, label: { formatter: '60%', color: '#dc2626' } },
          ],
        },
      }],
    })
  }, [plantCards])

  const rowsList = d?.list || []
  const allRows = allSt.data || rowsList
  const unmetRows = useMemo(() => allRows.filter(isUnmetScore), [allRows])
  const shownRows = qual === 'unmet' ? unmetRows.slice((page - 1) * 20, page * 20) : rowsList
  const shownTotal = qual === 'unmet' ? unmetRows.length : (d?.total || 0)
  const passGoodN = rowsList.filter(x => x.fullScore > 0 && x.total / x.fullScore * 100 >= 80).length
  const failN = rowsList.filter(x => x.fullScore > 0 && x.total / x.fullScore * 100 < 60).length
  const unassessedN = contracts.filter(c => c.status === 'active' && (c.lastMonth || '') < prevMonth() && (c.startDay || '').slice(0, 7) <= prevMonth()).length
  const avgPctVal = d?.total ? Number(d.stats?.avgPct) : null

  const exportScores = async () => {
    const targetRows = qual === 'unmet' ? unmetRows : allRows
    if (!targetRows.length || exporting) return
    setExporting(true)
    try {
      const detailMap = new Map()
      for (let i = 0; i < targetRows.length; i += 8) {
        const batch = targetRows.slice(i, i + 8)
        const settled = await Promise.all(batch.map(x => biz.get(`/assess/scores/${x.id}`).catch(() => null)))
        batch.forEach((x, idx) => { if (settled[idx]?.items) detailMap.set(x.id, settled[idx].items) })
      }
      exportCsv(
        `月度考核结果_${month || '全部月份'}_${qual === 'unmet' ? '未达标及扣分项_' : ''}${today()}.csv`,
        ['考核月份', '厂站', '承包方(运维单位)', '合同名称', '得分', '满分', '得分率(%)', '扣分合计', '扣分项数', '扣分项明细', '等级', '评分人', '总体评价'],
        targetRows.map(x => {
          const full = Number(x.fullScore), total = Number(x.total)
          const pct = full > 0 && Number.isFinite(total) ? (total * 100 / full).toFixed(1) : '--'
          const deductTotal = full > 0 && Number.isFinite(total) ? Math.max(0, full - total).toFixed(1) : '--'
          const items = detailMap.get(x.id)
          const deducts = Array.isArray(items) ? items.filter(it => Number(it.score) < Number(it.weight)) : null
          const deductCount = deducts ? deducts.length : (full > 0 && total < full ? '有扣分' : 0)
          const deductText = deducts
            ? (deducts.length
              ? deducts.map(it => `${it.name}(-${csvNum(Number(it.weight) - Number(it.score), 1)}分${it.remark ? ': ' + it.remark : ''})`).join('；')
              : '无扣分')
            : (full > 0 && total < full ? '存在扣分项' : '--')
          return [
            csvVal(x.month), csvVal(x.plantName), csvVal(x.vendor), csvVal(x.contractName),
            csvNum(x.total, 1), csvNum(x.fullScore, 1), pct, deductTotal, deductCount, deductText,
            csvVal(x.grade && x.grade !== '-' ? x.grade : null), csvVal(x.scorer), csvVal(x.remark),
          ]
        })
      )
      toast.ok(`已导出 ${targetRows.length} 条月度考核记录`)
    } finally {
      setExporting(false)
    }
  }

  return <>
    {d && <div className="biz-stats">
      <Stat k="考核记录" v={d.total} unit="份" icon="clipboard" tone="blue" />
      <Stat k="平均得分率" v={avgPctVal == null ? '--' : fmtN(avgPctVal, 1)} unit={avgPctVal == null ? '' : '%'} icon="chart" tone={avgPctVal == null ? 'gray' : avgPctVal >= 80 ? 'green' : avgPctVal >= 60 ? 'orange' : 'red'} color={pctColor(avgPctVal)} sub="≥80% 良好达标 · ≥90% 优秀" />
      <Stat k="优良达标占比" v={rowsList.length ? fmtN(passGoodN * 100 / rowsList.length, 1) : '--'} unit={rowsList.length ? '%' : ''} icon="checkCircle" tone={rowsList.length && passGoodN === rowsList.length ? 'green' : 'blue'} color={rowsList.length && passGoodN / rowsList.length >= 0.8 ? '#047857' : '#d97706'} sub={`当前页 ${passGoodN}/${rowsList.length} 份达优良`} />
      <Stat k="不合格预警" v={failN} unit="份" icon="alert" tone={failN ? 'red' : 'green'} color={failN ? '#dc2626' : '#16a34a'} sub={failN ? '得分率 <60%，需督办整改' : '当前无不合格记录'} />
      <Stat k="履约中合同" v={contracts.filter(c => c.status === 'active').length} unit="份" icon="folder" tone="aqua" />
      <Stat k={`${prevMonth()} 未考核`} v={unassessedN} unit="份" icon="clock" tone={unassessedN ? 'orange' : 'green'} color={unassessedN ? '#ea580c' : '#16a34a'} onClick={() => pick({ month: prevMonth() })} />
    </div>}
    {plantCards.length > 0 && <Card title="厂站 / 区域经营考核计分卡" sub="绿 ≥80% 达标 · 橙 60%–79.9% 待提升 · 红 <60% 不合格预警" ext={plantId && <Btn sm onClick={() => pick({ plantId: '' })}>查看全部厂站</Btn>}>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: 12 }}>
        {plantCards.map(p => {
          const active = String(p.plantId) === String(plantId)
          return <div key={p.plantId || p.plantName} onClick={() => p.plantId && pick({ plantId: active ? '' : String(p.plantId) })}
            style={{ border: `1px solid ${active ? '#1677ff' : p.fail > 0 ? '#fecaca' : '#e6ecf5'}`, borderRadius: 10, padding: '12px 14px', background: active ? '#eff6ff' : p.fail > 0 ? '#fffafa' : '#fff', cursor: p.plantId ? 'pointer' : 'default' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, marginBottom: 6 }}>
              <b style={{ fontSize: 13.5, color: '#0f172a', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{p.plantName}</b>
              <Tag c={pctTag(p.avgPct)}>{p.avgPct >= 90 ? '优秀' : p.avgPct >= 80 ? '达标' : p.avgPct >= 60 ? '合格' : '预警'}</Tag>
            </div>
            <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', marginBottom: 6 }}>
              <span style={{ ...NUM_STYLE, fontSize: 22, fontWeight: 700, color: pctColor(p.avgPct) }}>{fmtN(p.avgPct, 1)}%</span>
              <span className="biz-muted" style={{ ...NUM_STYLE, fontSize: 12 }}>均分 {fmtN(p.avgTotal, 1)} / {fmtN(p.avgFull, 1)}</span>
            </div>
            <ScoreMeter pct={p.avgPct} />
            <div className="biz-muted" style={{ ...NUM_STYLE, fontSize: 11.5, marginTop: 6, display: 'flex', justifyContent: 'space-between' }}>
              <span>考核 {p.count} 份</span>
              <span style={{ color: p.fail > 0 ? '#dc2626' : '#047857' }}>{p.fail > 0 ? `不合格 ${p.fail} 份` : `优良 ${p.good}/${p.count}`}</span>
            </div>
          </div>
        })}
      </div>
    </Card>}
    <div className="biz-grid2">
      <Card title="厂站考核得分率排名" sub="按平均得分率降序（虚线为 60% 合格线 / 80% 达标线）">
        {rankChart ? <div className="biz-chart" style={{ height: Math.max(240, Math.min(plantCards.length, 10) * 30 + 44) }}><Chart option={rankChart} /></div>
          : d ? <div className="biz-empty">暂无考核排名数据</div> : <Loading st={st} />}
      </Card>
      <Card title="近 6 个月得分率趋势" sub="虚线：≥80% 良好达标 · ≥60% 合格">
        {chart ? <div className="biz-chart" style={{ height: Math.max(240, Math.min(plantCards.length, 10) * 30 + 44) }}><Chart option={chart} /></div>
          : tr.data ? <div className="biz-empty">暂无考核数据</div> : <Loading st={tr} />}
      </Card>
    </div>
    <Card flush title="月度考核记录" ext={<>
      <Input type="month" value={month} max={thisMonth()} onChange={v => pick({ month: v })} />
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={contractId} onChange={v => pick({ contractId: v })} all="全部合同" style={{ maxWidth: 200 }} options={contracts.map(c => ({ v: String(c.id), n: c.name }))} />
      <Btn sm kind={qual !== 'unmet' ? 'pri' : undefined} onClick={() => pick({ qual: '' })}>全部 ({allSt.data ? allRows.length : (d?.total ?? 0)})</Btn>
      <Btn sm kind={qual === 'unmet' ? 'pri' : undefined} onClick={() => pick({ qual: 'unmet' })}>未达标(&lt;85或扣分项) ({unmetRows.length})</Btn>
      <Btn sm icon="file" loading={exporting} disabled={exporting || !(qual === 'unmet' ? unmetRows.length : allRows.length)} onClick={exportScores}>导出 CSV</Btn>
      {can('assess.score') && <Btn kind="pri" onClick={() => setForm({ contractId, month: prevMonth() })}>+ 月度评分</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={shownRows} empty="暂无考核记录" selected={Number(id)} onRow={x => setQs({ id: x.id })} rowClass={x => x.grade === '不合格' && 'biz-row-over'} columns={[
          { k: 'month', t: '月份', w: 88, r: x => <span style={NUM_STYLE}>{x.month}</span> },
          { k: 'contractName', t: '合同', w: 185 },
          { k: 'plantName', t: '厂站', w: 130 },
          { k: 'vendor', t: '运维单位', w: 150 },
          { k: 'total', t: '得分', w: 82, num: true, r: x => { const p = x.fullScore > 0 ? x.total / x.fullScore * 100 : null; return <b style={{ ...NUM_STYLE, color: pctColor(p) }}>{fmtN(x.total, 1)}</b> } },
          { k: 'fullScore', t: '满分', w: 76, num: true, r: x => <span style={NUM_STYLE}>{fmtN(x.fullScore, 1)}</span> },
          { k: 'pct', t: '得分率', w: 92, num: true, r: x => { const p = x.fullScore > 0 ? x.total / x.fullScore * 100 : null; return p != null ? <b style={{ ...NUM_STYLE, color: pctColor(p) }}>{fmtN(p, 1)}%</b> : '--' } },
          { k: 'deduct', t: '扣分', w: 82, num: true, r: x => x.fullScore > 0 && x.total < x.fullScore ? <span className="biz-over" style={NUM_STYLE}>-{fmtN(x.fullScore - x.total, 1)}</span> : <span className="biz-muted" style={NUM_STYLE}>0.0</span> },
          { k: 'grade', t: '等级', w: 82, r: x => <GradeTag g={x.grade} /> },
          { k: 'scorer', t: '评分人', w: 90 },
        ]} />
        <Pager page={page} size={20} total={shownTotal} onChange={setPage} />
      </>}
      <div className="biz-muted" style={{ padding: '0 18px 12px' }}>等级口径：≥90% 优秀，≥80% 良好，≥60% 合格，其余不合格；未达标过滤涵盖得分率 &lt;85% 或存在扣分项记录</div>
    </Card>
    {id && <ScoreDetail id={id} onClose={() => setQs({ id: '' })} onRescore={x => setForm(x)} />}
    {form && <ScoreForm init={form} contracts={contracts.filter(c => c.status === 'active')} onClose={() => setForm(null)}
      onDone={r => { setForm(null); reload(); if (r?.score?.id) setQs({ id: r.score.id }) }} />}
  </>
}

function ScoreDetail({ id, onClose, onRescore }) {
  const { can } = useBiz()
  const st = useLoad(() => biz.get(`/assess/scores/${id}`), [id])
  const d = st.data, s = d?.score
  const exportDetail = () => {
    if (!s || !d?.items?.length) return
    exportCsv(
      `考核评分明细_${s.plantName || d.contract?.plantName || ''}_${s.month}.csv`,
      ['月份', '厂站', '运维单位', '合同', '类别', '指标', '分值', '得分', '扣分', '判定', '扣分说明'],
      d.items.map(x => [
        csvVal(s.month), csvVal(s.plantName || d.contract?.plantName), csvVal(s.vendor || d.contract?.vendor),
        csvVal(d.contract?.name || s.contractName), csvVal(x.category), csvVal(x.name),
        csvNum(x.weight, 1), csvNum(x.score, 1),
        x.score < x.weight ? `-${csvNum(Number(x.weight) - Number(x.score), 1)}` : '0.0',
        x.score < x.weight ? '扣分' : '满分',
        csvVal(x.remark),
      ])
    )
    toast.ok(`已导出 ${d.items.length} 项评分明细`)
  }
  return <Drawer title={s ? `考核评分 · ${s.month}` : '考核评分'} onClose={onClose} width={760}
    footer={s ? <>
      <Btn icon="file" disabled={!d?.items?.length} onClick={exportDetail}>导出 CSV</Btn>
      {can('assess.score') && d.contract?.status === 'active' && <Btn kind="pri" onClick={() => { onClose(); onRescore({ contractId: String(s.contractId), month: s.month }) }}>重新评分</Btn>}
    </> : null}>
    {!d ? <Loading st={st} /> : <>
      <dl className="biz-desc">
        <div className="biz-full"><dt>合同</dt><dd><b>{d.contract?.name || s.contractName}</b> {d.contract?.code}</dd></div>
        <div><dt>厂站</dt><dd>{s.plantName || d.contract?.plantName}</dd></div><div><dt>运维单位</dt><dd>{s.vendor || d.contract?.vendor}</dd></div>
        <div><dt>得分</dt><dd style={NUM_STYLE}><b style={{ fontSize: 18, color: pctColor(s.fullScore > 0 ? s.total * 100 / s.fullScore : null) }}>{fmtN(s.total, 1)}</b> / {fmtN(s.fullScore, 1)}（{s.fullScore > 0 ? fmtN(s.total * 100 / s.fullScore, 1) + '%' : '--'}）</dd></div><div><dt>等级</dt><dd><GradeTag g={s.grade} /></dd></div>
        <div><dt>评分人</dt><dd>{s.scorer}</dd></div><div><dt>评分时间</dt><dd style={NUM_STYLE}>{fmtT(s.updatedAt || s.createdAt)}</dd></div>
        <div className="biz-full"><dt>总体评价</dt><dd>{s.remark || '--'}</dd></div>
      </dl>
      <Table rowKey="indicatorId" rows={d.items} rowClass={x => x.score < x.weight && 'biz-row-over'} columns={[
        { k: 'category', t: '类别', w: 96 }, { k: 'name', t: '指标' },
        { k: 'weight', t: '分值', num: true, w: 68, r: x => <span style={NUM_STYLE}>{fmtN(x.weight, 1)}</span> },
        { k: 'score', t: '得分', num: true, w: 72, r: x => <b style={{ ...NUM_STYLE, color: x.score < x.weight ? '#dc2626' : '#047857' }}>{fmtN(x.score, 1)}</b> },
        { k: 'deduct', t: '扣分', num: true, w: 72, r: x => x.score < x.weight ? <span className="biz-over" style={NUM_STYLE}>-{fmtN(x.weight - x.score, 1)}</span> : <span style={{ ...NUM_STYLE, color: '#047857' }}>0.0</span> },
        { k: 'st', t: '判定', w: 76, r: x => x.score < x.weight ? <Tag c="red">扣分</Tag> : <Tag c="green">满分</Tag> },
        { k: 'remark', t: '扣分说明' },
      ]} />
    </>}
  </Drawer>
}

function ScoreForm({ init, contracts, onClose, onDone }) {
  const [cid, setCid] = useState(init.contractId || (contracts[0] ? String(contracts[0].id) : ''))
  const [month, setMonth] = useState(init.month || prevMonth())
  const st = useLoad(() => cid && month ? biz.get('/assess/scores/form', { contractId: cid, month }) : Promise.resolve(null), [cid, month])
  const [rows, setRows] = useState([])
  const [remark, setRemark] = useState('')
  const [run, busy] = useAct()
  const d = st.data
  useEffect(() => {
    if (!d) return
    const old = {}; (d.items || []).forEach(i => { old[i.indicatorId] = i })
    setRows((d.indicators || []).map(ind => {
      const o = old[ind.id]
      return { indicatorId: ind.id, category: ind.category, name: ind.name, weight: ind.weight, method: ind.method, score: String(o ? o.score : ind.weight), remark: o?.remark || '' }
    }))
    setRemark(d.score?.remark || '')
  }, [d])
  const ro = !d?.canScore
  const setRow = (i, patch) => setRows(l => l.map((x, j) => j === i ? { ...x, ...patch } : x))
  const num = x => x.score === '' ? NaN : Number(x.score)
  const total = rows.reduce((a, x) => a + (isNaN(num(x)) ? 0 : num(x)), 0)
  const full = rows.reduce((a, x) => a + x.weight, 0)
  const pct = full > 0 ? total / full * 100 : 0
  const grade = full <= 0 ? '-' : pct >= 90 ? '优秀' : pct >= 80 ? '良好' : pct >= 60 ? '合格' : '不合格'
  const bad = x => { const v = num(x); return isNaN(v) || v < 0 || v > x.weight }
  const needRemark = x => !bad(x) && num(x) < x.weight && !x.remark.trim()
  const submit = () => {
    const b1 = rows.find(bad); if (b1) return window.alert(`「${b1.name}」得分应在 0 ~ ${b1.weight} 之间`)
    const b2 = rows.find(needRemark); if (b2) return window.alert(`「${b2.name}」有扣分，请填写扣分说明`)
    run(() => biz.post('/assess/scores', { contractId: Number(cid), month, remark: remark.trim(), items: rows.map(x => ({ indicatorId: x.indicatorId, score: num(x), remark: x.remark.trim() })) }),
      '考核评分已保存').then(r => r && onDone(r))
  }
  return <Modal title="月度考核评分" width={900} onClose={onClose} footer={<><Btn onClick={onClose}>{ro ? '关闭' : '取消'}</Btn>
    {!ro && <Btn kind="pri" disabled={busy || !rows.length} onClick={submit}>提交评分</Btn>}</>}>
    <div className="biz-form biz-three" style={{ marginBottom: 12 }}>
      <Field label="考核合同" req><Select value={cid} onChange={setCid} all="请选择" options={contracts.map(c => ({ v: String(c.id), n: `${c.name}（${c.plantName}）` }))} /></Field>
      <Field label="考核月份" req><Input type="month" max={thisMonth()} value={month} onChange={setMonth} /></Field>
      <Field label="合计得分"><div style={{ lineHeight: '32px' }}><b style={{ fontSize: 18 }}>{fmtN(total, 1)}</b> / {fmtN(full, 1)}（{fmtN(pct, 1)}%） <GradeTag g={grade} /></div></Field>
    </div>
    {!cid ? <div className="biz-alert biz-warn">请选择履约中的考核合同。</div> : !d ? <Loading st={st} /> : <>
      {d.score && <div className="biz-alert">该合同 {month} 已评分（{fmtN(d.score.total, 1)} 分，{d.score.scorer}，{fmtT(d.score.updatedAt || d.score.createdAt)}），{ro ? '仅可查看。' : '提交后将更新该月评分。'}</div>}
      {ro && !d.score && <div className="biz-alert biz-warn">当前不可对该合同该月评分，仅可查看指标。</div>}
      {!rows.length ? <div className="biz-alert biz-warn">尚未配置启用的考核指标，请先在「考核指标」中维护。</div> :
        <Table rowKey="indicatorId" rows={rows.map((x, i) => ({ ...x, i }))} rowClass={x => !bad(x) && num(x) < x.weight && 'biz-row-over'} columns={[
          { k: 'category', t: '类别', w: 90 },
          { k: 'name', t: '指标', r: x => <><div>{x.name}</div>{x.method && <div className="biz-muted" style={{ fontSize: 12, whiteSpace: 'pre-wrap' }}>{x.method}</div>}</> },
          { k: 'weight', t: '分值', w: 60, num: true, r: x => fmtN(x.weight, 1) },
          { k: 'score', t: '得分', w: 110, r: x => <Input type="number" min="0" max={x.weight} step="any" disabled={ro} bad={bad(x)} value={x.score} onChange={v => setRow(x.i, { score: v })} style={{ width: 90 }} /> },
          { k: 'remark', t: '扣分说明', w: 280, r: x => <Input disabled={ro} bad={needRemark(x)} placeholder={!bad(x) && num(x) < x.weight ? '有扣分，必填' : '选填'} value={x.remark} onChange={v => setRow(x.i, { remark: v })} style={{ width: '100%' }} /> },
        ]} />}
      <div className="biz-form biz-one" style={{ marginTop: 12 }}><Field label="总体评价"><Area disabled={ro} value={remark} onChange={setRemark} placeholder="本月运维总体情况（选填）" /></Field></div>
    </>}
  </Modal>
}
