import React from 'react'
import { useLoad, Tag, Btn, Loading, fmtN } from '../kit'
import { f4Linkage } from '../iot/api_f4'
import '../iot/f4.css'

const hit = (on, armed) => {
  if (!armed) return <span className="f4-miss">未设</span>
  return on ? <span className="f4-hit">命中</span> : <span className="f4-miss">未命中</span>
}
const num = v => (v == null ? '无' : fmtN(v, 3))

export function f4WoDraft(base, link) {
  const b = base || {}
  if (!link) return b
  const content = [link.action, link.team ? `责任班组：${link.team}` : '', b.content].filter(Boolean).join('\n')
  return { ...b, type: link.type || b.type, title: link.title || b.title, priority: link.level || b.priority, content }
}

export default function F4Linkage({ id, canCreate, onCreate }) {
  const st = useLoad(() => f4Linkage(id), [id])
  const d = st.data
  return <>
    <h4 className="bw-h4">联动 <Tag c="gray" title={d?.caliber || '演示口径，非考核'}>演示</Tag></h4>
    {!d ? <Loading st={st} /> : <>
      {!d.matched ? <p className="f4-note">这条告警没有对上联动规则，下面只给通用处置草稿。</p> : <>
        <div className="biz-desc">
          <div><dt>规则</dt><dd>{d.rule?.name}（{d.rule?.code}）</dd></div>
          <div><dt>等级 / 预置位</dt><dd>{d.rule?.level} / {d.rule?.preset}</dd></div>
          <div><dt>阈值</dt><dd>实际 {num(d.basis?.threshold?.actual)}，限值 {num(d.basis?.threshold?.limit)} {hit(d.basis?.threshold?.hit, d.basis?.threshold?.armed)}</dd></div>
          <div><dt>变化率</dt><dd>实际 {num(d.basis?.rate?.actual)}，限值 {num(d.basis?.rate?.limit)} {hit(d.basis?.rate?.hit, d.basis?.rate?.armed)}</dd></div>
          <div><dt>持续</dt><dd>{d.basis?.sustain?.actualMin ?? 0} 分钟 / 要求 {d.basis?.sustain?.needMin ?? 0} 分钟 {hit(d.basis?.sustain?.hit, d.basis?.sustain?.armed)}</dd></div>
          <div><dt>曲线</dt><dd>{d.basis?.hasSamples ? `${d.basis.seriesFrom} ${d.basis.seriesN} 点` : '没有已有曲线，实际值留空'}</dd></div>
        </div>
        <p className="f4-note">{d.basis?.threshold?.text} {d.basis?.rate?.text} {d.basis?.sustain?.text}</p>
      </>}
      <h4 className="bw-h4">视频通道</h4>
      {d.video?.available
        ? <div>同厂通道 {d.video.name || d.video.iotCode}（{d.video.iotCode}），预置位 {d.video.preset}，{d.video.online ? '在线' : '离线'}。<Tag c="blue">预置位 {d.video.preset}</Tag></div>
        : <div>{d.video?.text}{d.video?.preset ? `。规则预置位 ${d.video.preset}，当前没有通道。` : ''}</div>}
      <h4 className="bw-h4">工单建议 <span className="biz-muted">只是草稿，点按钮才走原来的建单</span></h4>
      <div className="biz-desc">
        <div className="biz-full"><dt>标题</dt><dd>{d.draft?.title}</dd></div>
        <div><dt>类型</dt><dd>{d.draft?.type}</dd></div>
        <div><dt>等级</dt><dd>{d.draft?.levelName || d.draft?.level}</dd></div>
        <div><dt>责任班组</dt><dd>{d.draft?.team}</dd></div>
        <div className="biz-full"><dt>建议处置</dt><dd style={{ whiteSpace: 'pre-wrap' }}>{d.draft?.action}</dd></div>
      </div>
      <div style={{ marginTop: 8 }}>
        <Btn sm kind="pri" disabled={!canCreate} title={canCreate ? '' : '当前账号不能建单，建议只展示'}
          onClick={() => canCreate && onCreate?.(d.draft)}>按建议建单</Btn>
      </div>
    </>}
  </>
}
