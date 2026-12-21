import React, { useState } from 'react'
import { biz, usePlants, useLoad, useAct, Tabs, FilterBar, PlantSelect, Table, Card, Tag, Btn, Modal, Field, Input, Select } from './kit'

const HAZARDS = ['强酸', '强碱', '强氧化剂', '还原有机物', '一般药剂'].map(v => ({ v, n: v }))
const fmtDate = v => (v ? String(v).slice(0, 10) : '—')

export default function ChemStockDoseOps() {
  const plants = usePlants()
  const [tab, setTab] = useState('lots')
  const [plantId, setPlantId] = useState('')
  const [modal, setModal] = useState(null)
  const [form, setForm] = useState(null)
  const [run, busy] = useAct()

  const bays = useLoad(() => biz.get('/t69-chem-stock/bays', { plantId }), [plantId])
  const lots = useLoad(() => biz.get('/t69-chem-stock/lots', { plantId }), [plantId])
  const txns = useLoad(() => biz.get('/t69-chem-stock/txns', { plantId }), [plantId])
  const takes = useLoad(() => biz.get('/t69-chem-stock/stocktakes', { plantId }), [plantId])

  const reload = () => [bays, lots, txns, takes].forEach(x => x.reload())
  const br = bays.data?.list || []
  const lr = lots.data?.list || []
  const pid = plantId || String(plants[0]?.id || '')

  const open = k => {
    const defaultBays = br.filter(x => String(x.plantId) === String(pid))
    const defaultBayId = defaultBays[0] ? String(defaultBays[0].id) : ''
    const defaultLots = lr.filter(x => String(x.plantId) === String(pid) && (!defaultBayId || String(x.bayId) === defaultBayId))
    const defaultLot = defaultLots[0] || lr.find(x => String(x.plantId) === String(pid))
    setModal(k)
    if (k === 'lot') {
      setForm({ plantId: pid, bayId: defaultBayId, lotNo: '', chemName: '', hazardClass: '一般药剂', qtyTon: '', expiryDate: '' })
    } else if (k === 'txn') {
      setForm({
        plantId: pid,
        bayId: defaultLot ? String(defaultLot.bayId) : defaultBayId,
        lotId: defaultLot ? String(defaultLot.id) : '',
        txnNo: '',
        txnType: '出库',
        qtyTon: '',
        handler: '',
      })
    } else if (k === 'take') {
      setForm({ plantId: pid, lotId: defaultLot ? String(defaultLot.id) : '', auditNo: '', countedQtyTon: '', counter: '' })
    } else if (k === 'confirm') {
      setForm({ reviewer: '' })
    } else {
      setForm({ approver: '' })
    }
  }

  const edit = (k, v) => setForm(f => (f ? { ...f, [k]: v } : f))
  const bayOptions = br.filter(x => String(x.plantId) === String(form?.plantId || pid)).map(x => ({ v: String(x.id), n: x.bayName }))
  const lotsFor = lr.filter(x => String(x.plantId) === String(form?.plantId || pid) && (!form?.bayId || String(x.bayId) === String(form.bayId)))

  const submit = async () => {
    if (!modal || form === null) return
    const mode = typeof modal === 'string' ? modal : modal.kind
    let fn
    if (mode === 'lot') {
      const payload = { ...form, plantId: +form.plantId, bayId: +form.bayId, qtyTon: +form.qtyTon }
      if (form.expiryDate) payload.expiryDate = form.expiryDate + 'T00:00:00Z'
      else delete payload.expiryDate
      fn = () => biz.post('/t69-chem-stock/lots', payload)
    } else if (mode === 'txn') {
      fn = () => biz.post('/t69-chem-stock/txns', { ...form, plantId: +form.plantId, bayId: +form.bayId, lotId: +form.lotId, qtyTon: +form.qtyTon })
    } else if (mode === 'take') {
      fn = () => biz.post('/t69-chem-stock/stocktakes', { ...form, plantId: +form.plantId, lotId: +form.lotId, countedQtyTon: +form.countedQtyTon })
    } else if (mode === 'confirm') {
      fn = () => biz.put('/t69-chem-stock/txns/' + modal.row.id + '/confirm', form)
    } else {
      fn = () => biz.put('/t69-chem-stock/stocktakes/' + modal.row.id + '/approve', form)
    }
    const ok = await run(fn, '操作完成')
    if (ok) {
      setModal(null)
      setForm(null)
      reload()
    }
  }

  const rows = tab === 'lots' ? lr : tab === 'txns' ? txns.data?.list || [] : takes.data?.list || []
  const active = tab === 'lots' ? lots : tab === 'txns' ? txns : takes
  const err = [bays, lots, txns, takes].find(x => x.error)?.error

  const cols =
    tab === 'lots'
      ? [
          { k: 'lotNo', t: '批次 / 药剂', r: r => <>{r.lotNo} · {r.chemName}</> },
          { k: 'hazardClass', t: '危险类别' },
          { k: 'qtyTon', t: '库存（吨）', num: true },
          { k: 'expiryDate', t: '有效期', r: r => fmtDate(r.expiryDate) },
          { k: 'status', t: '状态', r: r => <Tag c={r.status === '在库' ? 'green' : r.status === '过期冻结' ? 'red' : 'gray'}>{r.status || '—'}</Tag> },
        ]
      : tab === 'txns'
        ? [
            { k: 'txnNo', t: '流水编号' },
            { k: 'txnType', t: '类型' },
            { k: 'qtyTon', t: '数量（吨）', num: true },
            { k: 'handler', t: '经办人' },
            { k: 'reviewer', t: '复核人', r: r => r.reviewer || '—' },
            { k: 'status', t: '状态', r: r => <Tag c={r.status === '已完成' ? 'green' : 'orange'}>{r.status || '—'}</Tag> },
            {
              k: 'op',
              t: '操作',
              r: r =>
                r.status === '待复核' ? (
                  <Btn sm kind="pri" onClick={() => { setModal({ kind: 'confirm', row: r }); setForm({ reviewer: '' }) }}>
                    双锁复核
                  </Btn>
                ) : (
                  '—'
                ),
            },
          ]
        : [
            { k: 'auditNo', t: '盘点编号' },
            { k: 'qty', t: '账面 / 实盘 / 差异', r: r => `${r.bookQtyTon} / ${r.countedQtyTon} / ${r.diffTon}` },
            { k: 'counter', t: '盘点人' },
            { k: 'approver', t: '审核人', r: r => r.approver || '—' },
            { k: 'status', t: '状态', r: r => <Tag c={r.status === '已核销' ? 'green' : 'orange'}>{r.status || '—'}</Tag> },
            {
              k: 'op',
              t: '操作',
              r: r =>
                r.status === '待审核' ? (
                  <Btn sm kind="pri" onClick={() => { setModal({ kind: 'approve', row: r }); setForm({ approver: '' }) }}>
                    盘点核销
                  </Btn>
                ) : (
                  '—'
                ),
            },
          ]

  const kind = typeof modal === 'string' ? modal : modal?.kind
  const editForm = typeof modal === 'string' && ['lot', 'txn', 'take'].includes(modal)
  const titleMap = { lot: '新增药剂批次', txn: '新增出入库流水', take: '新增月度盘点', confirm: '双锁复核', approve: '盘点核销' }

  return (
    <div>
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">药剂危化品出入库与月度盘点</h2>
          <div className="biz-page-s">MSDS 禁配混存拦截、双人双锁出入库复核、月度盘点差异核销</div>
        </div>
      </div>
      <Tabs value={tab} onChange={setTab} items={[{ k: 'lots', n: '批次库存' }, { k: 'txns', n: '双人双锁出入库' }, { k: 'takes', n: '月度盘点核销' }]} />
      <FilterBar
        right={
          <>
            <Btn onClick={reload}>刷新</Btn>
            <Btn kind="pri" onClick={() => open(tab === 'lots' ? 'lot' : tab === 'txns' ? 'txn' : 'take')}>
              + 新增
            </Btn>
          </>
        }
      >
        <PlantSelect
          value={plantId}
          plants={plants}
          onChange={v => {
            setPlantId(v)
            setForm(f => (f ? { ...f, plantId: v || pid, bayId: '', lotId: '' } : f))
          }}
        />
      </FilterBar>
      {err && <div className="biz-alert biz-err">{err}</div>}
      <Card title={tab === 'lots' ? '药剂批次库存' : tab === 'txns' ? '双人双锁出入库流水' : '月度盘点与差异核销'}>
        <Table columns={cols} rows={rows} loading={active.loading} empty="暂无记录" />
      </Card>
      {modal && (
        <Modal
          title={titleMap[kind] || '办理'}
          onClose={() => { setModal(null); setForm(null) }}
          footer={<><Btn onClick={() => { setModal(null); setForm(null) }}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>提交</Btn></>}
        >
          {form !== null && editForm && (
            <>
              <Field label="厂站" req>
                <PlantSelect all={false} plants={plants} value={form.plantId} onChange={v => setForm(f => (f ? { ...f, plantId: v, bayId: '', lotId: '' } : f))} />
              </Field>
              {kind === 'lot' && (
                <>
                  <Field label="库位" req><Select value={form.bayId} onChange={v => edit('bayId', v)} all="请选择库位" options={bayOptions} /></Field>
                  <Field label="批次编号" req><Input value={form.lotNo} onChange={v => edit('lotNo', v)} /></Field>
                  <Field label="药剂名称" req><Input value={form.chemName} onChange={v => edit('chemName', v)} /></Field>
                  <Field label="危险类别" req><Select value={form.hazardClass} options={HAZARDS} onChange={v => edit('hazardClass', v)} /></Field>
                  <Field label="数量（吨）" req><Input type="number" value={form.qtyTon} onChange={v => edit('qtyTon', v)} /></Field>
                  <Field label="有效期"><Input type="date" value={form.expiryDate} onChange={v => edit('expiryDate', v)} /></Field>
                </>
              )}
              {kind === 'txn' && (
                <>
                  <Field label="库位" req><Select value={form.bayId} onChange={v => setForm(f => (f ? { ...f, bayId: v, lotId: '' } : f))} all="请选择库位" options={bayOptions} /></Field>
                  <Field label="批次" req><Select value={form.lotId} onChange={v => edit('lotId', v)} all="请选择批次" options={lotsFor.map(x => ({ v: String(x.id), n: `${x.lotNo} ${x.chemName}` }))} /></Field>
                  <Field label="流水编号" req><Input value={form.txnNo} onChange={v => edit('txnNo', v)} /></Field>
                  <Field label="类型" req><Select value={form.txnType} options={[{ v: '入库', n: '入库' }, { v: '出库', n: '出库' }]} onChange={v => edit('txnType', v)} /></Field>
                  <Field label="数量（吨）" req><Input type="number" value={form.qtyTon} onChange={v => edit('qtyTon', v)} /></Field>
                  <Field label="经办人" req><Input value={form.handler} onChange={v => edit('handler', v)} /></Field>
                </>
              )}
              {kind === 'take' && (
                <>
                  <Field label="批次" req><Select value={form.lotId} onChange={v => edit('lotId', v)} all="请选择批次" options={lotsFor.map(x => ({ v: String(x.id), n: `${x.lotNo} ${x.chemName}` }))} /></Field>
                  <Field label="盘点编号" req><Input value={form.auditNo} onChange={v => edit('auditNo', v)} /></Field>
                  <Field label="实盘数量" req><Input type="number" value={form.countedQtyTon} onChange={v => edit('countedQtyTon', v)} /></Field>
                  <Field label="盘点人" req><Input value={form.counter} onChange={v => edit('counter', v)} /></Field>
                </>
              )}
            </>
          )}
          {form !== null && !editForm && (
            <Field label={kind === 'confirm' ? '复核人' : '审核人'} req>
              <Input value={form[kind === 'confirm' ? 'reviewer' : 'approver']} onChange={v => edit(kind === 'confirm' ? 'reviewer' : 'approver', v)} />
            </Field>
          )}
        </Modal>
      )}
    </div>
  )
}
