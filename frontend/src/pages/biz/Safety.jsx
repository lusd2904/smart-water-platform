// T22-2 安全应急：隐患排查治理（厂站隐患 / 集团督办两条闭环）、有限空间/危险作业票、危化品台账（盘点）、应急预案库（含演练）、堤防险情（上报 / 处置 / 销号）
// 来源：驾驶舱 污水厂 › 安全应急、集团 › 安全监管、水利 › 堤防河湖 的台账与办理部分；驾驶舱侧保留态势、气体监测与指挥类操作
import React, { useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, Search, askText, fmtN, fmtT, BizIcon } from './kit'

export default function Safety({ sub }) {
  if (sub === 'permits') return <Permits />
  if (sub === 'chemicals') return <Chemicals />
  if (sub === 'plans') return <Plans />
  if (sub === 'levee') return <Levee />
  return <Hazards />
}

const srcTabs = [{ k: 'plant', n: '厂站隐患' }, { k: 'group', n: '集团督办' }]
const levelColor = { 重大: 'red', 较大: 'orange', 一般: 'blue' }
const hzColor = { 待整改: 'red', 整改中: 'orange', 已整改: 'purple', 待验收: 'purple', 已验收: 'green', 已闭环: 'green' }
const fmtD = t => (t ? fmtT(t).slice(0, 10) : '--')
const deadlineLeft = t => {
  const left = t ? new Date(t).getTime() - Date.now() : NaN
  if (!Number.isFinite(left)) return '期限待确认'
  const hours = Math.ceil(Math.abs(left) / 3600000)
  const duration = hours >= 24 ? `${Math.floor(hours / 24)} 天 ${hours % 24} 小时` : `${hours} 小时`
  return left < 0 ? `已超期 ${duration}` : `剩余 ${duration}`
}

