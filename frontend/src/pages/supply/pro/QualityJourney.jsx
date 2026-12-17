import { T29supfChart as Chart, T29supfMeta } from '../t29supf-ui'
import React, { useMemo } from 'react'
import { Link } from 'react-router-dom'
import { fmt } from '../../../components/ui'
import { number, stageStatistics } from './engineering'
import './professional.css'

const KINDS = [['factory', '出厂水'], ['network', '主干管网'], ['tap', '末端龙头']]
const GB5749_LIMITS = { factoryClMin: 0.3, tapClMin: 0.05, turbMax: 1.0 }

export default function QualityJourney({ points, rawData, rawError, onStage }) {
  const stages = useMemo(() => KINDS.map(([kind, name]) => ({ kind, name, ...stageStatistics(points.filter(p => p.kind === kind), kind === 'factory' ? GB5749_LIMITS.factoryClMin : GB5749_LIMITS.tapClMin) })), [points])
  const sources = rawData?.sources || []
  const knownSources = sources.filter(p => p.source === 'measured' && p.isDemo !== true && number(p.waterClass) != null)
  const sourcePass = knownSources.filter(p => p.waterClass >= 1 && p.waterClass <= 3 && !(p.issues?.length)).length
  const sourceStage = { kind: 'source', name: '水源地', count: sources.length, known: knownSources.length, passing: sourcePass, rate: knownSources.length ? sourcePass / knownSources.length * 100 : null }
  const option = useMemo(() => ({
    animation: false, grid: { left: 45, right: 44, top: 54, bottom: 28 },
    legend: { top: 0, left: 'center', itemWidth: 11, itemGap: 10, textStyle: { color: '#9cbbd7', fontSize: 10 }, data: ['平均余氯', 'min–max包络', '余氯下限', '最大浊度'] },
    tooltip: { trigger: 'axis', valueFormatter: v => number(v) == null ? '未接入' : fmt(v, 3) },
    xAxis: { type: 'category', boundaryGap: false, data: KINDS.map(x => x[1]), axisLabel: { fontSize: 10 } },
    yAxis: [{ type: 'value', name: '余氯 mg/L', min: 0 }, { type: 'value', name: '浊度 NTU', min: 0, max: Math.max(1.2, ...stages.map(s => s.turbMax || 0)) * 1.1, splitLine: { show: false } }],
    series: [
      { name: '包络基线', type: 'line', data: stages.map(s => s.min), stack: 'envelope', stackStrategy: 'all', symbol: 'none', lineStyle: { color: '#2dd4bf', width: 1, opacity: 0.4 }, tooltip: { show: false } },
      { name: 'min–max包络', type: 'line', data: stages.map(s => s.max == null ? null : s.max - s.min), stack: 'envelope', stackStrategy: 'all', symbol: 'none', lineStyle: { color: '#2dd4bf', width: 1 }, areaStyle: { color: 'rgba(45,212,191,.2)' }, tooltip: { valueFormatter: () => '范围见各级样本卡片' } },
      { name: '平均余氯', type: 'line', data: stages.map(s => s.mean), symbolSize: 7, lineStyle: { color: '#38bdf8', width: 2.5 }, itemStyle: { color: '#38bdf8' } },
      { name: '余氯下限', type: 'line', data: [GB5749_LIMITS.factoryClMin, GB5749_LIMITS.tapClMin, GB5749_LIMITS.tapClMin], step: 'end', symbolSize: 4, lineStyle: { color: '#fbbf24', width: 1.5, type: 'dashed' }, itemStyle: { color: '#fbbf24' } },
      { name: '最大浊度', type: 'line', yAxisIndex: 1, data: stages.map(s => s.turbMax), symbol: 'diamond', symbolSize: 5, lineStyle: { color: '#a78bfa', width: 1.5 }, itemStyle: { color: '#a78bfa' }, markLine: { symbol: 'none', lineStyle: { color: '#f87171', type: 'dashed' }, label: { formatter: '浊度≤1.0', position: 'insideEndTop', fontSize: 10 }, data: [{ yAxis: GB5749_LIMITS.turbMax }] } },
    ],
  }), [stages])
  return <section className="sup-pro sup-pro-quality" aria-label="四级水质达标漏斗与沿程余氯衰减包络">
    <T29supfMeta data={rawData} /><div className="sup-pro-heading"><b>四级水质达标漏斗</b><span className="sup-pro-badge">当前组织范围</span></div>
    <div className="sup-pro-funnel">{[sourceStage, ...stages].map((stage, i) => {
      const content = <><i style={{ width: (100 - i * 12) + '%' }} /><span><em>0{i + 1}</em><b>{stage.name}</b></span><strong className={stage.rate != null && stage.rate < 100 ? 'sup-pro-warning' : ''}>{stage.rate == null ? '待采样' : fmt(stage.rate, 1) + '%'}</strong><small>{stage.passing}/{stage.known} 有效点{stage.count > stage.known ? ' · 待补 ' + (stage.count - stage.known) : ''}</small></>
      return stage.kind === 'source' ? <Link key={stage.kind} to="/supply/source?view=raw" aria-label="查看上游水源">{content}</Link> : <button type="button" key={stage.kind} onClick={() => onStage(stage.kind)} aria-label={'筛选' + stage.name + '监测点'}>{content}</button>
    })}</div>
    <p className="sup-pro-note">水源按Ⅰ–Ⅲ类且无当前预警作参考，不套用饮用水限值；其余按余氯、浊度及现有点位判定统计。缺测/离线不计入有效点。{rawError ? '水源数据读取失败：' + rawError : ''}</p>
    <div className="sup-pro-heading"><b>沿程余氯衰减 · 样本包络</b><span className="sup-pro-note">GB 5749-2022</span></div>
    <div className="sup-pro-chart"><Chart option={option} hasData={stages.some(stage => stage.known > 0)} /></div>
    <div className="sup-pro-quality-values">{stages.map(s => <div key={s.kind}><b>{s.name}</b><span>{s.min == null ? '暂无有效样本' : fmt(s.min, 2) + '–' + fmt(s.max, 2) + ' mg/L'}</span></div>)}</div>
    <p className="sup-pro-note">GB 5749-2022：出厂余氯 ≥{GB5749_LIMITS.factoryClMin} mg/L，管网末梢余氯 ≥{GB5749_LIMITS.tapClMin} mg/L，浊度 ≤{GB5749_LIMITS.turbMax.toFixed(1)} NTU。包络为各级样本 min–max，横轴为阶段，非同一路径实测水龄；补氯/混供可造成回升。原水未消毒，不参与余氯衰减统计。</p>
    <nav className="sup-pro-links" aria-label="水质上下游联动"><Link to="/supply/source?view=plant">上游制水</Link><Link to="/supply/secondary">二供水箱</Link><Link to="/supply/dispatch">供水调度 →</Link></nav>
  </section>
}
