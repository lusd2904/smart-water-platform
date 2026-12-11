import React, { useState } from 'react'
import { http } from '../../../api'
import { useLoad, useQS, Card, Tag, Btn, Tabs, Loading, Empty, Table, Pager, Drawer, Select, Search, BizChart, fmtN, fmtT } from '../kit'
import { rateColor, pct, offlineText } from './format'
import F4Shadow from './F4Shadow'

export default function Device() {
  const [qs, setQs] = useQS()
  const product = qs('product')
  const online = qs('online')
  const kw = qs('kw')
  const code = qs('code')
  const [page, setPage] = useState(1)
  const prods = useLoad(() => http.get('/iot/products'), [])
  const list = useLoad(() => http.get('/iot/devices', { params: { product, online, keyword: kw, page, size: 20 } }), [product, online, kw, page])
  const detail = useLoad(() => (code ? http.get(`/iot/devices/${encodeURIComponent(code)}`, { params: { n: 30 } }) : Promise.resolve(null)), [code])
  const pick = p => { setPage(1); setQs(p) }
  const rows = list.data
  const d = detail.data
  return <>
    <Card flush title="设备" ext={<>
      <Select value={product} onChange={v => pick({ product: v })} all="全部产品" options={(prods.data?.list || []).map(p => ({ v: p.key, n: p.name || p.key }))} />
      <Select value={online} onChange={v => pick({ online: v })} all="全部状态" options={[{ v: 'online', n: '在线' }, { v: 'offline', n: '离线' }]} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="设备码或名称" />
      <Btn sm icon="refresh" onClick={list.reload}>刷新</Btn>
    </>}>
      {!rows ? <Loading st={list} /> : <>
        <Table rows={rows.list} rowKey="iotCode" onRow={r => setQs({ code: r.iotCode })} selected={code} empty="没有符合条件的设备" columns={[
          { k: 'iotCode', t: '设备码' },
          { k: 'name', t: '名称' },
          { k: 'productName', t: '产品', r: r => r.productName || r.productKey },
          { k: 'plantName', t: '厂站', r: r => r.plantName || '--' },
          { k: 'online', t: '状态', r: r => <Tag c={r.online ? 'green' : 'red'}>{r.online ? '在线' : '离线'}</Tag> },
          { k: 'lastSeen', t: '最后上报', r: r => fmtT(r.lastSeen, true) },
          { k: 'arrivalRate', t: '到报率', num: true, r: r => <span style={{ color: rateColor(r.arrivalRate) }}>{pct(r.arrivalRate)}%</span> },
          { k: 'validRate', t: '有效率', num: true, r: r => `${pct(r.validRate)}%` },
        ]} />
        <Pager page={page} size={20} total={rows.total} onChange={setPage} />
      </>}
    </Card>
    {code && <DeviceDrawer key={code} code={code} d={d} detail={detail} onClose={() => setQs({ code: '' })} />}
  </>
}

function DeviceDrawer({ code, d, detail, onClose }) {
  const [tab, setTab] = useState('overview')
  const hours = d?.hours || []
  return <Drawer title={d?.device?.name || code} sub={code} width={860} onClose={onClose}>
    <Tabs value={tab} onChange={setTab} items={[{ k: 'overview', n: '概况' }, { k: 'shadow', n: '影子' }]} />
    {tab === 'shadow' ? <F4Shadow code={code} /> : !d ? <Loading st={detail} /> : <>
        <div className="biz-muted" style={{ marginBottom: 8 }}>
          {d.device.plantName || '未挂厂站'} · {d.device.productName || d.device.productKey} · {d.device.online ? '在线' : `离线 ${offlineText(d.device.offlineSec)}`} · 最后上报 {fmtT(d.device.lastSeen, true)}
        </div>
        <Card title="近 24 小时">
          {hours.length ? <BizChart height={240} option={{
            legend: { top: 0, right: 8 },
            grid: { left: 46, right: 16, top: 36, bottom: 28 },
            xAxis: { type: 'category', data: hours.map(h => String(h.hour).slice(11, 16)) },
            yAxis: { type: 'value', max: 100, axisLabel: { formatter: '{value}%' } },
            series: [
              { name: '在线率', type: 'line', smooth: true, showSymbol: false, data: hours.map(h => h.onlineRate) },
              { name: '到报率', type: 'line', smooth: true, showSymbol: false, data: hours.map(h => h.arrivalRate) },
              { name: '有效率', type: 'line', smooth: true, showSymbol: false, data: hours.map(h => h.validRate) },
            ],
          }} /> : <Empty text="暂无小时曲线" />}
        </Card>
        <div className="biz-grid2" style={{ marginTop: 12 }}>
          <Card title="影子 · 上报">
            <pre className="biz-muted" style={{ whiteSpace: 'pre-wrap', fontSize: 12 }}>{JSON.stringify(d.shadow?.reported || {}, null, 2)}</pre>
          </Card>
          <Card title="影子 · 期望">
            <pre className="biz-muted" style={{ whiteSpace: 'pre-wrap', fontSize: 12 }}>{JSON.stringify(d.shadow?.desired || {}, null, 2)}</pre>
          </Card>
        </div>
        <Card flush title="最近报文" style={{ marginTop: 12 }}>
          <Table rows={d.readings || []} rowKey="ts" empty="暂无读数" columns={[
            { k: 'ts', t: '时间', r: r => fmtT(r.ts, true) },
            { k: 'prop', t: '属性' },
            { k: 'target', t: '目标' },
            { k: 'code', t: '编码' },
            { k: 'value', t: '值', num: true, r: r => fmtN(r.value, 3) },
            { k: 'q', t: '质量', num: true, r: r => r.q === 0 ? <Tag c="green">有效</Tag> : <Tag c="orange">{r.q}</Tag> },
          ]} />
        </Card>
      </>}
  </Drawer>
}