// ---------------------------------------------------------------- 隐患排查治理
function Hazards() {
  const [qs, setQs] = useQS()
  const src = qs('src') === 'group' ? 'group' : 'plant'
  const plantId = qs('plantId'), status = qs('status'), level = qs('level'), category = qs('category'), kw = qs('kw'), id = qs('id')
  const [page, setPage] = useState(1)
  const sts = useLoad(() => biz.get('/safety/hazards/stats', { src, plantId }), [src, plantId])
  const st = useLoad(() => biz.get('/safety/hazards', { src, plantId, status, level, category, keyword: kw, page, size: 20 }), [src, plantId, status, level, category, kw, page])
  const s = sts.data, d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const toggle = v => pick({ status: status === v ? '' : v })
  const reload = () => { st.reload(); sts.reload() }
  return <>
    <Tabs value={src} onChange={k => pick({ src: k, status: '', category: '', id: '' })} items={srcTabs} />
    {s && <div className="biz-stats">
      <Stat k="隐患总数" v={s.total} onClick={() => pick({ status: '' })} />
      <Stat k="未整改完成" v={s.open} color={s.open ? '#d97706' : '#16a34a'} onClick={() => toggle('open')} />
      <Stat k="待验收" v={s.check} color={s.check ? '#7c3aed' : undefined} onClick={() => toggle('check')} />
      <Stat k="已超期" v={s.overdue} color={s.overdue ? '#dc2626' : '#16a34a'} onClick={() => toggle('overdue')} />
      <Stat k="重大隐患（未闭环）" v={s.major} color={s.major ? '#dc2626' : undefined} onClick={() => pick({ level: level === '重大' ? '' : '重大', status: 'open' })} />
      <Stat k="整改闭环率" v={fmtN(s.rate, 1)} unit="%" />
    </div>}
    {s?.steps && <div className="biz-muted" style={{ margin: '0 0 8px' }}>闭环流程：{s.steps.join(' → ')}{src === 'plant' ? '（已整改可退回整改中）' : '（待验收可退回整改中）'}</div>}
    <Card flush title={src === 'group' ? '集团督办隐患' : '厂站隐患'} ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={status} onChange={v => pick({ status: v })} all="全部状态" options={[{ v: 'open', n: '未整改完成' }, { v: 'check', n: '待验收' }, { v: 'overdue', n: '已超期' }, { v: 'closed', n: '已闭环/已验收' },
        ...(s?.steps || []).map(x => ({ v: x, n: x }))]} />
      <Select value={level} onChange={v => pick({ level: v })} all="全部等级" options={['重大', '较大', '一般']} />
      <Select value={category} onChange={v => pick({ category: v })} all="全部类别" options={Object.keys(s?.openByCategory || {})} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编号/标题/位置" />
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={x => setQs({ id: x.id })} rowClass={x => x.overdue && 'biz-row-over'} columns={[
          { k: 'code', t: '编号' },
          { k: 'title', t: '隐患', r: x => <>{x.overdue && <Tag c="red">超期</Tag>} {x.title}</> },
          { k: 'level', t: '等级', r: x => <Tag c={levelColor[x.level] || 'gray'}>{x.level}</Tag> },
          { k: 'category', t: '类别' }, { k: 'plantName', t: '厂站' }, { k: 'location', t: '位置' },
          { k: 'owner', t: '整改责任人' },
          { k: 'foundAt', t: '发现', r: x => fmtD(x.foundAt) },
          { k: 'deadline', t: '整改期限 / 销号倒计时', r: x => <span className={x.overdue ? 'biz-over' : ''}>{fmtD(x.deadline)} · {x.closed ? '已销号' : deadlineLeft(x.deadline)}</span> },
          { k: 'status', t: '状态', r: x => <Tag c={hzColor[x.status] || 'gray'}>{x.status}</Tag> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {id && <HazardDrawer id={id} src={src} onClose={() => setQs({ id: '' })} onChanged={reload} />}
  </>
}

function HazardDrawer({ id, src, onClose, onChanged }) {
  const { can } = useBiz()
  const st = useLoad(() => biz.get(`/safety/hazards/${id}`, { src }), [id, src])
  const [run, busy] = useAct()
  const x = st.data
  const done = () => { st.reload(); onChanged() }
  const handle = async () => {
    let measure = ''
    if (x.src === 'group' && x.next === '整改中') {
      const v = await askText(`开始整改：${x.title}`, { placeholder: '整改措施（选填，可后续补充）', okText: '开始整改' })
      if (v == null) return
      measure = v
    } else if (x.src === 'group') {
      const v = await askText(`提交验收：${x.title}`, { required: !x.measure, placeholder: x.measure ? `已登记措施：${x.measure}（可补充）` : '请填写已落实的整改措施', okText: '提交验收' })
      if (v == null) return
      measure = v
    } else if (!window.confirm(`将隐患流转到「${x.next}」？`)) return
    run(() => biz.post(`/safety/hazards/${x.id}/handle`, { src: x.src, measure }), `已流转到「${x.next}」`).then(r => r && done())
  }
  const accept = async pass => {
    const remark = await askText(pass ? '验收通过' : '验收不通过，退回整改', { required: !pass, placeholder: pass ? '验收意见（选填）' : '请填写不通过原因', danger: !pass, okText: pass ? '验收通过' : '退回整改' })
    if (remark == null) return
    run(() => biz.post(`/safety/hazards/${x.id}/accept`, { src: x.src, pass, remark }), pass ? '验收通过' : '已退回整改中').then(r => r && done())
  }
  const cur = x ? x.steps.indexOf(x.status) : -1
  return <Drawer title={x ? `隐患 ${x.code}` : '隐患详情'} width={720} onClose={onClose} footer={x && !x.closed && <>
    {x.check && can('safety.hazard.accept') && <><Btn kind="danger" disabled={busy} onClick={() => accept(false)}>不通过，退回整改</Btn>
      <Btn kind="ok" disabled={busy} onClick={() => accept(true)}>验收通过</Btn></>}
    {x.next && can('safety.hazard.handle') && <Btn kind="pri" disabled={busy} onClick={handle}>{x.next === '整改中' ? '开始整改' : `整改完成（→ ${x.next}）`}</Btn>}
    {!(x.check && can('safety.hazard.accept')) && !(x.next && can('safety.hazard.handle')) && <span className="biz-muted">当前角色在此环节无办理权限</span>}
  </>}>
    {!x ? <Loading st={st} /> : <>
      <div className="biz-steps">{x.steps.map((n, i) => <div key={n} className={'biz-step' + (i < cur || x.closed ? ' biz-done' : i === cur ? ' biz-cur' : '')}>
        <div className="biz-step-dot">{i < cur || x.closed ? <BizIcon n="check" s={14} w={2.4} /> : i + 1}</div>{n}</div>)}</div>
      {!x.closed && <div className={`biz-alert ${x.overdue ? 'biz-err' : ''}`}>闭环销号倒计时：{deadlineLeft(x.deadline)}；整改期限 {fmtD(x.deadline)}，请落实整改并提交验收。</div>}
      <dl className="biz-desc">
        <div className="biz-full"><dt>隐患</dt><dd><b>{x.title}</b></dd></div>
        <div><dt>来源</dt><dd>{x.src === 'group' ? '集团督办' : '厂站排查'}</dd></div>
        <div><dt>状态</dt><dd><Tag c={hzColor[x.status] || 'gray'}>{x.status}</Tag></dd></div>
        <div><dt>等级</dt><dd><Tag c={levelColor[x.level] || 'gray'}>{x.level}</Tag></dd></div>
        <div><dt>类别</dt><dd>{x.category}</dd></div>
        <div><dt>厂站</dt><dd>{x.plantName}</dd></div>
        <div><dt>位置</dt><dd>{x.location || '--'}</dd></div>
        <div><dt>发现人</dt><dd>{x.finder || '--'}</dd></div>
        <div><dt>整改责任人</dt><dd>{x.owner || '--'}</dd></div>
        <div><dt>发现时间</dt><dd>{fmtT(x.foundAt)}</dd></div>
        <div><dt>整改期限</dt><dd className={x.overdue ? 'biz-over' : ''}>{fmtD(x.deadline)}</dd></div>
        <div><dt>{x.src === 'group' ? '闭环时间' : '整改完成'}</dt><dd>{fmtT(x.doneAt)}</dd></div>
        <div className="biz-full"><dt>整改措施</dt><dd>{x.measure || '--'}</dd></div>
      </dl>
    </>}
  </Drawer>
}

// ---------------------------------------------------------------- 作业票
const pmColor = { 待审批: 'orange', 作业中: 'blue', 已关闭: 'gray', 已完成: 'green', 已作废: 'gray' }
const pmStatus = { plant: ['待审批', '作业中', '已关闭'], group: ['待审批', '作业中', '已完成', '已作废'] }
const gasValid = v => typeof v === 'number' && Number.isFinite(v)
const permitGasOK = p => p.gasOk && (!p.confined || (
  [p.o2, p.ch4, p.h2s, p.co].every(gasValid) &&
  p.o2 >= 19.5 && p.o2 <= 23.5 && p.ch4 >= 0 && p.ch4 < 10 &&
  p.h2s >= 0 && p.h2s < 10 && p.co >= 0 && p.co < 24
))
const gasCell = (v, bad, unit) => <span className={!gasValid(v) || bad ? 'biz-over' : ''}>{gasValid(v) ? `${fmtN(v, 1)}${unit}` : '待检测'}</span>

function Permits() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const src = qs('src') === 'group' ? 'group' : 'plant'
  const plantId = qs('plantId'), status = qs('status'), kind = qs('kind'), kw = qs('kw')
  const [page, setPage] = useState(1)
  const st = useLoad(() => biz.get('/safety/permits', { src, plantId, status, kind: src === 'group' ? kind : '', keyword: kw, page, size: 20 }), [src, plantId, status, kind, kw, page])
  const [run, busy] = useAct()
  const d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const approve = p => permitGasOK(p) && window.confirm(`审批作业票 ${p.code}（${p.location}）？确认已落实先通风、再检测、后作业及现场监护。`) &&
    run(() => biz.post(`/safety/permits/${p.id}/approve`, { src: p.src }), '已审批，作业中').then(r => r && st.reload())
  const close = (p, a) => {
    const n = a === 'void' ? '作废' : p.src === 'group' ? '确认作业完成' : '关闭作业票'
    if (!window.confirm(`${n}：${p.code}？`)) return
    run(() => biz.post(`/safety/permits/${p.id}/close`, { src: p.src }), `已${a === 'void' ? '作废' : p.src === 'group' ? '完成' : '关闭'}`).then(r => r && st.reload())
  }
  const actName = (p, a) => a === 'approve' ? '审批' : a === 'void' ? '作废' : p.src === 'group' ? '完成' : '关闭'
  return <>
    <Tabs value={src} onChange={k => pick({ src: k, status: '', kind: '' })} items={[{ k: 'plant', n: '厂站有限空间作业票' }, { k: 'group', n: '集团危险作业票' }]} />
    {d && <div className="biz-stats">
      {(pmStatus[src]).map(n => <Stat key={n} k={n} v={d.byStatus?.[n] || 0} color={n === '待审批' && d.byStatus?.[n] ? '#d97706' : undefined}
        onClick={() => pick({ status: status === n ? '' : n })} />)}
    </div>}
    {d?.rule && <div className="biz-alert">{d.rule}</div>}
    <div className="biz-alert"><b>有限空间准入核验：</b>先通风、再检测、后作业；O₂ 19.5–23.5%、LEL &lt; 10%、H₂S &lt; 10 ppm、CO &lt; 24 ppm。四项均合格后方可审批，任一不合格须通风并复测。</div>
    <Card flush title="作业票" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={status} onChange={v => pick({ status: v })} all="全部状态" options={pmStatus[src]} />
      {src === 'group' && <Select value={kind} onChange={v => pick({ kind: v })} all="全部作业类型" options={['有限空间', '动火', '高处', '临时用电', '吊装']} />}
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编号/位置/负责人" />
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} rowClass={p => p.status === '待审批' && p.confined && !permitGasOK(p) && 'biz-row-over'} columns={[
          { k: 'code', t: '编号' }, { k: 'plantName', t: '厂站' },
          { k: 'kind', t: '作业类型', r: p => <>{p.kind || '有限空间'}{p.workType ? ` · ${p.workType}` : ''}</> },
          { k: 'location', t: '作业地点' }, { k: 'leader', t: '负责人' }, { k: 'guardian', t: '监护人' },
          { k: 'workers', t: '人数', num: true },
          { k: 'gas', t: '气体检测（O₂/LEL/H₂S/CO）', r: p => !p.confined ? '--' : <span>
            {gasCell(p.o2, p.o2 < 19.5 || p.o2 > 23.5, '%')} / {gasCell(p.ch4, p.ch4 < 0 || p.ch4 >= 10, '%LEL')} / {gasCell(p.h2s, p.h2s < 0 || p.h2s >= 10, 'ppm')} / {gasCell(p.co, p.co < 0 || p.co >= 24, 'ppm')}
            {' '}{permitGasOK(p) ? <Tag c="green">合格</Tag> : <Tag c="red">不合格 / 待核验</Tag>}</span> },
          { k: 'startAt', t: '开始', r: p => fmtT(p.startAt) }, { k: 'endAt', t: '结束', r: p => fmtT(p.endAt) },
          { k: 'approver', t: '审批人', r: p => p.approver || '--' },
          { k: 'status', t: '状态', r: p => <Tag c={pmColor[p.status] || 'gray'}>{p.status}</Tag> },
          { k: 'op', t: '操作', r: p => can('safety.permit.approve') && <span style={{ display: 'flex', gap: 4 }}>{(p.actions || []).map(a =>
            <Btn key={a} sm kind="link" disabled={busy || (a === 'approve' && !permitGasOK(p))} title={a === 'approve' && !permitGasOK(p) ? '四气体检测缺失或不合格，须通风复测' : undefined}
              onClick={() => a === 'approve' ? approve(p) : close(p, a)}>{actName(p, a)}</Btn>)}</span> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
  </>
}

// ---------------------------------------------------------------- 危化品台账
function Chemicals() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), kw = qs('kw'), flag = qs('flag')
  const st = useLoad(() => biz.get('/safety/chemicals', { plantId, keyword: kw, flag }), [plantId, kw, flag])
  const [chk, setChk] = useState(null)
  const d = st.data
  return <>
    {d && <div className="biz-stats">
      <Stat k="危化品品种" v={d.stats?.kinds} onClick={() => setQs({ flag: '' })} />
      <Stat k="库存超 90% 预警线" v={d.stats?.high} color={d.stats?.high ? '#dc2626' : '#16a34a'} onClick={() => setQs({ flag: flag === 'high' ? '' : 'high' })} />
      <Stat k="超 30 天未盘点" v={d.stats?.stale} color={d.stats?.stale ? '#d97706' : '#16a34a'} onClick={() => setQs({ flag: flag === 'stale' ? '' : 'stale' })} />
    </div>}
    <div className="biz-alert"><b>安全储量红线对比：</b>逐项核对实存量与储存上限；超过 90% 预警，达到 100% 红线请立即核查并落实处置。{d?.rule}</div>
    <Card flush title="危化品台账" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />
      <a className="biz-btn biz-soft" href={plantId ? `/wwtp/safety?plantId=${encodeURIComponent(plantId)}` : '/wwtp/safety'}>查看污水厂安全实时态势</a>
      <Select value={flag} onChange={v => setQs({ flag: v })} all="全部" options={[{ v: 'high', n: '库存偏高' }, { v: 'stale', n: '盘点超期' }]} />
      <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="名称/危险类别/库位" />
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={d.list} rowClass={c => (c.ratio > 90 || c.stale) && 'biz-row-over'} columns={[
        { k: 'name', t: '名称' }, { k: 'hazard', t: '危险类别', r: c => <Tag c="orange">{c.hazard}</Tag> }, { k: 'plantName', t: '厂站' },
        { k: 'stock', t: '库存', num: true, r: c => `${fmtN(c.stock)} ${c.unit}` },
        { k: 'maxStock', t: '储存上限', num: true, r: c => `${fmtN(c.maxStock)} ${c.unit}` },
        { k: 'ratio', t: '储量 / 安全红线', num: true, r: c => c.maxStock > 0 ? <><Tag c={c.ratio >= 100 ? 'red' : c.ratio > 90 ? 'orange' : 'green'}>{fmtN(c.ratio, 1)}% / 100%</Tag>{c.ratio >= 100 ? '达到红线' : c.ratio > 90 ? '接近红线' : '储量正常'}</> : <Tag c="orange">上限待确认</Tag> },
        { k: 'location', t: '库位' }, { k: 'keeper', t: '保管人' },
        { k: 'checkedAt', t: '最近盘点', r: c => <>{c.stale && <Tag c="orange">超期</Tag>} {fmtD(c.checkedAt)}</> },
        { k: 'op', t: '操作', r: c => can('safety.chemical.edit') && <Btn sm kind="link" onClick={() => setChk(c)}>盘点</Btn> },
      ]} />}
    </Card>
    {chk && <ChemCheck c={chk} onClose={() => setChk(null)} onDone={() => { setChk(null); st.reload() }} />}
  </>
}

function ChemCheck({ c, onClose, onDone }) {
  const [f, setF] = useState({ stock: String(c.stock ?? ''), remark: '' })
  const [run, busy] = useAct()
  const v = Number(f.stock)
  const submit = () => {
    if (f.stock === '' || isNaN(v) || v < 0) return window.alert('实盘库存须为不小于 0 的数字')
    if (c.maxStock && v > c.maxStock && !window.confirm(`实盘 ${v}${c.unit} 超过储存上限 ${c.maxStock}${c.unit}，确定登记？`)) return
    run(() => biz.post(`/safety/chemicals/${c.id}/check`, { stock: v, remark: f.remark.trim() }), '盘点已登记').then(r => r && onDone())
  }
  return <Modal title={`危化品盘点：${c.name}`} width={460} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>登记盘点</Btn></>}>
    <div className="biz-alert">账面库存 {fmtN(c.stock)} {c.unit}，储存上限 {fmtN(c.maxStock)} {c.unit}；上次盘点 {fmtD(c.checkedAt)}</div>
    <div className="biz-form biz-one">
      <Field label={`实盘库存（${c.unit}）`} req><Input type="number" min="0" value={f.stock} onChange={x => setF(y => ({ ...y, stock: x }))} /></Field>
      <Field label="备注"><Input value={f.remark} maxLength={200} onChange={x => setF(y => ({ ...y, remark: x }))} placeholder="差异原因等（选填）" /></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- 应急预案库
const planKinds = ['综合预案', '专项预案', '现场处置方案']
function Plans() {
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), kind = qs('kind'), id = qs('id')
  const st = useLoad(() => biz.get('/safety/plans', { plantId, kind }), [plantId, kind])
  const d = st.data
  const sel = d?.plans?.find(x => String(x.plan.id) === id)
  return <>
    {d && <div className="biz-stats">
      <Stat k="预案数" v={d.stats?.plans} />
      <Stat k="近一年完成演练" v={d.stats?.drillDone} unit="次" />
      <Stat k="计划中演练" v={d.stats?.drillPlan} unit="次" />
      <Stat k="演练平均得分" v={fmtN(d.stats?.avgScore, 1)} />
      <Stat k="待修订（超 3 年）" v={d.stats?.reviseDue} color={d.stats?.reviseDue ? '#d97706' : '#16a34a'} />
    </div>}
    <Card flush title="应急预案库" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v, id: '' })} />
      <Select value={kind} onChange={v => setQs({ kind: v, id: '' })} all="全部类型" options={planKinds} />
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={d.plans.map(x => ({ ...x.plan, plantName: x.plantName, nDrills: x.drills, lastDrill: x.lastDrill, reviseDue: x.reviseDue }))}
        selected={Number(id)} onRow={p => setQs({ id: p.id })} columns={[
          { k: 'code', t: '编号' }, { k: 'name', t: '预案名称' }, { k: 'kind', t: '类型' }, { k: 'level', t: '响应级别' },
          { k: 'plantName', t: '厂站' }, { k: 'owner', t: '责任人' },
          { k: 'revisedAt', t: '修订日期', r: p => <>{p.reviseDue && <Tag c="orange">待修订</Tag>} {fmtD(p.revisedAt)}</> },
          { k: 'nDrills', t: '演练次数', num: true }, { k: 'lastDrill', t: '最近演练', r: p => p.lastDrill ? fmtD(p.lastDrill) : <span className="biz-muted">未演练</span> },
        ]} />}
    </Card>
    {d && <Card flush title="演练记录">
      <Table rowKey="k" rows={d.drills.map((x, i) => ({ ...x.drill, k: x.drill?.id ?? i, plantName: x.plantName, planName: x.planName }))} empty="暂无演练记录" columns={[
        { k: 'date', t: '日期', r: x => fmtD(x.date) }, { k: 'name', t: '演练名称' }, { k: 'kind', t: '形式' },
        { k: 'planName', t: '对应预案' }, { k: 'plantName', t: '厂站' }, { k: 'participants', t: '参演人数', num: true },
        { k: 'score', t: '评分', num: true, r: x => x.status === '已完成' ? fmtN(x.score, 1) : '--' },
        { k: 'issues', t: '发现问题', r: x => x.issues || '--' },
        { k: 'status', t: '状态', r: x => <Tag c={x.status === '已完成' ? 'green' : 'blue'}>{x.status}</Tag> },
      ]} />
    </Card>}
    {sel && <Drawer title={`${sel.plan.name}（${sel.plan.code}）`} width={680} onClose={() => setQs({ id: '' })}>
      <dl className="biz-desc">
        <div><dt>类型</dt><dd>{sel.plan.kind}</dd></div><div><dt>响应级别</dt><dd>{sel.plan.level || '--'}</dd></div>
        <div><dt>厂站</dt><dd>{sel.plantName}</dd></div><div><dt>责任人</dt><dd>{sel.plan.owner || '--'}</dd></div>
        <div><dt>修订日期</dt><dd>{fmtD(sel.plan.revisedAt)} {sel.reviseDue && <Tag c="orange">待修订</Tag>}</dd></div>
        <div><dt>演练</dt><dd>{sel.drills} 次，最近 {sel.lastDrill ? fmtD(sel.lastDrill) : '未演练'}</dd></div>
        <div className="biz-full"><dt>概述</dt><dd>{sel.plan.summary || '--'}</dd></div>
        <div className="biz-full"><dt>应急资源</dt><dd>{sel.plan.resources || '--'}</dd></div>
      </dl>
      <h4 style={{ margin: '16px 0 8px' }}>处置步骤</h4>
      {sel.steps?.length ? <ol style={{ paddingLeft: 20, lineHeight: 1.9 }}>{sel.steps.map((x, i) => <li key={i}>{x}</li>)}</ol> : <div className="biz-muted">未登记处置步骤</div>}
    </Drawer>}
  </>
}

