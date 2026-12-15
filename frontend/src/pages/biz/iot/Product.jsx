import React, { useState } from 'react'
import { http } from '../../../api'
import { useLoad, useBiz, Card, Btn, Loading, Table, Drawer, Field, Input, toast, fmtN } from '../kit'
import { rateColor, pct } from './format'

const blankProperty = { name: '', unit: '', rangeLo: '', rangeHi: '', sampleSec: '60' }

export default function Product() {
  const ov = useLoad(() => http.get('/iot/products'), [])
  const canEdit = !!useBiz()?.can?.('iot.bind.edit')
  const [sel, setSel] = useState(null)
  const [propEdit, setPropEdit] = useState(null)
  const [saving, setSaving] = useState(false)
  const rows = ov.data?.list || null

  const editProperty = (product, property) => setPropEdit({
    productKey: product.key,
    productName: product.name || product.key,
    code: property.code,
    ...Object.fromEntries(Object.keys(blankProperty).map(key => [key, String(property[key] ?? blankProperty[key])])),
  })

  const saveProperty = async () => {
    if (!propEdit) return
    const body = {
      name: propEdit.name.trim(),
      unit: propEdit.unit.trim(),
      rangeLo: Number(propEdit.rangeLo),
      rangeHi: Number(propEdit.rangeHi),
      sampleSec: Number(propEdit.sampleSec),
    }
    if (!body.name || !Number.isFinite(body.rangeLo) || !Number.isFinite(body.rangeHi) || body.rangeHi <= body.rangeLo || !Number.isInteger(body.sampleSec) || body.sampleSec < 1 || body.sampleSec > 86400) {
      toast.err('请填写属性名称、有效量程和 1 到 86400 秒的采集周期')
      return
    }
    setSaving(true)
    try {
      await http.put('/iot/products/' + encodeURIComponent(propEdit.productKey) + '/properties/' + encodeURIComponent(propEdit.code), body)
      toast.ok('物模型属性已保存')
      setPropEdit(null)
      ov.reload()
      setSel(current => current ? { ...current, properties: current.properties.map(p => p.code === propEdit.code ? { ...p, ...body } : p) } : current)
    } catch (e) {
      toast.err(e.message || '保存失败')
    } finally {
      setSaving(false)
    }
  }

  return <>
    <div className="biz-bar" style={{ marginBottom: 12 }}>
      <span className="biz-muted">属性量程、单位与采集周期维护；在线率等统计按现有接口口径展示。</span>
      <span className="biz-sp" />
      <Btn sm icon="refresh" onClick={ov.reload}>刷新</Btn>
    </div>
    {!rows ? <Loading st={ov} /> : <Card flush title="产品物模型">
      <Table rows={rows} rowKey="key" onRow={setSel} selected={sel?.key} empty="暂无产品" columns={[
        { k: 'key', t: '产品键' },
        { k: 'name', t: '名称' },
        { k: 'categoryName', t: '板块' },
        { k: 'protocol', t: '协议' },
        { k: 'propCount', t: '属性', num: true },
        { k: 'devices', t: '设备', num: true },
        { k: 'onlineRate', t: '在线率', num: true, r: r => <span style={{ color: rateColor(r.onlineRate) }}>{pct(r.onlineRate)}%</span> },
        { k: 'arrivalRate', t: '到报率', num: true, r: r => pct(r.arrivalRate) + '%' },
        { k: 'validRate', t: '有效率', num: true, r: r => pct(r.validRate) + '%' },
      ]} />
    </Card>}
    {sel && <Drawer title={sel.name || sel.key} sub={sel.key} onClose={() => setSel(null)}>
      <Table rows={sel.properties || []} rowKey="code" empty="该产品没有属性" columns={[
        { k: 'code', t: '属性' },
        { k: 'name', t: '名称' },
        { k: 'unit', t: '单位', r: r => r.unit || '--' },
        { k: 'kind', t: '类型' },
        { k: 'sampleSec', t: '周期(秒)', num: true },
        { k: 'range', t: '量程', r: r => fmtN(r.rangeLo, 2) + ' ~ ' + fmtN(r.rangeHi, 2) },
        ...(canEdit ? [{ k: 'op', t: '操作', r: p => <Btn sm kind="link" onClick={e => { e.stopPropagation(); editProperty(sel, p) }}>编辑</Btn> }] : []),
      ]} />
    </Drawer>}
    {propEdit && <Drawer title="编辑物模型属性" sub={propEdit.productName + ' · ' + propEdit.code} onClose={() => setPropEdit(null)} footer={<>
      <Btn onClick={() => setPropEdit(null)}>取消</Btn>
      <Btn kind="pri" loading={saving} onClick={saveProperty}>保存</Btn>
    </>}>
      <Field label="属性名称" req><Input value={propEdit.name} onChange={v => setPropEdit(s => ({ ...s, name: v }))} maxLength={64} /></Field>
      <Field label="单位"><Input value={propEdit.unit} onChange={v => setPropEdit(s => ({ ...s, unit: v }))} maxLength={16} /></Field>
      <div className="biz-grid2">
        <Field label="量程下限" req><Input type="number" value={propEdit.rangeLo} onChange={v => setPropEdit(s => ({ ...s, rangeLo: v }))} /></Field>
        <Field label="量程上限" req><Input type="number" value={propEdit.rangeHi} onChange={v => setPropEdit(s => ({ ...s, rangeHi: v }))} /></Field>
      </div>
      <Field label="采集周期（秒）" req><Input type="number" min="1" max="86400" value={propEdit.sampleSec} onChange={v => setPropEdit(s => ({ ...s, sampleSec: v }))} /></Field>
      <p className="biz-muted">共享产品属性会影响该产品下所有设备。仅覆盖全部关联厂站的授权组织可以修改。</p>
    </Drawer>}
  </>
}
