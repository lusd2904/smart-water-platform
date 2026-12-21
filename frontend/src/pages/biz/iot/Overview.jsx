import React, { useState } from 'react'
import { http } from '../../../api'
import { useLoad, Card, Tag, Btn, Select, Loading, Empty, Table, Stat, BizChart, fmtT, toast, today } from '../kit'
import { exportCsv, NUM_STYLE } from '../ReportMonthly'
import { rateColor, pct, offlineText, LINK } from './format'
import F4TsCard from './F4TsCard'
import F4LinkStats from './F4LinkStats'
import P5Video from './P5Video'
import './f4.css'

// 离线 Top、按产品、适配器同一行里用表内滚动对齐高度，避免被另一张卡撑出空白。
const TABLE_MAX = 376
const CHART_H = 260
const DEMO_FALLBACK = '三个率来自设备最后上报和小时统计，演示口径，非考核。'
const PLATFORM_PROTOCOLS = ['HJ 212-2017', 'SL 651-2014', 'Modbus', 'MQTT', 'HTTP']
const CATEGORY_DIAG = [
  { name: '原水', aliases: ['原水', 'raw', 'source'], to: '/supply/source?view=raw' },
  { name: '供水', aliases: ['供水', 'supply'], to: '/supply/overview' },
  { name: '排水', aliases: ['排水', 'drainage'], to: '/drainage/twin' },
  { name: '污水', aliases: ['污水', '污水厂', 'wwtp'], to: '/wwtp/twin' },
  { name: '水利', aliases: ['水利', 'hydro'], to: '/hydro/levee' },
  { name: '农污', aliases: ['农污', '农水', '农村污水', '农村供水', 'rural'], to: '/supply/rural-supply' },
]

const rateNum = v => {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

const csvVal = v => (v == null || v === '' ? '--' : v)
const csvRate = (v, idle = false) => (idle || v == null || v === '' || Number.isNaN(Number(v)) ? '--' : Number(v).toFixed(2))
const adapterValidRate = r => (r?.received > 0 && r?.valid != null ? (Number(r.valid) / Number(r.received)) * 100 : null)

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
    animation: false,
    legend: { top: 0, right: 8 },
    grid: { left: 58, right: 24, top: 42, bottom: 42, containLabel: true },
    xAxis: { type: 'category', data: rows.map(x => x.name), axisLabel: { interval: 0, rotate: rows.length > 5 ? 18 : 0 } },
    yAxis: { type: 'value', max: 100, name: '比例', nameTextStyle: { padding: [0, 0, 8, 0] }, axisLabel: { formatter: '{value}%' } },
    series: [
      { name: '在线率', type: 'bar', barMaxWidth: 16, emphasis: { disabled: true }, data: rows.map(x => rateNum(x.onlineRate)) },
      { name: '到报率', type: 'bar', barMaxWidth: 16, emphasis: { disabled: true }, data: rows.map(x => rateNum(x.arrivalRate)) },
      { name: '有效率', type: 'bar', barMaxWidth: 16, emphasis: { disabled: true }, data: rows.map(x => rateNum(x.validRate)) },
    ],
  }} />
}

