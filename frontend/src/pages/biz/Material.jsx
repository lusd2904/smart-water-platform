// 物资采购：库存台账（低于安全库存预警）、出入库流水、采购申请（区域 → ≥阈值集团两级审批 → 到货入库）、供应商档案
import React, { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, Search, Check, Steps, askText, fmtN, fmtT, today, toast, BizIcon, Stars } from './kit'

export default function Material({ sub }) {
  if (sub === 'txns') return <Txns />
  if (sub === 'purchase') return <Purchases />
  if (sub === 'suppliers') return <Suppliers />
  return <Stock />
}

const defaultCats = ['药剂', '化验试剂', '备品备件', '劳保', '其他']
const yuan = v => '¥ ' + fmtN(v, 2)
const scenes = [
  { k: '', n: '全部' },
  { k: 'chemical', n: '水处理药剂', terms: ['PAC', 'PAM', '乙酸钠', '次氯酸钠', '聚合氯化铝', '聚丙烯酰胺'] },
  { k: 'flood', n: '防汛抢险物资', terms: ['龙吸水', '沙袋', '应急发电车', '救生衣'] },
]
const sceneOf = m => scenes.slice(1).find(s => s.terms.some(term => (m.name || '').toLowerCase().includes(term.toLowerCase())))?.k || ''
const matchesScene = (m, scene) => !scene || sceneOf(m) === scene
const expiryPattern = /有效期[：:]\s*(\d{4}-\d{2}-\d{2})/
const expiryOf = m => m.expiryDate || m.expiresAt || m.expiry || m.expireAt || expiryPattern.exec(m.remark || '')?.[1] || ''
const expiryDays = m => {
  const value = expiryOf(m)
  return value ? Math.round((new Date(value).setHours(0, 0, 0, 0) - new Date().setHours(0, 0, 0, 0)) / 86400000) : Infinity
}
const numOrNaN = v => (v == null || v === '' ? NaN : Number(v))
const stockQtyOf = m => numOrNaN(m?.stock ?? m?.qty)
const safeMinOf = m => numOrNaN(m?.safeStock ?? m?.minQty)
const lowStock = m => {
  if (m?.warn) return true
  const qty = stockQtyOf(m), minQty = safeMinOf(m)
  return Number.isFinite(qty) && Number.isFinite(minQty) && qty < minQty
}
const isSafetyWarn = m => {
  if (lowStock(m)) return true
  const qty = stockQtyOf(m), minQty = safeMinOf(m)
  if (Number.isFinite(qty) && qty <= 0) return true
  return Number.isFinite(qty) && Number.isFinite(minQty) && minQty > 0 && qty <= minQty
}
const suggestReplenishQty = m => {
  const qty = stockQtyOf(m), minQty = safeMinOf(m)
  if (!Number.isFinite(qty) || !Number.isFinite(minQty) || minQty <= 0 || !(qty < minQty)) return 0
  return Math.max(0, Math.ceil(Math.max(minQty * 1.5 - qty, minQty - qty)))
}
const atRisk = m => isSafetyWarn(m) || expiryDays(m) <= 30
const dispatchTo = x => x.toPlantName || x.transferTo || x.destination || /(?:调往|调拨至|送往|支援)[：:]?\s*([^，,；;]+)/.exec(x.purpose || '')?.[1] || ''
function escapeCsvCell(v) {
  if (v == null) return ''
  const s = String(v)
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}
function downloadCsv(filename, headers, rows) {
  const lines = [headers.map(escapeCsvCell).join(','), ...rows.map(r => r.map(escapeCsvCell).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
  toast.ok(`已导出 ${rows.length} 条记录`)
}
// 现有接口不支持场景筛选，按接口上限完整取数后筛选和分页。
async function loadMaterialRows(path, params = {}) {
  const first = await biz.get(path, { ...params, page: 1, size: 200 })
  const list = [...(first.list || [])]
  for (let page = 2; list.length < first.total; page++) {
    const next = await biz.get(path, { ...params, page, size: 200 })
    if (!next.list?.length) break
    list.push(...next.list)
  }
  return { ...first, list }
}
function RiskTags({ m }) {
  const days = expiryDays(m)
  const qty = stockQtyOf(m), minQty = safeMinOf(m)
  const isOut = Number.isFinite(qty) && qty <= 0
  const isLow = lowStock(m)
  const isAtLine = !isLow && !isOut && Number.isFinite(qty) && Number.isFinite(minQty) && minQty > 0 && qty <= minQty
  return <>
    {isOut ? <Tag c="red">缺货</Tag> : isLow ? <Tag c="red">低于安全库存</Tag> : isAtLine ? <Tag c="orange">触及安全线</Tag> : null}
    {days < 0 ? <Tag c="red">已过期</Tag> : days <= 30 ? <Tag c="orange">临期 {days} 天</Tag> : null}
  </>
}
function StockRedlineBar({ stock, safeStock, unit = '' }) {
  const cur = Number(stock), safe = safeStock == null || safeStock === '' ? NaN : Number(safeStock)
  if (!Number.isFinite(cur)) return <span className="biz-muted">--</span>
  if (!Number.isFinite(safe) || safe <= 0) {
    return <div style={{ minWidth: 120 }}><b>{fmtN(cur)} {unit}</b><div className="biz-muted" style={{ fontSize: 11 }}>未设安全红线</div></div>
  }
  const scaleMax = Math.max(cur, safe * 1.6, 1)
  const fillPct = Math.min(100, Math.max(cur > 0 ? 5 : 0, (cur / scaleMax) * 100))
  const safeLinePct = Math.min(92, Math.max(12, (safe / scaleMax) * 100))
  const isZero = cur <= 0
  const isBelow = cur < safe
  const isNear = !isBelow && cur < safe * 1.25
  const barColor = isZero ? '#dc2626' : isBelow ? 'linear-gradient(90deg, #dc2626, #f97316)' : isNear ? '#f59e0b' : '#10b981'
  const gap = Math.max(0, safe - cur)
  return (
    <div style={{ minWidth: 150 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', gap: 6, fontSize: 12 }}>
        <span className={isBelow ? 'biz-over' : ''}><b>{fmtN(cur)}</b> / {fmtN(safe)} {unit}</span>
        <span style={{ fontSize: 11, fontWeight: 600, color: isBelow ? '#dc2626' : isNear ? '#d97706' : '#059669' }}>
          {isZero ? '缺货' : isBelow ? `缺 ${fmtN(gap)}` : `${Math.round((cur / safe) * 100)}%`}
        </span>
      </div>
      <div style={{ position: 'relative', height: 6, borderRadius: 99, background: '#e2e8f0', marginTop: 4 }}>
        <div style={{ width: `${fillPct}%`, height: '100%', borderRadius: 99, background: barColor }} />
        <span title={`安全库存红线：${fmtN(safe)} ${unit}`} style={{
          position: 'absolute', left: `${safeLinePct}%`, top: -2, bottom: -2, width: 2, background: '#dc2626', borderRadius: 1,
        }} />
      </div>
    </div>
  )
}
function SceneSwitch({ value, onChange }) {
  return <div role="group" aria-label="物资场景" style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginBottom: 10 }}>
    {scenes.map(s => <Btn key={s.k || 'all'} aria-pressed={value === s.k} kind={value === s.k ? 'pri' : undefined} style={{ borderRadius: 22 }} onClick={() => onChange(s.k)}>{s.n}</Btn>)}
    <span className="biz-muted" style={{ alignSelf: 'center' }}>{value === 'chemical' ? 'PAC / PAM / 乙酸钠 / 次氯酸钠 · 生产药剂保供' : value === 'flood' ? '龙吸水泵车 / 沙袋 / 应急发电车 / 救生衣 · 跨厂站应急调拨' : '生产药剂保供 + 防汛应急物资调拨'}</span>
  </div>
}
function WaterLinks({ m }) {
  const query = m ? '?' + new URLSearchParams({ plantId: m.plantId || '', materialId: m.materialId || m.id || '', src: 'material' }) : ''
  return <span style={{ display: 'inline-flex', gap: 10, flexWrap: 'wrap' }}><a href={'/hydro/flood' + query}>防汛调度</a><a href={'/drainage/flood' + query}>排涝抢险</a><a href={'/wwtp/production' + query}>生产对账</a></span>
}

const trColor = { pending_out: 'orange', in_transit: 'blue', received: 'green', cancelled: 'gray' }

// ---------------------------------------------------------------- 库存台账与跨厂站调拨
function Stock() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const tab = qs('tab') === 'transfers' ? 'transfers' : 'stock'
  const plantId = qs('plantId'), category = qs('category'), kw = qs('kw'), warn = qs('warn') === '1', scene = qs('scene')
  const [page, setPage] = useState(1)
  const [edit, setEdit] = useState(null)
  const [txn, setTxn] = useState(null)
  const [buy, setBuy] = useState(null)
  const [transferInit, setTransferInit] = useState(null)
  const st = useLoad(() => loadMaterialRows('/material/items', { plantId, category, kw }), [plantId, category, kw])
  const d = st.data
  const moves = useLoad(() => loadMaterialRows('/material/txns', { plantId }), [plantId])
  const trSt = useLoad(() => biz.get('/material/transfers', { plantId }), [plantId])
  const trList = trSt.data?.list || []
  const trStats = trSt.data?.stats || {}
  const baseRows = (d?.list || []).filter(m => matchesScene(m, scene))
  const rows = baseRows.filter(m => !warn || isSafetyWarn(m))
  const baseSafetyWarnCount = baseRows.filter(isSafetyWarn).length
  const totalCategories = new Set(rows.map(m => m.category).filter(Boolean)).size
  const safetyWarnCount = rows.filter(isSafetyWarn).length
  const outOfStockCount = rows.filter(m => Number.isFinite(stockQtyOf(m)) && stockQtyOf(m) <= 0).length
  const redlines = rows.filter(lowStock).length
  const nearExpiry = rows.filter(m => expiryDays(m) <= 30).length
  const pricedRows = rows.filter(m => Number(m.price) > 0)
  const stockValue = pricedRows.reduce((sum, m) => sum + Math.max(0, stockQtyOf(m) || 0) * Number(m.price), 0)
  const pick = p => { setPage(1); setQs(p) }
  const canTransfer = can('material.transfer.edit')
  const reloadAll = () => { st.reload(); moves.reload(); trSt.reload() }
  const exportStockCsv = () => {
    if (!rows.length) return
    downloadCsv(
      `物资库存台账_${today()}.csv`,
      ['编码', '名称', '规格', '类别', '厂站', '当前库存', '单位', '安全库存', '建议补货量', '预警状态', '参考单价(元)', '库存估算价值(元)', '有效期', '库位', '备注'],
      rows.map(m => {
        const qty = stockQtyOf(m), minQty = safeMinOf(m), suggest = suggestReplenishQty(m), days = expiryDays(m)
        const price = Number(m.price)
        const statusParts = []
        if (Number.isFinite(qty) && qty <= 0) statusParts.push('缺货')
        else if (lowStock(m)) statusParts.push('低于安全库存')
        else if (isSafetyWarn(m)) statusParts.push('触及安全线')
        if (days < 0) statusParts.push('已过期')
        else if (days <= 30) statusParts.push(`临期${days}天`)
        return [
          m.code || '',
          m.name || '',
          m.spec || '',
          m.category || '',
          m.plantName || '',
          Number.isFinite(qty) ? qty : '',
          m.unit || '',
          Number.isFinite(minQty) ? minQty : '',
          suggest > 0 ? suggest : '',
          statusParts.length ? statusParts.join('；') : '正常',
          price > 0 ? price.toFixed(2) : '',
          price > 0 && Number.isFinite(qty) ? (qty * price).toFixed(2) : '',
          expiryOf(m) ? String(expiryOf(m)).slice(0, 10) : '',
          m.location || '',
          m.remark || '',
        ]
      })
    )
  }

  return <>
    <Tabs value={tab} onChange={k => setQs({ tab: k === 'stock' ? '' : k, trId: '' })} items={[
      { k: 'stock', n: '库存台账' },
      { k: 'transfers', n: '跨厂站调拨单', c: trStats.todoReceive || trStats.in_transit || 0 },
    ]} />
    {tab === 'transfers' ? <TransfersPanel trSt={trSt} plantId={plantId} setQs={setQs} qs={qs} onChanged={reloadAll} /> : <>
      {d && <div className="biz-stats">
        <Stat k="总品类数" icon="box" tone="blue" v={rows.length} unit="种" sub={warn ? `全库 ${baseRows.length} 种 · 含 ${totalCategories} 个大类` : `涵盖 ${totalCategories} 个大类`} />
        <Stat k="低库存 / 缺货预警" icon="alert" tone={safetyWarnCount ? 'red' : 'green'} v={safetyWarnCount} unit="项" color={safetyWarnCount ? '#dc2626' : '#16a34a'}
          sub={outOfStockCount ? `含缺货 ${outOfStockCount} 项 · 低于红线 ${redlines} 项` : `低于红线 ${redlines} 项 · 点击快筛`} onClick={() => pick({ warn: warn ? '' : '1' })} />
        <Stat k="库存总价值估算" icon="file" tone="purple" v={pricedRows.length ? fmtN(stockValue, 0) : '--'} unit={pricedRows.length ? '元' : ''}
          sub={pricedRows.length ? (pricedRows.length === rows.length ? `已按 ${pricedRows.length} 项参考单价估算` : `含 ${pricedRows.length}/${rows.length} 项有单价物资`) : '暂无参考单价'} />
        <Stat k="临期30天 / 已过期" icon="clock" tone={nearExpiry ? 'orange' : 'green'} v={nearExpiry} unit="项" color={nearExpiry ? '#d97706' : '#16a34a'} sub="按当前登记有效期" />
        <Stat k="在途调拨单" icon="layers" tone="aqua" v={trStats.in_transit || 0} unit="单" color={trStats.todoReceive ? '#2563eb' : undefined} sub="点击查看调拨单" onClick={() => setQs({ tab: 'transfers', trStatus: 'in_transit' })} />
      </div>}
      <SceneSwitch value={scene} onChange={v => pick({ scene: v })} />
      <div className="biz-alert" style={{ display: 'flex', gap: 14, flexWrap: 'wrap' }}>红线：库存低于或触及安全库存（红色竖线标尺），或有效期在30天内；跨厂站应急调拨请通过「跨站调拨」生成标准调拨单（调出出库 → 在途 → 调入确认入库）。<WaterLinks /></div>
      <Card flush title="库存台账" ext={<>
        <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
        <Select value={category} onChange={v => pick({ category: v })} all="全部类别" options={d?.categories || defaultCats} />
        <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编码/名称/规格" />
        <Btn kind={warn ? 'pri' : undefined} icon="alert" aria-pressed={warn} onClick={() => pick({ warn: warn ? '' : '1' })}>
          仅看安全库存预警{baseSafetyWarnCount ? ` (${baseSafetyWarnCount})` : ''}
        </Btn>
        <Btn icon="file" disabled={!rows.length} onClick={exportStockCsv}>导出 CSV</Btn>
        {canTransfer && <Btn onClick={() => setTransferInit({})}>+ 跨站调拨</Btn>}
        {can('material.item.edit') && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增物资</Btn>}
      </>}>
        {!d || st.loading || st.error ? <Loading st={{ ...st, data: null }} /> : <>
          <Table rows={rows.slice((page - 1) * 20, page * 20)} rowClass={m => atRisk(m) && 'biz-row-over'} columns={[
            { k: 'code', t: '编码' }, { k: 'name', t: '名称', r: m => <><RiskTags m={m} /> {m.name}</> }, { k: 'spec', t: '规格' },
            { k: 'category', t: '类别' }, { k: 'plantName', t: '厂站' },
            { k: 'expiry', t: '有效期', r: m => expiryOf(m) ? String(expiryOf(m)).slice(0, 10) : '未登记' },
            { k: 'stock', t: '库存 / 安全红线预警', r: m => <StockRedlineBar stock={m.stock} safeStock={m.safeStock} unit={m.unit} /> },
            { k: 'replenish', t: '建议补货量', r: m => {
              const suggest = suggestReplenishQty(m)
              if (!(suggest > 0)) return <span className="biz-muted">--</span>
              const qty = stockQtyOf(m)
              const isOut = Number.isFinite(qty) && qty <= 0
              return <span className="biz-tag" title={`安全库存 ${fmtN(safeMinOf(m))} ${m.unit}，当前 ${fmtN(qty)} ${m.unit}，建议补足至 1.5 倍安全线`}
                style={{ background: isOut ? '#fef2f2' : '#fff7ed', color: isOut ? '#b91c1c' : '#c2410c', border: `1px solid ${isOut ? '#fecaca' : '#fdba74'}`, fontWeight: 600 }}>
                <i className="biz-tag-dot" />建议补 +{fmtN(suggest, 0)} {m.unit}
              </span>
            } },
            { k: 'price', t: '参考单价', num: true, r: m => yuan(m.price) }, { k: 'location', t: '库位' },
            { k: 'dispatch', t: '最近应急调拨', r: m => {
              const tr = trList.find(x => x.fromMaterialId === m.id || x.toMaterialId === m.id)
              if (tr) return <div><a onClick={() => setQs({ tab: 'transfers', trId: tr.id })}>{tr.fromPlantName} → {tr.toPlantName}</a> <Tag c={trColor[tr.status] || 'gray'}>{tr.statusName}</Tag><div><WaterLinks m={m} /></div></div>
              const tx = moves.data?.list.find(x => x.materialId === m.id && x.kind === 'out' && dispatchTo(x))
              return <div>{moves.loading ? '加载中…' : moves.error ? '调拨记录加载失败' : tx ? m.plantName + ' → ' + dispatchTo(tx) : '暂无调拨记录'}<div><WaterLinks m={m} /></div></div>
            } },
            { k: 'op', t: '操作', r: m => <span style={{ display: 'flex', gap: 4 }}>
              {can('material.txn') && <><Btn sm kind="link" onClick={() => setTxn({ m, kind: 'in' })}>入库</Btn><Btn sm kind="link" onClick={() => setTxn({ m, kind: 'out' })}>出库</Btn></>}
              {canTransfer && m.stock > 0 && <Btn sm kind="link" onClick={() => setTransferInit(m)}>调拨</Btn>}
              {can('material.purchase.apply') && lowStock(m) && <Btn sm kind="link" onClick={() => setBuy(m)}>补货申请</Btn>}
              {can('material.item.edit') && <Btn sm kind="link" onClick={() => setEdit(m)}>编辑</Btn>}</span> },
          ]} />
          <Pager page={page} size={20} total={rows.length} onChange={setPage} />
        </>}
      </Card>
      {edit && <MatEdit m={edit} cats={d?.categories || defaultCats} onClose={() => setEdit(null)} onDone={() => { setEdit(null); st.reload() }} />}
      {txn && <TxnDlg {...txn} onClose={() => setTxn(null)} onDone={() => { setTxn(null); reloadAll() }} />}
      {buy && <PurchaseCreate init={buy} onClose={() => setBuy(null)} onDone={() => setBuy(null)} />}
      {transferInit && <TransferCreateModal init={transferInit} targetPlants={trSt.data?.targetPlants || []} onClose={() => setTransferInit(null)} onDone={() => { setTransferInit(null); reloadAll() }} />}
    </>}
  </>
}

function MatEdit({ m, cats, onClose, onDone }) {
  const plants = usePlants()
  const [f, setF] = useState({ plantId: m.plantId ? String(m.plantId) : '', code: m.code || '', name: m.name || '', spec: m.spec || '', unit: m.unit || '',
    category: m.category || cats[0], safeStock: String(m.safeStock ?? ''), price: String(m.price ?? ''), location: m.location || '', remark: (m.remark || '').replace(expiryPattern, '').replace(/^；+|；+$/g, '').trim(), expiryDate: String(expiryOf(m)).slice(0, 10), stock: '' })
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const submit = () => {
    if (!f.name.trim() || !f.unit.trim()) return window.alert('名称和单位必填')
    const nums = { safeStock: Number(f.safeStock || 0), price: Number(f.price || 0), stock: Number(f.stock || 0) }
    if (Object.values(nums).some(v => isNaN(v) || v < 0)) return window.alert('数量和单价须为不小于 0 的数字')
    const { expiryDate, ...fields } = f
    const body = { ...fields, ...nums, remark: [fields.remark.trim(), expiryDate && '有效期：' + expiryDate].filter(Boolean).join('；'), plantId: Number(f.plantId) }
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
      <Field label="有效期" hint="可选；用于30天临期预警"><Input type="date" {...b('expiryDate')} /></Field>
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
    run(() => biz.post('/material/txns', { materialId: m.id, kind, qty, price: Number(f.price || 0), purpose: f.purpose.trim() }), kind === 'in' ? '入库成功' : '出库成功').then(r => r && onDone())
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

function TransfersPanel({ trSt, plantId, setQs, qs, onChanged }) {
  const { can } = useBiz()
  const [creating, setCreating] = useState(false)
  const [run, busy] = useAct()
  const trStatus = qs('trStatus'), trKw = qs('trKw'), trId = qs('trId')
  const d = trSt.data
  const stats = d?.stats || {}
  const rows = (d?.list || []).filter(x => {
    if (trStatus && x.status !== trStatus) return false
    if (trKw) {
      const k = trKw.toLowerCase()
      return [x.code, x.materialName, x.reason, x.fromPlantName, x.toPlantName].some(v => String(v || '').toLowerCase().includes(k))
    }
    return true
  })
  const sel = (d?.list || []).find(x => String(x.id) === trId)
  const canTransfer = can('material.transfer.edit')

  const doDispatch = async (tr) => {
    const remark = await askText(`确认调出：${tr.code}（${tr.materialName} ${tr.qty}${tr.unit} → ${tr.toPlantName}）`, { placeholder: '发运车次/物流备注（选填）', okText: '确认调出并扣减库存' })
    if (remark == null) return
    run(() => biz.post(`/material/transfers/${tr.id}/dispatch`, { remark }), '已确认调出，调拨单进入在途').then(r => r && onChanged())
  }
  const doReceive = async (tr) => {
    const remark = await askText(`确认收货入库：${tr.code}（${tr.fromPlantName} → ${tr.toPlantName}，${tr.materialName} ${tr.qty}${tr.unit}）`, { placeholder: '清点验收入库备注（选填）', okText: '确认收货并入库' })
    if (remark == null) return
    run(() => biz.post(`/material/transfers/${tr.id}/receive`, { remark }), '已确认收货，目标厂站库存已增加').then(r => r && onChanged())
  }
  const doCancel = async (tr) => {
    const reason = await askText(`取消调拨单：${tr.code}`, { required: true, placeholder: tr.status === 'in_transit' ? '取消原因（取消后将自动退回原厂站库存）' : '请填写取消原因', danger: true, okText: '确认取消' })
    if (reason == null) return
    run(() => biz.post(`/material/transfers/${tr.id}/cancel`, { reason }), '调拨单已取消').then(r => r && onChanged())
  }

  return <>
    {d && <div className="biz-stats">
      <Stat k="调拨单总数" v={stats.total || 0} onClick={() => setQs({ trStatus: '' })} />
      <Stat k="待调出" v={stats.pending_out || 0} color={stats.pending_out ? '#d97706' : undefined} onClick={() => setQs({ trStatus: trStatus === 'pending_out' ? '' : 'pending_out' })} />
      <Stat k="在途待收货" v={stats.in_transit || 0} color={stats.in_transit ? '#2563eb' : undefined} onClick={() => setQs({ trStatus: trStatus === 'in_transit' ? '' : 'in_transit' })} />
      <Stat k="待我方收货" v={stats.todoReceive || 0} color={stats.todoReceive ? '#dc2626' : '#16a34a'} onClick={() => setQs({ trStatus: 'in_transit' })} />
      <Stat k="已收货入库" v={stats.received || 0} color="#16a34a" onClick={() => setQs({ trStatus: trStatus === 'received' ? '' : 'received' })} />
    </div>}
    <div className="biz-alert">标准跨厂站调拨闭环：发起调拨单 → 调出厂站确认出库（扣减调出库存、写入出库流水）→ 在途 → 调入厂站确认收货入库（增加调入库存、写入入库流水）。</div>
    <Card flush title="跨厂站应急物资调拨单" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />
      <Select value={trStatus} onChange={v => setQs({ trStatus: v })} all="全部状态" options={[{ v: 'pending_out', n: '待调出' }, { v: 'in_transit', n: '在途' }, { v: 'received', n: '已收货入库' }, { v: 'cancelled', n: '已取消' }]} />
      <Search value={trKw} onChange={v => setQs({ trKw: v })} placeholder="单号/物资/事由" />
      {canTransfer && <Btn kind="pri" onClick={() => setCreating(true)}>+ 发起调拨单</Btn>}
    </>}>
      {!d ? <Loading st={trSt} /> : <Table rows={rows} selected={Number(trId)} onRow={x => setQs({ trId: x.id })} empty="暂无跨厂站调拨单" columns={[
        { k: 'code', t: '调拨单号' },
        { k: 'materialName', t: '物资', r: x => <>{x.materialName} <span className="biz-muted">{x.spec}</span></> },
        { k: 'qty', t: '调拨数量', num: true, r: x => `${fmtN(x.qty)} ${x.unit}` },
        { k: 'route', t: '调拨路线', r: x => <b>{x.fromPlantName} → {x.toPlantName}</b> },
        { k: 'reason', t: '应急事由' },
        { k: 'dispatchAt', t: '调出人 / 时间', r: x => x.dispatchAt ? `${x.dispatchBy} · ${fmtT(x.dispatchAt)}` : <span className="biz-muted">待调出</span> },
        { k: 'receiveAt', t: '收货人 / 时间', r: x => x.receiveAt ? `${x.receiveBy} · ${fmtT(x.receiveAt)}` : <span className="biz-muted">--</span> },
        { k: 'status', t: '状态', r: x => <Tag c={trColor[x.status] || 'gray'}>{x.statusName}</Tag> },
        { k: 'op', t: '操作', r: x => <span style={{ display: 'flex', gap: 4 }} onClick={e => e.stopPropagation()}>
          <Btn sm kind="link" onClick={() => setQs({ trId: x.id })}>详情</Btn>
          {x.canDispatch && <Btn sm kind="link" disabled={busy} onClick={() => doDispatch(x)}>确认调出</Btn>}
          {x.canReceive && <Btn sm kind="link" disabled={busy} onClick={() => doReceive(x)}>确认收货</Btn>}
          {x.canCancel && <Btn sm kind="link" disabled={busy} onClick={() => doCancel(x)}>取消</Btn>}
        </span> },
      ]} />}
    </Card>
    {sel && <TransferDetailDrawer tr={sel} busy={busy} onClose={() => setQs({ trId: '' })} onDispatch={() => doDispatch(sel)} onReceive={() => doReceive(sel)} onCancel={() => doCancel(sel)} />}
    {creating && <TransferCreateModal init={{}} targetPlants={d?.targetPlants || []} onClose={() => setCreating(false)} onDone={() => { setCreating(false); onChanged() }} />}
  </>
}

function TransferDetailDrawer({ tr, busy, onClose, onDispatch, onReceive, onCancel }) {
  const cur = tr.status === 'pending_out' ? 1 : tr.status === 'in_transit' ? 2 : 3
  return <Drawer title={`调拨单 ${tr.code}`} width={680} onClose={onClose} footer={<>
    {tr.canCancel && <Btn kind="danger" disabled={busy} onClick={onCancel}>取消调拨</Btn>}
    {tr.canDispatch && <Btn kind="pri" disabled={busy} onClick={onDispatch}>确认调出出库</Btn>}
    {tr.canReceive && <Btn kind="ok" disabled={busy} onClick={onReceive}>确认收货入库</Btn>}
  </>}>
    {tr.status === 'cancelled'
      ? <div className="biz-alert biz-err">该调拨单已取消：{tr.cancelReason || '无取消原因'}</div>
      : <Steps items={['发起调拨单', '调出厂站出库', '在途运输', '调入厂站收货入库']} cur={cur} finished={tr.status === 'received'} />}
    <dl className="biz-desc" style={{ marginTop: 14 }}>
      <div><dt>调拨单号</dt><dd><b>{tr.code}</b></dd></div>
      <div><dt>状态</dt><dd><Tag c={trColor[tr.status] || 'gray'}>{tr.statusName}</Tag></dd></div>
      <div><dt>调出厂站</dt><dd>{tr.fromPlantName}</dd></div>
      <div><dt>调入厂站</dt><dd>{tr.toPlantName}</dd></div>
      <div><dt>物资名称</dt><dd>{tr.materialName}（{tr.materialCode}）</dd></div>
      <div><dt>规格 / 类别</dt><dd>{tr.spec || '--'} · {tr.category}</dd></div>
      <div><dt>调拨数量</dt><dd><b>{fmtN(tr.qty)} {tr.unit}</b></dd></div>
      <div><dt>发起人 / 时间</dt><dd>{tr.creator} · {fmtT(tr.createdAt)}</dd></div>
      <div className="biz-full"><dt>应急调拨事由</dt><dd>{tr.reason || '--'}</dd></div>
      <div><dt>调出确认</dt><dd>{tr.dispatchAt ? `${tr.dispatchBy} · ${fmtT(tr.dispatchAt)}` : '待确认'}</dd></div>
      <div><dt>调出备注</dt><dd>{tr.dispatchRemark || '--'}</dd></div>
      <div><dt>收货确认</dt><dd>{tr.receiveAt ? `${tr.receiveBy} · ${fmtT(tr.receiveAt)}` : '待收货'}</dd></div>
      <div><dt>收货备注</dt><dd>{tr.receiveRemark || '--'}</dd></div>
    </dl>
  </Drawer>
}

function TransferCreateModal({ init, targetPlants, onClose, onDone }) {
  const plants = usePlants()
  const [f, setF] = useState({
    fromPlantId: init?.plantId ? String(init.plantId) : '',
    fromMaterialId: init?.id ? String(init.id) : '',
    toPlantId: '',
    qty: '',
    reason: '',
    autoDispatch: true,
  })
  const [run, busy] = useAct()
  useEffect(() => { if (!f.fromPlantId && plants[0]) setF(x => ({ ...x, fromPlantId: String(plants[0].id) })) }, [plants])
  const matsSt = useLoad(() => f.fromPlantId ? biz.get('/material/items', { plantId: f.fromPlantId, size: 200 }) : Promise.resolve(null), [f.fromPlantId])
  const matList = matsSt.data?.list || []
  const selectedMat = matList.find(x => String(x.id) === f.fromMaterialId) || (init?.id ? init : null)
  const dstOptions = (targetPlants.length ? targetPlants : plants).filter(p => String(p.id) !== String(f.fromPlantId)).map(p => ({ v: String(p.id), n: p.shortName || p.name }))
  const qty = Number(f.qty)
  const submit = () => {
    if (!f.fromMaterialId) return window.alert('请选择调出物资')
    if (!f.toPlantId) return window.alert('请选择调入厂站')
    if (!(qty > 0)) return window.alert('调拨数量须大于 0')
    if (selectedMat && qty > selectedMat.stock) return window.alert(`调拨数量不能超过当前库存 ${selectedMat.stock} ${selectedMat.unit}`)
    if (!f.reason.trim()) return window.alert('请填写应急调拨事由')
    run(() => biz.post('/material/transfers', {
      fromMaterialId: Number(f.fromMaterialId),
      toPlantId: Number(f.toPlantId),
      qty,
      reason: f.reason.trim(),
      autoDispatch: f.autoDispatch,
    }), f.autoDispatch ? '调拨单已创建并调出出库（在途）' : '调拨单已创建（待调出）').then(r => r && onDone())
  }
  return <Modal title="发起跨厂站应急物资调拨单" width={600} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>提交调拨单</Btn></>}>
    <div className="biz-form">
      <Field label="调出厂站" req><PlantSelect plants={plants} all={false} value={f.fromPlantId} disabled={!!init?.id} onChange={v => setF(x => ({ ...x, fromPlantId: v, fromMaterialId: '' }))} /></Field>
      <Field label="调入厂站" req><Select value={f.toPlantId} onChange={v => setF(x => ({ ...x, toPlantId: v }))} all="请选择接收厂站" options={dstOptions} /></Field>
      <Field label="调出物资" req full><Select value={f.fromMaterialId} disabled={!!init?.id} onChange={v => setF(x => ({ ...x, fromMaterialId: v }))} all="请选择调出物资"
        options={matList.map(m => ({ v: String(m.id), n: `${m.name}（${m.spec || m.code} · 库存 ${fmtN(m.stock)} ${m.unit}）` }))} /></Field>
      <Field label={selectedMat ? `调拨数量（${selectedMat.unit}）` : '调拨数量'} req><Input type="number" min="0" value={f.qty} onChange={v => setF(x => ({ ...x, qty: v }))} /></Field>
      <Field label="调出方式"><Check checked={f.autoDispatch} onChange={v => setF(x => ({ ...x, autoDispatch: v }))}>建单后立即确认调出（扣减调出库存并进入在途）</Check></Field>
      <Field label="应急调拨事由" req full><Area rows={2} value={f.reason} onChange={v => setF(x => ({ ...x, reason: v }))} placeholder="如：汛期排涝应急抢险支援、加药系统应急保供" /></Field>
    </div>
    {selectedMat && <div className="biz-muted" style={{ marginTop: 6 }}>当前可用库存：{fmtN(selectedMat.stock)} {selectedMat.unit}</div>}
  </Modal>
}

// ---------------------------------------------------------------- 出入库流水
function Txns() {
  const go = useNavigate()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), kind = qs('kind'), materialId = qs('materialId'), scene = qs('scene'), warn = qs('warn') === '1'
  const [page, setPage] = useState(1)
  const st = useLoad(() => loadMaterialRows('/material/txns', { plantId, kind, materialId }), [plantId, kind, materialId])
  const mats = useLoad(() => loadMaterialRows('/material/items', { plantId }), [plantId])
  const trSt = useLoad(() => biz.get('/material/transfers', { plantId }), [plantId])
  const items = new Map((mats.data?.list || []).map(m => [m.id, m]))
  const trByTxn = new Map()
  ;(trSt.data?.list || []).forEach(tr => {
    if (tr.dispatchTxnId) trByTxn.set(tr.dispatchTxnId, tr)
    if (tr.receiveTxnId) trByTxn.set(tr.receiveTxnId, tr)
  })
  const trTodo = trSt.data?.stats?.todoReceive || 0
  const d = st.data
  const rows = (d?.list || []).map(x => {
    const m = items.get(x.materialId)
    return { ...x, material: m ? { ...m, stock: x.after, warn: false } : x, transfer: trByTxn.get(x.id) }
  }).filter(x => matchesScene(x, scene) && (!warn || atRisk(x.material)))
  const inRows = rows.filter(x => x.kind === 'in')
  const outRows = rows.filter(x => x.kind !== 'in')
  const inAmt = inRows.reduce((s, x) => s + (Number(x.amount) || 0), 0)
  const outAmt = outRows.reduce((s, x) => s + (Number(x.amount) || 0), 0)
  const riskCount = rows.filter(x => atRisk(x.material)).length
  const pick = p => { setPage(1); setQs(p) }
  const exportTxnsCsv = () => {
    if (!rows.length) return
    downloadCsv(
      `物资出入库流水_${today()}.csv`,
      ['时间', '厂站', '经办人', '物资名称', '规格', '类型', '数量', '单位', '单价(元)', '金额(元)', '变动后库存', '安全库存', '预警状态', '用途/来源', '关联调拨'],
      rows.map(x => {
        const days = expiryDays(x.material)
        const riskParts = []
        if (Number.isFinite(stockQtyOf(x.material)) && stockQtyOf(x.material) <= 0) riskParts.push('缺货')
        else if (lowStock(x.material)) riskParts.push('低于安全库存')
        else if (isSafetyWarn(x.material)) riskParts.push('触及安全线')
        if (days < 0) riskParts.push('已过期')
        else if (days <= 30) riskParts.push(`临期${days}天`)
        const rel = x.transfer
          ? `${x.transfer.code} (${x.transfer.fromPlantName}→${x.transfer.toPlantName})`
          : dispatchTo(x) ? `${x.plantName}→${dispatchTo(x)}` : ''
        return [
          fmtT(x.createdAt),
          x.plantName || '',
          x.operator || '',
          x.name || '',
          x.material?.spec || '',
          x.kind === 'in' ? '入库' : '领用出库',
          x.qty ?? '',
          x.unit || '',
          Number.isFinite(Number(x.price)) ? Number(x.price).toFixed(2) : '',
          Number.isFinite(Number(x.amount)) ? Number(x.amount).toFixed(2) : '',
          x.after ?? '',
          x.material?.safeStock ?? '',
          riskParts.length ? riskParts.join('；') : '正常',
          x.purpose || '',
          rel,
        ]
      })
    )
  }
  return <>
    <SceneSwitch value={scene} onChange={v => pick({ scene: v })} />
    {d && <div className="biz-stats">
      <Stat k="出入库流水" icon="list" tone="blue" v={rows.length} unit="笔" sub={`入库 ${inRows.length} 笔 · 领用出库 ${outRows.length} 笔`} />
      <Stat k="入库累计金额" icon="arrowDown" tone="green" v={fmtN(inAmt, 0)} unit="元" sub={`共 ${inRows.length} 笔入库`} />
      <Stat k="领用出库金额" icon="arrowUp" tone="orange" v={fmtN(outAmt, 0)} unit="元" sub={`共 ${outRows.length} 笔领用`} />
      <Stat k="触及红线 / 临期" icon="alert" tone={riskCount ? 'red' : 'green'} v={riskCount} unit="笔" color={riskCount ? '#dc2626' : '#16a34a'}
        sub="点击只看红线记录" onClick={() => pick({ warn: warn ? '' : '1' })} />
    </div>}
    {trTodo > 0 && <div className="biz-alert biz-warn" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
      <span>当前有 <b>{trTodo}</b> 笔跨厂站应急调拨物资正在途中待确认收货入库。</span>
      <Btn sm kind="pri" onClick={() => go('/biz/material/stock?tab=transfers')}>前往确认收货 ›</Btn>
    </div>}
    <div className="biz-alert" style={{ display: 'flex', gap: 14, flexWrap: 'wrap' }}>流水红线按变动后库存对比当前安全库存（红色竖线标尺）；有效期取当前物资档案。<WaterLinks /></div>
    <Card flush title="出入库与领用记录" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={kind} onChange={v => pick({ kind: v })} all="出库/入库" options={[{ v: 'in', n: '入库' }, { v: 'out', n: '领用出库' }]} />
      <Btn kind={warn ? 'pri' : undefined} onClick={() => pick({ warn: warn ? '' : '1' })}>只看红线 / 临期</Btn>
      <Btn icon="file" disabled={!rows.length} onClick={exportTxnsCsv}>导出 CSV</Btn>
      {materialId && <Btn sm onClick={() => pick({ materialId: '' })}>清除物资筛选 ×</Btn>}
    </>}>
      {!d || st.loading || st.error || mats.loading || mats.error ? <Loading st={{ ...((mats.error || mats.loading) ? mats : st), data: null }} /> : <>
        <Table rows={rows.slice((page - 1) * 20, page * 20)} rowClass={x => atRisk(x.material) && 'biz-row-over'} columns={[
          { k: 'createdAt', t: '时间 / 经办人', r: x => <div style={{ minWidth: 130 }}><div>{fmtT(x.createdAt)}</div><div className="biz-muted" style={{ fontSize: 11.5 }}>{x.plantName} · 经办：{x.operator || '--'}</div></div> },
          { k: 'name', t: '物资档案', r: x => <div style={{ minWidth: 150 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }}><RiskTags m={x.material} /><a onClick={() => pick({ materialId: x.materialId })} style={{ fontWeight: 600 }}>{x.name}</a></div>
            <div className="biz-muted" style={{ fontSize: 11.5 }}>{x.material?.spec || '--'} · 效期 {expiryOf(x.material) ? String(expiryOf(x.material)).slice(0, 10) : '未登记'}</div>
          </div> },
          { k: 'kind', t: '类型 / 数量金额', r: x => <div style={{ minWidth: 135 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              {x.kind === 'in' ? <Tag c="green">入库</Tag> : <Tag c="orange">领用出库</Tag>}
              <b style={{ color: x.kind === 'in' ? '#059669' : '#d97706', fontVariantNumeric: 'tabular-nums' }}>
                {x.kind === 'in' ? '+' : '−'}{fmtN(x.qty)} {x.unit}
              </b>
            </div>
            <div className="biz-muted" style={{ fontSize: 11.5, marginTop: 2 }}>单价 {yuan(x.price)} · 合计 {yuan(x.amount)}</div>
          </div> },
          { k: 'after', t: '变动后库存 / 安全红线', r: x => <StockRedlineBar stock={x.after} safeStock={x.material?.safeStock} unit={x.unit} /> },
          { k: 'purpose', t: '领用用途 / 来源与关联', r: x => <div style={{ minWidth: 200 }}>
            <div style={{ display: 'flex', gap: 4, flexWrap: 'wrap', alignItems: 'center' }}>
              {x.purchaseId > 0 && <Tag c="blue">采购到货</Tag>}
              {x.transfer && <Tag c="purple">调拨单 {x.transfer.code}</Tag>}
              <span style={{ color: '#0f172a' }}>{x.purpose || '--'}</span>
            </div>
            <div className="biz-muted" style={{ fontSize: 11.5, marginTop: 3, display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'center' }}>
              {x.transfer ? <a onClick={() => go(`/biz/material/stock?tab=transfers&trId=${x.transfer.id}`)}>{x.transfer.fromPlantName} → {x.transfer.toPlantName} ({x.transfer.statusName})</a>
                : dispatchTo(x) ? <span>{x.plantName} → {dispatchTo(x)}</span> : null}
              <WaterLinks m={x} />
            </div>
          </div> },
        ]} />
        <Pager page={page} size={20} total={rows.length} onChange={setPage} />
      </>}
    </Card>
  </>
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
  const [csvBusy, setCsvBusy] = useState(false)
  const st = useLoad(() => biz.get('/material/purchases', { status, plantId, page, size: 20 }), [status, plantId, page])
  const todo = useLoad(() => can('material.purchase.approve') ? biz.get('/material/purchases', { status: 'todo', size: 1 }) : Promise.resolve(null), [])
  const d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { st.reload(); todo.reload() }
  const exportPurchasesCsv = async () => {
    if (!d?.list?.length || csvBusy) return
    setCsvBusy(true)
    try {
      const all = d.total > d.list.length ? (await loadMaterialRows('/material/purchases', { status, plantId })).list : d.list
      const threshold = Number(d.threshold || 0)
      downloadCsv(
        `物资采购申请_${today()}.csv`,
        ['单号', '事由', '厂站', '申请人', '金额(元)', '审批级别', '状态', '申请时间', '申请理由'],
        all.map(p => [
          p.code || '',
          p.title || '',
          p.plantName || '',
          p.applicant || '',
          Number.isFinite(Number(p.amount)) ? Number(p.amount).toFixed(2) : '',
          threshold > 0 && Number(p.amount) >= threshold ? '区域+集团审批' : '区域审批',
          p.statusName || p.status || '',
          fmtT(p.createdAt),
          p.reason || '',
        ])
      )
    } catch (e) {
      toast.err(e?.message || '导出采购申请失败')
    } finally {
      setCsvBusy(false)
    }
  }
  return <>
    <Tabs value={status} onChange={k => pick({ status: k })} items={prTabs.filter(([k]) => k !== 'todo' || can('material.purchase.approve')).map(([k, n]) => ({ k, n, c: k === 'todo' ? todo.data?.total : 0 }))} />
    <Card flush title="采购申请" ext={<>
      {d && <span className="biz-muted">金额 ≥ {fmtN(d.threshold, 0)} 元需集团审批</span>}
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Btn icon="file" loading={csvBusy} disabled={!d?.list?.length} onClick={exportPurchasesCsv}>导出 CSV</Btn>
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
        return <div key={n} className={'biz-step' + (ok ? ' biz-done' : cur ? ' biz-cur' : '')}><div className="biz-step-dot">{ok ? <BizIcon n="check" s={14} w={2.4} /> : i + 1}</div>{n}</div>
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
  const list = st.data || []
  const exportSuppliersCsv = () => {
    if (!list.length) return
    downloadCsv(
      `供应商档案_${today()}.csv`,
      ['名称', '类别', '联系人', '电话', '地址', '评级(星)', '状态', '维护组织', '备注'],
      list.map(s => [
        s.name || '',
        s.category || '',
        s.contact || '',
        s.phone || '',
        s.address || '',
        s.rating ?? '',
        s.status === 'active' ? '合作中' : '已停用',
        s.orgName || '',
        s.remark || '',
      ])
    )
  }
  return <Card flush title="供应商档案" ext={<>
    <Select value={category} onChange={v => setQs({ category: v })} all="全部类别" options={supCats} />
    <Select value={status} onChange={v => setQs({ status: v })} all="全部状态" options={[{ v: 'active', n: '合作中' }, { v: 'disabled', n: '已停用' }]} />
    <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="名称/联系人" />
    <Btn icon="file" disabled={!list.length} onClick={exportSuppliersCsv}>导出 CSV</Btn>
    {editable ? <Btn kind="pri" onClick={() => setEdit({})}>+ 新增供应商</Btn> : <span className="biz-muted">供应商由集团统一维护</span>}
  </>}>
    {!st.data ? <Loading st={st} /> : <Table rows={st.data} columns={[
      { k: 'name', t: '名称' }, { k: 'category', t: '类别' }, { k: 'contact', t: '联系人' }, { k: 'phone', t: '电话' }, { k: 'address', t: '地址' },
      { k: 'rating', t: '评级', r: s => <Stars n={s.rating || 0} /> },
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
      <Field label="评级"><Select {...b('rating')} options={[5, 4, 3, 2, 1].map(n => ({ v: String(n), n: `${n} 星` }))} /></Field>
      <Field label="联系人"><Input {...b('contact')} /></Field>
      <Field label="电话"><Input {...b('phone')} /></Field>
      <Field label="地址" full><Input {...b('address')} /></Field>
      <Field label="状态"><Select {...b('status')} options={[{ v: 'active', n: '合作中' }, { v: 'disabled', n: '已停用' }]} /></Field>
      <Field label="备注" full><Area {...b('remark')} /></Field>
    </div>
  </Modal>
}
