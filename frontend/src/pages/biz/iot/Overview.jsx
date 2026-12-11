import React from 'react'
import { http } from '../../../api'
import { useLoad, Card, Tag, Btn, Loading, Empty, Table, Stat, BizChart, fmtT } from '../kit'
import { rateColor, pct, offlineText, LINK } from './format'
import F4TsCard from './F4TsCard'
import F4LinkStats from './F4LinkStats'

const linkTag = s => {
  const [t, c] = LINK[s] || [s || '--', 'gray']
  return <Tag c={c}>{t}</Tag>
}

export default function Overview() {
  const ov = useLoad(() => http.get('/iot/overview', { params: { top: 10 } }), [])
  const d = ov.data
  return <>
    <div className="biz-bar" style={{ marginBottom: 12 }}>
      <span className="biz-muted">三个率来自设备最后上报和小时统计，演示口径，非考核。</span>
      <span className="biz-sp" />
      <Btn sm icon="refresh" onClick={ov.reload}>刷新</Btn>
    </div>
    {!d ? <Loading st={ov} /> : <>
      <div className="biz-stats">
        <Stat k="在线率" v={pct(d.onlineRate)} unit="%" color={rateColor(d.onlineRate)} sub={`在线 ${d.online} / ${d.devices}`} icon="cpu" tone="green" />
        <Stat k="到报率" v={pct(d.arrivalRate)} unit="%" color={rateColor(d.arrivalRate)} sub={`实收 ${d.received} / 应到 ${d.expected}`} icon="chart" tone="blue" />
        <Stat k="有效率" v={pct(d.validRate)} unit="%" color={rateColor(d.validRate)} sub={`通过 ${d.valid} / 实收 ${d.received}`} icon="checkCircle" tone="aqua" />
        <Stat k="适配器" v={d.adapters.length} unit="条" sub={`窗口 ${d.window === '24h' ? '24 小时' : '自然日'}`} icon="wave" tone="orange" />
      </div>
      {d.basis?.note && <div className="biz-muted" style={{ margin: '-4px 0 12px', fontSize: 12 }}>{d.basis.note} {d.basis.onlineRate}</div>}
      <div className="biz-grid2" style={{ marginBottom: 16 }}>
        <Card title="按产品">
          <Table rows={d.byProduct} rowKey="k" empty="暂无产品" columns={[
            { k: 'name', t: '产品' },
            { k: 'devices', t: '设备', num: true },
            { k: 'online', t: '在线', num: true },
            { k: 'onlineRate', t: '在线率', num: true, r: r => <span style={{ color: rateColor(r.onlineRate) }}>{pct(r.onlineRate)}%</span> },
            { k: 'arrivalRate', t: '到报率', num: true, r: r => `${pct(r.arrivalRate)}%` },
            { k: 'validRate', t: '有效率', num: true, r: r => `${pct(r.validRate)}%` },
          ]} />
        </Card>
        <Card title="按板块">
          {d.byCategory.length ? <BizChart height={260} option={{
            legend: { top: 0, right: 8 },
            grid: { left: 48, right: 16, top: 36, bottom: 28 },
            xAxis: { type: 'category', data: d.byCategory.map(x => x.name) },
            yAxis: { type: 'value', max: 100, axisLabel: { formatter: '{value}%' } },
            series: [
              { name: '在线率', type: 'bar', barMaxWidth: 16, data: d.byCategory.map(x => x.onlineRate) },
              { name: '到报率', type: 'bar', barMaxWidth: 16, data: d.byCategory.map(x => x.arrivalRate) },
              { name: '有效率', type: 'bar', barMaxWidth: 16, data: d.byCategory.map(x => x.validRate) },
            ],
          }} /> : <Empty text="暂无板块" />}
        </Card>
      </div>
      <div className="biz-grid2">
        <Card flush title="离线 Top" ext={<span className="biz-muted">从未上报排在前面</span>}>
          <Table rows={d.offlineTop} rowKey="iotCode" empty="当前范围没有离线设备" columns={[
            { k: 'iotCode', t: '设备码' },
            { k: 'productName', t: '产品', r: r => r.productName || r.productKey },
            { k: 'plantName', t: '厂站', r: r => r.plantName || '--' },
            { k: 'lastSeen', t: '最后上报', r: r => fmtT(r.lastSeen, true) },
            { k: 'offlineSec', t: '离线时长', r: r => offlineText(r.offlineSec) },
          ]} />
        </Card>
        <Card flush title="适配器状态">
          <Table rows={d.adapters} empty="暂无适配器" columns={[
            { k: 'name', t: '适配器' },
            { k: 'plantName', t: '厂站', r: r => r.plantName || '--' },
            { k: 'protocol', t: '协议' },
            { k: 'linkStatus', t: '链路', r: r => linkTag(r.linkStatus) },
            { k: 'lastHeartbeatAt', t: '最后心跳', r: r => fmtT(r.lastHeartbeatAt, true) },
          ]} />
        </Card>
      </div>
    </>}
    <div className="biz-grid2" style={{ marginTop: 16 }}>
      <F4TsCard />
      <F4LinkStats />
    </div>
  </>
}
