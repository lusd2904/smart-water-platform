// 物资采购：库存台账（低于安全库存预警）、出入库流水、采购申请（区域 → ≥阈值集团两级审批 → 到货入库）、供应商档案
import React, { useEffect, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, Search, askText, fmtN, fmtT,
} from './kit'

export default function Material({ sub }) {
  if (sub === 'txns') return <Txns />
  if (sub === 'purchase') return <Purchases />
  if (sub === 'suppliers') return <Suppliers />
  return <Stock />
}

const defaultCats = ['药剂', '化验试剂', '备品备件', '劳保', '其他']
const yuan = v => '¥ ' + fmtN(v, 2)

// ---------------------------------------------------------------- 库存台账
function Stock() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), category = qs('category'), kw = qs('kw'), warn = qs('warn') === '1'
  const [page, setPage] = useState(1)
  const [edit, setEdit] = useState(null)
  const [txn, setTxn] = useState(null)
  const [buy, setBuy] = useState(null)
  const st = useLoad(() => biz.get('/material/items', { plantId, category, kw, warn, page, size: 20 }), [plantId, category, kw, warn, page])
  const d = st.data
  const pick = p => { setPage(1); setQs(p) }
  return <>
    {d && <div className="biz-stats">
      <Stat k="物资品类" v={d.total} />
      <Stat k="低于安全库存" v={d.stats?.warn} color={d.stats?.warn ? '#dc2626' : '#16a34a'} onClick={() => pick({ warn: warn ? '' : '1' })} />
      <Stat k="库存金额" v={fmtN(d.stats?.value, 0)} unit="元" />
    </div>}
    <Card flush title="库存台账" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={category} onChange={v => pick({ category: v })} all="全部类别" options={d?.categories || defaultCats} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编码/名称/规格" />
      <Btn kind={warn ? 'pri' : undefined} onClick={() => pick({ warn: warn ? '' : '1' })}>只看预警</Btn>
      {can('material.item.edit') && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增物资</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} rowClass={m => m.warn && 'biz-row-over'} columns={[
          { k: 'code', t: '编码' }, { k: 'name', t: '名称', r: m => <>{m.warn && <Tag c="red">预警</Tag>} {m.name}</> }, { k: 'spec', t: '规格' },
          { k: 'category', t: '类别' }, { k: 'plantName', t: '厂站' },
          { k: 'stock', t: '库存', num: true, r: m => <span className={m.warn ? 'biz-over' : ''}>{fmtN(m.stock)} {m.unit}</span> },
          { k: 'safeStock', t: '安全库存', num: true, r: m => `${fmtN(m.safeStock)} ${m.unit}` },
          { k: 'price', t: '参考单价', num: true, r: m => yuan(m.price) }, { k: 'location', t: '库位' },
          { k: 'op', t: '操作', r: m => <span style={{ display: 'flex', gap: 4 }}>
            {can('material.txn') && <><Btn sm kind="link" onClick={() => setTxn({ m, kind: 'in' })}>入库</Btn><Btn sm kind="link" onClick={() => setTxn({ m, kind: 'out' })}>出库</Btn></>}
            {can('material.purchase.apply') && m.warn && <Btn sm kind="link" onClick={() => setBuy(m)}>补货申请</Btn>}
            {can('material.item.edit') && <Btn sm kind="link" onClick={() => setEdit(m)}>编辑</Btn>}</span> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {edit && <MatEdit m={edit} cats={d?.categories || defaultCats} onClose={() => setEdit(null)} onDone={() => { setEdit(null); st.reload() }} />}
    {txn && <TxnDlg {...txn} onClose={() => setTxn(null)} onDone={() => { setTxn(null); st.reload() }} />}
    {buy && <PurchaseCreate init={buy} onClose={() => setBuy(null)} onDone={() => setBuy(null)} />}
  </>
}

function MatEdit({ m, cats, onClose, onDone }) {
  const plants = usePlants()
  const [f, setF] = useState({ plantId: m.plantId ? String(m.plantId) : '', code: m.code || '', name: m.name || '', spec: m.spec || '', unit: m.unit || '',
    category: m.category || cats[0], safeStock: String(m.safeStock ?? ''), price: String(m.price ?? ''), location: m.location || '', remark: m.remark || '', stock: '' })
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const submit = () => {
    if (!f.name.trim() || !f.unit.trim()) return window.alert('名称和单位必填')
    const nums = { safeStock: Number(f.safeStock || 0), price: Number(f.price || 0), stock: Number(f.stock || 0) }
    if (Object.values(nums).some(v => isNaN(v) || v < 0)) return window.alert('数量和单价须为不小于 0 的数字')
    const body = { ...f, ...nums, plantId: Number(f.plantId) }
    run(() => m.id ? biz.put(`/material/items/${m.id}`, body) : biz.post('/material/items', body), '物资档案已保存').then(r => r && onDone())
  }
  return <Modal title={m.id ? '编辑物资' : '新增物资'} width={640} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect plants={plants} all={false} {...b('plantId')} /></Field>
      <Field label="类别"><Select {...b('category')} options={cats} /></Field>
      <Field label="编码" hint="留空自动生成"><Input {...b('code')} disabled={!!m.id} /></Field>
      <Field label="名称" req><Input {...b('name')} /></Field>
      <Field label="规格"><Input {...b('spec')} /></Field>
      <Field label="单位" req><Input {...b('unit')} placeholder="kg / 个 / 瓶" /></Field>
      <Field label="安全库存"><Input type="number" min="0" {...b('safeStock')} /></Field>
      <Field label="参考单价（元）"><Input type="number" min="0" {...b('price')} /></Field>
      {!m.id && <Field label="期初库存"><Input type="number" min="0" {...b('stock')} /></Field>}
      <Field label="库位"><Input {...b('location')} /></Field>
      <Field label="备注" full><Input {...b('remark')} /></Field>
    </div>
    {m.id && <div className="biz-muted" style={{ marginTop: 8 }}>库存数量只能通过出入库登记变更。</div>}
  </Modal>
}

function TxnDlg({ m, kind, onClose, onDone }) {
  const [f, setF] = useState({ qty: '', price: String(m.price || ''), purpose: '' })
  const [run, busy] = useAct()
  const qty = Number(f.qty)
  const submit = () => {
    if (!(qty > 0)) return window.alert('数量须大于 0')
    if (kind === 'out' && qty > m.stock) return window.alert(`出库数量不能超过当前库存 ${m.stock} ${m.unit}`)
    if (kind === 'out' && !f.purpose.trim()) return window.alert('请填写领用用途')
    run(() => biz.post('/material/txns', { materialId: m.id, kind, qty, price: Number(f.price || 0), purpose: f.purpose }), kind === 'in' ? '入库成功' : '出库成功').then(r => r && onDone())
  }
  return <Modal title={`${kind === 'in' ? '入库' : '出库'}：${m.name}`} width={460} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>确定</Btn></>}>
    <div className="biz-alert">当前库存 {fmtN(m.stock)} {m.unit}，安全库存 {fmtN(m.safeStock)} {m.unit}</div>
    <div className="biz-form biz-one">
      <Field label={`数量（${m.unit}）`} req><Input type="number" min="0" value={f.qty} onChange={v => setF(x => ({ ...x, qty: v }))} /></Field>
      {kind === 'in' && <Field label="单价（元）"><Input type="number" min="0" value={f.price} onChange={v => setF(x => ({ ...x, price: v }))} /></Field>}
      <Field label={kind === 'in' ? '来源说明' : '领用用途'} req={kind === 'out'}><Input value={f.purpose} onChange={v => setF(x => ({ ...x, purpose: v }))} /></Field>
      {qty > 0 && <div className="biz-muted">变动后库存：{fmtN(kind === 'in' ? m.stock + qty : m.stock - qty)} {m.unit}</div>}
    </div>
  </Modal>
}

// ---------------------------------------------------------------- 出入库流水
function Txns() {
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), kind = qs('kind'), materialId = qs('materialId')
  const [page, setPage] = useState(1)
  const st = useLoad(() => biz.get('/material/txns', { plantId, kind, materialId, page, size: 20 }), [plantId, kind, materialId, page])
  const d = st.data
  const pick = p => { setPage(1); setQs(p) }
  return <Card flush title="出入库流水" ext={<>
    <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
    <Select value={kind} onChange={v => pick({ kind: v })} all="出库/入库" options={[{ v: 'in', n: '入库' }, { v: 'out', n: '出库' }]} />
    {materialId && <Btn sm onClick={() => pick({ materialId: '' })}>清除物资筛选 ×</Btn>}
  </>}>
    {!d ? <Loading st={st} /> : <>
      <Table rows={d.list} columns={[
        { k: 'createdAt', t: '时间', r: x => fmtT(x.createdAt) }, { k: 'plantName', t: '厂站' },
        { k: 'name', t: '物资', r: x => <a onClick={() => pick({ materialId: x.materialId })}>{x.name}</a> },
        { k: 'kind', t: '类型', r: x => x.kind === 'in' ? <Tag c="green">入库</Tag> : <Tag c="orange">出库</Tag> },
        { k: 'qty', t: '数量', num: true, r: x => `${fmtN(x.qty)} ${x.unit}` }, { k: 'price', t: '单价', num: true, r: x => yuan(x.price) },
        { k: 'amount', t: '金额', num: true, r: x => yuan(x.amount) }, { k: 'after', t: '变动后库存', num: true, r: x => fmtN(x.after) },
        { k: 'purpose', t: '用途/来源', r: x => <>{x.purchaseId > 0 && <Tag c="blue">采购到货</Tag>} {x.purpose}</> }, { k: 'operator', t: '经办人' },
      ]} />
      <Pager page={page} size={20} total={d.total} onChange={setPage} />
    </>}
  </Card>
}

