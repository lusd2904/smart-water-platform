import React, { useState } from 'react'
import { http } from '../../../api'
import { useLoad, useQS, useBiz, Card, Btn, Loading, Table, Pager, Drawer, Field, Input, Select, Search, toast } from '../kit'

const TARGETS = [{ v: 'monitor', n: '监测点' }, { v: 'device', n: '设备读数' }, { v: 'metric', n: '厂级指标' }]
const AGGS = [{ v: 'last', n: '最新' }, { v: 'avg', n: '平均' }, { v: 'sum', n: '求和' }, { v: 'integral', n: '积分' }]
const empty = { iotCode: '', propCode: '', productKey: '', target: 'monitor', targetId: '', targetCode: '', agg: 'last' }

export default function Bind() {
  const bizCtx = useBiz()
  const can = bizCtx?.can?.('iot.bind.edit')
  const [qs, setQs] = useQS()
  const device = qs('device')
  const target = qs('target')
  const kw = qs('kw')
  const [page, setPage] = useState(1)
  const [edit, setEdit] = useState(null)
  const [saving, setSaving] = useState(false)
  const list = useLoad(() => http.get('/iot/binds', { params: { device, target, keyword: kw, page, size: 20 } }), [device, target, kw, page])
  const pick = p => { setPage(1); setQs(p) }
  const rows = list.data

  const save = async () => {
    const body = {
      iotCode: edit.iotCode.trim(),
      propCode: edit.propCode.trim(),
      productKey: edit.productKey.trim(),
      target: edit.target,
      targetId: Number(edit.targetId) || 0,
      targetCode: edit.targetCode.trim(),
      agg: edit.agg || 'last',
    }
    setSaving(true)
    try {
      if (edit.id) await http.put(`/iot/binds/${edit.id}`, body)
      else await http.post('/iot/binds', body)
      toast.ok(edit.id ? '映射已更新' : '映射已新增')
      setEdit(null)
      list.reload()
    } catch (e) {
      toast.err(e.message || '保存失败')
    } finally {
      setSaving(false)
    }
  }
  const remove = async row => {
    if (!window.confirm(`删除 ${row.iotCode} / ${row.propCode} 的映射？`)) return
    try {
      await http.delete(`/iot/binds/${row.id}`)
      toast.ok('映射已删除')
      list.reload()
    } catch (e) {
      toast.err(e.message || '删除失败')
    }
  }

  return <>
    <Card flush title="点位映射" ext={<>
      <Search value={device} onChange={v => pick({ device: v })} placeholder="设备码" />
      <Select value={target} onChange={v => pick({ target: v })} all="全部目标" options={TARGETS} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="属性或目标编码" />
      {can && <Btn sm kind="pri" icon="plus" onClick={() => setEdit({ ...empty })}>新增映射</Btn>}
      <Btn sm icon="refresh" onClick={list.reload}>刷新</Btn>
    </>}>
      {!rows ? <Loading st={list} /> : <>
        <Table rows={rows.list} empty="暂无映射" columns={[
          { k: 'iotCode', t: '设备' },
          { k: 'propCode', t: '属性' },
          { k: 'plantName', t: '厂站', r: r => r.plantName || '--' },
          { k: 'target', t: '目标', r: r => TARGETS.find(x => x.v === r.target)?.n || r.target },
          { k: 'targetCode', t: '目标编码' },
          { k: 'targetId', t: '目标 ID', num: true },
          { k: 'agg', t: '聚合', r: r => AGGS.find(x => x.v === r.agg)?.n || r.agg },
          ...(can ? [{ k: 'op', t: '操作', r: r => <span onClick={e => e.stopPropagation()}>
            <Btn sm kind="link" onClick={() => setEdit({ ...r, targetId: String(r.targetId ?? '') })}>编辑</Btn>
            <Btn sm kind="link" onClick={() => remove(r)}>删除</Btn>
          </span> }] : []),
        ]} />
        <Pager page={page} size={20} total={rows.total} onChange={setPage} />
      </>}
    </Card>
    {edit && <Drawer title={edit.id ? '编辑映射' : '新增映射'} onClose={() => setEdit(null)} footer={<>
      <Btn onClick={() => setEdit(null)}>取消</Btn>
      <Btn kind="pri" loading={saving} onClick={save}>保存</Btn>
    </>}>
      <Field label="设备码" req><Input value={edit.iotCode} onChange={v => setEdit(s => ({ ...s, iotCode: v }))} /></Field>
      <Field label="属性码" req><Input value={edit.propCode} onChange={v => setEdit(s => ({ ...s, propCode: v }))} /></Field>
      <Field label="产品键" hint="留空则沿用设备的产品"><Input value={edit.productKey} onChange={v => setEdit(s => ({ ...s, productKey: v }))} /></Field>
      <Field label="目标类型" req><Select value={edit.target} onChange={v => setEdit(s => ({ ...s, target: v }))} options={TARGETS} /></Field>
      <Field label="目标 ID"><Input value={edit.targetId} onChange={v => setEdit(s => ({ ...s, targetId: v }))} /></Field>
      <Field label="目标编码" req><Input value={edit.targetCode} onChange={v => setEdit(s => ({ ...s, targetCode: v }))} /></Field>
      <Field label="聚合"><Select value={edit.agg} onChange={v => setEdit(s => ({ ...s, agg: v }))} options={AGGS} /></Field>
    </Drawer>}
  </>
}
