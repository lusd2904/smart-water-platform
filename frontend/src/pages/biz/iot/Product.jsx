import React, { useState } from 'react'
import { http } from '../../../api'
import { useLoad, Card, Btn, Loading, Table, Drawer, fmtN } from '../kit'
import { rateColor, pct } from './format'

export default function Product() {
  const ov = useLoad(() => http.get('/iot/products'), [])
  const [sel, setSel] = useState(null)
  const rows = ov.data?.list || null
  return <>
    <div className="biz-bar" style={{ marginBottom: 12 }}>
      <span className="biz-muted">物模型只读。属性的采集周期用于在线判定。</span>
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
        { k: 'arrivalRate', t: '到报率', num: true, r: r => `${pct(r.arrivalRate)}%` },
        { k: 'validRate', t: '有效率', num: true, r: r => `${pct(r.validRate)}%` },
      ]} />
    </Card>}
    {sel && <Drawer title={`${sel.name || sel.key}`} sub={sel.key} onClose={() => setSel(null)}>
      <Table rows={sel.properties || []} rowKey="code" empty="该产品没有属性" columns={[
        { k: 'code', t: '属性' },
        { k: 'name', t: '名称' },
        { k: 'unit', t: '单位', r: r => r.unit || '--' },
        { k: 'kind', t: '类型' },
        { k: 'sampleSec', t: '周期(秒)', num: true },
        { k: 'range', t: '量程', r: r => `${fmtN(r.rangeLo, 2)} ~ ${fmtN(r.rangeHi, 2)}` },
      ]} />
    </Drawer>}
  </>
}
