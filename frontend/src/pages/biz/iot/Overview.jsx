import React from 'react'
import { http } from '../../../api'
import { useLoad, Card, Tag, Btn, Loading, Empty, Table, Stat, BizChart, fmtT } from '../kit'
import { rateColor, pct, offlineText, LINK } from './format'
import F4TsCard from './F4TsCard'
import F4LinkStats from './F4LinkStats'
import P5Video from './P5Video'
import './f4.css'

// 离线 Top、按产品、适配器同一行里用表内滚动对齐高度，避免被另一张卡撑出空白。
const TABLE_MAX = 376
const CHART_H = 260
const DEMO_FALLBACK = '三个率来自设备最后上报和小时统计，演示口径，非考核。'

const rateNum = v => {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

// 三个率已是 0–100 的百分数。全为 0 时不画空坐标轴。
const ratesAllZero = rows => (rows || []).every(x => rateNum(x.onlineRate) === 0 && rateNum(x.arrivalRate) === 0 && rateNum(x.validRate) === 0)

function DemoTip({ text }) {
  return <span className="iot-demo">
    <span className="iot-demo-line">{text}</span>
    <button type="button" className="iot-demo-btn">说明</button>
    <span className="iot-demo-pop" role="tooltip">{text}</span>
  </span>
}

function CategoryChart({ rows }) {
  if (!rows?.length) return <Empty text="暂无板块" />
  if (ratesAllZero(rows)) {
    return <div className="iot-chart-empty" style={{ height: CHART_H }}>
      <p>各板块暂无上报数据（演示环境未接入实时设备）</p>
    </div>
  }
  return <BizChart height={CHART_H} option={{
    legend: { top: 0, right: 8 },
    grid: { left: 48, right: 16, top: 36, bottom: 28 },
    xAxis: { type: 'category', data: rows.map(x => x.name) },
    yAxis: { type: 'value', max: 100, axisLabel: { formatter: '{value}%' } },
    series: [
      { name: '在线率', type: 'bar', barMaxWidth: 16, data: rows.map(x => rateNum(x.onlineRate)) },
      { name: '到报率', type: 'bar', barMaxWidth: 16, data: rows.map(x => rateNum(x.arrivalRate)) },
      { name: '有效率', type: 'bar', barMaxWidth: 16, data: rows.map(x => rateNum(x.validRate)) },
    ],
  }} />
}

const linkTag = s => {
  const [t, c] = LINK[s] || [s || '--', 'gray']
  return <Tag c={c}>{t}</Tag>
}

export default function Overview() {
  const ov = useLoad(() => http.get('/iot/overview', { params: { top: 24 } }), [])
  const d = ov.data
  const offline = d?.offlineTop || []
  return <>
    <div className="iot-ov-hd">
      <h2 className="biz-page-t">接入总览</h2>
      <DemoTip text={d?.basis?.note || DEMO_FALLBACK} />
      <Btn sm icon="refresh" onClick={ov.reload}>刷新</Btn>
    </div>
    {!d ? <Loading st={ov} /> : <>
      <div className="biz-stats">
        <Stat k="在线率" v={pct(d.onlineRate)} unit="%" color={rateColor(d.onlineRate)} sub={`在线 ${d.online} / ${d.devices}`} icon="cpu" tone="green" />
        <Stat k="到报率" v={pct(d.arrivalRate)} unit="%" color={rateColor(d.arrivalRate)} sub={`实收 ${d.received} / 应到 ${d.expected}`} icon="chart" tone="blue" />
        <Stat k="有效率" v={pct(d.validRate)} unit="%" color={rateColor(d.validRate)} sub={`通过 ${d.valid} / 实收 ${d.received}`} icon="checkCircle" tone="aqua" />
        <Stat k="适配器" v={d.adapters.length} unit="条" sub={`窗口 ${d.window === '24h' ? '24 小时' : '自然日'}`} icon="wave" tone="orange" />
      </div>
      <div className="biz-grid2 iot-fit" style={{ marginBottom: 16 }}>
        <Card flush title="按产品">
          <Table rows={d.byProduct} rowKey="k" maxH={TABLE_MAX} empty="暂无产品" columns={[
            { k: 'name', t: '产品' },
            { k: 'devices', t: '设备', num: true },
            { k: 'online', t: '在线', num: true },
            { k: 'onlineRate', t: '在线率', num: true, r: r => <span style={{ color: rateColor(r.onlineRate) }}>{pct(r.onlineRate)}%</span> },
            { k: 'arrivalRate', t: '到报率', num: true, r: r => `${pct(r.arrivalRate)}%` },
            { k: 'validRate', t: '有效率', num: true, r: r => `${pct(r.validRate)}%` },
          ]} />
        </Card>
        <Card title="按板块">
          <CategoryChart rows={d.byCategory} />
        </Card>
      </div>
      <div className="biz-grid2 iot-fit">
        <Card flush title="离线 Top" ext={<span className="biz-muted">从未上报在前，超出 8 条可滚动</span>}>
          {offline.length ? <Table rows={offline} rowKey="iotCode" maxH={TABLE_MAX} columns={[
            { k: 'iotCode', t: '设备码' },
            { k: 'productName', t: '产品', r: r => r.productName || r.productKey },
            { k: 'plantName', t: '厂站', r: r => r.plantName || '--' },
            { k: 'lastSeen', t: '最后上报', r: r => fmtT(r.lastSeen) },
            { k: 'offlineSec', t: '离线时长', r: r => offlineText(r.offlineSec) },
          ]} /> : <Empty text="当前无离线设备" />}
        </Card>
        <Card flush title="适配器状态">
          <Table rows={d.adapters} maxH={TABLE_MAX} empty="暂无适配器" columns={[
            { k: 'name', t: '适配器' },
            { k: 'plantName', t: '厂站', r: r => r.plantName || '--' },
            { k: 'protocol', t: '协议' },
            { k: 'linkStatus', t: '链路', r: r => linkTag(r.linkStatus) },
            { k: 'lastHeartbeatAt', t: '最后心跳', r: r => fmtT(r.lastHeartbeatAt, true) },
          ]} />
        </Card>
      </div>
    </>}
    <div className="biz-grid2 iot-fit" style={{ marginTop: 16 }}>
      <F4TsCard />
      <F4LinkStats />
    </div>
    <div style={{ marginTop: 16 }}><P5Video /></div>
  </>
}
