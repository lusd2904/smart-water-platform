import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { useApp } from '../../../ctx'
import { Panel, Stat, Chart, DataTable, Pager, Tag, fmt } from '../../../components/ui'
import { eqApi, tfmt, dfmt } from './api'

// 备品备件：分类库存、低库存预警、台账、领用出库/采购入库、出入库流水
const CAT_C = { 密封件: 'blue', 轴承: 'orange', 易损件: 'yellow', 电气: 'red', 仪表耗材: 'green', '膜/灯管': 'blue', 润滑油品: 'gray' }

function StockBar({ s }) {
  const r = s.safeStock ? s.stock / s.safeStock : 1
  const c = s.stock === 0 ? '#ff4d4f' : r < 1 ? '#ffc53d' : '#2ee6a6'
  return <span className="sp-stock"><i><b style={{ width: `${Math.min(100, r * 50)}%`, background: c }} /><em /></i>
    <span className="num" style={{ color: c }}>{fmt(s.stock, 0)}</span><small>/{fmt(s.safeStock, 0)} {s.unit}</small></span>
}

export function PlantSelect({ plants, value, onChange }) {
  if (!plants || plants.length <= 1) return null
  return <select className="ipt" value={value} onChange={e => onChange(e.target.value)}>
    <option value="">全部厂站</option>{plants.map(p => <option key={p.id} value={p.id}>{p.shortName}</option>)}</select>
}