// ---------------------------------------------------------------- 堤防险情
const lvColor = { reported: 'red', handling: 'orange', closed: 'green' }
function Levee() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const status = qs('status') || 'open', leveeId = qs('leveeId')
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const meta = useLoad(() => biz.get('/safety/levee/meta'), [])
  const st = useLoad(() => biz.get('/safety/levee/hazards', { status: status === 'all' ? '' : status, leveeId, page, size: 10 }), [status, leveeId, page])
  const [run, busy] = useAct()
  const m = meta.data, d = st.data
  const caps = m?.caps || {}
  const canReport = caps.report && can('safety.levee.report'), canHandle = caps.handle && can('safety.levee.handle'), canClose = caps.close && can('safety.levee.close')
  const sn = m?.statusNames || { reported: '已上报', handling: '处置中', closed: '已销号' }
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { st.reload(); meta.reload() }
  const flow = async (x, to) => {
    const n = to === 'handle' ? '开始处置' : '险情销号'
    const remark = await askText(`${n}：${x.leveeName} ${x.location}`, { placeholder: to === 'handle' ? '处置措施（选填）' : '销号说明（选填）', okText: n })
    if (remark == null) return
    run(() => biz.post(`/safety/levee/hazards/${x.id}/${to}`, { remark }), to === 'handle' ? '已转入处置' : '已销号').then(r => r && reload())
  }
  return <>
    {m && <div className="biz-stats">
      {['reported', 'handling', 'closed'].map(k => <Stat key={k} k={sn[k]} v={m.byStatus?.[k] || 0} color={k === 'reported' && m.byStatus?.[k] ? '#dc2626' : undefined}
        onClick={() => pick({ status: status === k ? 'open' : k })} />)}
      <Stat k="堤段" v={m.levees?.length} unit="段" />
      <Stat k="当前视角" v={m.level} />
    </div>}
    {m?.rule && <div className="biz-alert">{m.rule}</div>}
    <div className="biz-grid2" style={{ gridTemplateColumns: '3fr 2fr' }}>
      <Card flush title="险情台账" ext={<>
        <Select value={status} onChange={v => pick({ status: v })} options={[{ v: 'open', n: '未销号' }, { v: 'reported', n: sn.reported }, { v: 'handling', n: sn.handling }, { v: 'closed', n: sn.closed }, { v: 'all', n: '全部' }]} />
        <Select value={leveeId} onChange={v => pick({ leveeId: v })} all="全部堤段" options={(m?.levees || []).map(l => ({ v: String(l.id), n: l.name }))} />
        <a className="biz-btn biz-soft" href="/hydro/levee">查看水利堤防实时态势</a>
        {canReport && <Btn kind="pri" onClick={() => setAdding(true)}>+ 上报险情</Btn>}
      </>}>
        {!d ? <Loading st={st} /> : <>
          <Table rows={d.list} rowClass={x => x.grade === '重大' && x.status !== 'closed' && 'biz-row-over'} columns={[
            { k: 'code', t: '编号' }, { k: 'leveeName', t: '堤段' }, { k: 'location', t: '桩号' },
            { k: 'kind', t: '险情类型' }, { k: 'grade', t: '等级', r: x => <Tag c={levelColor[x.grade] || 'gray'}>{x.grade}</Tag> },
            { k: 'reporter', t: '上报人' }, { k: 'createdAt', t: '上报时间', r: x => fmtT(x.createdAt) },
            { k: 'status', t: '状态', r: x => <Tag c={lvColor[x.status] || 'gray'}>{sn[x.status] || x.status}</Tag> },
            { k: 'remark', t: '情况说明', r: x => <span style={{ whiteSpace: 'pre-wrap' }}>{x.remark}</span> },
            { k: 'op', t: '操作', r: x => x.status === 'reported' && canHandle ? <Btn sm kind="link" disabled={busy} onClick={() => flow(x, 'handle')}>处置</Btn>
              : x.status === 'handling' && canClose ? <Btn sm kind="link" disabled={busy} onClick={() => flow(x, 'close')}>销号</Btn> : null },
          ]} />
          <Pager page={page} size={10} total={d.total} onChange={setPage} />
        </>}
      </Card>
      <Card flush title="堤段">
        {!m ? <Loading st={meta} /> : <Table rows={m.levees} selected={Number(leveeId)} onRow={l => pick({ leveeId: String(l.id) === leveeId ? '' : l.id })} columns={[
          { k: 'code', t: '编号' }, { k: 'name', t: '堤段' }, { k: 'river', t: '河流' },
          { k: 'riskPoints', t: '险工险段', num: true }, { k: 'lastPatrol', t: '最近巡查', r: l => l.lastPatrol || '--' },
        ]} />}
      </Card>
    </div>
    {adding && m && <LeveeReport meta={m} leveeId={leveeId} onClose={() => setAdding(false)} onDone={() => { setAdding(false); reload() }} />}
  </>
}

