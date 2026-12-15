import React, { useEffect, useMemo, useState } from 'react'

const lastMonth = () => {
  const date = new Date()
  date.setDate(1)
  date.setMonth(date.getMonth() - 1)
  return `${date.getFullYear()} 年 ${date.getMonth() + 1} 月`
}

export function DrinkingWaterReport() {
  const period = useMemo(lastMonth, [])
  const measures = [
    ['出厂水浊度', '≤ 1', 'NTU'],
    ['出厂水游离氯（接触 30 分钟后）', '0.3–2', 'mg/L'],
    ['末梢水浊度', '≤ 1', 'NTU'],
    ['末梢水游离氯', '≥ 0.05', 'mg/L'],
    ['菌落总数', '≤ 100', 'CFU/mL'],
  ]
  return <article className="open-card open-public-board" aria-labelledby="open-water-monthly-title">
    <div className="open-card-h"><h2 id="open-water-monthly-title">出厂 / 末梢水质月报</h2><span className="open-tag blue">{period} 公示周期</span></div>
    <p className="open-public-intro">生活饮用水指标对照 GB 5749-2022；限值须结合采样点及消毒方式理解。</p>
    <div className="open-water-indicators">{measures.map(([name, limit, unit]) => <div className="open-water-indicator" key={name}>
      <span>{name}</span><b>{limit}<small> {unit}</small></b><i>本期实测：待水务部门发布</i>
    </div>)}</div>
    <div className="open-note warn open-board-note">本门户现有水质接口提供污水处理出水数据，尚未接入生活饮用水出厂及管网末梢月度检测结果，故不展示推算或替代数值。</div>
    <div className="open-public-source">标准来源：GB 5749-2022《生活饮用水卫生标准》；月报数据来源：供水单位检测与发布，当前未接入。</div>
  </article>
}

export function ServiceNoticeBoard() {
  return <article className="open-card open-public-board" aria-labelledby="open-service-notices-title">
    <div className="open-card-h"><h2 id="open-service-notices-title">计划停水与管网抢修</h2><span className="open-tag orange">片区公告</span></div>
    <p className="open-public-intro">查看影响区域、开始与预计恢复时间，以及现场抢修进展。</p>
    <div className="open-notice-empty"><span aria-hidden="true">◷</span><b>公告信息暂未接入</b><p>现有公众开放接口没有停水或抢修公告数据；此处不代表当前没有相关作业。</p></div>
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
  useEffect(() => {
    const urls = files.map(file => URL.createObjectURL(file))
    setPreviews(urls)
    return () => urls.forEach(URL.revokeObjectURL)
  }, [files])

  const pickIncident = event => {
    const incident = INCIDENTS.find(item => item.label === event.target.value)
    if (incident && categories.some(item => item.name === incident.category)) onCategory(incident.category)
  }
  const pickPhotos = event => {
    const selected = Array.from(event.target.files || []).filter(file => file.type.startsWith('image/')).slice(0, 3)
    onFiles(selected)
    event.target.value = ''
  }

  return <div className="open-fr full open-snap-fields">
    <label htmlFor="open-snap-kind">市民随手拍 · 上报分类</label>
    <select id="open-snap-kind" className="open-ipt" defaultValue="" onChange={pickIncident}>
      <option value="">选择现场问题，自动匹配受理类别</option>
      {INCIDENTS.map(item => <option key={item.label} value={item.label}>{item.label}（{item.category}）</option>)}
    </select>
    {category && <span className="h">当前受理类别：{category}</span>}
    <label htmlFor="open-snap-photos">现场照片（最多 3 张）</label>
    <input id="open-snap-photos" className="open-ipt open-snap-input" type="file" accept="image/*" multiple onChange={pickPhotos} />
    {previews.length > 0 && <div className="open-snap-previews">{previews.map((url, index) => <img key={url} src={url} alt={`现场照片 ${index + 1}`} />)}</div>}
    <span className="h">当前投诉接口只接收文字和问题分类；照片仅在本机预览，不会上传或附在受理记录中。请在文字描述中写明现场情况与具体位置。</span>
  </div>
}
