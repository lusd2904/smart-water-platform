// 防汛启动单确认、撤销与解除统一在业务系统办理（走 /api/biz/safety/flood/* 代理并记录审计）。
import React from 'react'
import { biz, useLoad, useAct, useBiz, Card, Stat, Tag, Btn, Loading, Table, fmtT } from './kit'

const STATUS = {
  draft: ['orange', '待确认'],
  confirmed: ['red', '已启动'],
  cancelled: ['gray', '已撤销'],
  closed: ['green', '已解除'],
}
const NEXT = {
  draft: [['confirmed', '确认启动', 'pri'], ['cancelled', '撤销', 'soft']],
  confirmed: [['closed', '解除预案', 'soft']],
}
const ts = value => value ? fmtT(value) : '--'
const LEVEL = { 1: 'Ⅰ级', 2: 'Ⅱ级', 3: 'Ⅲ级', 4: 'Ⅳ级' }

export default function FloodLaunchOps() {
  const list = useLoad(() => biz.get('/safety/flood/launches'), [])
  const [run, busy] = useAct()
  const { can } = useBiz()
  const rows = list.data || []
  const counts = rows.reduce((out, item) => { out[item.status] = (out[item.status] || 0) + 1; return out }, {})
  const allowed = can('safety.flood.edit')
  const move = (item, status, label) => {
    if (!allowed || busy || list.loading || list.error || !NEXT[item.status]?.some(([next]) => next === status)) return
    run(() => biz.post(`/safety/flood/launches/${encodeURIComponent(item.batch)}/status`, { status }), item.batch + ' · ' + label + '完成')
      .then(ok => ok && list.reload())
  }
  const actions = item => (NEXT[item.status] || []).filter(() => allowed)

  return <>
    <div className="biz-stats">
      <Stat k="启动单总数" v={list.data ? rows.length : null} unit="单" />
      <Stat k="待确认" v={list.data ? counts.draft || 0 : null} unit="单" color={counts.draft ? '#d97706' : undefined} />
      <Stat k="已启动" v={list.data ? counts.confirmed || 0 : null} unit="单" color={counts.confirmed ? '#dc2626' : undefined} />
      <Stat k="已解除 / 撤销" v={list.data ? (counts.closed || 0) + (counts.cancelled || 0) : null} unit="单" />
    </div>
    {list.data && list.error && <div className="biz-alert biz-err">刷新失败：{list.error}，请刷新后办理。</div>}
    <Card flush title="防汛预案启动单" sub="确认、撤销与解除（最近20批）" ext={<Btn sm loading={list.loading} disabled={busy} onClick={list.reload}>刷新</Btn>}>
      {!list.data ? <Loading st={list} /> : <Table rows={rows} rowKey="batch" columns={[
        { k: 'batch', t: '启动单号', w: 165 },
        { k: 'level', t: '响应级别', w: 110, r: item => LEVEL[item.level] || item.level },
        { k: 'status', t: '状态', w: 100, r: item => <Tag c={STATUS[item.status]?.[0] || 'gray'}>{STATUS[item.status]?.[1] || item.status}</Tag> },
        { k: 'issuer', t: '发起人', w: 110 },
        { k: 'createdAt', t: '生成时间', w: 160, r: item => ts(item.createdAt) },
        { k: 'reason', t: '建议依据', r: item => item.reason || '--' },
        { k: 'op', t: '办理', w: 200, r: item => <span style={{ display: 'flex', gap: 6 }} onClick={event => event.stopPropagation()}>
          {actions(item).map(([status, label, kind]) => <Btn key={status} sm kind={kind} disabled={busy || list.loading || !!list.error} onClick={() => move(item, status, label)}>{label}</Btn>)}
        </span> },
      ]} empty="暂无防汛启动单" />}
    </Card>
    {!allowed && <div className="biz-alert biz-warn" style={{ marginTop: 12 }}>办理需要 safety.flood.edit 权限。</div>}
    <div className="biz-muted" style={{ marginTop: 8 }}>驾驶舱生成待办；所有启动状态变更在此办理。</div>
  </>
}
