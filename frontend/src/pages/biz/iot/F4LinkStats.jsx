import React from 'react'
import { useLoad, Card, Tag, Loading, Empty, Table } from '../kit'
import { f4LinkageStats } from './api_f4'
import './f4.css'

const pct = v => (v == null ? '--' : `${(Number(v) * 100).toFixed(1)}%`)

export default function F4LinkStats() {
  const st = useLoad(() => f4LinkageStats(), [])
  const d = st.data
  return <Card title="告警联动" sub="近 7 天能否带出视频和工单" ext={<Tag c="gray" title={d?.caliber || '演示口径，非考核'}>演示</Tag>}>
    {!d ? <Loading st={st} /> : <>
      <p className="f4-note">
        近 {d.days} 天 {d.alarmTotal} 条告警里，{d.matched} 条对上了联动规则。
        有视频通道的占 {pct(d.videoRate)}，已经有工单的占 {pct(d.workOrderRate)}。
        找不到通道的详情里写「无可用视频通道」，不编造摄像头。
      </p>
      <div className="f4-kpis">
        <div><b>{d.alarmTotal}</b><span>告警</span></div>
        <div><b>{d.matched}</b><span>命中规则</span></div>
        <div><b>{pct(d.videoRate)}</b><span>有视频通道</span></div>
        <div><b>{pct(d.workOrderRate)}</b><span>已转工单</span></div>
      </div>
      <p className="f4-note">{d.ruleCaliber} {d.videoCaliber} {d.workOrderCaliber}</p>
      {d.byRule?.length ? <Table rows={d.byRule} rowKey="ruleId" columns={[
        { k: 'name', t: '规则' },
        { k: 'code', t: '编码' },
        { k: 'level', t: '等级', num: true },
        { k: 'hits', t: '命中', num: true },
      ]} /> : <Empty text="近 7 天没有对上规则的告警" />}
    </>}
  </Card>
}
