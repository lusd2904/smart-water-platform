import React, { useState } from 'react'
import { biz, useLoad, useAct, usePlants, Card, Tag, Btn, Tabs, Table, Modal, Field, Input, Area, Select, PlantSelect, FilterBar, toast } from './kit'

const ROOT = '/t73-fixed-asset'
const tabs = [{ k: 'cards', n: '资产卡片' }, { k: 'transfers', n: '跨厂调拨' }, { k: 'scraps', n: '报废核销' }, { k: 'stocktakes', n: '年度盘点' }]
const labels = { 在用: '在用', 调拨中: '调拨中', 待报废: '待报废', 已报废核销: '已报废核销', 待接收: '待接收', 已完成: '已完成', 已取消: '已取消', 待审批: '待审批', 待复核: '待复核', 已核销: '已核销' }
const status = value => <Tag c={['在用', '已完成', '已核销', '已报废核销'].includes(value) ? 'green' : ['调拨中', '待报废'].includes(value) ? 'red' : 'orange'}>{labels[value] || '其他状态'}</Tag>
const blank = { plantId: '', assetId: '', assetNo: '', assetName: '', category: '工艺设备', originalValue: '', accumDepr: '', enabledAt: '', usefulYears: '', transferNo: '', toPlantId: '', reason: '', scrapNo: '', techAppraisalDocNo: '', resolutionDocNo: '', salvageValue: '', salvageVoucherNo: '', stocktakeNo: '', stocktakeYear: new Date().getFullYear(), result: '相符', differenceNote: '' }
const money = v => Number(v || 0).toFixed(2)