function LeveeReport({ meta, leveeId, onClose, onDone }) {
  const [f, setF] = useState({ leveeId: leveeId || (meta.levees?.[0] ? String(meta.levees[0].id) : ''), kind: meta.kinds?.[0] || '', grade: meta.grades?.[0] || '一般', location: '', remark: '' })
  const [run, busy] = useAct()
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const submit = () => {
    if (!f.leveeId) return window.alert('请选择堤段')
    run(() => biz.post('/safety/levee/hazards', { ...f, leveeId: Number(f.leveeId), location: f.location.trim(), remark: f.remark.trim() }), '险情已上报').then(r => r && onDone())
  }
  return <Modal title="上报堤防险情" width={560} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>上报</Btn></>}>
    <div className="biz-form">
      <Field label="堤段" req><Select {...b('leveeId')} options={(meta.levees || []).map(l => ({ v: String(l.id), n: `${l.name}（${l.river}）` }))} /></Field>
      <Field label="险情类型" req><Select {...b('kind')} options={meta.kinds || []} /></Field>
      <Field label="等级"><Select {...b('grade')} options={meta.grades || []} /></Field>
      <Field label="桩号" hint="如 K3+250，留空记为待定位"><Input {...b('location')} maxLength={32} /></Field>
      <Field label="情况说明" full><Area {...b('remark')} maxLength={200} placeholder="险情范围、发展趋势、已采取措施（留空记为巡堤查险发现）" /></Field>
    </div>
  </Modal>
}