// ---------------------------------------------------------------- 采购申请
const prColor = { pending_region: 'orange', pending_group: 'red', approved: 'blue', rejected: 'gray', received: 'green' }
const prTabs = [['', '全部'], ['todo', '待我审批'], ['mine', '我申请的'], ['pending_region', '待区域审批'], ['pending_group', '待集团审批'], ['approved', '待入库'], ['received', '已入库'], ['rejected', '已驳回']]
function Purchases() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const status = qs('status'), plantId = qs('plantId'), id = qs('id')
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const st = useLoad(() => biz.get('/material/purchases', { status, plantId, page, size: 20 }), [status, plantId, page])
  const todo = useLoad(() => can('material.purchase.approve') ? biz.get('/material/purchases', { status: 'todo', size: 1 }) : Promise.resolve(null), [])
  const d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { st.reload(); todo.reload() }
  return <>
    <Tabs value={status} onChange={k => pick({ status: k })} items={prTabs.filter(([k]) => k !== 'todo' || can('material.purchase.approve')).map(([k, n]) => ({ k, n, c: k === 'todo' ? todo.data?.total : 0 }))} />
    <Card flush title="采购申请" ext={<>
      {d && <span className="biz-muted">金额 ≥ {fmtN(d.threshold, 0)} 元需集团审批</span>}
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      {can('material.purchase.apply') && <Btn kind="pri" onClick={() => setAdding(true)}>+ 采购申请</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={p => setQs({ id: p.id })} columns={[
          { k: 'code', t: '单号' }, { k: 'title', t: '事由' }, { k: 'plantName', t: '厂站' }, { k: 'applicant', t: '申请人' },
          { k: 'amount', t: '金额', num: true, r: p => <span className={p.amount >= d.threshold ? 'biz-over' : ''}>{yuan(p.amount)}</span> },
          { k: 'status', t: '状态', r: p => <Tag c={prColor[p.status] || 'gray'}>{p.statusName}</Tag> },
          { k: 'createdAt', t: '申请时间', r: p => fmtT(p.createdAt) },
          { k: 'op', t: '', r: p => p.canApprove && <Tag c="red">待我审批</Tag> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {id && <PurchaseDetail id={id} onClose={() => setQs({ id: '' })} onChanged={reload} />}
    {adding && <PurchaseCreate onClose={() => setAdding(false)} onDone={p => { setAdding(false); reload(); p?.id && setQs({ id: p.id }) }} />}
  </>
}

function PurchaseDetail({ id, onClose, onChanged }) {
  const st = useLoad(() => biz.get(`/material/purchases/${id}`), [id])
  const [run, busy] = useAct()
  const d = st.data, p = d?.purchase
  const done = () => { st.reload(); onChanged() }
  const approve = async pass => {
    const op = await askText(pass ? '审批通过' : '驳回申请', { required: !pass, placeholder: pass ? '审批意见（选填）' : '请填写驳回原因', danger: !pass })
    if (op == null) return
    run(() => biz.post(`/material/purchases/${id}/approve`, { pass, opinion: op }), pass ? '已审批通过' : '已驳回').then(r => r && done())
  }
  const receive = () => window.confirm('确认到货？明细中已关联物资的将自动入库。') &&
    run(() => biz.post(`/material/purchases/${id}/receive`), '已到货入库').then(r => r && done())
  const big = p && p.amount >= d.threshold
  const steps = p ? [['提交申请', true], ['区域审批', p.status !== 'pending_region'], ...(big ? [['集团审批', !['pending_region', 'pending_group'].includes(p.status)]] : []), ['到货入库', p.status === 'received']] : []
  return <Drawer title={p ? `采购申请 ${p.code}` : '采购申请'} width={760} onClose={onClose} footer={d && <>
    {p.canApprove && <><Btn kind="danger" disabled={busy} onClick={() => approve(false)}>驳回</Btn><Btn kind="ok" disabled={busy} onClick={() => approve(true)}>审批通过</Btn></>}
    {d.canReceive && <Btn kind="pri" disabled={busy} onClick={receive}>到货入库</Btn>}</>}>
    {!d ? <Loading st={st} /> : <>
      {p.status !== 'rejected' && <div className="biz-steps">{steps.map(([n, ok], i) => {
        const cur = !ok && (i === 0 || steps[i - 1][1])
        return <div key={n} className={'biz-step' + (ok ? ' biz-done' : cur ? ' biz-cur' : '')}><div className="biz-step-dot">{ok ? '✓' : i + 1}</div>{n}</div>
      })}</div>}
      {p.status === 'rejected' && <div className="biz-alert biz-err">该申请已被驳回。</div>}
      <dl className="biz-desc">
        <div className="biz-full"><dt>事由</dt><dd><b>{p.title}</b></dd></div>
        <div><dt>厂站</dt><dd>{p.plantName}</dd></div><div><dt>状态</dt><dd><Tag c={prColor[p.status] || 'gray'}>{p.statusName}</Tag></dd></div>
        <div><dt>申请人</dt><dd>{p.applicant}</dd></div><div><dt>申请时间</dt><dd>{fmtT(p.createdAt)}</dd></div>
        <div><dt>金额</dt><dd className={big ? 'biz-over' : ''}>{yuan(p.amount)}{big ? '（需集团审批）' : ''}</dd></div>
        <div><dt>供应商</dt><dd>{d.supplier?.id ? `${d.supplier.name}（${d.supplier.contact || ''} ${d.supplier.phone || ''}）` : '--'}</dd></div>
        <div className="biz-full"><dt>申请理由</dt><dd>{p.reason || '--'}</dd></div>
      </dl>
      <Table rows={d.items} columns={[
        { k: 'name', t: '物资', r: x => <>{x.name} {!x.materialId && <Tag c="gray">新物资</Tag>}</> }, { k: 'spec', t: '规格' },
        { k: 'qty', t: '数量', num: true, r: x => `${fmtN(x.qty)} ${x.unit}` }, { k: 'price', t: '单价', num: true, r: x => yuan(x.price) }, { k: 'amount', t: '金额', num: true, r: x => yuan(x.amount) },
      ]} />
      <h4 style={{ margin: '16px 0 12px' }}>审批记录</h4>
      {!d.flows?.length ? <div className="biz-muted">暂无审批记录</div> : <div className="biz-timeline">{d.flows.map(f => <div className="biz-tl-item" key={f.id}>
        <div className="biz-tl-hd">{f.stage === 'group' ? '集团审批' : '区域审批'} · {f.approver} {f.result === 'pass' ? <Tag c="green">通过</Tag> : <Tag c="red">驳回</Tag>}<span>{fmtT(f.createdAt)}</span></div>
        {f.opinion && <div className="biz-tl-bd">{f.opinion}</div>}</div>)}</div>}
    </>}
  </Drawer>
}

export function PurchaseCreate({ init, onClose, onDone }) {
  const plants = usePlants()
  const [f, setF] = useState({ plantId: init?.plantId ? String(init.plantId) : '', title: init ? `${init.name} 补货` : '', reason: init ? `库存 ${init.stock}${init.unit}，低于安全库存 ${init.safeStock}${init.unit}` : '', supplierId: '' })
  const blank = () => ({ materialId: 0, name: '', spec: '', unit: '', qty: '', price: '' })
  const [items, setItems] = useState(init ? [{ materialId: init.id, name: init.name, spec: init.spec, unit: init.unit, qty: String(Math.max(1, Math.ceil(init.safeStock * 2 - init.stock))), price: String(init.price || '') }] : [blank()])
  const sups = useLoad(() => biz.get('/material/suppliers', { status: 'active' }), [])
  const mats = useLoad(() => f.plantId ? biz.get('/material/items', { plantId: f.plantId, size: 200 }) : Promise.resolve(null), [f.plantId])
  const me = useLoad(() => biz.get('/me'), [])
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const setIt = (i, patch) => setItems(l => l.map((x, j) => j === i ? { ...x, ...patch } : x))
  const pickMat = (i, mid) => {
    const m = (mats.data?.list || []).find(x => String(x.id) === mid)
    setIt(i, m ? { materialId: m.id, name: m.name, spec: m.spec, unit: m.unit, price: String(m.price || '') } : { materialId: 0 })
  }
  const total = items.reduce((s, x) => s + (Number(x.qty) || 0) * (Number(x.price) || 0), 0)
  const th = me.data?.purchaseThreshold || 50000
  const submit = () => {
    if (!f.title.trim()) return window.alert('采购事由必填')
    const list = items.filter(x => x.name.trim())
    if (!list.length) return window.alert('请至少填写一条采购明细')
    for (const x of list) if (!(Number(x.qty) > 0) || !x.unit.trim() || !(Number(x.price) >= 0)) return window.alert(`「${x.name}」的数量、单位、单价填写有误`)
    run(() => biz.post('/material/purchases', { plantId: Number(f.plantId), title: f.title, reason: f.reason, supplierId: Number(f.supplierId || 0),
      items: list.map(x => ({ materialId: x.materialId || 0, name: x.name, spec: x.spec, unit: x.unit, qty: Number(x.qty), price: Number(x.price || 0) })) }), '采购申请已提交').then(p => p && onDone(p))
  }
  return <Modal title="采购申请" width={900} onClose={onClose} footer={<><span className="biz-muted" style={{ marginRight: 'auto' }}>合计 <b className={total >= th ? 'biz-over' : ''}>{yuan(total)}</b>{total >= th ? `（≥ ${fmtN(th, 0)} 元，需区域、集团两级审批）` : '（区域审批）'}</span>
    <Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>提交申请</Btn></>}>
    <div className="biz-form" style={{ marginBottom: 12 }}>
      <Field label="厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
      <Field label="供应商"><Select value={f.supplierId} onChange={v => setF(x => ({ ...x, supplierId: v }))} all="暂不指定" options={(sups.data || []).map(s => ({ v: String(s.id), n: `${s.name}（${s.category}）` }))} /></Field>
      <Field label="采购事由" req full><Input value={f.title} onChange={v => setF(x => ({ ...x, title: v }))} /></Field>
      <Field label="申请理由" full><Area value={f.reason} onChange={v => setF(x => ({ ...x, reason: v }))} /></Field>
    </div>
    <Table rowKey="i" rows={items.map((x, i) => ({ ...x, i }))} columns={[
      { k: 'm', t: '库存物资', w: 170, r: x => <Select value={x.materialId ? String(x.materialId) : ''} onChange={v => pickMat(x.i, v)} all="新物资（手填）" style={{ width: 160 }}
        options={(mats.data?.list || []).map(m => ({ v: String(m.id), n: m.name }))} /> },
      { k: 'name', t: '名称', r: x => <Input value={x.name} disabled={!!x.materialId} onChange={v => setIt(x.i, { name: v })} style={{ width: 130 }} /> },
      { k: 'spec', t: '规格', r: x => <Input value={x.spec} disabled={!!x.materialId} onChange={v => setIt(x.i, { spec: v })} style={{ width: 100 }} /> },
      { k: 'unit', t: '单位', r: x => <Input value={x.unit} disabled={!!x.materialId} onChange={v => setIt(x.i, { unit: v })} style={{ width: 60 }} /> },
      { k: 'qty', t: '数量', r: x => <Input type="number" min="0" value={x.qty} onChange={v => setIt(x.i, { qty: v })} style={{ width: 80 }} /> },
      { k: 'price', t: '单价', r: x => <Input type="number" min="0" value={x.price} onChange={v => setIt(x.i, { price: v })} style={{ width: 90 }} /> },
      { k: 'amt', t: '金额', num: true, r: x => yuan((Number(x.qty) || 0) * (Number(x.price) || 0)) },
      { k: 'op', t: '', r: x => items.length > 1 && <Btn sm kind="link" onClick={() => setItems(l => l.filter((_, j) => j !== x.i))}>删除</Btn> },
    ]} />
    <div style={{ marginTop: 8 }}><Btn sm onClick={() => setItems(l => [...l, blank()])}>+ 添加明细</Btn></div>
  </Modal>
}

// ---------------------------------------------------------------- 供应商档案
const supCats = ['药剂', '化验试剂', '备品备件', '劳保', '设备', '工程服务', '其他']
function Suppliers() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const category = qs('category'), kw = qs('kw'), status = qs('status')
  const [edit, setEdit] = useState(null)
  const st = useLoad(() => biz.get('/material/suppliers', { category, kw, status }), [category, kw, status])
  const editable = can('material.supplier.edit')
  return <Card flush title="供应商档案" ext={<>
    <Select value={category} onChange={v => setQs({ category: v })} all="全部类别" options={supCats} />
    <Select value={status} onChange={v => setQs({ status: v })} all="全部状态" options={[{ v: 'active', n: '合作中' }, { v: 'disabled', n: '已停用' }]} />
    <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="名称/联系人" />
    {editable ? <Btn kind="pri" onClick={() => setEdit({})}>+ 新增供应商</Btn> : <span className="biz-muted">供应商由集团统一维护</span>}
  </>}>
    {!st.data ? <Loading st={st} /> : <Table rows={st.data} columns={[
      { k: 'name', t: '名称' }, { k: 'category', t: '类别' }, { k: 'contact', t: '联系人' }, { k: 'phone', t: '电话' }, { k: 'address', t: '地址' },
      { k: 'rating', t: '评级', r: s => <span style={{ color: '#faad14' }}>{'★'.repeat(s.rating || 0)}<span style={{ color: '#d9d9d9' }}>{'★'.repeat(5 - (s.rating || 0))}</span></span> },
      { k: 'status', t: '状态', r: s => s.status === 'active' ? <Tag c="green">合作中</Tag> : <Tag c="gray">已停用</Tag> },
      { k: 'orgName', t: '维护组织' },
      { k: 'op', t: '操作', r: s => editable && s.writable && <Btn sm kind="link" onClick={() => setEdit(s)}>编辑</Btn> },
    ]} />}
    {edit && <SupEdit s={edit} onClose={() => setEdit(null)} onDone={() => { setEdit(null); st.reload() }} />}
  </Card>
}
function SupEdit({ s, onClose, onDone }) {
  const [f, setF] = useState({ name: s.name || '', category: s.category || supCats[0], contact: s.contact || '', phone: s.phone || '', address: s.address || '',
    rating: String(s.rating || 3), status: s.status || 'active', remark: s.remark || '' })
  const [run, busy] = useAct()
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const submit = () => {
    if (!f.name.trim()) return window.alert('供应商名称必填')
    const body = { ...f, rating: Number(f.rating) }
    run(() => s.id ? biz.put(`/material/suppliers/${s.id}`, body) : biz.post('/material/suppliers', body), '供应商已保存').then(r => r && onDone())
  }
  return <Modal title={s.id ? '编辑供应商' : '新增供应商'} width={600} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="名称" req full><Input {...b('name')} /></Field>
      <Field label="类别"><Select {...b('category')} options={supCats} /></Field>
      <Field label="评级"><Select {...b('rating')} options={[5, 4, 3, 2, 1].map(n => ({ v: String(n), n: '★'.repeat(n) }))} /></Field>
      <Field label="联系人"><Input {...b('contact')} /></Field>
      <Field label="电话"><Input {...b('phone')} /></Field>
      <Field label="地址" full><Input {...b('address')} /></Field>
      <Field label="状态"><Select {...b('status')} options={[{ v: 'active', n: '合作中' }, { v: 'disabled', n: '已停用' }]} /></Field>
      <Field label="备注" full><Area {...b('remark')} /></Field>
    </div>
  </Modal>
}
