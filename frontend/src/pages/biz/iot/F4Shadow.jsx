import React from 'react'
import { useLoad, Card, Tag, Loading, Table, fmtT } from '../kit'
import { f4Shadow } from './api_f4'
import './f4.css'

const ACK = { acked: 'green', pending: 'orange', timeout: 'red' }
const show = v => (v == null || v === '' ? '--' : typeof v === 'object' ? JSON.stringify(v) : String(v))

export default function F4Shadow({ code }) {
  const st = useLoad(() => f4Shadow(code), [code])
  const d = st.data
  return <Card title="影子" sub="掉线仍看最后值和期望配置" style={{ marginTop: 12 }}>
    {!d ? <Loading st={st} /> : <>
      <p className="f4-note">{d.note}</p>
      <p className="f4-note">{d.receiptNote}</p>
      <div className="biz-desc">
        <div><dt>在线</dt><dd><Tag c={d.online ? 'green' : 'red'}>{d.online ? '在线' : '离线'}</Tag></dd></div>
        <div><dt>最后上线</dt><dd>{fmtT(d.lastSeen, true)}</dd></div>
        <div><dt>回执</dt><dd><Tag c={ACK[d.ack] || 'gray'}>{d.ackText || d.ack}</Tag></dd></div>
        <div><dt>版本</dt><dd>期望 {d.desiredVersion ?? '--'} · 上报 {d.cfgVersion == null ? '未带回执版本' : d.cfgVersion}</dd></div>
      </div>
      <Table rows={d.rows || []} rowKey="key" rowClass={r => (r.diff ? 'f4-diff' : '')} empty="还没有上报值或期望配置" columns={[
        { k: 'key', t: '项' },
        { k: 'reported', t: '上报值', r: r => show(r.reported) },
        { k: 'at', t: '上报时间', r: r => fmtT(r.at, true) },
        { k: 'desired', t: '期望', r: r => show(r.desired) },
        { k: 'diff', t: '差异', r: r => r.diff ? <span className="f4-hit">不一致</span> : <span className="f4-miss">一致或仅上报</span> },
      ]} />
    </>}
  </Card>
}