function CategoryDiagnostics({ rows, idle }) {
  const find = item => (rows || []).find(row => item.aliases.some(alias =>
    [row.name, row.k].some(value => String(value || '').toLowerCase() === alias.toLowerCase())))
  return <div className="biz-grid2" style={{ gridTemplateColumns: 'repeat(auto-fit, minmax(230px, 1fr))', gap: 10 }}>
    {CATEGORY_DIAG.map(item => {
      const row = find(item)
      const metrics = [
        { label: '设备在线率', value: row?.onlineRate, denominator: row?.devices, basis: row ? '在线 ' + row.online + ' / 设备 ' + row.devices : '未接入该板块设备' },
        { label: '数据完整率', value: row?.arrivalRate, denominator: row?.expected, basis: row ? '实收 ' + row.received + ' / 应到 ' + row.expected : '暂无应到与实收统计' },
        { label: '上报及时率', value: null, denominator: 0, basis: '准时上报计数待接入' },
      ]
      return <a key={item.name} href={item.to} style={{ display: 'block', padding: '12px 14px', border: '1px solid var(--biz-line, #dbe4ee)', borderRadius: 8, color: 'inherit', textDecoration: 'none' }} title={'进入' + item.name + '驾驶舱'}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
          <strong>{item.name}</strong><span className="biz-muted">进入驾驶舱 →</span>
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: 8, fontSize: 12 }}>
          {metrics.map(({ label, value, denominator, basis }) => <div key={label} title={basis}>
            <div className="biz-muted">{label}</div><b style={{ ...NUM_STYLE, color: idle || !denominator || value == null ? '#64748b' : rateColor(value) }}>{idle ? '待机' : denominator && value != null ? pct(value) + '%' : '--'}</b>
            <div className="biz-muted" style={{ ...NUM_STYLE, marginTop: 4 }}>{basis}</div>
          </div>)}
        </div>
        <div className="biz-muted" style={{ ...NUM_STYLE, marginTop: 10 }}>{!row ? '暂无该板块分类数据，请核对设备所属板块' : idle ? '实时链路未启用，暂不判定故障' : '离线 ' + Math.max(0, row.devices - row.online) + ' 台 · 缺报 ' + Math.max(0, row.expected - row.received) + ' 条 · 无效 ' + Math.max(0, row.received - row.valid) + ' 条'}</div>
      </a>
    })}
  </div>
}

const linkTag = (s, idle = false) => {
  if (idle) return <Tag c="gray">待机</Tag>
  const [t, c] = LINK[s] || [s || '--', 'gray']
  return <Tag c={c}>{t}</Tag>
}

