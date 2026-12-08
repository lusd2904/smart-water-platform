// 数据运维：采集链路监控、设备在线率（基于 devices 表：status≠offline 记为在线，按类型 / 厂站 / 状态）、任务日志、数据备份（仅集团视角）
import React, { useState } from 'react'
import { Panel, Chart, DataTable, Pager, fmt } from '../../components/ui'
import { dataApi } from './api'
import { useData, Kpi, Kpis, Seg, Sel, Box, RateRow, JOB_STATUS, DEV_STATUS, stTag, rateColor, pieOpt, barOpt, grad, big, tsLabel, secLabel } from './common'
import './data.css'

const SIZE = 8
const KINDS = ['采集', '清洗', '计算', '同步', '上报', '备份']
const DEV_COLOR = { running: '#2ee6a6', stopped: '#8aa4c8', standby: '#2fb4ff', maintain: '#ffc53d', fault: '#ff4d4f', offline: '#5a6b85' }

export default function Ops() {
  const ov = useData(() => dataApi.ops())
  const [f, setF] = useState({ status: '', kind: '' })
  const [page, setPage] = useState(1)
  const list = useData(() => dataApi.jobs({ ...f, page, size: SIZE }), [f.status, f.kind, page])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const d = ov.data

  const cols = [
    { k: 'startAt', t: '开始时间', w: '12%', r: r => <span className="num">{tsLabel(r.startAt)}</span> },
    { k: 'name', t: '任务', w: '24%', r: r => <span title={r.name}>{r.name}</span> },
    { k: 'kind', t: '类型', w: '8%' },
    { k: 'plantName', t: '范围', w: '12%', r: r => <span title={r.plantName}>{r.plantName || '--'}</span> },
    { k: 'seconds', t: '耗时', w: '9%', r: r => <span className="num">{secLabel(r.seconds)}</span> },
    { k: 'rows', t: '处理量', w: '9%', r: r => <span className="num">{big(r.rows)}</span> },
    { k: 'status', t: '状态', w: '9%', r: r => stTag(JOB_STATUS, r.status) },
    { k: 'msg', t: '说明', w: '17%', r: r => <span title={r.msg} className="dp-tip">{r.msg || '--'}</span> },
  ]

  return <div className="dp-grid" style={{ gridTemplateColumns: '1fr 1.5fr 1fr' }}>
    <div className="dp-col">
      <Panel title="运维概况" style={{ height: 232, flex: 'none' }} className="dp-nos">
        {d ? <Kpis cols={3}>
          <Kpi k="设备总数" v={fmt(d.kpi.devices, 0)} unit="台" sub={`在线 ${d.kpi.online}`} />
          <Kpi k="设备在线率" v={fmt(d.kpi.onlineRate, 2)} unit="%" c={rateColor(d.kpi.onlineRate)} />
          <Kpi k="运行率" v={fmt(d.kpi.runRate, 2)} unit="%" sub={`运行 ${d.kpi.running} · 故障 ${d.kpi.fault}`} />
          <Kpi k="采集链路" v={d.kpi.links} unit="条" sub={`延迟 ${d.kpi.linkDelay} · 离线 ${d.kpi.linkOffline}`} />
          <Kpi k="链路在线率" v={fmt(d.kpi.linkRate, 2)} unit="%" c={rateColor(d.kpi.linkRate)} />
          <Kpi k="24h 任务" v={d.kpi.jobs} unit="次" c={d.kpi.jobFailed ? '#ff8a3d' : undefined} sub={`失败 ${d.kpi.jobFailed} · 运行中 ${d.kpi.jobRunning}`} />
        </Kpis> : <div className="loading">加载中…</div>}
      </Panel>
      <Panel title="采集链路监控" ext={d && <span>在线 {d.kpi.linkOnline}/{d.kpi.links}</span>} style={{ height: 330, flex: 'none' }}>
        <Box s={ov}>{d => d.links.length ? <>
          <Chart style={{ height: 170 }} option={barOpt(d.links.map(x => x.k), [
            { name: '链路数', data: d.links.map(x => x.n), itemStyle: { color: grad('#2fb4ff', 'rgba(47,180,255,.15)') } },
            { name: '在线', data: d.links.map(x => x.v), itemStyle: { color: grad('#2ee6a6', 'rgba(46,230,166,.15)') } },
          ], { grid: { left: 36, right: 12, top: 28, bottom: 22 } })} />
          {d.links.map(x => <RateRow key={x.k} name={x.k} rate={x.rate} extra={`${fmt(x.v, 0)}/${x.n}`} />)}
        </> : <div className="empty">暂无采集链路</div>}</Box>
      </Panel>
      <Panel title="设备状态分布" style={{ flex: 1 }}>
        <Box s={ov}>{d => d.deviceStatus.length ? <Chart option={pieOpt(d.deviceStatus.map(x => ({ name: DEV_STATUS[x.k] || x.k, value: x.n, itemStyle: { color: DEV_COLOR[x.k] } })), { unit: ' 台' })} /> : <div className="empty">暂无设备</div>}</Box>
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="设备在线率（按站点类型）" style={{ height: 150, flex: 'none' }} className="dp-nos">
        <Box s={ov}>{d => d.deviceTypes.length ? <div className="dp-cards" style={{ gridTemplateColumns: `repeat(${d.deviceTypes.length}, 1fr)` }}>{d.deviceTypes.map(x => <div key={x.k} className="dp-card">
          <div className="t"><span>{x.k}</span><b style={{ color: rateColor(x.rate) }}>{fmt(x.rate, 2)}%</b></div>
          <div className="dp-bar" style={{ margin: '6px 0' }}><i style={{ width: `${x.rate}%`, background: rateColor(x.rate) }} /></div>
          <div className="d">设备 {x.n} · 在线 {x.online} · 运行 {x.running} · 故障 <span style={{ color: x.fault ? '#ff4d4f' : undefined }}>{x.fault}</span></div>
        </div>)}</div> : <div className="empty">暂无设备</div>}</Box>
      </Panel>
      <Panel title="24h 任务类型（总数 / 失败）" style={{ height: 240, flex: 'none' }}>
        <Box s={ov}>{d => <Chart option={barOpt(d.jobKinds.map(x => x.k), [
          { name: '执行次数', data: d.jobKinds.map(x => x.n), itemStyle: { color: grad('#3ff2ff', 'rgba(47,180,255,.15)') } },
          { name: '失败', data: d.jobKinds.map(x => x.v), itemStyle: { color: grad('#ff4d4f', 'rgba(255,77,79,.15)') } },
        ], { grid: { left: 40, right: 14, top: 28, bottom: 22 } })} />}</Box>
      </Panel>
      <Panel title="任务日志" style={{ flex: 1 }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
        <div className="dp-bar-tools">
          <Seg value={f.status} onChange={v => set('status', v)} options={[['', '全部'], ['failed', '失败'], ['running', '运行中'], ['success', '成功']]} />
          <span className="lb">类型</span><Sel value={f.kind} onChange={v => set('kind', v)} options={KINDS} />
          <span className="sp" />
        </div>
        <div className="dp-tb"><DataTable columns={cols} rows={list.data?.list || (list.error ? [] : null)} /></div>
        <Pager page={page} size={SIZE} total={list.data?.total || 0} onChange={setPage} />
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="厂站设备在线率（低 → 高）" style={{ flex: 1 }}>
        <Box s={ov}>{d => d.devicePlants.length ? d.devicePlants.map(p => <RateRow key={p.k} name={p.k} rate={p.rate} extra={`${p.n}台`} />) : <div className="empty">暂无厂站</div>}</Box>
      </Panel>
      <Panel title="数据备份" ext={d?.kpi.backupVisible && <span>近 30 次成功率 {fmt(d.kpi.backupRate, 1)}% · {fmt(d.kpi.backupGb, 1)} GB</span>} style={{ height: 380, flex: 'none' }} className="dp-nos">
        <Box s={ov}>{d => !d.kpi.backupVisible ? <div className="dp-lock"><i>⛨</i>数据备份为平台级运维信息<br />仅集团视角可见</div>
          : d.backups.length ? <div className="dp-list">{d.backups.slice(0, 6).map(b => <div key={b.id} className="dp-li">
            <div className="m"><b title={b.name}>{b.name}</b><span>{b.kind} · {b.target} · {tsLabel(b.at)} · 保留 {b.keepDays} 天</span></div>
            <div className="r" style={{ color: b.status === 'success' ? '#2ee6a6' : '#ff4d4f' }}>{fmt(b.sizeGb, 1)} GB<small>{b.status === 'success' ? `成功 · ${secLabel(b.seconds)}` : '失败'}</small></div>
          </div>)}</div> : <div className="empty">暂无备份记录</div>}</Box>
      </Panel>
    </div>
  </div>
}
