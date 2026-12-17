import React, { useEffect, useMemo, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { HudDeepLink, HudTag, Icon } from '../../../components/hud'
import { DOMAINS, contextParams, readContext } from './domain'
import './pro.css'

export function useEntityContext() {
  const { search } = useLocation()
  return useMemo(() => readContext(search), [search])
}

export function AskContext({ context, onAsk, busy }) {
  const [loaded, setLoaded] = useState('')
  const signature = JSON.stringify(context)
  useEffect(() => {
    const timer = setTimeout(() => setLoaded(signature), 650)
    return () => clearTimeout(timer)
  }, [signature])
  const pending = loaded !== signature
  const domains = context.domain ? [context.domain] : ['supply', 'drainage', 'wwtp']
  const focusedQuestions = [
    ['supply', 'CJJ 92 口径下近30天各 DMA 漏损率是多少？请结合夜间最小流量、压力突降和高危 DMA 溯源线索说明待核项。'],
    ['wwtp', '按 GB 18918 对标各污水厂进出水水质、达标率与吨水电耗，列出偏离项及需复核数据。'],
    ['drainage', '预演暴雨情景下厂站网河联排，比较泵站启停、调蓄能力和河道水位约束。'],
    ['supply', '筛查二次供水泵房清洗消毒逾期情况，并关联低余氯点位、采样时间与末梢压力。'],
  ].filter(([domain]) => domains.includes(domain)).map(([, question]) => question)
  return <section className="ai-pro-context" aria-label="水务实体上下文">
    <div className="ai-pro-heading">
      <Icon n="compass" s={18} />
      <strong role="status" aria-live="polite">{pending ? '正在研判实体上下文' : context.hasEntity ? '实体上下文已载入 · 待业务核验' : '水务专业问诊 · 请选择业务问题'}</strong>
      {context.hasEntity && <HudTag c="cyan">{context.entityType || '实体'}{context.entityId ? ' · ' + context.entityId : ''}</HudTag>}
      {context.sector && <HudTag c="cyan">来源板块 · {context.sector}</HudTag>}
      {context.domain && <HudTag c="ai">{DOMAINS[context.domain].name}</HudTag>}
      <span className="ai-pro-spacer" />
      <HudDeepLink inline to={context.from || DOMAINS[context.domain]?.route || '/cockpit/overview'}
        params={context.from ? {} : contextParams(context)}>{context.from ? '返回来源页面' : '前往业务驾驶舱'}</HudDeepLink>
    </div>
    <p className="ai-pro-note">{context.completeEntity
      ? '本次提问携带实体类型、编号与来源；资产身份、监测时效及数据权限须在业务页核验。'
      : context.hasInput && (context.hasEntity || context.sector) ? '已接收来源板块或实体编号；实体类型未提供时，请在业务页核对专业归属。'
        : '从供排水厂网驾驶舱进入可自动携带实体；也可从以下场景开始研判。'}
      {context.hasEntity && !context.knownType && ' 未识别该实体类型，请在来源页面核对专业归属。'}</p>
    <div className="ai-pro-question-groups">{domains.map(key => <div key={key} className="ai-pro-question-group">
      <span>{DOMAINS[key].name}</span><div className="ai-pro-chips">{DOMAINS[key].questions.map(q =>
        <button type="button" className="hud-btn ghost sm" key={q} disabled={busy} onClick={() => onAsk(q)}>{q}</button>)}</div>
    </div>)}</div>
    {focusedQuestions.length > 0 && <div className="ai-pro-question-group">
      <span>水务专项核查</span><div className="ai-pro-chips">{focusedQuestions.map(q =>
        <button type="button" className="hud-btn ghost sm" key={q} disabled={busy} onClick={() => onAsk(q)}>{q}</button>)}</div>
    </div>}
  </section>
}

export function KnowledgeReferences({ references = [], error, question }) {
  return <section className="ai-pro-references" aria-label="知识库引用出处">
    <div className="ai-pro-heading"><Icon n="book" s={15} /><strong>知识库检索出处</strong><HudTag c="amber">关联检索 · 需核验适用性</HudTag></div>
    <p className="ai-pro-note">{question ? '对应问题：' + question : '提问后展示关联知识。'} 检索条目不代表回答已获规程背书。</p>
    {error ? <p role="status">知识检索暂不可用，当前回答没有可核验的知识引用。</p> : !references.length
      ? <p>未检索到匹配规程，请到业务知识库核验后处置。</p>
      : <ol>{references.slice(0, 3).map((ref, i) => <li key={ref.code || ref.id || i}>
        <div className="ai-pro-heading"><b>[{i + 1}] {ref.title}</b><HudTag c="cyan">{ref.code || '知识条目'}</HudTag></div>
        <p className="ai-pro-cite-source">出处：{ref.source || '未登记'} · 版本：{ref.version || '未登记'}</p>
        <p>{ref.content}</p>
        <HudDeepLink inline to="/biz/config/ai-knowledge" params={{ q: ref.code || ref.title }}>查看原文与适用范围</HudDeepLink>
      </li>)}</ol>}
  </section>
}
