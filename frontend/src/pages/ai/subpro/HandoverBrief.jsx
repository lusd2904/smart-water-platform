import React, { useState } from 'react'
import { HudDeepLink, HudTag } from '../../../components/hud'
import { handoverText } from './dutyState'

export default function HandoverBrief({ play, record, fields, organization, onChange, saveError }) {
  const [snapshot, setSnapshot] = useState(null)
  const [message, setMessage] = useState('')
  const source = JSON.stringify({ play, record, fields, organization })
  const stale = snapshot && snapshot.source !== source
  const generate = () => {
    const generatedAt = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' }).format(new Date())
    setSnapshot({ source, text: handoverText({ play, record, fields, organization, generatedAt }) })
    setMessage('已生成当前记录的交接草稿，请人工核对。')
  }
  const copy = async () => {
    try { await navigator.clipboard.writeText(snapshot.text); setMessage('简报已复制；未完成正式签收。') }
    catch { setMessage('无法访问剪贴板，请在简报框中选择并复制。') }
  }
  const download = () => {
    const url = URL.createObjectURL(new Blob([snapshot.text], { type: 'text/plain;charset=utf-8' }))
    const link = document.createElement('a')
    link.href = url; link.download = '值班交接简报.txt'; link.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
    setMessage('已导出简报；未完成正式签收。')
  }
  return <section className="subp-card subp-handover">
    <header className="subp-head"><div><span className="subp-kicker">SHIFT HANDOVER · LOCAL DRAFT</span><h2>跨班次值班交接简报</h2></div><HudTag c="amber">未签收</HudTag></header>
    <p className="subp-description">整理当前「{play.name}」的排查结果、异常线索和待核实项；交接前补齐责任人与后续动作。</p>
    <div className="subp-field-grid"><label className="subp-field"><span>交接班次</span><select value={fields.shift} onChange={e => onChange({ shift: e.target.value })}><option>夜班 → 早班</option><option>早班 → 中班</option><option>中班 → 夜班</option><option>临时交接</option></select></label>
      <label className="subp-field"><span>交班人</span><input value={fields.from} onChange={e => onChange({ from: e.target.value })} /></label></div>
    <label className="subp-field"><span>接班责任人</span><input value={fields.to} onChange={e => onChange({ to: e.target.value })} placeholder="明确接班责任人" /></label>
    <label className="subp-field"><span>已采取措施 / 未结工单</span><textarea rows={3} value={fields.actions} onChange={e => onChange({ actions: e.target.value })} placeholder="填写措施及工单编号；未执行请注明" /></label>
    <label className="subp-field"><span>下一次复核 / 报告</span><textarea rows={2} value={fields.followUp} onChange={e => onChange({ followUp: e.target.value })} placeholder="填写责任人、跟进动作和具体时间" /></label>
    <div className="subp-stop"><b>{saveError ? '本机存储不可用，请及时导出' : '当前账户与组织的本机草稿'}</b><span>记录保留在此浏览器。未自动读取实时告警、工单，也未发送或签收。</span></div>
    <div className="subp-handover-actions"><button type="button" className="subp-primary" onClick={generate}>{snapshot ? '重新生成简报' : '生成交接简报'}</button><button type="button" disabled={!snapshot || stale} onClick={copy}>复制</button><button type="button" disabled={!snapshot || stale} onClick={download}>导出 TXT</button></div>
    {stale && <div className="subp-stale" role="status">排查或交接内容已变化，请重新生成简报后复制 / 导出。</div>}
    <div className="subp-message" role="status">{message}</div>
    {snapshot ? <label className="subp-field"><span>简报预览 · {stale ? '待更新' : '待人工核对'}</span><textarea className="subp-brief" readOnly rows={11} value={snapshot.text} onFocus={e => e.target.select()} /></label> : <div className="subp-placeholder">尚未生成简报。未排查项将保留为待办，缺测项不会自动转为正常。</div>}
    <HudDeepLink inline to="/biz/work/alarms">核对最新告警与处置记录</HudDeepLink>
  </section>
}
