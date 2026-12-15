// 农污关键站只读视频弹窗（R04）：优先播放 streamUrl；无视频流时用 2D Canvas 渲染孪生模拟画面（不新开 WebGL 上下文）
import React, { useEffect, useRef, useState } from 'react'
import { HudTag, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { ruralApi } from './api'

const pad = n => String(n).padStart(2, '0')
const fmtTs = t => { if (t == null) return '缺测'; const d = new Date(t); return Number.isNaN(d.getTime()) ? '缺测' : `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}` }

const qualityLabel = { good: '正常', stale: '已过期', missing: '缺测' }
function RuralMeta({ meta }) {
  const missing = !meta || meta.source == null || meta.source === 'missing' || meta.quality === 'missing'
  const quality = missing ? 'missing' : (meta.quality || 'missing')
  const labels = { measured: '实测', mqtt: '实测', estimated: '估算', simulated: '估算', seed: '种子', ext_seed: '种子', demo_feed: '种子', missing: '缺测' }
  const source = missing ? '缺测' : (labels[meta.source] || '缺测')
  const asOf = meta?.asOf ?? meta?.timestamp
  const timestamp = missing ? '缺测' : fmtTs(asOf)
  const demo = !missing && meta?.isDemo === true
  const label = qualityLabel[quality] || '质量未知'
  const text = [source, demo ? '演示' : '', quality === 'stale' ? label : '', 'asOf ' + timestamp].filter(Boolean).join(' · ')
  return <span className={'rr-meta ' + quality} title={text}>{text}</span>
}

function parseBBox(s) {
  try {
    const a = typeof s === 'string' ? JSON.parse(s) : s
    if (!Array.isArray(a) || a.length !== 4) return null
    return { x: a[0], y: a[1], w: a[2], h: a[3] }
  } catch { return null }
}

export default function RuralVideoPopup({ stationId, onClose }) {
  const res = useApi(() => stationId ? ruralApi.video(stationId) : Promise.resolve(null), [stationId])
  const cvs = useRef(null)
  const [vidErr, setVidErr] = useState(false)

  const st = res.data?.station
  const cam = res.data?.camera
  const events = res.data?.events || []
  const online = !!cam?.online
  const useVideo = online && !!cam?.streamUrl && !vidErr
  const sim = online && !useVideo

  useEffect(() => { setVidErr(false) }, [stationId, cam?.streamUrl])
  useEffect(() => {
    const k = e => { if (e.key === 'Escape') onClose?.() }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [onClose])

  // 2D Canvas 农污站监控模拟画面（池体/进水堰/液位波动）
  useEffect(() => {
    if (!sim || !cvs.current) return
    const ctx = cvs.current.getContext('2d')
    let raf = 0, t0 = performance.now()
    const draw = t => {
      raf = requestAnimationFrame(draw)
      if (document.hidden) return
      const w = 480, h = 270, dt = (t - t0) / 1000
      ctx.fillStyle = '#071426'
      ctx.fillRect(0, 0, w, h)
      // 地面与反应池轮廓
      ctx.strokeStyle = 'rgba(56,189,248,0.35)'
      ctx.lineWidth = 1.5
      ctx.strokeRect(44, 54, 392, 168)
      ctx.fillStyle = 'rgba(14,42,74,0.85)'
      ctx.fillRect(46, 56, 388, 164)
      // 水面波动
      ctx.beginPath()
      for (let x = 50; x <= 430; x += 6) {
        const y = 138 + Math.sin(x * 0.04 + dt * 2.2) * 4 + Math.cos(x * 0.02 - dt * 1.4) * 2
        if (x === 50) ctx.moveTo(x, y); else ctx.lineTo(x, y)
      }
      ctx.strokeStyle = '#2dd4bf'
      ctx.lineWidth = 2
      ctx.stroke()
      // 格栅/曝气区网格
      ctx.strokeStyle = 'rgba(148,195,240,0.12)'
      ctx.lineWidth = 1
      for (let gx = 120; gx < 420; gx += 75) {
        ctx.beginPath(); ctx.moveTo(gx, 56); ctx.lineTo(gx, 220); ctx.stroke()
      }
      ctx.fillStyle = '#94b2d0'
      ctx.font = '12px sans-serif'
      ctx.fillText('一体化生化池与出水堰监控视角（孪生模拟）', 56, 82)
    }
    raf = requestAnimationFrame(draw)
    return () => cancelAnimationFrame(raf)
  }, [sim, stationId])

  if (!stationId) return null
  const eventMeasured = e => e?.source === 'measured' && e?.isDemo !== true && e?.quality === 'good'
  const pendingBoxes = online ? events.filter(e => eventMeasured(e) && e.status === 'pending').map(e => ({ e, b: parseBBox(e.bbox) })).filter(x => x.b) : []

  return <div className="rr-vpop">
    <div className="rr-vpop-hd">
      <Icon n="video" s={16} c="var(--hud-primary)" />
      <b>{st ? `${st.name} · 关键站视频` : '加载视频通道…'}</b>
      {cam && <span className="num t-muted">{cam.code}</span>}
      {cam && <HudTag c={online ? 'green' : 'red'}>{online ? '在线' : '离线'}</HudTag>}
      {res.data?.dataMeta?.isDemo === true && <HudTag c="orange">演示数据</HudTag>}
      <span className="rr-x" onClick={onClose} title="关闭（Esc）"><Icon n="x" s={16} /></span>
    </div>
    <div className="rr-vpop-meta">视频通道 <RuralMeta meta={res.data?.dataMeta} /> · 演示画面与事件不代表现场实测</div>

    <div className="rr-vpop-view">
      {res.error && <div className="rr-vpop-off"><b>{res.error}</b></div>}
      {!res.error && !res.data && <div className="rr-vpop-off">正在读取视频通道…</div>}
      {!res.error && res.data && !cam && <div className="rr-vpop-off"><b>视频通道缺测</b><small><RuralMeta meta={res.data.dataMeta} /></small></div>}
      {cam && useVideo && <video key={cam.streamUrl} src={cam.streamUrl} autoPlay muted loop playsInline onError={() => setVidErr(true)} />}
      {cam && sim && <canvas ref={cvs} width={480} height={270} />}
      {cam && !online && <div className="rr-vpop-off"><b>通道离线</b><small>{cam.code} · 无信号回传</small></div>}
      {cam && online && <>
        <div className="rr-vpop-osd tl"><span className="num">{cam.code}</span><span>{st?.town || ''}</span></div>
        <div className="rr-vpop-osd tr">演示样本时间 <span className="num">{fmtTs(res.data?.dataMeta?.timestamp)}</span></div>
        {sim && <div className="rr-vpop-osd bl">模拟画面 · 未接入实时流</div>}
        {pendingBoxes.map(({ e, b }) => <div key={e.id} className="rr-vpop-box"
          style={{ left: `${b.x * 100}%`, top: `${b.y * 100}%`, width: `${b.w * 100}%`, height: `${b.h * 100}%` }}>
          <span>{e.kind} {(e.confidence * 100).toFixed(0)}%</span>
        </div>)}
      </>}
    </div>

    <div className="rr-vpop-ev">
      <div style={{ fontSize: 12, color: 'var(--hud-t2)', fontWeight: 600 }}>最近 10 条视频识别事件（满溢 / 运维离岗 / 闯入） · <RuralMeta meta={res.data?.eventMeta} /></div>
      {!events.length ? <div className="rr-hint">{res.data?.eventMeta?.quality === 'missing' ? '事件记录缺测' : res.data?.eventMeta?.quality === 'stale' ? '事件记录已过期' : '暂无异常识别事件'}</div> : events.map(ev => <div key={ev.id} style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 12 }}>
        <HudTag c={eventMeasured(ev) ? (ev.status === 'pending' ? 'orange' : 'gray') : 'gray'}>{eventMeasured(ev) ? ev.kind : ev.isDemo === true ? '演示事件 · ' + ev.kind : '事件缺测'}</HudTag>
        <RuralMeta meta={ev} />
        <span className="num t-muted">置信度 {(ev.confidence * 100).toFixed(0)}%</span>
        <span className="rr-sp" />
        <span className="num t-muted">{fmtTs(ev.occurredAt)}</span>
        <HudTag c={eventMeasured(ev) ? (ev.status === 'pending' ? 'red' : 'green') : 'gray'}>{eventMeasured(ev) ? (ev.status === 'pending' ? '待处置' : '已确认') : ev.isDemo === true ? '演示' : '缺测'}</HudTag>
      </div>)}
    </div>

    <div className="rr-vpop-ft">
      <span>只读视频监控 · 告警核实处置请至业务系统</span>
      <HudDeepLink to="/biz/work/alarms" params={{ kind: 'rural', stationId }} inline>去业务系统处置</HudDeepLink>
    </div>
  </div>
}
