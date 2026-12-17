import React, { useMemo, useState } from 'react'
import { http } from '../../../api'
import { useLoad, useBiz, Card, Btn, Loading, Table, Drawer, Field, Input, Search, toast, fmtN, today } from '../kit'
import { exportCsv, NUM_STYLE } from '../ReportMonthly'
import { rateColor, pct } from './format'

const blankProperty = { name: '', unit: '', rangeLo: '', rangeHi: '', sampleSec: '60' }
const csvVal = v => (v == null || v === '' ? '--' : v)
const csvRate = v => (v == null || v === '' || Number.isNaN(Number(v)) ? '--' : Number(v).toFixed(2))
const csvNum = (v, dec = 2) => (v == null || v === '' || Number.isNaN(Number(v)) ? '--' : Number(v).toFixed(dec))

export default function Product() {
  const ov = useLoad(() => http.get('/iot/products'), [])
  const canEdit = !!useBiz()?.can?.('iot.bind.edit')
  const [sel, setSel] = useState(null)
  const [propEdit, setPropEdit] = useState(null)
  const [saving, setSaving] = useState(false)
  const [protocolFilter, setProtocolFilter] = useState('')
  const [kw, setKw] = useState('')
  const rows = ov.data?.list || null

  const protocols = useMemo(() => {
    const counts = new Map()
    for (const r of rows || []) {
      const p = (r.protocol || '').trim() || '未标注'
      counts.set(p, (counts.get(p) || 0) + 1)
    }
    return Array.from(counts.entries()).map(([value, count]) => ({ value, count }))
  }, [rows])

  const filteredRows = useMemo(() => {
    const q = kw.trim().toLowerCase()
    return (rows || []).filter(r => {
      const proto = (r.protocol || '').trim() || '未标注'
      if (protocolFilter && proto !== protocolFilter) return false
      if (!q) return true
      return [r.key, r.name, r.categoryName, r.protocol].some(v => String(v || '').toLowerCase().includes(q))
    })
  }, [rows, protocolFilter, kw])

  const exportProductsCsv = () => {
    if (!filteredRows.length) return
    const csvRows = []
    for (const p of filteredRows) {
      const props = p.properties || []
      const base = [
        csvVal(p.key),
        csvVal(p.name),
        csvVal(p.categoryName),
        csvVal(p.protocol),
        p.propCount ?? props.length ?? '--',
        p.devices ?? '--',
        csvRate(p.onlineRate),
        csvRate(p.arrivalRate),
        csvRate(p.validRate),
      ]
      if (!props.length) {
        csvRows.push([...base, '--', '--', '--', '--', '--', '--', '--'])
      } else {
        for (const prop of props) {
          csvRows.push([
            ...base,
            csvVal(prop.code),
            csvVal(prop.name),
            csvVal(prop.unit),
            csvVal(prop.kind),
            prop.sampleSec ?? '--',
            csvNum(prop.rangeLo, 2),
            csvNum(prop.rangeHi, 2),
          ])
        }
      }
    }
    exportCsv(
      `物联产品与物模型点位定义_${protocolFilter || '全部协议'}_${today()}.csv`,
      ['产品键', '产品名称', '所属板块', '协议类型', '属性总数', '设备数', '在线率(%)', '到报率(%)', '有效率(%)', '属性编码', '属性名称', '单位', '数据类型', '采集周期(秒)', '量程下限', '量程上限'],
      csvRows,
    )
    toast.ok(`已导出 ${filteredRows.length} 个产品、共 ${csvRows.length} 条点位定义`)
  }

  const exportProductDetailCsv = product => {
    const props = product?.properties || []
    if (!props.length) return
    exportCsv(
      `物模型点位_${product.key}_${today()}.csv`,
      ['产品键', '产品名称', '协议类型', '属性编码', '属性名称', '单位', '数据类型', '采集周期(秒)', '量程下限', '量程上限'],
      props.map(prop => [
        csvVal(product.key),
        csvVal(product.name),
        csvVal(product.protocol),
        csvVal(prop.code),
        csvVal(prop.name),
        csvVal(prop.unit),
        csvVal(prop.kind),
        prop.sampleSec ?? '--',
        csvNum(prop.rangeLo, 2),
        csvNum(prop.rangeHi, 2),
      ]),
    )
    toast.ok(`已导出 ${props.length} 条点位定义`)
  }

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
    <div className="biz-bar" style={{ marginBottom: 12, flexWrap: 'wrap', gap: 8 }}>
      <span className="biz-muted">属性量程、单位与采集周期维护；在线率等统计按现有接口口径展示。</span>
      <span className="biz-sp" />
      <Search value={kw} onChange={setKw} placeholder="产品键/名称" />
      <Btn sm icon="file" disabled={!filteredRows.length} onClick={exportProductsCsv}>导出 CSV</Btn>
      <Btn sm icon="refresh" onClick={ov.reload}>刷新</Btn>
    </div>
    {!rows ? <Loading st={ov} /> : <Card flush title="产品物模型" sub={<span style={NUM_STYLE}>共 {filteredRows.length} / {rows.length} 个产品</span>} ext={<div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
      <button type="button" className={'biz-chip-f' + (!protocolFilter ? ' biz-on' : '')} onClick={() => setProtocolFilter('')}>
        全部协议 <b style={NUM_STYLE}>{rows.length}</b>
      </button>
      {protocols.map(p => (
        <button key={p.value} type="button" className={'biz-chip-f' + (protocolFilter === p.value ? ' biz-on' : '')}
          onClick={() => setProtocolFilter(cur => cur === p.value ? '' : p.value)}>
          {p.value} <b style={NUM_STYLE}>{p.count}</b>
        </button>
      ))}
    </div>}>
      <Table rows={filteredRows} rowKey="key" onRow={setSel} selected={sel?.key} empty={protocolFilter || kw ? '当前筛选条件下暂无产品' : '暂无产品'} columns={[
        { k: 'key', t: '产品键', r: r => <span style={NUM_STYLE}>{r.key}</span> },
        { k: 'name', t: '名称' },
        { k: 'categoryName', t: '板块', r: r => r.categoryName || '--' },
        { k: 'protocol', t: '协议', r: r => r.protocol || '--' },
        { k: 'propCount', t: '属性', num: true },
        { k: 'devices', t: '设备', num: true },
        { k: 'onlineRate', t: '在线率', num: true, r: r => <span style={{ ...NUM_STYLE, color: rateColor(r.onlineRate) }}>{pct(r.onlineRate)}%</span> },
        { k: 'arrivalRate', t: '到报率', num: true, r: r => <span style={NUM_STYLE}>{pct(r.arrivalRate)}%</span> },
        { k: 'validRate', t: '有效率', num: true, r: r => <span style={NUM_STYLE}>{pct(r.validRate)}%</span> },
      ]} />
    </Card>}
    {sel && <Drawer title={sel.name || sel.key} sub={sel.key} ext={<Btn sm icon="file" disabled={!(sel.properties || []).length} onClick={() => exportProductDetailCsv(sel)}>导出点位 CSV</Btn>} onClose={() => setSel(null)}>
      <Table rows={sel.properties || []} rowKey="code" empty="该产品没有属性" columns={[
        { k: 'code', t: '属性', r: r => <span style={NUM_STYLE}>{r.code}</span> },
        { k: 'name', t: '名称' },
        { k: 'unit', t: '单位', r: r => r.unit || '--' },
        { k: 'kind', t: '类型' },
        { k: 'sampleSec', t: '周期(秒)', num: true },
        { k: 'range', t: '量程', num: true, r: r => <span style={NUM_STYLE}>{fmtN(r.rangeLo, 2) + ' ~ ' + fmtN(r.rangeHi, 2)}</span> },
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
