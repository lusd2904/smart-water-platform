// 运维考核：外委合同台账、考核指标（集团下发 / 本级维护）、月度考核评分（扣分须说明、得分率趋势）
import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Chart } from '../../components/ui'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, Search, Check, fmtN, fmtT, thisMonth, prevMonth, light,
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
  const plantId = qs('plantId'), status = qs('status'), kw = qs('kw')
  const st = useLoad(() => biz.get('/assess/contracts', { plantId, status, kw }), [plantId, status, kw])
  const [edit, setEdit] = useState(null)
  const editable = can('assess.contract.edit')
  const d = st.data
  return <>
    {d && <div className="biz-stats">
      <Stat k="履约中合同" v={d.stats?.active} color="#1677ff" onClick={() => setQs({ status: 'active' })} />
      <Stat k="30 天内到期" v={d.stats?.expiring} color={d.stats?.expiring ? '#ea580c' : undefined} />
      <Stat k="履约中合同金额" v={fmtN(d.stats?.amount)} unit="万元" />
      <Stat k="合同总数" v={d.list?.length} onClick={() => setQs({ status: '' })} />
    </div>}
    <Card flush title="外委运维合同" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />
      <Select value={status} onChange={v => setQs({ status: v })} all="全部状态" options={[{ v: 'active', n: '履约中' }, { v: 'terminated', n: '已终止' }]} />
      <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="编号/名称/单位" />
      {editable && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增合同</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={d.list} empty="暂无合同" rowClass={c => c.status === 'active' && c.days < 0 && 'biz-row-over'} columns={[
        { k: 'code', t: '合同编号', w: 140 }, { k: 'name', t: '合同名称' }, { k: 'plantName', t: '厂站' }, { k: 'vendor', t: '运维单位' },
        { k: 'period', t: '合同期', r: c => `${c.startDay || '--'} ~ ${c.endDay || '--'}` },
        { k: 'amount', t: '金额（万元）', num: true, r: c => fmtN(c.amount) },
        { k: 'status', t: '状态', r: c => <ContractState c={c} /> },
        { k: 'last', t: '最近考核', r: c => c.lastMonth ? <>{c.lastMonth} · {fmtN(c.lastTotal, 1)} 分 <GradeTag g={c.lastGrade} /></> : <span className="biz-muted">未考核</span> },
        { k: 'op', t: '操作', r: c => <span style={{ display: 'flex', gap: 6 }}>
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
  return <>
    {d && <div className="biz-stats">
      <Stat k="启用指标满分合计" v={fmtN(d.fullScore, 1)} unit="分" color={Math.abs(d.fullScore - 100) > 0.001 ? '#ea580c' : '#16a34a'} />
      <Stat k="启用指标" v={(d.list || []).filter(x => x.enabled).length} unit="项" />
      {byCat.slice(0, 4).map(([k, v]) => <Stat key={k} k={k} v={fmtN(v, 1)} unit="分" />)}
    </div>}
    {d && Math.abs(d.fullScore - 100) > 0.001 && <div className="biz-alert biz-warn">启用指标权重合计为 {fmtN(d.fullScore, 1)} 分，建议调整为 100 分，便于得分率与等级换算。</div>}
    <Card flush title="考核指标" ext={<>
      <span className="biz-muted">月度考核按启用指标逐项打分；上级下发的指标只读</span>
      {editable && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增指标</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={d.list} empty="尚未配置考核指标" columns={[
        { k: 'sort', t: '序号', w: 60, num: true }, { k: 'category', t: '类别', w: 110, r: x => <Tag c="blue">{x.category}</Tag> },
        { k: 'name', t: '指标名称' }, { k: 'weight', t: '分值', w: 70, num: true, r: x => fmtN(x.weight, 1) },
        { k: 'method', t: '评分方法', r: x => <span style={{ whiteSpace: 'pre-wrap' }}>{x.method}</span> },
        { k: 'orgName', t: '维护组织', w: 140 },
        { k: 'enabled', t: '状态', w: 70, r: x => x.enabled ? <Tag c="green">启用</Tag> : <Tag c="gray">停用</Tag> },
        { k: 'op', t: '操作', w: 80, r: x => editable && (x.writable ? <Btn sm kind="link" onClick={() => setEdit(x)}>编辑</Btn> : <span className="biz-muted">上级下发</span>) },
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
  const month = qs('month'), plantId = qs('plantId'), contractId = qs('contractId'), id = qs('id')
  const [page, setPage] = useState(1)
  const [form, setForm] = useState(null)
  const cts = useLoad(() => biz.get('/assess/contracts'), [])
  const st = useLoad(() => biz.get('/assess/scores', { month, plantId, contractId, page, size: 20 }), [month, plantId, contractId, page])
  const tr = useLoad(() => biz.get('/assess/scores/trend', { plantId, contractId }), [plantId, contractId])
  const d = st.data
  const contracts = cts.data?.list || []
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { st.reload(); tr.reload(); cts.reload() }
  const chart = useMemo(() => {
    const t = tr.data
    if (!t?.months?.length) return null
    return light({
      legend: { data: ['得分率', '考核数'] },
      grid: { left: 50, right: 50, top: 34, bottom: 28 },
      xAxis: { type: 'category', data: t.months },
      yAxis: [{ type: 'value', name: '%', min: 0, max: 100 }, { type: 'value', name: '份', minInterval: 1, splitLine: { show: false } }],
      series: [
        { name: '得分率', type: 'line', smooth: true, connectNulls: true, data: t.avgPct, label: { show: true, color: '#1677ff', formatter: p => p.value == null ? '' : p.value } },
        { name: '考核数', type: 'bar', yAxisIndex: 1, barWidth: 18, itemStyle: { color: '#bfd6f6' }, data: t.count },
      ],
    })
  }, [tr.data])
  return <>
    {d && <div className="biz-stats">
      <Stat k="考核记录" v={d.total} unit="份" />
      <Stat k="平均得分率" v={d.total ? fmtN(d.stats?.avgPct, 1) : '--'} unit="%" color="#1677ff" />
      <Stat k="履约中合同" v={contracts.filter(c => c.status === 'active').length} />
      <Stat k={`${prevMonth()} 未考核`} v={contracts.filter(c => c.status === 'active' && (c.lastMonth || '') < prevMonth() && (c.startDay || '').slice(0, 7) <= prevMonth()).length}
        color="#ea580c" onClick={() => pick({ month: prevMonth() })} />
    </div>}
    <div className="biz-grid2">
      <Card flush title="月度考核记录" ext={<>
        <Input type="month" value={month} max={thisMonth()} onChange={v => pick({ month: v })} />
        <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
        <Select value={contractId} onChange={v => pick({ contractId: v })} all="全部合同" style={{ maxWidth: 200 }} options={contracts.map(c => ({ v: String(c.id), n: c.name }))} />
        {can('assess.score') && <Btn kind="pri" onClick={() => setForm({ contractId, month: prevMonth() })}>+ 月度评分</Btn>}
      </>}>
        {!d ? <Loading st={st} /> : <>
          <Table rows={d.list} empty="暂无考核记录" selected={Number(id)} onRow={x => setQs({ id: x.id })} rowClass={x => x.grade === '不合格' && 'biz-row-over'} columns={[
            { k: 'month', t: '月份', w: 80 }, { k: 'contractName', t: '合同' }, { k: 'plantName', t: '厂站' }, { k: 'vendor', t: '运维单位' },
            { k: 'total', t: '得分', num: true, r: x => <b>{fmtN(x.total, 1)}</b> }, { k: 'fullScore', t: '满分', num: true, r: x => fmtN(x.fullScore, 1) },
            { k: 'pct', t: '得分率', num: true, r: x => x.fullScore > 0 ? fmtN(x.total / x.fullScore * 100, 1) + '%' : '--' },
            { k: 'grade', t: '等级', r: x => <GradeTag g={x.grade} /> }, { k: 'scorer', t: '评分人' },
          ]} />
          <Pager page={page} size={20} total={d.total} onChange={setPage} />
        </>}
      </Card>
      <Card title="近 6 个月得分率趋势">
        {chart ? <div className="biz-chart" style={{ height: 320 }}><Chart option={chart} /></div> : tr.data ? <div className="biz-empty">暂无考核数据</div> : <Loading st={tr} />}
        <div className="biz-muted" style={{ marginTop: 8 }}>等级：≥90% 优秀，≥80% 良好，≥60% 合格，其余不合格</div>
      </Card>
    </div>
    {id && <ScoreDetail id={id} onClose={() => setQs({ id: '' })} onRescore={x => setForm(x)} />}
    {form && <ScoreForm init={form} contracts={contracts.filter(c => c.status === 'active')} onClose={() => setForm(null)}
      onDone={r => { setForm(null); reload(); if (r?.score?.id) setQs({ id: r.score.id }) }} />}
  </>
}

function ScoreDetail({ id, onClose, onRescore }) {
  const { can } = useBiz()
  const st = useLoad(() => biz.get(`/assess/scores/${id}`), [id])
  const d = st.data, s = d?.score
  return <Drawer title={s ? `考核评分 · ${s.month}` : '考核评分'} onClose={onClose} width={760}
    footer={s && can('assess.score') && d.contract?.status === 'active' ? <Btn kind="pri" onClick={() => { onClose(); onRescore({ contractId: String(s.contractId), month: s.month }) }}>重新评分</Btn> : null}>
    {!d ? <Loading st={st} /> : <>
      <dl className="biz-desc">
        <div className="biz-full"><dt>合同</dt><dd><b>{d.contract?.name || s.contractName}</b> {d.contract?.code}</dd></div>
        <div><dt>厂站</dt><dd>{s.plantName || d.contract?.plantName}</dd></div><div><dt>运维单位</dt><dd>{s.vendor || d.contract?.vendor}</dd></div>
        <div><dt>得分</dt><dd><b style={{ fontSize: 18 }}>{fmtN(s.total, 1)}</b> / {fmtN(s.fullScore, 1)}</dd></div><div><dt>等级</dt><dd><GradeTag g={s.grade} /></dd></div>
        <div><dt>评分人</dt><dd>{s.scorer}</dd></div><div><dt>评分时间</dt><dd>{fmtT(s.updatedAt || s.createdAt)}</dd></div>
        <div className="biz-full"><dt>总体评价</dt><dd>{s.remark || '--'}</dd></div>
      </dl>
      <Table rowKey="indicatorId" rows={d.items} rowClass={x => x.score < x.weight && 'biz-row-over'} columns={[
        { k: 'category', t: '类别', w: 100 }, { k: 'name', t: '指标' }, { k: 'weight', t: '分值', num: true, w: 70, r: x => fmtN(x.weight, 1) },
        { k: 'score', t: '得分', num: true, w: 70, r: x => <b className={x.score < x.weight ? 'biz-over' : ''}>{fmtN(x.score, 1)}</b> },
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
