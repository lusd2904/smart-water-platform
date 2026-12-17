// 泵站单站组态图(B01)、调蓄池工况(B02)与环境安防(X40)
import React from 'react'
import { fmt } from '../../../components/ui'
import { HudKv, HudTag, Icon } from '../../../components/hud'
import { PUMP_KIND, PUMP_STATUS, pumpTag } from '../common'

const STOR_TAG = { standby: ['gray', '待命蓄空'], filling: ['cyan', '进水蓄存'], flushing: ['amber', '冲洗清淤'], emptying: ['green', '雨后放空'], full: ['red', '满容警戒'] }

export default function ScadaDiagram({ sel, scada, gasPoint, onOpenVideo, onCreateDraft, draftBusy }) {
  if (!sel) return <div className="hud-empty">请在地图或列表中选择泵站/调蓄池</div>

  const fb = scada?.forebay || {}
  const st = scada?.station || sel
  const env = scada?.env || {}
  const pumps = scada?.pumps || []
  const stor = scada?.storage
  const levelM = fb.levelM ?? st.level
  const alertM = fb.alertM ?? st.alertLevelM ?? st.alertLevel ?? st.warnLevel
  const highAlertM = fb.highAlertM ?? st.highAlertM ?? (alertM != null ? alertM * 1.15 : null)
  const lvPct = levelM == null || highAlertM == null ? 0 : Math.max(0, Math.min(100, levelM / Math.max(0.1, highAlertM) * 100))
  const alertPct = alertM == null || highAlertM == null ? 0 : Math.max(0, Math.min(100, alertM / Math.max(0.1, highAlertM) * 100))
  const isStorage = st.kind === 'storage' && stor
  const runningPumps = pumps.length ? pumps.filter(p => p.status === 'running').length : st.runningPumps
  const totalPumps = pumps.length || st.pumpCount
  const measuredFlow = fb.instFlowM3h ?? st.instFlowM3h ?? st.flowM3h
  const designFlow = st.designFlowM3h ?? (st.kind !== 'storage' ? st.capacity : null)

  return <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
    <div className="dr-pump-overview">
      <div className="dr-pump-overview-head">{pumpTag(st.status)}<span className="drh-hint">{scada ? '单站实时工况' : '站点台账概要 · 实时 SCADA 加载中'}</span></div>
      <div className="dr-pump-level">
        <div className="dr-pump-level-label"><span>{isStorage ? '池内液位' : '前池液位'} <b>{fmt(levelM, 2)} m</b></span><span>启泵 {fmt(fb.startLevelM ?? st.startLevelM, 2)} m · 警戒 {fmt(alertM, 2)} m</span></div>
        <div className="dr-pump-level-track"><i style={{ width: `${lvPct}%` }} /><b style={{ left: `${alertPct}%` }} title="警戒液位" /></div>
      </div>
      <div className="dr-pump-overview-metrics">
        <span>运行泵 <b>{runningPumps == null ? '暂无' : `${runningPumps}/${totalPumps ?? '—'} 台`}</b></span>
        <span>流量 <b>{fmt(measuredFlow, 0)} / {fmt(designFlow, 0)} m³/h</b></span>
        <span>H₂S <b>{gasPoint ? `${fmt(gasPoint.last, 1)} ppm` : '未接入'}</b></span>
        <span>水浸 <b>{env.floodAlarm == null ? '未接入' : env.floodAlarm ? '告警' : '正常'}</b></span>
        <span>门禁 <b>{env.doorStatus == null ? '未接入' : ({ closed: '关闭', open: '开启', alarm: '异常' }[env.doorStatus] || '正常')}</b></span>
      </div>
    </div>
    <div className="drh-bar" style={{ marginBottom: 0 }}>
      {pumpTag(st.status)}
      <HudTag c="cyan">{PUMP_KIND[st.kind] || st.kind}</HudTag>
      {fb.modeName && <HudTag c="gray">{fb.modeName}</HudTag>}
      <span className="drh-sp" />
      <button className="hud-btn ghost sm" onClick={() => onOpenVideo?.({
        title: `${st.name} · 站内安防视频`, code: env.cameraCode, online: env.cameraOnline,
        metrics: `温度 ${fmt(env.tempC, 1)}℃ · 湿度 ${fmt(env.humidityPct, 0)}% · 门禁 ${env.doorStatus || 'closed'} · 水淹 ${env.floodAlarm ? '告警' : '正常'}`,
      })}><Icon n="video" s={12} />视频</button>
      <button className="hud-btn sm" disabled={draftBusy} onClick={() => onCreateDraft?.(st, fb)}>
        <Icon n="dispatch" s={12} />{draftBusy ? '提交中…' : '调度草稿'}
      </button>
    </div>

    {/* B01 组态 SVG（只读态势：进水闸门 -> 前池液位 -> 泵组电流/频率/流量 -> 出水闸门） */}
    <div className="dr2-scada">
      <svg viewBox="0 0 380 116" style={{ width: '100%', height: 112, display: 'block' }}>
        {/* 进水管与进水闸门 */}
        <path d="M8 58 H74" stroke="#2fb4ff" strokeWidth="6" strokeLinecap="round" opacity="0.6" />
        <rect x="30" y="34" width="18" height="48" rx="3" fill="#0b1f3b" stroke="#38bdf8" strokeWidth="1.2" />
        <text x="39" y="28" textAnchor="middle" fill="#9cc9f0" fontSize="9">进水闸 {fmt(fb.gateInPct, 0)}%</text>
        <rect x="33" y={78 - (fb.gateInPct || 50) * 0.36} width="12" height="10" rx="1.5" fill="#38bdf8" />

        {/* 前池/调蓄池池体 */}
        <rect x="74" y="24" width="76" height="72" rx="4" fill="#041022" stroke="#2fb4ff" strokeWidth="1.2" />
        <rect x="76" y={94 - lvPct * 0.66} width="72" height={lvPct * 0.66} rx="2" fill={levelM != null && alertM != null && levelM >= alertM ? 'rgba(255,77,79,.45)' : 'rgba(47,180,255,.38)'} />
        {/* 警戒水位虚线 */}
        <line x1="74" y1={94 - alertPct * 0.66} x2="150" y2={94 - alertPct * 0.66} stroke="#ff4d4f" strokeWidth="1" strokeDasharray="3 2" />
        <text x="112" y="18" textAnchor="middle" fill="#9cc9f0" fontSize="9">{isStorage ? '池内水位' : '前池液位'} {fmt(levelM, 2)}m</text>
        <text x="112" y="64" textAnchor="middle" fill="#e7f6ff" fontSize="11" fontWeight="700">{isStorage ? `${fmt(stor.fillRatePct, 0)}%` : `警 ${fmt(alertM, 1)}m`}</text>

        {/* 集水管到并联泵组 */}
        <path d="M150 58 H172" stroke="#2fb4ff" strokeWidth="4" opacity="0.7" />
        <path d="M172 22 V94" stroke="#2fb4ff" strokeWidth="3" opacity="0.6" />
        {(pumps.slice(0, 4).length ? pumps.slice(0, 4) : [{ seq: 1, status: st.status, currentA: 0, freqHz: 0 }]).map((p, idx) => {
          const y = 26 + idx * 22
          const c = p.status === 'running' ? '#2ee6a6' : p.status === 'fault' ? '#ff4d4f' : '#64748b'
          return <g key={p.id || idx}>
            <path d={`M172 ${y} H296`} stroke={c} strokeWidth="2" opacity={p.status === 'running' ? 0.9 : 0.4} />
            <circle cx="204" cy={y} r="7.5" fill="#061428" stroke={c} strokeWidth="1.8" />
            <text x="204" y={y + 3} textAnchor="middle" fill="#e7f6ff" fontSize="8" fontWeight="700">#{p.seq || idx + 1}</text>
            <text x="218" y={y + 3} fill={c} fontSize="9">
              {p.status === 'running' ? `${fmt(p.currentA, 0)}A · ${fmt(p.freqHz, 1)}Hz` : (PUMP_STATUS[p.status] || p.status)}
            </text>
          </g>
        })}

        {/* 出水总管与出水闸门 */}
        <path d="M296 22 V94" stroke="#2ee6a6" strokeWidth="3" opacity="0.6" />
        <path d="M296 58 H372" stroke="#2ee6a6" strokeWidth="6" strokeLinecap="round" opacity="0.75" />
        <rect x="320" y="34" width="18" height="48" rx="3" fill="#0b1f3b" stroke="#2ee6a6" strokeWidth="1.2" />
        <text x="330" y="28" textAnchor="middle" fill="#9cc9f0" fontSize="9">出水闸 {fmt(fb.gateOutPct, 0)}%</text>
        <text x="336" y="102" textAnchor="middle" fill="#2ee6a6" fontSize="10" fontWeight="700">{fmt(fb.instFlowM3h, 0)} m³/h</text>
      </svg>
    </div>

    {/* B02 调蓄池专有工况块 */}
    {isStorage && <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <div className="drh-bar" style={{ marginBottom: 0 }}>
        <HudTag c={(STOR_TAG[stor.state] || ['cyan'])[0]}>{(STOR_TAG[stor.state] || ['', stor.stateLabel])[1]}</HudTag>
        <span className="drh-hint">有效容积 {fmt(stor.capacityM3, 0)} m³ · 可用率 <b className="num t-ok">{fmt(stor.availRatePct, 0)}%</b></span>
      </div>
      <HudKv cols={4} items={[
        { k: '当前蓄量', v: stor.currentVolM3, unit: 'm³', n: 0 },
        { k: '可用空间', v: stor.availVolM3, unit: 'm³', n: 0, color: 'var(--hud-ok)' },
        { k: '进水流量', v: stor.inFlowM3h, unit: 'm³/h', n: 0 },
        { k: '出水/放空', v: stor.outFlowM3h, unit: 'm³/h', n: 0 },
      ]} />
    </div>}

    {/* X40 泵站环境量与安防 */}
    <div className="dr2-env">
      <span className="dr2-env-item"><Icon n="thermo" s={12} c="var(--hud-primary)" />{fmt(env.tempC, 1)}℃ / {fmt(env.humidityPct, 0)}%</span>
      <span className={'dr2-env-item' + (env.floodAlarm ? ' alarm' : '')}><Icon n="drop" s={12} />水淹：{env.floodAlarm ? '告警' : '正常'}</span>
      <span className={'dr2-env-item' + (env.smokeAlarm ? ' alarm' : '')}><Icon n="alert" s={12} />烟感：{env.smokeAlarm ? '告警' : '正常'}</span>
      <span className="dr2-env-item"><Icon n="wind" s={12} />风机：{env.fanOn ? '开启' : '待机'}</span>
      <span className={'dr2-env-item' + (env.doorStatus === 'alarm' ? ' alarm' : '')}><Icon n="lock" s={12} />门禁：{{ closed: '关闭', open: '开启', alarm: '异常入侵' }[env.doorStatus] || '正常'}</span>
    </div>
  </div>
}
