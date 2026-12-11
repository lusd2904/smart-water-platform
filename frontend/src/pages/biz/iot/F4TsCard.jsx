import React from 'react'
import { useLoad, Card, Tag, Loading, fmtT } from '../kit'
import { f4TsStatus } from './api_f4'
import './f4.css'

const nameOf = b => (b === 'tdengine' ? 'TDengine' : 'MySQL')

export default function F4TsCard() {
  const st = useLoad(() => f4TsStatus(), [])
  const d = st.data
  return <Card title="时序库" sub="当前后端、连通、写入与保留" ext={<Tag c="gray" title={d?.caliber || '演示口径，非考核'}>演示</Tag>}>
    {!d ? <Loading st={st} /> : <>
      <p className="f4-note">{d.note}</p>
      <div className="biz-desc">
        <div><dt>后端</dt><dd>{nameOf(d.backend)}{d.fallback && <Tag c="orange">已回退</Tag>}</dd></div>
        <div><dt>最近写入</dt><dd>{d.lastWriteAt ? fmtT(d.lastWriteAt, true) : '无'}</dd></div>
        <div><dt>写入延迟</dt><dd>{d.writeLagText || '--'}{d.writeLagSec != null ? `（${d.writeLagSec} 秒）` : ''}</dd></div>
        <div className="biz-full"><dt>延迟口径</dt><dd>{d.writeLagCaliber}</dd></div>
        <div className="biz-full"><dt>保留</dt><dd>
          {(d.retention || []).map(x => <div key={x.kind}>{x.kind}：{x.days} 天。{x.text}</div>)}
          <div>{d.retentionNote}</div>
        </dd></div>
        {d.fallbackReason && <div className="biz-full"><dt>回退原因</dt><dd>{d.fallbackReason}</dd></div>}
      </div>
    </>}
  </Card>
}