export default function GroupFixedAssetOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('cards')
  const [plantId, setPlantId] = useState('')
  const [tick, setTick] = useState(0)
  const [form, setForm] = useState(null)
  const [run, busy] = useAct()
  const state = useLoad(() => biz.get(ROOT + '/' + tab, { plantId }), [tab, plantId, tick])
  const cardState = useLoad(() => biz.get(ROOT + '/cards', { plantId }), [plantId, tick])
  const rows = state.data?.list || []
  const cards = cardState.data?.list || []
  const set = (key, value) => setForm(current => ({ ...current, [key]: value }))
  const open = (kind, row = {}) => setForm({ ...blank, kind, plantId: String(plantId || plants[0]?.id || ''), ...row })
  const save = async () => {
    const data = { ...form, plantId: Number(form.plantId), assetId: Number(form.assetId || 0) }
    for (const key of ['originalValue', 'accumDepr', 'usefulYears', 'salvageValue', 'stocktakeYear']) data[key] = Number(data[key] || 0)
    if (data.enabledAt) data.enabledAt = new Date(data.enabledAt).toISOString(); else delete data.enabledAt
    delete data.kind
    const ok = await run(() => biz.post(ROOT + '/' + tab, data), '业务记录已保存')
    if (ok) { setForm(null); setTick(value => value + 1) }
  }
  const act = async (row, action, body = {}) => {
    const ok = await run(() => biz.put(ROOT + '/' + tab + '/' + row.id + '/' + action, body), '业务操作已完成')
    if (ok) setTick(value => value + 1)
  }
  const cols = tab === 'cards' ? [
    { k: 'assetNo', t: '资产编号' }, { k: 'assetName', t: '资产名称' }, { k: 'category', t: '资产类别' },
    { k: 'originalValue', t: '原值', r: r => money(r.originalValue) }, { k: 'accumDepr', t: '累计折旧', r: r => money(r.accumDepr) }, { k: 'netValue', t: '净值', r: r => money(r.netValue) }, { k: 'status', t: '状态', r: r => status(r.status) },
    { k: 'op', t: '操作', r: r => r.status === '在用' ? <><Btn sm onClick={() => open('transfer', { assetId: String(r.id), plantId: String(r.plantId) })}>发起调拨</Btn> <Btn sm onClick={() => open('scrap', { assetId: String(r.id), plantId: String(r.plantId) })}>申请报废</Btn></> : status(r.status) }
  ] : tab === 'transfers' ? [
    { k: 'transferNo', t: '调拨单号' }, { k: 'plantId', t: '调出厂站' }, { k: 'toPlantId', t: '调入厂站' }, { k: 'reason', t: '调拨原因' }, { k: 'status', t: '状态', r: r => status(r.status) }, { k: 'op', t: '操作', r: r => r.status === '待接收' ? <Btn sm onClick={() => act(r, 'receive')}>异人签收</Btn> : '—' }
  ] : tab === 'scraps' ? [
    { k: 'scrapNo', t: '报废单号' }, { k: 'reason', t: '申请原因' }, { k: 'salvageValue', t: '残值', r: r => money(r.salvageValue) }, { k: 'status', t: '状态', r: r => status(r.status) }, { k: 'op', t: '操作', r: r => r.status === '待审批' ? <Btn sm onClick={() => open('approveScrap', { scrapId: r.id })}>审批核销</Btn> : '—' }
  ] : [
    { k: 'stocktakeNo', t: '盘点单号' }, { k: 'stocktakeYear', t: '年度' }, { k: 'result', t: '盘点结果' }, { k: 'bookNetValue', t: '账面净值', r: r => money(r.bookNetValue) }, { k: 'status', t: '状态', r: r => status(r.status) }, { k: 'op', t: '操作', r: r => r.status === '待复核' ? <Btn sm onClick={() => act(r, 'review')}>异人复核</Btn> : '—' }
  ]
  const submit = async () => {
    if (form.kind === 'approveScrap') {
      const body = { techAppraisalDocNo: form.techAppraisalDocNo, resolutionDocNo: form.resolutionDocNo, salvageValue: Number(form.salvageValue || 0), salvageVoucherNo: form.salvageVoucherNo }
      const ok = await run(() => biz.put(ROOT + '/scraps/' + form.scrapId + '/approve', body), '报废资产已核销')
      if (ok) { setForm(null); setTick(value => value + 1) }
      return
    }
    if (form.kind === 'transfer') {
      const data = { plantId: Number(form.plantId), toPlantId: Number(form.toPlantId), assetId: Number(form.assetId), transferNo: form.transferNo, reason: form.reason }
      const ok = await run(() => biz.post(ROOT + '/transfers', data), '调拨申请已提交')
      if (ok) { setForm(null); setTick(value => value + 1) }
      return
    }
    if (form.kind === 'scrap') {
      const data = { plantId: Number(form.plantId), assetId: Number(form.assetId), scrapNo: form.scrapNo, reason: form.reason }
      const ok = await run(() => biz.post(ROOT + '/scraps', data), '报废申请已提交')
      if (ok) { setForm(null); setTick(value => value + 1) }
      return
    }
    if (form.kind === 'stocktake') {
      const data = { plantId: Number(form.plantId), assetId: Number(form.assetId), stocktakeNo: form.stocktakeNo, stocktakeYear: Number(form.stocktakeYear), result: form.result, differenceNote: form.differenceNote }
      const ok = await run(() => biz.post(ROOT + '/stocktakes', data), '盘点单已提交')
      if (ok) { setForm(null); setTick(value => value + 1) }
      return
    }
    await save()
  }
  const field = (key, label, type = 'text') => <Field key={key} label={label}><Input type={type} value={form[key] ?? ''} onChange={value => set(key, value)} /></Field>
  let fields = null
  if (form?.kind === 'card') fields = <>{field('assetNo', '资产编号')}{field('assetName', '资产名称')}<Field label="资产类别"><Select value={form.category} onChange={value => set('category', value)} options={['构筑物', '工艺设备', '管网资产', '自控仪表', '运输车辆']} /></Field>{field('originalValue', '原值', 'number')}{field('accumDepr', '累计折旧', 'number')}{field('enabledAt', '启用日期', 'date')}{field('usefulYears', '使用年限', 'number')}</>
  else if (form?.kind === 'transfer') fields = <>{field('transferNo', '调拨单号')}<Field label="调入厂站"><Select all="请选择调入厂站" value={form.toPlantId} onChange={value => set('toPlantId', value)} options={plants.map(p => ({ v: String(p.id), n: p.shortName || p.name }))} /></Field><Field label="调拨原因"><Area value={form.reason} onChange={value => set('reason', value)} /></Field></>
  else if (form?.kind === 'scrap') fields = <>{field('scrapNo', '报废单号')}<Field label="申请原因"><Area value={form.reason} onChange={value => set('reason', value)} /></Field></>
  else if (form?.kind === 'approveScrap') fields = <>{field('techAppraisalDocNo', '技术鉴定文号')}{field('resolutionDocNo', '决策决议号')}{field('salvageValue', '残值金额', 'number')}{field('salvageVoucherNo', '残值收款凭证号')}</>
  else if (form?.kind === 'stocktake') fields = <>{field('stocktakeNo', '盘点单号')}{field('stocktakeYear', '盘点年度', 'number')}<Field label="盘点结果"><Select value={form.result} onChange={value => set('result', value)} options={['相符', '盘盈', '盘亏']} /></Field><Field label="差异说明"><Area value={form.differenceNote} onChange={value => set('differenceNote', value)} /></Field></>
  const newKind = { cards: 'card', transfers: 'transfer', scraps: 'scrap', stocktakes: 'stocktake' }[tab]
  const create = () => { if (tab === 'cards') open('card'); else if (tab === 'stocktakes') open('stocktake'); else toast.err(tab === 'transfers' ? '请在资产卡片中发起调拨' : '请在资产卡片中申请报废') }
  return <div><Card title="集团固定资产核算与处置" sub="财务卡片核算 · 跨厂调拨原子签收 · 报废鉴定与残值核销 · 异人年度盘点"><FilterBar><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /><Btn onClick={() => setTick(value => value + 1)}>刷新</Btn><Btn onClick={create}>{newKind === 'card' ? '新增资产卡片' : newKind === 'stocktake' ? '发起盘点' : '新增'}</Btn></FilterBar><Tabs items={tabs} value={tab} onChange={setTab} />{state.error && <div className="biz-alert">{state.error}</div>}<Table columns={cols} rows={rows} loading={state.loading} empty="暂无固定资产记录" /></Card>{form && <Modal title={{ card: '新增固定资产卡片', transfer: '发起跨厂调拨', scrap: '申请资产报废', approveScrap: '报废处置审批核销', stocktake: '发起年度资产盘点' }[form.kind]} onClose={() => !busy && setForm(null)} footer={<><Btn onClick={() => setForm(null)}>取消</Btn><Btn loading={busy} onClick={submit}>提交</Btn></>}>{form.kind !== 'approveScrap' && <Field label="所属厂站"><PlantSelect plants={plants} value={form.plantId} onChange={value => setForm(current => ({ ...current, plantId: value, assetId: current.kind === 'stocktake' ? '' : current.assetId }))} all={false} /></Field>}{form.kind === 'stocktake' && <Field label="资产卡片"><Select all="请选择资产卡片" value={form.assetId} onChange={value => set('assetId', value)} options={cards.filter(row => String(row.plantId) === String(form.plantId) && row.status !== '已报废核销').map(row => ({ v: String(row.id), n: row.assetNo + ' · ' + row.assetName }))} /></Field>}{fields}</Modal>}</div>
}
