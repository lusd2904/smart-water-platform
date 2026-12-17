import React, { useEffect, useMemo, useState } from 'react'
import { oapi, tsFmt, useOpen } from '../api'

const lastMonth = () => {
  const date = new Date()
  date.setDate(1)
  date.setMonth(date.getMonth() - 1)
  return `${date.getFullYear()} 年 ${date.getMonth() + 1} 月`
}

const fmtMeasure = (val, maxDigits = 2) => {
  if (val == null || val === '') return null
  const n = Number(val)
  if (!Number.isFinite(n)) return null
  return Number.isInteger(n) ? String(n) : n.toFixed(maxDigits).replace(/\.?0+$/, '')
}

const fmtFileSize = bytes => {
  const n = Number(bytes)
  if (!Number.isFinite(n) || n <= 0) return '0 KB'
  if (n >= 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`
  return `${Math.max(1, Math.round(n / 1024))} KB`
}

const WATER_METRICS = [
  {
    key: 'turbidityFactory',
    name: '出厂水浊度',
    limitText: '≤ 1',
    unit: 'NTU',
    digits: 2,
    check: v => v <= 1,
    pct: v => Math.min(100, Math.max(6, (v / 1) * 100)),
  },
  {
    key: 'freeClFactory',
    name: '出厂水游离氯（接触 30 分钟后）',
    limitText: '0.3–2',
    unit: 'mg/L',
    digits: 2,
    check: v => v >= 0.3 && v <= 2,
    pct: v => Math.min(100, Math.max(6, (v / 2) * 100)),
  },
  {
    key: 'turbidityTap',
    name: '末梢水浊度',
    limitText: '≤ 1',
    unit: 'NTU',
    digits: 2,
    check: v => v <= 1,
    pct: v => Math.min(100, Math.max(6, (v / 1) * 100)),
  },
  {
    key: 'freeClTap',
    name: '末梢水游离氯',
    limitText: '≥ 0.05',
    unit: 'mg/L',
    digits: 2,
    check: v => v >= 0.05,
    pct: v => Math.min(100, Math.max(8, Math.min(v / 0.5, 1) * 100)),
  },
  {
    key: 'bacteriaCfu',
    name: '菌落总数',
    limitText: '≤ 100',
    unit: 'CFU/mL',
    digits: 0,
    check: v => v <= 100,
    pct: v => Math.min(100, Math.max(6, (v / 100) * 100)),
  },
]

export function DrinkingWaterReport() {
  const period = useMemo(lastMonth, [])
  const st = useOpen(() => oapi.drinkingWater(), [])
  const list = Array.isArray(st.data?.list) ? st.data.list : []
  const [activeKey, setActiveKey] = useState('')
  const cur = useMemo(() => {
    if (!list.length) return null
    return list.find(item => String(item.id ?? item.plantName) === activeKey) || list[0]
  }, [list, activeKey])

  if (st.error || !cur) {
    return <article className="open-card open-public-board" aria-labelledby="open-water-monthly-title">
      <div className="open-card-h"><h2 id="open-water-monthly-title">出厂 / 末梢水质月报</h2><span className="open-tag blue">{period} 公示周期</span></div>
      <p className="open-public-intro">生活饮用水指标对照 GB 5749-2022；限值须结合采样点及消毒方式理解。</p>
      <div className="open-water-indicators">{WATER_METRICS.map(m => <div className="open-water-indicator" key={m.key}>
        <span>{m.name}</span><b>{m.limitText}<small> {m.unit}</small></b><i>本期实测：待水务部门发布</i>
      </div>)}</div>
      <div className="open-note warn open-board-note">
        {st.loading ? '正在同步供水厂站生活饮用水月报数据…' : '本门户尚未接入或暂未发布本期生活饮用水出厂及管网末梢月度检测结果，故不展示推算或替代数值。'}
      </div>
      <div className="open-public-source">标准来源：GB 5749-2022《生活饮用水卫生标准》；月报数据来源：供水单位检测与发布，当前未接入。</div>
    </article>
  }

  const showPeriod = cur.period || st.data?.period || period
  const passRate = fmtMeasure(cur.passRatePct, 1)
  const passOk = cur.passRatePct == null || Number(cur.passRatePct) >= 100

  return <article className="open-card open-public-board" aria-labelledby="open-water-monthly-title">
    <div className="open-card-h">
      <h2 id="open-water-monthly-title">出厂 / 末梢水质月报</h2>
      <span className="open-tag blue open-num">{showPeriod} 公示</span>
      {passRate != null && <span className={'open-tag ' + (passOk ? 'green' : 'orange')}>综合合格率 {passRate}%</span>}
    </div>
    <p className="open-public-intro">生活饮用水指标对照 {st.data?.standard || 'GB 5749-2022'}；限值须结合采样点及消毒方式理解。</p>
    <div className="open-water-plants" role="tablist" aria-label="供水厂站切换">
      {list.map(item => {
        const key = String(item.id ?? item.plantName)
        const on = String(cur.id ?? cur.plantName) === key
        return <button key={key} type="button" role="tab" aria-selected={on} className={'open-water-pill' + (on ? ' on' : '')}
          onClick={() => setActiveKey(key)}>{item.plantName || '供水厂站'}</button>
      })}
    </div>
    <div className="open-water-indicators">
      {WATER_METRICS.map(m => {
        const raw = cur[m.key]
        const text = fmtMeasure(raw, m.digits)
        const num = text != null ? Number(raw) : null
        const ok = num != null ? m.check(num) : null
        const barPct = num != null ? m.pct(num) : 0
        return <div key={m.key} className={'open-water-indicator' + (num == null ? ' na' : ok ? ' ok' : ' bad')}>
          <span>{m.name}</span>
          <span className={'open-tag ' + (num == null ? 'gray' : ok ? 'green' : 'red')}>{num == null ? '暂无' : ok ? '合格' : '异常'}</span>
          <div className="open-water-val open-num">
            {text != null ? <>{text}<small> {m.unit}</small></> : <span className="open-muted" style={{ fontSize: 13 }}>暂无实测</span>}
            <span className="open-water-lim">限值 {m.limitText} {m.unit}</span>
          </div>
          <div className="open-water-bar"><i style={{ width: `${barPct}%` }} /></div>
        </div>
      })}
    </div>
    <div className="open-water-meta">
      <span>检测样本：<b className="open-num">{cur.sampleCount ?? '--'}</b> 份</span>
      <span>综合合格率：<b className="open-num">{passRate != null ? `${passRate}%` : '--'}</b></span>
      {cur.coliformText && <span>总大肠菌群：<b>{cur.coliformText}</b></span>}
    </div>
    <div className="open-public-source">
      检测单位：{cur.labName || '属地供水单位水质检测中心'}
      {cur.publishedAt ? ` · 发布时间 ${tsFmt(cur.publishedAt)}` : ''} · 依据 {st.data?.standard || 'GB 5749-2022'}
    </div>
  </article>
}

function noticeBadge(notice) {
  const s = String(notice?.status || '').toLowerCase()
  const k = String(notice?.kind || '').toLowerCase()
  if (s === 'restored' || s === 'resolved' || s === 'done' || s === 'completed' || s.includes('恢复')) {
    return { color: 'green', text: '已恢复通水', restored: true }
  }
  if (k === 'repair' || k === 'emergency' || k === 'urgent' || k.includes('抢修') || s === 'repairing') {
    return { color: 'red', text: '突发抢修', restored: false }
  }
  return { color: 'orange', text: '计划停水', restored: false }
}

export function ServiceNoticeBoard() {
  const st = useOpen(() => oapi.notices(), [])
  const list = Array.isArray(st.data?.list) ? st.data.list : []

  if (st.error || !list.length) {
    return <article className="open-card open-public-board" aria-labelledby="open-service-notices-title">
      <div className="open-card-h"><h2 id="open-service-notices-title">计划停水与管网抢修</h2><span className="open-tag orange">片区公告</span></div>
      <p className="open-public-intro">查看影响区域、开始与预计恢复时间，以及现场抢修进展。</p>
      <div className="open-notice-empty"><span aria-hidden="true">◷</span><b>公告信息暂未接入</b>
        <p>{st.loading ? '正在获取最新停水与抢修公告…' : '当前暂无已发布的停水或抢修公告数据；此处不代表当前没有相关作业。'}</p></div>
      <div className="open-public-source">信息来源：供水调度与管网养护公告；请以属地供水单位发布为准。</div>
    </article>
  }

  return <article className="open-card open-public-board" aria-labelledby="open-service-notices-title">
    <div className="open-card-h">
      <h2 id="open-service-notices-title">计划停水与管网抢修</h2>
      <span className="open-tag orange open-num">共 {list.length} 条公告</span>
    </div>
    <p className="open-public-intro">查看影响区域、起止与预计恢复时间、临时供水保障措施与抢修进展。</p>
    <div className="open-notice-list">
      {list.map(n => {
        const badge = noticeBadge(n)
        return <div key={n.id || n.code || n.title} className="open-notice-item">
          <div className="open-notice-head">
            <span className={'open-tag ' + badge.color}>{badge.text}</span>
            <b title={n.title}>{n.title}</b>
            {n.code && <span className="open-notice-code open-num">{n.code}</span>}
          </div>
          <div className="open-notice-meta">
            <div><span>影响片区</span><b>{n.areas || '--'}</b></div>
            <div><span>起止时间</span><b className="open-num">
              {tsFmt(n.startAt)} ~ {badge.restored && n.actualEndAt ? `${tsFmt(n.actualEndAt)}（已恢复）` : `${tsFmt(n.estimatedEndAt)}（预计）`}
            </b></div>
            {n.waterGuarantee && <div><span>供水保障</span><b>{n.waterGuarantee}</b></div>}
            {n.hotline && <div><span>服务热线</span><b className="open-num">{n.hotline}</b></div>}
          </div>
        </div>
      })}
    </div>
    <div className="open-public-source">信息来源：供水调度与管网养护公告；请以属地供水单位发布为准。</div>
  </article>
}

export function OpenDayGuide() {
  return <div className="open-note open-visit-guide">
    <b>水厂环保开放日预约指引</b>：在下方选择报名中的场次，查看集合地址与名额后填写姓名、手机号和人数；提交后保存预约号，并凭预约号及手机号后 4 位查询审核结果。请按场次说明携带证件并遵守现场安全要求。
  </div>
}

const INCIDENTS = [
  { label: '道路或小区积水', category: '排水不畅' },
  { label: '井盖缺失或移位', category: '井盖缺失' },
  { label: '管网漏水或破损', category: '管网破损' },
]

export function SnapPhotoFields({ category, categories, onCategory, files, onFiles }) {
  const [previews, setPreviews] = useState([])
  const [photoTip, setPhotoTip] = useState('')

  useEffect(() => {
    const items = (files || []).map((file, idx) => ({
      key: `${file.name}-${file.size}-${file.lastModified}-${idx}`,
      url: URL.createObjectURL(file),
      name: file.name || `照片 ${idx + 1}`,
      sizeText: fmtFileSize(file.size),
    }))
    setPreviews(items)
    return () => items.forEach(item => URL.revokeObjectURL(item.url))
  }, [files])

  const pickIncident = event => {
    const incident = INCIDENTS.find(item => item.label === event.target.value)
    if (incident && categories.some(item => item.name === incident.category)) onCategory(incident.category)
  }

  const pickPhotos = event => {
    const added = Array.from(event.target.files || []).filter(file => file.type.startsWith('image/'))
    event.target.value = ''
    if (!added.length) return
    const merged = [...(files || []), ...added]
    if (merged.length > 3) {
      setPhotoTip('最多选择 3 张现场照片，已为您保留前 3 张')
    } else {
      setPhotoTip('')
    }
    onFiles(merged.slice(0, 3))
  }

  const removeAt = index => {
    setPhotoTip('')
    onFiles((files || []).filter((_, i) => i !== index))
  }

  return <div className="open-fr full open-snap-fields">
    <label htmlFor="open-snap-kind">市民随手拍 · 上报分类</label>
    <select id="open-snap-kind" className="open-ipt" defaultValue="" onChange={pickIncident}>
      <option value="">选择现场问题，自动匹配受理类别</option>
      {INCIDENTS.map(item => <option key={item.label} value={item.label}>{item.label}（{item.category}）</option>)}
    </select>
    {category && <span className="h">当前受理类别：{category}</span>}
    <label htmlFor="open-snap-photos">现场照片（已选 {files.length} / 3 张）</label>
    <input id="open-snap-photos" className="open-ipt open-snap-input" type="file" accept="image/*" multiple onChange={pickPhotos} />
    {photoTip && <span className="open-err" style={{ fontSize: 12 }}>{photoTip}</span>}
    {previews.length > 0 && <div className="open-snap-previews">
      {previews.map((item, index) => <div key={item.key} className="open-snap-item">
        <img src={item.url} alt={`现场照片 ${index + 1}`} />
        <button type="button" className="open-snap-del" aria-label={`移除照片 ${index + 1}`} title="移除" onClick={() => removeAt(index)}>×</button>
        <span className="open-snap-size open-num">{item.sizeText}</span>
      </div>)}
    </div>}
    <span className="h">支持选择最多 3 张现场照片；提交投诉成功后将自动压缩（长边 ≤ 960px）并随受理编号与手机号后 4 位上传至受理档案。</span>
  </div>
}