export default function Overview() {
  const [win, setWin] = useState('day')
  const [exporting, setExporting] = useState(false)
  const ov = useLoad(() => http.get('/iot/overview', { params: win === '24h' ? { top: 24, window: '24h' } : { top: 24 } }), [win])
  const platSt = useLoad(() => http.get('/iot/platform/status').catch(() => null), [])
  const cmdSt = useLoad(() => http.get('/biz/iot/dispatch-commands', { params: { page: 1, pageSize: 8 } }), [])
  const d = ov.data
  const plat = platSt.data
  const platRust = !!(plat?.connected && String(plat?.mode || '').toLowerCase() !== 'embedded-go')
  const platHealthy = plat ? (plat.connected ? (plat.healthy !== false && plat.status !== 'error' && plat.status !== 'down') : !plat.error) : false
  const platProtocols = Array.isArray(plat?.protocols) && plat.protocols.length ? plat.protocols : PLATFORM_PROTOCOLS
  const iotIdle = d?.iotEnabled === false
  const offline = d?.offlineTop || []

  const exportOverviewCsv = async () => {
    if (!d || exporting) return
    setExporting(true)
    try {
      const d24 = d.window === '24h' ? d : await http.get('/iot/overview', { params: { top: 50, window: '24h' } })
      const idle24 = d24?.iotEnabled === false
      const csvRows = [
        [
          '全网汇总(24h)',
          '全部接入设备',
          '--',
          '--',
          idle24 ? '待机' : '在线统计',
          csvVal(d24.devices),
          csvVal(d24.online),
          csvVal(d24.expected),
          csvVal(d24.received),
          csvVal(d24.valid),
          csvRate(d24.onlineRate, idle24),
          csvRate(d24.arrivalRate, idle24),
          csvRate(d24.validRate, idle24),
          '--',
          '--',
        ],
        ...(d24.adapters || []).map(a => {
          const linkLabel = idle24 ? '待机' : (LINK[a.linkStatus]?.[0] || csvVal(a.linkStatus))
          const validPct = adapterValidRate(a)
          return [
            '协议网关',
            csvVal(a.name),
            csvVal(a.plantName),
            csvVal(a.protocol),
            linkLabel,
            csvVal(a.pointCount),
            '--',
            csvVal(a.expected),
            csvVal(a.received),
            csvVal(a.valid),
            '--',
            csvRate(a.arrivalRate, idle24 || !a.expected),
            csvRate(validPct, idle24 || !a.received),
            fmtT(a.lastHeartbeatAt || a.lastAt, true) || '--',
            a.delaySec != null ? a.delaySec : '--',
          ]
        }),
        ...(d24.byProduct || []).map(p => [
          '按产品(24h)',
          csvVal(p.name || p.k),
          '--',
          csvVal(p.k),
          idle24 ? '待机' : '统计',
          csvVal(p.devices),
          csvVal(p.online),
          csvVal(p.expected),
          csvVal(p.received),
          csvVal(p.valid),
          csvRate(p.onlineRate, idle24),
          csvRate(p.arrivalRate, idle24),
          csvRate(p.validRate, idle24),
          '--',
          '--',
        ]),
        ...(d24.byCategory || []).map(c => [
          '按板块(24h)',
          csvVal(c.name || c.k),
          csvVal(c.name),
          csvVal(c.k),
          idle24 ? '待机' : '统计',
          csvVal(c.devices),
          csvVal(c.online),
          csvVal(c.expected),
          csvVal(c.received),
          csvVal(c.valid),
          csvRate(c.onlineRate, idle24),
          csvRate(c.arrivalRate, idle24),
          csvRate(c.validRate, idle24),
          '--',
          '--',
        ]),
      ]
      exportCsv(
        `IoT协议网关与24h采集明细_${today()}.csv`,
        ['明细类型', '名称', '所属厂站/板块', '协议/编码', '链路/状态', '设备/点位数', '在线数', '24h应到条数', '24h实收条数', '24h有效条数', '在线率(%)', '到达率(%)', '有效率(%)', '最后心跳', '延迟(秒)'],
        csvRows,
      )
      toast.ok(`已导出 ${csvRows.length} 条协议网关与近 24h 明细`)
    } catch (e) {
      toast.err(e?.message || '导出近 24h 明细失败')
    } finally {
      setExporting(false)
    }
  }

  return <>
    <div className="iot-ov-hd">
      <h2 className="biz-page-t">接入总览</h2>
      <DemoTip text={d?.basis?.note || DEMO_FALLBACK} />
      <Select value={win} onChange={setWin} aria-label="统计窗口" options={[{ v: 'day', n: '今日自然日' }, { v: '24h', n: '近 24 小时' }]} />
      <Btn sm icon="file" loading={exporting} disabled={!d} onClick={exportOverviewCsv}>导出 CSV</Btn>
      <Btn sm icon="refresh" onClick={ov.reload}>刷新</Btn>
    </div>
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10, margin: '0 0 12px', padding: '8px 12px', border: '1px solid var(--biz-line, #dbe4ee)', borderRadius: 8, background: '#fafcff', fontSize: 12 }}>
      <div style={{ display: 'inline-flex', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
        <strong style={{ color: '#1f2d3d' }}>物联网接入平台引擎</strong>
        {platRust ? <Tag c="green" dot>独立 Rust sw-iot-server</Tag> : <Tag c="blue" dot>Go 内置引擎</Tag>}
        {!plat ? (
          <Tag c="gray">状态待获取</Tag>
        ) : platHealthy ? (
          <Tag c="green">{platRust ? '已连通 · 健康' : '运行正常'}</Tag>
        ) : (
          <Tag c="orange">{plat.error ? '已降级至内置模式' : '需检查'}</Tag>
        )}
        <span className="biz-muted">
          {plat?.note || (!plat ? '接入平台状态接口暂不可达，已按内置 Go 物联网模式展示' : (platRust ? '独立物联网接入服务已连接' : '当前运行内置 Go 物联网模式'))}
        </span>
      </div>
      <div style={{ display: 'inline-flex', alignItems: 'center', flexWrap: 'wrap', gap: 6 }}>
        <span className="biz-muted">支持协议：</span>
        {platProtocols.map(p => <Tag key={p} c="gray">{p}</Tag>)}
      </div>
    </div>
    {!d ? <Loading st={ov} /> : <>
      {iotIdle && <div className="iot-mode-note" style={{ margin: '0 0 12px', padding: '8px 12px', border: '1px solid rgba(56,189,248,.25)', borderRadius: 6, background: 'rgba(56,189,248,.07)', color: '#58718a', fontSize: 13 }}>{d.iotModeNote || '当前为轻量演示模式（未启用 iot 实时链路），在线率展示待机状态，非设备故障'}</div>}
      <div className="biz-stats">
        <Stat k="在线率" v={iotIdle ? '待机' : pct(d.onlineRate)} unit={iotIdle ? '' : '%'} color={iotIdle ? '#64748b' : rateColor(d.onlineRate)} sub={iotIdle ? '实时链路未启用' : `在线 ${d.online} / ${d.devices}`} icon="cpu" tone="green" />
        <Stat k="到报率" v={iotIdle ? '待机' : pct(d.arrivalRate)} unit={iotIdle ? '' : '%'} color={iotIdle ? '#64748b' : rateColor(d.arrivalRate)} sub={iotIdle ? '实时链路未启用' : `实收 ${d.received} / 应到 ${d.expected}`} icon="chart" tone="blue" />
        <Stat k="有效率" v={iotIdle ? '待机' : pct(d.validRate)} unit={iotIdle ? '' : '%'} color={iotIdle ? '#64748b' : rateColor(d.validRate)} sub={iotIdle ? '实时链路未启用' : `通过 ${d.valid} / 实收 ${d.received}`} icon="checkCircle" tone="aqua" />
        <Stat k="适配器" v={d.adapters.length} unit="条" sub={`窗口 ${d.window === '24h' ? '24 小时' : '自然日'}`} icon="wave" tone="orange" />
      </div>
      <Card title="下行控制命令审计与回执追踪" style={{ marginTop: 12 }}>
        <div className="biz-stats" style={{ marginBottom: 12 }}>
          {['acked', 'sent', 'timeout'].map(status => <Stat key={status} k={status === 'acked' ? '已回执' : status === 'sent' ? '已发送' : '超时'} v={cmdSt.data ? ((cmdSt.data.statusCounts || []).find(x => x.key === status)?.count ?? 0) : '--'} icon="wave" tone={status === 'acked' ? 'green' : status === 'sent' ? 'blue' : 'orange'} />)}
          <Stat k="平均回执耗时" v={cmdSt.data?.avgAckMs == null ? '--' : Math.round(cmdSt.data.avgAckMs)} unit={cmdSt.data?.avgAckMs == null ? '' : 'ms'} icon="clock" tone="aqua" />
        </div>
        {cmdSt.loading ? <Loading st={cmdSt} /> : <Table rows={cmdSt.data?.items || []} rowKey="commandId" empty="暂无下行命令审计记录" columns={[{ k: 'commandId', t: '命令编号', r: r => <span className="iot-cell-clip" title={r.commandId}>{r.commandId}</span> }, { k: 'source', t: '通道' }, { k: 'deviceName', t: '设备' }, { k: 'action', t: '动作' }, { k: 'status', t: '状态' }, { k: 'ackMs', t: '回执耗时', r: r => r.ackMs == null ? '--' : r.ackMs + ' ms' }, { k: 'issuedAt', t: '下发时间', r: r => fmtT(r.issuedAt, true) || '--' }]} />}
      </Card>
      <div className="biz-grid2 iot-fit" style={{ marginBottom: 16 }}>
        <Card flush title="按产品">
          <Table rows={d.byProduct} rowKey="k" maxH={TABLE_MAX} empty="暂无产品" columns={[
            { k: 'name', t: '产品' },
            { k: 'devices', t: '设备', num: true },
            { k: 'online', t: '在线', num: true },
            { k: 'onlineRate', t: '在线率', num: true, r: r => <span style={{ ...NUM_STYLE, color: iotIdle ? '#64748b' : rateColor(r.onlineRate) }}>{iotIdle ? '待机' : `${pct(r.onlineRate)}%`}</span> },
            { k: 'arrivalRate', t: '到报率', num: true, r: r => <span style={NUM_STYLE}>{iotIdle ? '待机' : `${pct(r.arrivalRate)}%`}</span> },
            { k: 'validRate', t: '有效率', num: true, r: r => <span style={NUM_STYLE}>{iotIdle ? '待机' : `${pct(r.validRate)}%`}</span> },
          ]} />
        </Card>
        <Card title="按板块">
          <CategoryChart rows={d.byCategory} />
        </Card>
      </div>
      <Card title="六大板块三率诊断" style={{ marginBottom: 16 }}>
        <p className="biz-muted" style={{ marginTop: 0 }}>设备在线率=在线设备/设备数；数据完整率按到报率（实收/应到）诊断，可能因补报超过 100%；上报及时率需准时上报计数，当前接口未提供。有效率继续在上方展示，三率为演示诊断口径。</p>
        <CategoryDiagnostics rows={d.byCategory} idle={iotIdle} />
      </Card>
      <div className="biz-grid2 iot-fit">
        <Card flush title="离线 Top" ext={<span className="biz-muted">从未上报在前，超出 8 条可滚动</span>}>
          {offline.length ? <Table rows={offline} rowKey="iotCode" maxH={TABLE_MAX} columns={[
            { k: 'iotCode', t: '设备码', r: r => <span style={NUM_STYLE}>{r.iotCode}</span> },
            { k: 'productName', t: '产品', r: r => r.productName || r.productKey },
            { k: 'plantName', t: '厂站', r: r => r.plantName || '--' },
            { k: 'lastSeen', t: '最后上报', r: r => <span style={NUM_STYLE}>{fmtT(r.lastSeen)}</span> },
            { k: 'offlineSec', t: '离线时长', num: true, r: r => <span style={NUM_STYLE}>{offlineText(r.offlineSec)}</span> },
          ]} /> : <Empty text="当前无离线设备" />}
        </Card>
        <Card flush title="适配器状态" ext={<span className="biz-muted" style={NUM_STYLE}>共 {d.adapters.length} 条</span>}>
          <div className="iot-protocol-grid" aria-label="协议接入网关状态">{Object.entries((d.adapters || []).reduce((acc, item) => {
            const key = item.protocol || '未标注'
            const group = acc[key] || { total: 0, online: 0, latest: null }
            group.total += 1; group.online += item.linkStatus === 'online' ? 1 : 0
            if (!group.latest || String(item.lastHeartbeatAt || '') > String(group.latest)) group.latest = item.lastHeartbeatAt
            acc[key] = group; return acc
          }, {})).map(([protocol, item]) => <div className="iot-protocol-card" key={protocol} title={protocol + ' · ' + item.online + '/' + item.total + ' 在线'}>
            <div><b>{protocol}</b><span className={item.online === item.total ? 'ok' : item.online ? 'warn' : 'bad'} style={NUM_STYLE}>{iotIdle ? '待机' : item.online + '/' + item.total}</span></div>
            <small style={NUM_STYLE}>{iotIdle ? '实时链路未启用' : item.online === item.total ? '链路正常' : '需检查网关'} · {item.latest ? fmtT(item.latest, true) : '无心跳'}</small>
          </div>)}</div>
          <Table rows={d.adapters} maxH={TABLE_MAX} empty="暂无适配器" columns={[
            { k: 'name', t: '适配器', r: r => <span className="iot-cell-clip" title={r.name}>{r.name || '--'}</span> },
            { k: 'plantName', t: '厂站', r: r => <span className="iot-cell-clip" title={r.plantName || '--'}>{r.plantName || '--'}</span> },
            { k: 'protocol', t: '协议' },
            { k: 'linkStatus', t: '链路', r: r => linkTag(r.linkStatus, iotIdle) },
            { k: 'arrivalRate', t: '到报率', num: true, r: r => <span style={NUM_STYLE}>{iotIdle || !r.expected ? '--' : `${pct(r.arrivalRate)}%`}</span> },
            { k: 'validRate', t: '有效率', num: true, r: r => { const v = adapterValidRate(r); return <span style={NUM_STYLE}>{iotIdle || v == null ? '--' : `${pct(v)}%`}</span> } },
            { k: 'lastHeartbeatAt', t: '最后心跳', r: r => <span style={NUM_STYLE}>{fmtT(r.lastHeartbeatAt, true)}</span> },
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