export default function Spares() {
  const { ver } = useApp()
  const [plants, setPlants] = useState(null)
  const [pf, setPf] = useState('')
  const [stats, setStats] = useState(null)
  const [f, setF] = useState({ category: '', keyword: '', low: '' })
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [list, setList] = useState({ list: null, total: 0 })
  const [sel, setSel] = useState(null)
  const [tx, setTx] = useState(null)
  const [form, setForm] = useState({ kind: 'out', qty: 1, remark: '' })
  const [msg, setMsg] = useState(null)
  const [tick, setTick] = useState(0)
  const size = 17

  useEffect(() => { api.plants().then(ps => setPlants(ps.sort((a, b) => a.id - b.id))).catch(() => setPlants([])) }, [ver])
  const pname = useMemo(() => Object.fromEntries((plants || []).map(p => [p.id, p.shortName])), [plants])
  useEffect(() => { setStats(null); eqApi.spareStats(pf ? { plantId: pf } : {}).then(setStats).catch(() => setStats(null)) }, [pf, tick, ver])
  useEffect(() => {
    setList(l => ({ ...l, list: null }))
    const p = { page, size }; if (pf) p.plantId = pf
    Object.entries(f).forEach(([k, v]) => { if (v) p[k] = v })
    eqApi.spares(p).then(setList).catch(() => setList({ list: [], total: 0 }))
  }, [pf, f, page, tick, ver])
  useEffect(() => {
    if (!sel) { setTx(null); return }
    setTx(null); eqApi.spareTxns(sel.id).then(r => { setTx(r.list); setSel(r.part) }).catch(() => setTx([]))
    // eslint-disable-next-line
  }, [sel?.id, tick])
  useEffect(() => { if (msg) { const t = setTimeout(() => setMsg(null), 5000); return () => clearTimeout(t) } }, [msg])
  const setFilter = (k, v) => { setPage(1); setF(o => ({ ...o, [k]: v })) }

  const catOpt = useMemo(() => stats && {
    grid: { left: 70, right: 56, top: 6, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: v => fmt(v, 2) + ' 万元' },
    xAxis: { type: 'value' }, yAxis: { type: 'category', data: stats.byCategory.map(c => c.category).reverse() },
    series: [{ type: 'bar', barWidth: 12, data: stats.byCategory.map(c => +(c.value / 10000).toFixed(2)).reverse(), label: { show: true, position: 'right', color: '#cfe8ff', formatter: p => p.value + '万' },
      itemStyle: { color: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: 'rgba(47,180,255,.2)' }, { offset: 1, color: '#3ff2ff' }] } } }],
  }, [stats])

  const submit = () => {
    if (!sel) return
    eqApi.spareTxn(sel.id, { kind: form.kind, qty: +form.qty, remark: form.remark || (form.kind === 'out' ? '维修领用' : '采购入库') })
      .then(r => { setMsg({ ok: true, t: `${r.part.name}${form.kind === 'out' ? ' 领用出库 ' : ' 入库 '}${form.qty}${r.part.unit}，当前库存 ${r.part.stock}` }); setForm({ ...form, qty: 1, remark: '' }); setTick(x => x + 1) })
      .catch(e => setMsg({ ok: false, t: e.message }))
  }

  return <div className="eq-sp">
    <div className="sp-stats">
      <Stat k="备件品类" v={fmt(stats?.kinds, 0)} unit="项" />
      <Stat k="库存金额" v={stats ? fmt(stats.value / 10000, 1) : null} unit="万元" color="#3ff2ff" />
      <Stat k="低于安全库存" v={fmt(stats?.low, 0)} unit="项" color="#ffc53d" />
      <Stat k="零库存" v={fmt(stats?.zero, 0)} unit="项" color="#ff4d4f" />
      <Stat k="近30天入库" v={stats ? fmt(stats.in30 / 10000, 1) : null} unit="万元" color="#2ee6a6" />
      <Stat k="近30天领用" v={stats ? fmt(stats.out30 / 10000, 1) : null} unit="万元" color="#ff8a3d" />
    </div>
    <Panel className="sp-l1" title="分类库存金额"><Chart option={catOpt} /></Panel>
    <Panel className="sp-l2" title="安全库存预警" ext={<span>库存/安全库存 由低到高</span>}>
      {!stats ? <div className="loading">加载中…</div> : !stats.lowList.length ? <div className="empty">库存充足</div> :
        <div className="worst">{stats.lowList.map(s => <div key={s.id} className="it" onClick={() => setSel(s)}>
          <div className="rk" style={{ fontSize: 12, color: s.stock === 0 ? '#ff4d4f' : '#ffc53d' }}>{s.stock === 0 ? '缺货' : '不足'}</div>
          <div style={{ minWidth: 0 }}><div className="nm">{s.name} <span className="muted">{s.spec}</span></div>
            <div className="sub">{pname[s.plantId]} · 适用{s.deviceCat} · 采购周期 {s.leadDays} 天</div></div>
          <div className="hv" style={{ fontSize: 15, color: s.stock === 0 ? '#ff4d4f' : '#ffc53d' }}>{fmt(s.stock, 0)}<small style={{ color: '#6f9cc8', fontSize: 11 }}>/{fmt(s.safeStock, 0)}</small></div>
        </div>)}</div>}
    </Panel>
    <Panel className="sp-mid" title="备件台账" ext={<span>点击行办理领用/入库</span>} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
      <div className="toolbar">
        <PlantSelect plants={plants} value={pf} onChange={v => { setPage(1); setSel(null); setPf(v) }} />
        <select className="ipt" value={f.category} onChange={e => setFilter('category', e.target.value)}><option value="">全部分类</option>
          {stats?.byCategory.map(c => <option key={c.category} value={c.category}>{c.category}（{c.kinds}）</option>)}</select>
        <label className="eq-chk"><input type="checkbox" checked={!!f.low} onChange={e => setFilter('low', e.target.checked ? '1' : '')} />仅低于安全库存</label>
        <input className="ipt" style={{ width: 180, marginLeft: 'auto' }} placeholder="名称 / 编码 / 规格" value={kw} onChange={e => setKw(e.target.value)} onKeyDown={e => e.key === 'Enter' && setFilter('keyword', kw.trim())} />
        <button className="btn" onClick={() => setFilter('keyword', kw.trim())}>查询</button>
      </div>
      <div style={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
        <DataTable rows={list.list} onRow={setSel} selected={sel?.id} columns={[
          { k: 'code', t: '编码', w: 80, r: s => <span className="num" style={{ color: '#8fd0ff' }}>{s.code}</span> },
          { k: 'name', t: '名称 / 规格', r: s => <span>{s.name} <span className="muted">{s.spec}</span></span> },
          { k: 'category', t: '分类', w: 76, r: s => <Tag c={CAT_C[s.category] || 'gray'}>{s.category}</Tag> },
          { k: 'deviceCat', t: '适用设备', w: 76 },
          { k: 'plantId', t: '厂站', w: 70, r: s => pname[s.plantId] || s.plantId },
          { k: 'stock', t: '库存 / 安全库存', w: 170, r: s => <StockBar s={s} /> },
          { k: 'price', t: '单价(元)', w: 76, r: s => <span className="num">{fmt(s.price, 0)}</span> },
          { k: 'location', t: '库位', w: 66, r: s => <span className="num">{s.location}</span> },
        ]} />
      </div>
      <Pager page={page} size={size} total={list.total} onChange={setPage} />
    </Panel>
    <Panel className="sp-r1" title="备件详情 · 出入库办理">
      {!sel ? <div className="empty">在台账或预警列表中选择一个备件</div> : <div className="sp-det">
        <div className="hd"><b>{sel.name}</b><span className="muted">{sel.spec}</span><Tag c={CAT_C[sel.category] || 'gray'}>{sel.category}</Tag></div>
        <div className="kv">
          <div><span>编码</span><b className="num">{sel.code}</b></div><div><span>厂站</span><b>{pname[sel.plantId]}</b></div>
          <div><span>适用设备</span><b>{sel.deviceCat}</b></div><div><span>库位</span><b className="num">{sel.location}</b></div>
          <div><span>供应商</span><b>{sel.supplier}</b></div><div><span>采购周期</span><b>{sel.leadDays} 天</b></div>
          <div><span>最近入库</span><b className="num">{dfmt(sel.lastIn)}</b></div><div><span>最近领用</span><b className="num">{dfmt(sel.lastOut)}</b></div>
        </div>
        <div className="big"><StockBar s={sel} /><span className="muted">库存金额 ¥{fmt(sel.stock * sel.price, 0)}</span></div>
        {sel.stock < sel.safeStock && <div className="sp-warn">低于安全库存，建议补货 {fmt(sel.safeStock * 2 - sel.stock, 0)} {sel.unit}（采购周期 {sel.leadDays} 天）</div>}
        <div className="sp-form">
          <span className="seg-eq"><button className={form.kind === 'out' ? 'on' : ''} onClick={() => setForm({ ...form, kind: 'out' })}>领用出库</button>
            <button className={form.kind === 'in' ? 'on' : ''} onClick={() => setForm({ ...form, kind: 'in' })}>采购入库</button></span>
          <input className="ipt" type="number" min="1" value={form.qty} onChange={e => setForm({ ...form, qty: e.target.value })} style={{ width: 70 }} />
          <span className="muted">{sel.unit}</span>
          <input className="ipt" placeholder="备注（如领用设备/工单号）" value={form.remark} onChange={e => setForm({ ...form, remark: e.target.value })} style={{ flex: 1, minWidth: 0 }} />
          <button className="btn" disabled={!(+form.qty > 0)} onClick={submit}>提交</button>
        </div>
        {msg && <div className={'sp-msg' + (msg.ok ? '' : ' err')}>{msg.t}</div>}
      </div>}
    </Panel>
    <Panel className="sp-r2" title={sel ? `出入库流水 · ${sel.name}` : '最近出入库'} bodyStyle={{ padding: '6px 10px' }}>
      <DataTable rows={sel ? tx : stats?.recent} columns={[
        { k: 'ts', t: '时间', w: 96, r: t => <span className="num">{tfmt(t.ts)}</span> },
        ...(sel ? [] : [{ k: 'partName', t: '备件', r: t => <span title={t.partName}>{t.partName}</span> }]),
        { k: 'kind', t: '类型', w: 44, r: t => <Tag c={t.kind === 'in' ? 'green' : 'orange'}>{t.kind === 'in' ? '入库' : '出库'}</Tag> },
        { k: 'qty', t: '数量', w: 40, r: t => <span className="num">{fmt(t.qty, 0)}</span> },
        ...(sel ? [{ k: 'remark', t: '说明', r: t => <span title={t.remark}>{t.remark}</span> }] : []),
        { k: 'operator', t: '经办', w: 70 },
      ]} />
    </Panel>
  </div>
}
