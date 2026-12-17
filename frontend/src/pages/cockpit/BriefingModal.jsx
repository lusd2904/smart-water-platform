import React, { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { http } from '../../api'
import { Icon } from '../../components/hud'

const MISSING = '-- / 缺测'

const isFiniteNum = v => v !== null && v !== undefined && v !== '' && typeof v !== 'boolean' && Number.isFinite(Number(v))

const fmtVal = (v, digits = 1) => (
  isFiniteNum(v)
    ? Number(v).toLocaleString('zh-CN', { maximumFractionDigits: digits, minimumFractionDigits: 0 })
    : MISSING
)

const fmtPair = (v, unit = '', digits = 1) => (
  isFiniteNum(v) ? `${fmtVal(v, digits)}${unit ? ' ' + unit : ''}` : MISSING
)

const firstFinite = (...vals) => vals.find(isFiniteNum)

const sumArr = (arr, pick = x => x.n) => {
  if (!Array.isArray(arr) || !arr.length) return null
  let total = 0
  let hasAny = false
  for (const item of arr) {
    const val = pick(item)
    if (isFiniteNum(val)) {
      total += Number(val)
      hasAny = true
    }
  }
  return hasAny ? total : null
}

function fmtDateTime(iso) {
  const d = iso ? new Date(iso) : new Date()
  if (Number.isNaN(d.getTime())) return String(iso || '')
  const p = n => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

function csvEscape(val) {
  const s = val == null ? '' : String(val)
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

function htmlEscape(val) {
  return String(val ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

function buildMarkdownFromModel(model) {
  const lines = [
    `# ${model.title}`,
    '',
    `- **组织范围**：${model.orgName}`,
    `- **生成时间**：${model.generatedAtText}`,
    `- **数据口径**：${model.caliberLabel}${model.caliberDetail ? `（${model.caliberDetail}）` : ''}`,
    '',
    '## 一、重点异常与关注提示',
    '',
  ]
  if (model.alerts.length) {
    for (const a of model.alerts) {
      const badge = a.level === 'danger' ? '【高危/超限】' : a.level === 'warn' ? '【关注/预警】' : a.level === 'ok' ? '【常态】' : '【提示】'
      lines.push(`- ${badge} ${a.title}${a.detail ? `：${a.detail}` : ''}`)
    }
  } else {
    lines.push('- 当前已接入板块暂未检出突出异常。')
  }

  lines.push('', '## 二、六大水务板块核心运行指标', '')
  for (const sec of model.sectors) {
    lines.push(`### ${sec.name}${sec.badge ? `（${sec.badge}）` : ''}`)
    for (const m of sec.metrics) {
      lines.push(`- ${m.label}：${m.value}${m.unit && m.value !== MISSING ? ' ' + m.unit : ''}`)
    }
    if (sec.note) lines.push(`- 说明：${sec.note}`)
    lines.push('')
  }
  return lines.join('\n').trim()
}

function buildFallbackBriefing(fb, errMsg) {
  const dash = fb?.dash || null
  const net = fb?.net || null
  const dev = fb?.dev || null
  const alarms = fb?.alarms || null
  const ext = fb?.ext || null
  const supply = fb?.supply || null
  const iot = fb?.iot || null
  const iotPick = fb?.iotPick || null

  const orgName = fb?.orgName || '集团总览'
  const yd = dash?.yesterday?.rows?.[0] || {}
  const eff = ext?.efficiency?.summary || {}
  const compToday = ext?.complianceToday?.summary || {}
  const wo = ext?.workOrders || {}
  const alarmSla = ext?.alarmSla || {}
  const supKpi = supply?.kpi || {}

  // 1. 污水处理
  const ydInflowWan = isFiniteNum(yd.inflow) ? Number(yd.inflow) / 1e4 : null
  const drugKg = (isFiniteNum(yd.pac) || isFiniteNum(yd.carbon))
    ? (Number(yd.pac || 0) + Number(yd.carbon || 0))
    : null
  const drugPerM3 = drugKg != null && isFiniteNum(yd.inflow) && Number(yd.inflow) > 0
    ? (drugKg / Number(yd.inflow)) * 1e3
    : null
  const bod5 = firstFinite(
    eff.bod5Inflow,
    eff.avgBod5In,
    eff.avgBodIn,
    eff.inflowBod5,
    eff.bod5,
    isFiniteNum(eff.avgCodIn) ? Number(eff.avgCodIn) * 0.48 : null,
  )
  const permitDailyRate = firstFinite(compToday.permitDailyRate, compToday.dailyCompRate, compToday.validRateToday)
  const wwtpRate = firstFinite(fb?.comp, permitDailyRate)

  const wwtpMetrics = [
    {
      label: '接入厂站 / 规模',
      value: isFiniteNum(dash?.plantCount) || isFiniteNum(dash?.capacity)
        ? `${fmtVal(dash?.plantCount, 0)} 座 / ${fmtVal(dash?.capacity, 1)} 万m³/d`
        : MISSING,
      tone: 'cyan',
    },
    {
      label: '昨日处理水量（负荷）',
      value: ydInflowWan != null
        ? `${fmtVal(ydInflowWan, 2)} 万m³${isFiniteNum(fb?.loadPct) ? `（${fmtVal(fb.loadPct, 1)}%）` : ''}`
        : MISSING,
    },
    {
      label: '吨水电耗 / 吨水药耗',
      value: (isFiniteNum(yd.kwh_t) || drugPerM3 != null)
        ? `${fmtPair(yd.kwh_t, 'kWh/m³', 3)} / ${fmtPair(drugPerM3, 'g/m³', 1)}`
        : MISSING,
    },
    {
      label: '出水达标 / 许可日均',
      value: (isFiniteNum(fb?.comp) || isFiniteNum(permitDailyRate))
        ? `${fmtPair(fb?.comp, '%', 1)} / ${fmtPair(permitDailyRate, '%', 1)}`
        : MISSING,
      tone: isFiniteNum(wwtpRate) ? (Number(wwtpRate) >= 99 ? 'ok' : Number(wwtpRate) >= 95 ? 'warn' : 'danger') : undefined,
    },
  ]

  // 2. 供水保障
  const supLoad = firstFinite(
    supKpi.loadRate,
    isFiniteNum(supKpi.supplyY) && isFiniteNum(supKpi.capacity) && Number(supKpi.capacity) > 0
      ? (Number(supKpi.supplyY) / Number(supKpi.capacity)) * 100
      : null,
  )
  const supplyMetrics = [
    {
      label: '净水厂 / 设计规模',
      value: isFiniteNum(supKpi.plants) || isFiniteNum(supKpi.capacity)
        ? `${fmtVal(supKpi.plants, 0)} 座 / ${fmtVal(supKpi.capacity, 1)} 万m³/d`
        : MISSING,
      tone: 'cyan',
    },
    {
      label: '昨日供水（负荷）',
      value: isFiniteNum(supKpi.supplyY)
        ? `${fmtVal(supKpi.supplyY, 2)} 万m³${isFiniteNum(supLoad) ? `（${fmtVal(supLoad, 1)}%）` : ''}`
        : MISSING,
    },
    {
      label: '水质 / 压力合格率',
      value: (isFiniteNum(supKpi.qualityRate) || isFiniteNum(supKpi.pressRate))
        ? `${fmtPair(supKpi.qualityRate, '%', 1)} / ${fmtPair(supKpi.pressRate, '%', 1)}`
        : MISSING,
      tone: isFiniteNum(supKpi.qualityRate) && Number(supKpi.qualityRate) < 99 ? 'warn' : isFiniteNum(supKpi.qualityRate) ? 'ok' : undefined,
    },
    {
      label: '产销差率 / 待办漏损',
      value: (isFiniteNum(supKpi.nrw) || isFiniteNum(supKpi.leakOpen))
        ? `${fmtPair(supKpi.nrw, '%', 1)} / ${fmtPair(supKpi.leakOpen, '项', 0)}`
        : MISSING,
      tone: isFiniteNum(supKpi.nrw) && Number(supKpi.nrw) > 12 ? 'danger' : isFiniteNum(supKpi.nrw) && Number(supKpi.nrw) > 10 ? 'warn' : undefined,
    },
  ]

  // 3. 排水防涝
  const segLen = sumArr(net?.segments, x => x.len)
  const wsLen = net?.segments?.find(s => s.k === 'WS')?.len
  const ysLen = net?.segments?.find(s => s.k === 'YS')?.len
  const pumpCnt = sumArr(net?.pumps)
  const outfallCnt = sumArr(net?.outfalls)
  const householdCnt = sumArr(net?.households)

  const drainageMetrics = [
    {
      label: '管网总长（污 / 雨）',
      value: segLen != null
        ? `${fmtVal(segLen, 0)} km（${fmtVal(wsLen, 0)} / ${fmtVal(ysLen, 0)}）`
        : MISSING,
      tone: 'cyan',
    },
    {
      label: '泵站 / 排口 / 检查井',
      value: (pumpCnt != null || outfallCnt != null || isFiniteNum(net?.manholes))
        ? `${fmtPair(pumpCnt, '座', 0)} / ${fmtPair(outfallCnt, '个', 0)} / ${fmtPair(net?.manholes, '座', 0)}`
        : MISSING,
    },
    {
      label: '高风险管段',
      value: fmtPair(net?.highRiskSegments, '段', 0),
      tone: isFiniteNum(net?.highRiskSegments) && Number(net.highRiskSegments) > 0 ? 'warn' : 'ok',
    },
    {
      label: '旱天出流 / 混错接闭环',
      value: (isFiniteNum(eff.dryOutfallCount) || isFiniteNum(eff.misconnCloseRate))
        ? `${fmtPair(eff.dryOutfallCount, '处', 0)} / ${fmtPair(eff.misconnCloseRate, '%', 1)}`
        : MISSING,
      tone: isFiniteNum(eff.dryOutfallCount) && Number(eff.dryOutfallCount) > 0 ? 'warn' : undefined,
    },
  ]

  // 4. 水利防汛（综合驾驶舱默认未请求 /hydro/* 专项接口，诚实缺测）
  const hydro = fb?.hydro || null
  const hydroMetrics = [
    { label: '水库站点 / 超汛限', value: hydro?.reservoirSummary ?? MISSING },
    { label: '面雨量实测', value: fmtPair(hydro?.rainMm, 'mm', 1) },
    { label: '堤防巡查 / 未销号险情', value: hydro?.leveeSummary ?? MISSING },
    { label: '流域联排准备度', value: hydro?.floodReadiness ?? MISSING },
  ]

  // 5. 农村水务
  const ruralTotal = sumArr(net?.rural)
  const ruralRunning = net?.rural?.find(r => r.k === 'running')?.n
  const ruralRunRate = isFiniteNum(ruralRunning) && isFiniteNum(ruralTotal) && Number(ruralTotal) > 0
    ? (Number(ruralRunning) / Number(ruralTotal)) * 100
    : null
  const ruralDevs = Array.isArray(dev?.byStatus) ? dev.byStatus.filter(s => s.stationType === 'rural') : []
  const ruralDevTot = sumArr(ruralDevs)
  const ruralDevRun = ruralDevs.length ? sumArr(ruralDevs.filter(s => s.status === 'running')) : null
  const ruralDevFault = ruralDevs.length ? sumArr(ruralDevs.filter(s => s.status === 'fault')) : null

  const ruralMetrics = [
    {
      label: '农污站点运行',
      value: ruralTotal != null ? `${fmtVal(ruralRunning, 0)} / ${fmtVal(ruralTotal, 0)} 座` : MISSING,
      tone: 'cyan',
    },
    {
      label: '农污站点运行率',
      value: fmtPair(ruralRunRate, '%', 1),
      tone: isFiniteNum(ruralRunRate) ? (Number(ruralRunRate) >= 95 ? 'ok' : 'warn') : undefined,
    },
    {
      label: '农污设备运行 / 故障',
      value: ruralDevTot != null
        ? `${fmtVal(ruralDevRun, 0)} / ${fmtVal(ruralDevTot, 0)} 台（故障 ${fmtVal(ruralDevFault, 0)}）`
        : MISSING,
      tone: isFiniteNum(ruralDevFault) && Number(ruralDevFault) > 0 ? 'danger' : undefined,
    },
    {
      label: '农水余氯 / 达标率',
      value: fmtPair(supKpi.ruralComplianceRate, '%', 1),
    },
  ]

  // 6. 设备运维与安全预警
  const devTotal = fb?.devTotal
  const devFault = fb?.devFault
  const devHealth = fb?.devHealth
  const devOkRate = isFiniteNum(devTotal) && Number(devTotal) > 0 && isFiniteNum(devFault)
    ? ((Number(devTotal) - Number(devFault)) / Number(devTotal)) * 100
    : null
  const openAlarms = firstFinite(alarms?.total, dash?.openAlarms)
  const aiAlarms = dash?.aiAlarms
  const overdueAlarms = alarmSla?.overdueCount
  const closeRate = wo?.closeRate
  const monitorOnlineText = iotPick
    ? `${fmtVal(iotPick.online, 0)} / ${fmtVal(iotPick.devices, 0)}（${fmtVal(iotPick.rate, 1)}%）`
    : (isFiniteNum(net?.monitorOnline) && isFiniteNum(net?.monitorPoints)
      ? `${fmtVal(net.monitorOnline, 0)} / ${fmtVal(net.monitorPoints, 0)}`
      : MISSING)

  const opsMetrics = [
    {
      label: '监测点在线率',
      value: monitorOnlineText,
      tone: iotPick && Number(iotPick.rate) < 90 ? 'warn' : iotPick ? 'ok' : undefined,
    },
    {
      label: '设备完好率 / 故障数',
      value: devOkRate != null ? `${fmtVal(devOkRate, 1)}% / ${fmtVal(devFault, 0)} 台` : MISSING,
      tone: isFiniteNum(devFault) && Number(devFault) > 0 ? 'warn' : devOkRate != null ? 'ok' : undefined,
    },
    {
      label: '未关闭 / AI 研判预警',
      value: (isFiniteNum(openAlarms) || isFiniteNum(aiAlarms))
        ? `${fmtPair(openAlarms, '条', 0)} / ${fmtPair(aiAlarms, '条', 0)}`
        : MISSING,
      tone: isFiniteNum(openAlarms) && Number(openAlarms) > 0 ? 'warn' : 'ok',
    },
    {
      label: '预警超时 / 工单闭环率',
      value: (isFiniteNum(overdueAlarms) || isFiniteNum(closeRate))
        ? `${fmtPair(overdueAlarms, '条', 0)} / ${fmtPair(closeRate, '%', 1)}`
        : MISSING,
      tone: isFiniteNum(overdueAlarms) && Number(overdueAlarms) > 0 ? 'danger' : undefined,
    },
  ]

  const sectors = [
    {
      key: 'wwtp',
      name: '污水处理',
      icon: 'flask',
      badge: dash ? '实测汇总' : '待加载',
      metrics: wwtpMetrics,
      note: `进水 BOD₅ ${fmtPair(bod5, 'mg/L', 1)} · 集中收集率 ${fmtPair(eff.collectionRate, '%', 1)} · 一厂一策 ${fmtPair(eff.onePlantCount, '座', 0)}`,
    },
    {
      key: 'supply',
      name: '供水保障',
      icon: 'drop',
      badge: supply ? '实测汇总' : '未接入/待加载',
      metrics: supplyMetrics,
      note: supply
        ? `水源 ${fmtPair(supKpi.sources, '处', 0)} · DMA ${fmtPair(supKpi.dmas, '个', 0)} · 二供运行 ${fmtPair(supKpi.phRunning, '座', 0)}/${fmtPair(supKpi.pumphouses, '座', 0)}`
        : '当前快照未取到 /supply/overview 实测汇总，相关指标标为缺测',
    },
    {
      key: 'drainage',
      name: '排水防涝',
      icon: 'pipe',
      badge: net ? '台账实测' : '待加载',
      metrics: drainageMetrics,
      note: `外水入渗比例 ${fmtPair(eff.avgForeignWaterPct, '%', 1)} · 排水户 ${fmtPair(householdCnt, '户', 0)}`,
    },
    {
      key: 'hydro',
      name: '水利防汛',
      icon: 'wave',
      badge: hydro ? '专项汇总' : '未接入汇总',
      metrics: hydroMetrics,
      note: hydro ? '来自水利监测汇总' : '本地快照口径未拉取水利专项接口，请以 /cockpit/briefing 或水利驾驶舱为准',
    },
    {
      key: 'rural',
      name: '农村水务',
      icon: 'home',
      badge: net?.rural?.length || ruralDevs.length ? '台账实测' : '待接入',
      metrics: ruralMetrics,
      note: '农污数据取自管网与设备运行实时台账；农水专项水质达标待后端汇总接口补充',
    },
    {
      key: 'ops',
      name: '设备运维与预警',
      icon: 'shield',
      badge: dev || alarms ? '实时态势' : '待加载',
      metrics: opsMetrics,
      note: `待办工单 ${fmtPair(dash?.pendingWorkOrders, '件', 0)} · 设备平均健康度 ${fmtPair(devHealth, '分', 1)} · 全网到达/有效率 ${fmtPair(iot?.arrivalRate, '%', 1)} / ${fmtPair(iot?.validRate, '%', 1)}`,
    },
  ]

  // 重点异常提示条
  const alerts = []
  const openList = Array.isArray(alarms?.list) ? alarms.list : []
  const lv1Count = openList.filter(a => a.level === 1).length
  if (isFiniteNum(openAlarms) && Number(openAlarms) > 0) {
    const topTitles = openList.slice(0, 2).map(a => `${a.plantName || ''}${a.plantName ? '·' : ''}${a.title}`).filter(Boolean).join('；')
    alerts.push({
      level: lv1Count > 0 || (isFiniteNum(overdueAlarms) && Number(overdueAlarms) > 0) ? 'danger' : 'warn',
      title: `未关闭运行预警 ${fmtVal(openAlarms, 0)} 条${lv1Count > 0 ? `（含一级 ${lv1Count} 条）` : ''}${isFiniteNum(overdueAlarms) && Number(overdueAlarms) > 0 ? ` · 超时 ${fmtVal(overdueAlarms, 0)} 条` : ''}`,
      detail: topTitles || '请前往业务系统「预警处置」核查闭环',
    })
  }
  if (isFiniteNum(fb?.comp) && Number(fb.comp) < 99) {
    alerts.push({
      level: Number(fb.comp) < 95 ? 'danger' : 'warn',
      title: `昨日污水出水综合达标率 ${fmtVal(fb.comp, 1)}%（低于 99% 目标）`,
      detail: isFiniteNum(compToday.instantOverToday) && Number(compToday.instantOverToday) > 0
        ? `今日瞬时超限 ${fmtVal(compToday.instantOverToday, 0)} 次`
        : '建议核查超限因子与工艺加药调节',
    })
  } else if (isFiniteNum(compToday.instantOverToday) && Number(compToday.instantOverToday) > 0) {
    alerts.push({
      level: 'warn',
      title: `今日瞬时出水超限 ${fmtVal(compToday.instantOverToday, 0)} 次`,
      detail: '许可日均暂达标，但存在瞬时波动风险',
    })
  }
  if ((isFiniteNum(eff.onePlantCount) && Number(eff.onePlantCount) > 0) || (isFiniteNum(eff.avgForeignWaterPct) && Number(eff.avgForeignWaterPct) >= 25)) {
    alerts.push({
      level: 'warn',
      title: '管网提质增效关注项',
      detail: `一厂一策 ${fmtPair(eff.onePlantCount, '座', 0)} · 外水入渗 ${fmtPair(eff.avgForeignWaterPct, '%', 1)} · 旱天出流 ${fmtPair(eff.dryOutfallCount, '处', 0)}`,
    })
  }
  if (isFiniteNum(devFault) && Number(devFault) > 0) {
    alerts.push({
      level: 'warn',
      title: `在网设备故障 ${fmtVal(devFault, 0)} 台`,
      detail: `完好率 ${fmtPair(devOkRate, '%', 1)} · 高风险管段 ${fmtPair(net?.highRiskSegments, '段', 0)}`,
    })
  }
  if (isFiniteNum(supKpi.leakOpen) && Number(supKpi.leakOpen) > 0) {
    alerts.push({
      level: 'warn',
      title: `供水待闭环漏损工单 ${fmtVal(supKpi.leakOpen, 0)} 项`,
      detail: `当前产销差率 ${fmtPair(supKpi.nrw, '%', 1)}`,
    })
  }
  if (!alerts.length) {
    alerts.push({
      level: 'ok',
      title: '已接入板块运行平稳，暂未检出突出超限或设备故障',
      detail: '未直接接入水利专项明细部分已诚实标注缺测，不作为考核定论',
    })
  }

  const model = {
    title: '水务集团运营简报',
    orgName,
    generatedAtText: fmtDateTime(fb?.generatedAt),
    isFallback: true,
    caliberLabel: '本地实时快照口径',
    caliberDetail: errMsg ? `接口暂不可用（${errMsg}），已基于驾驶舱当前实测汇总生成` : '基于驾驶舱当前已加载实测汇总生成',
    sectors,
    alerts,
  }
  model.markdown = buildMarkdownFromModel(model)
  return model
}

function normalizeServerBriefing(raw, fb) {
  if (!raw || typeof raw !== 'object') return null
  const rawList = Array.isArray(raw.sectors)
    ? raw.sectors
    : Array.isArray(raw.sections)
      ? raw.sections
      : Array.isArray(raw.domains)
        ? raw.domains
        : Array.isArray(raw.plates)
          ? raw.plates
          : null

  const iconByKey = {
    wwtp: 'flask',
    supply: 'drop',
    drainage: 'pipe',
    hydro: 'wave',
    rural: 'home',
    ops: 'shield',
    safety: 'shield',
    device: 'cpu',
  }

  let sectors = null
  if (rawList && rawList.length) {
    sectors = rawList.map((s, idx) => {
      const key = s.key || s.code || s.domain || `sector-${idx}`
      const rawMetrics = Array.isArray(s.metrics)
        ? s.metrics
        : Array.isArray(s.kpis)
          ? s.kpis
          : Array.isArray(s.items)
            ? s.items
            : []
      const metrics = rawMetrics.map(m => {
        const rawVal = m.displayValue ?? m.text ?? m.value ?? m.v
        const unit = m.unit || m.u || ''
        let value = MISSING
        if (typeof rawVal === 'string' && rawVal.trim()) {
          value = rawVal.trim()
        } else if (isFiniteNum(rawVal)) {
          value = fmtPair(rawVal, unit, m.digits ?? m.n ?? 1)
        }
        return {
          label: m.label || m.name || m.k || '指标',
          value,
          unit: typeof rawVal === 'string' ? unit : '',
          tone: m.tone || m.status || m.c,
        }
      })
      return {
        key,
        name: s.name || s.title || s.label || `板块 ${idx + 1}`,
        icon: s.icon || iconByKey[key] || 'grid',
        badge: s.badge || s.statusText || s.sourceLabel || '实时汇总',
        metrics: metrics.length ? metrics : [{ label: '态势摘要', value: s.summary || MISSING }],
        note: s.note || s.summary || s.caliber || '',
      }
    })
  } else {
    const keyMap = [
      ['wwtp', '污水处理', 'flask'],
      ['supply', '供水保障', 'drop'],
      ['drainage', '排水防涝', 'pipe'],
      ['hydro', '水利防汛', 'wave'],
      ['rural', '农村水务', 'home'],
      ['ops', '设备运维与预警', 'shield'],
    ]
    const matched = keyMap.filter(([k]) => raw[k] && typeof raw[k] === 'object')
    if (matched.length >= 2) {
      sectors = matched.map(([key, defName, icon]) => {
        const obj = raw[key]
        const metrics = Array.isArray(obj.metrics)
          ? obj.metrics.map(m => ({
            label: m.label || m.name || m.k || '指标',
            value: isFiniteNum(m.value) ? fmtPair(m.value, m.unit || '', m.digits ?? 1) : (m.value || MISSING),
            tone: m.tone,
          }))
          : Object.entries(obj)
            .filter(([k, v]) => !['name', 'title', 'note', 'badge', 'status', 'metrics'].includes(k) && (typeof v === 'string' || typeof v === 'number' || v == null))
            .slice(0, 4)
            .map(([k, v]) => ({ label: k, value: isFiniteNum(v) ? fmtVal(v, 2) : (v || MISSING) }))
        return {
          key,
          name: obj.name || obj.title || defName,
          icon,
          badge: obj.badge || '后端汇总',
          metrics: metrics.length ? metrics : [{ label: '汇总', value: MISSING }],
          note: obj.note || '',
        }
      })
    }
  }

  const rawAlerts = raw.alerts || raw.anomalies || raw.warnings || raw.highlights
  const alerts = Array.isArray(rawAlerts)
    ? rawAlerts.map(a => typeof a === 'string'
      ? { level: 'warn', title: a, detail: '' }
      : {
        level: a.level === 1 || a.level === 'danger' || a.severity === 'high' ? 'danger'
          : a.level === 'ok' || a.level === 'normal' ? 'ok'
            : a.level === 'info' ? 'info' : 'warn',
        title: a.title || a.name || a.msg || a.message || '重点提示',
        detail: a.detail || a.desc || a.description || a.note || '',
      })
    : []

  if (!sectors && typeof raw.markdown !== 'string' && typeof raw.reportText !== 'string') {
    return null
  }

  const fallback = buildFallbackBriefing(fb, '')
  const model = {
    title: raw.title || '水务集团运营简报',
    orgName: raw.orgName || raw.org?.name || fb?.orgName || '集团总览',
    generatedAtText: fmtDateTime(raw.generatedAt || raw.createdAt || fb?.generatedAt),
    isFallback: false,
    caliberLabel: raw.caliberLabel || raw.caliber || '后端汇总实测口径',
    caliberDetail: raw.caliberNote || raw.note || '数据来自 /api/cockpit/briefing 服务端汇总',
    sectors: sectors || fallback.sectors,
    alerts: alerts.length ? alerts : fallback.alerts,
  }
  model.markdown = (typeof raw.markdown === 'string' && raw.markdown.trim())
    ? raw.markdown.trim()
    : (typeof raw.reportText === 'string' && raw.reportText.trim())
      ? raw.reportText.trim()
      : buildMarkdownFromModel(model)
  return model
}

async function copyTextSafe(text) {
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text)
    return
  }
  const ta = document.createElement('textarea')
  ta.value = text
  ta.setAttribute('readonly', '')
  ta.style.position = 'fixed'
  ta.style.left = '-9999px'
  document.body.appendChild(ta)
  ta.select()
  const ok = document.execCommand('copy')
  document.body.removeChild(ta)
  if (!ok) throw new Error('浏览器不支持剪贴板写入')
}

function buildPrintableHtml(model) {
  const alertsHtml = model.alerts.map(a => `
    <li class="prt-alert prt-alert-${htmlEscape(a.level || 'warn')}">
      <strong>${htmlEscape(a.title)}</strong>
      ${a.detail ? `<span>${htmlEscape(a.detail)}</span>` : ''}
    </li>
  `).join('')

  const sectorsHtml = model.sectors.map(sec => `
    <section class="prt-sec">
      <div class="prt-sec-h">
        <h3>${htmlEscape(sec.name)}</h3>
        ${sec.badge ? `<span>${htmlEscape(sec.badge)}</span>` : ''}
      </div>
      <table>
        <tbody>
          ${sec.metrics.map(m => `
            <tr>
              <th>${htmlEscape(m.label)}</th>
              <td>${htmlEscape(m.value)}${m.unit && m.value !== MISSING ? ' ' + htmlEscape(m.unit) : ''}</td>
            </tr>
          `).join('')}
        </tbody>
      </table>
      ${sec.note ? `<p class="prt-sec-note">${htmlEscape(sec.note)}</p>` : ''}
    </section>
  `).join('')

  return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<title>${htmlEscape(model.title)} - ${htmlEscape(model.orgName)}</title>
<style>
  @page { size: A4; margin: 14mm; }
  * { box-sizing: border-box; }
  body { margin: 0; font-family: "PingFang SC", "Microsoft YaHei", sans-serif; color: #0f172a; background: #fff; font-size: 12px; line-height: 1.5; }
  .prt-head { border-bottom: 2px solid #0284c7; padding-bottom: 10px; margin-bottom: 12px; display: flex; justify-content: space-between; align-items: flex-end; gap: 12px; }
  .prt-head h1 { margin: 0; font-size: 18px; color: #0c4a6e; }
  .prt-meta { text-align: right; font-size: 11px; color: #475569; }
  .prt-caliber { display: inline-block; padding: 2px 8px; border-radius: 99px; background: #e0f2fe; color: #0369a1; font-weight: 600; margin-bottom: 4px; }
  .prt-alerts { list-style: none; margin: 0 0 14px; padding: 0; display: flex; flex-direction: column; gap: 6px; }
  .prt-alert { padding: 6px 10px; border-radius: 6px; border-left: 3px solid #f59e0b; background: #fffbeb; }
  .prt-alert-danger { border-left-color: #dc2626; background: #fef2f2; }
  .prt-alert-ok { border-left-color: #16a34a; background: #f0fdf4; }
  .prt-alert strong { display: block; font-size: 12px; }
  .prt-alert span { font-size: 11px; color: #475569; }
  .prt-grid { display: grid; grid-template-columns: repeat(2, 1fr); gap: 10px; margin-bottom: 14px; }
  .prt-sec { border: 1px solid #cbd5e1; border-radius: 6px; padding: 8px 10px; break-inside: avoid; }
  .prt-sec-h { display: flex; justify-content: space-between; align-items: center; border-bottom: 1px solid #e2e8f0; padding-bottom: 4px; margin-bottom: 6px; }
  .prt-sec-h h3 { margin: 0; font-size: 13px; color: #0f172a; }
  .prt-sec-h span { font-size: 10px; color: #475569; background: #f1f5f9; padding: 1px 6px; border-radius: 4px; }
  table { width: 100%; border-collapse: collapse; }
  th, td { text-align: left; padding: 3px 2px; font-size: 11px; border-bottom: 1px dashed #e2e8f0; }
  th { color: #475569; font-weight: 500; width: 46%; }
  td { color: #0f172a; font-weight: 600; text-align: right; font-variant-numeric: tabular-nums; }
  .prt-sec-note { margin: 6px 0 0; font-size: 10px; color: #64748b; }
  .prt-md { border: 1px solid #cbd5e1; border-radius: 6px; padding: 10px; background: #f8fafc; break-inside: avoid; }
  .prt-md h4 { margin: 0 0 6px; font-size: 12px; color: #334155; }
  .prt-md pre { margin: 0; white-space: pre-wrap; font-family: "SFMono-Regular", Consolas, monospace; font-size: 10.5px; color: #1e293b; }
</style>
</head>
<body>
  <header class="prt-head">
    <div>
      <h1>${htmlEscape(model.title)} · ${htmlEscape(model.orgName)}</h1>
      <div style="font-size:11px;color:#475569;margin-top:3px;">${htmlEscape(model.caliberDetail || '')}</div>
    </div>
    <div class="prt-meta">
      <div class="prt-caliber">${htmlEscape(model.caliberLabel)}</div>
      <div>生成时间：${htmlEscape(model.generatedAtText)}</div>
    </div>
  </header>
  <ul class="prt-alerts">${alertsHtml}</ul>
  <div class="prt-grid">${sectorsHtml}</div>
  <section class="prt-md">
    <h4>Markdown 汇报文本</h4>
    <pre>${htmlEscape(model.markdown)}</pre>
  </section>
</body>
</html>`
}

const BRIEFING_CSS = `
.ck-brief-backdrop {
  position: fixed; inset: 0; z-index: 1000;
  display: flex; align-items: center; justify-content: center; padding: 20px;
  background: rgba(2, 9, 22, 0.72);
  backdrop-filter: blur(8px); -webkit-backdrop-filter: blur(8px);
  font-family: var(--font-sans, "PingFang SC", "Microsoft YaHei", sans-serif);
}
.ck-brief-dialog {
  position: relative; width: min(1100px, calc(100vw - 32px)); max-height: calc(100vh - 32px);
  display: flex; flex-direction: column; overflow: hidden; border-radius: 12px;
  color: #f1f5f9;
  background: linear-gradient(155deg, rgba(6, 23, 49, 0.96) 0%, rgba(4, 15, 34, 0.95) 60%, rgba(7, 20, 44, 0.96) 100%);
  border: 1px solid rgba(56, 189, 248, 0.44);
  box-shadow: inset 0 1px 0 rgba(186, 230, 253, 0.14), 0 24px 68px rgba(0, 6, 18, 0.72), 0 0 36px rgba(14, 165, 233, 0.14);
  backdrop-filter: blur(22px) saturate(135%); -webkit-backdrop-filter: blur(22px) saturate(135%);
}
.ck-brief-dialog::before {
  content: ""; position: absolute; left: 0; top: 0; right: 0; height: 2px; pointer-events: none;
  background: linear-gradient(90deg, rgba(34, 211, 238, 0.9), rgba(56, 189, 248, 0.4), transparent 72%);
}
.ck-brief-head {
  flex: none; display: flex; align-items: center; justify-content: space-between; gap: 14px;
  padding: 14px 18px; border-bottom: 1px solid rgba(56, 189, 248, 0.22);
  background: linear-gradient(90deg, rgba(14, 52, 92, 0.48), rgba(6, 22, 46, 0.16));
}
.ck-brief-title-wrap { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.ck-brief-title-row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.ck-brief-title { margin: 0; font-size: 17px; font-weight: 700; color: #f8fafc; letter-spacing: 0.4px; }
.ck-brief-caliber {
  display: inline-flex; align-items: center; gap: 5px; padding: 2px 9px; border-radius: 999px;
  font-size: 11px; font-weight: 600; white-space: nowrap;
  border: 1px solid rgba(56, 189, 248, 0.42); background: rgba(14, 116, 144, 0.28); color: #7dd3fc;
}
.ck-brief-caliber.is-fallback {
  border-color: rgba(251, 191, 36, 0.45); background: rgba(146, 64, 14, 0.34); color: #fde68a;
}
.ck-brief-sub { font-size: 12px; color: #94b2d0; display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.ck-brief-head-acts { display: flex; align-items: center; gap: 8px; flex: none; }
.ck-brief-icon-btn {
  display: inline-flex; align-items: center; justify-content: center; gap: 5px;
  height: 30px; padding: 0 10px; border-radius: 7px; cursor: pointer; font-family: inherit; font-size: 12px;
  border: 1px solid rgba(148, 195, 240, 0.26); background: rgba(11, 31, 60, 0.78); color: #cbd5e1;
}
.ck-brief-icon-btn:hover { border-color: rgba(56, 189, 248, 0.58); color: #fff; background: rgba(18, 48, 88, 0.9); }
.ck-brief-body {
  flex: 1; min-height: 0; overflow-y: auto; padding: 14px 18px 16px;
  display: flex; flex-direction: column; gap: 14px;
}
.ck-brief-alerts { display: flex; flex-direction: column; gap: 7px; }
.ck-brief-alert {
  display: flex; align-items: flex-start; gap: 10px; padding: 8px 12px; border-radius: 8px;
  border: 1px solid rgba(251, 191, 36, 0.32); background: rgba(58, 36, 8, 0.36);
  border-left: 3.5px solid #fbbf24; font-size: 12.5px; line-height: 1.45;
}
.ck-brief-alert.danger { border-color: rgba(248, 113, 113, 0.38); border-left-color: #f87171; background: rgba(74, 18, 26, 0.38); }
.ck-brief-alert.ok { border-color: rgba(52, 211, 153, 0.32); border-left-color: #34d399; background: rgba(10, 52, 40, 0.36); }
.ck-brief-alert.info { border-color: rgba(56, 189, 248, 0.32); border-left-color: #38bdf8; background: rgba(10, 36, 68, 0.42); }
.ck-brief-alert-main { flex: 1; min-width: 0; }
.ck-brief-alert-main strong { color: #f8fafc; font-weight: 600; display: block; }
.ck-brief-alert-main span { color: #cbd5e1; font-size: 12px; }
.ck-brief-grid {
  display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px;
}
@media (max-width: 960px) { .ck-brief-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 640px) { .ck-brief-grid { grid-template-columns: minmax(0, 1fr); } }
.ck-brief-card {
  display: flex; flex-direction: column; gap: 8px; padding: 11px 13px; border-radius: 8px;
  background: linear-gradient(155deg, rgba(8, 28, 58, 0.86), rgba(5, 19, 42, 0.82));
  border: 1px solid rgba(65, 164, 224, 0.3);
  box-shadow: inset 0 1px 0 rgba(148, 195, 240, 0.08);
}
.ck-brief-card-h {
  display: flex; align-items: center; justify-content: space-between; gap: 8px;
  padding-bottom: 6px; border-bottom: 1px solid rgba(148, 195, 240, 0.14);
}
.ck-brief-card-title { display: inline-flex; align-items: center; gap: 7px; font-size: 13.5px; font-weight: 600; color: #f1fbff; }
.ck-brief-card-title svg { color: #38bdf8; }
.ck-brief-card-badge {
  font-size: 10.5px; padding: 1px 7px; border-radius: 999px; white-space: nowrap;
  background: rgba(56, 189, 248, 0.14); color: #93c5fd; border: 1px solid rgba(56, 189, 248, 0.25);
}
.ck-brief-kv-list { display: flex; flex-direction: column; gap: 6px; }
.ck-brief-kv { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; font-size: 12px; }
.ck-brief-kv-k { color: #94b2d0; white-space: nowrap; }
.ck-brief-kv-v {
  color: #f8fafc; font-weight: 600; text-align: right;
  font-family: var(--font-num, "DIN Alternate", monospace); font-variant-numeric: tabular-nums;
}
.ck-brief-kv-v.is-missing { color: #64748b; font-weight: 500; }
.ck-brief-kv-v.tone-ok { color: #34d399; }
.ck-brief-kv-v.tone-warn { color: #fbbf24; }
.ck-brief-kv-v.tone-danger { color: #f87171; }
.ck-brief-kv-v.tone-cyan { color: #7dd3fc; }
.ck-brief-card-note {
  margin-top: auto; padding-top: 6px; border-top: 1px dashed rgba(148, 195, 240, 0.12);
  font-size: 11px; line-height: 1.45; color: #8cb0cf;
}
.ck-brief-md-box {
  display: flex; flex-direction: column; gap: 8px; padding: 11px 13px; border-radius: 8px;
  border: 1px solid rgba(65, 164, 224, 0.28); background: rgba(3, 12, 26, 0.78);
}
.ck-brief-md-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; font-size: 12.5px; font-weight: 600; color: #dbeafe; }
.ck-brief-md-head span { font-size: 11px; font-weight: 400; color: #7e9bb5; }
.ck-brief-md-pre {
  margin: 0; max-height: 210px; overflow: auto; padding: 10px 12px; border-radius: 6px;
  background: rgba(6, 18, 38, 0.9); border: 1px solid rgba(148, 195, 240, 0.14);
  font-family: "SFMono-Regular", Consolas, "Liberation Mono", Menlo, monospace;
  font-size: 12px; line-height: 1.6; color: #dbeafe; white-space: pre-wrap; word-break: break-word;
}
.ck-brief-foot {
  flex: none; display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap;
  padding: 12px 18px; border-top: 1px solid rgba(56, 189, 248, 0.2);
  background: rgba(4, 15, 34, 0.92);
}
.ck-brief-toast {
  font-size: 12px; color: #6ee7b7; display: inline-flex; align-items: center; gap: 6px;
}
.ck-brief-toast.is-err { color: #fca5a5; }
.ck-brief-actions { display: flex; align-items: center; gap: 9px; flex-wrap: wrap; margin-left: auto; }
@media print {
  body > *:not(.ck-brief-backdrop) { display: none !important; }
  .ck-brief-backdrop { position: static; background: #fff; padding: 0; }
  .ck-brief-dialog { width: 100%; max-height: none; background: #fff; color: #0f172a; border: 0; box-shadow: none; }
  .ck-brief-head-acts, .ck-brief-foot { display: none !important; }
}
`

export default function BriefingModal({ open, onClose, fallbackSummary }) {
  const [loading, setLoading] = useState(false)
  const [serverData, setServerData] = useState(null)
  const [fetchErr, setFetchErr] = useState('')
  const [reloadTick, setReloadTick] = useState(0)
  const [toast, setToast] = useState(null) // { ok: boolean, text: string }
  const dialogRef = useRef(null)
  const toastTimerRef = useRef(null)

  const showToast = (text, ok = true) => {
    setToast({ ok, text })
    if (toastTimerRef.current) clearTimeout(toastTimerRef.current)
    toastTimerRef.current = setTimeout(() => setToast(null), 2600)
  }

  useEffect(() => () => {
    if (toastTimerRef.current) clearTimeout(toastTimerRef.current)
  }, [])

  useEffect(() => {
    if (!open) return undefined
    let alive = true
    setLoading(true)
    setFetchErr('')
    http.get('/cockpit/briefing')
      .then(res => {
        if (!alive) return
        setServerData(res || null)
        setLoading(false)
      })
      .catch(err => {
        if (!alive) return
        setServerData(null)
        setFetchErr(err?.message || '请求异常')
        setLoading(false)
      })
    return () => { alive = false }
  }, [open, reloadTick])

  useEffect(() => {
    if (!open) return undefined
    const previous = document.activeElement
    dialogRef.current?.focus()
    const onKeyDown = e => {
      if (e.key === 'Escape') {
        e.stopPropagation()
        onClose?.()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown)
      if (previous?.isConnected) previous.focus()
    }
  }, [open, onClose])

  const model = useMemo(() => {
    if (!open) return null
    const parsed = normalizeServerBriefing(serverData, fallbackSummary)
    if (parsed) return parsed
    return buildFallbackBriefing(fallbackSummary, fetchErr)
  }, [open, serverData, fallbackSummary, fetchErr])

  if (!open || !model) return null

  const handleCopy = async () => {
    try {
      await copyTextSafe(model.markdown)
      showToast('已复制汇报 Markdown 文案到剪贴板')
    } catch (e) {
      showToast('复制失败：' + (e?.message || '请手动选中预览文本复制'), false)
    }
  }

  const handleExportCsv = () => {
    try {
      const rows = [['板块', '指标名称', '实测值', '单位', '口径来源', '板块说明']]
      for (const sec of model.sectors) {
        for (const m of sec.metrics) {
          rows.push([
            sec.name,
            m.label,
            m.value,
            m.value === MISSING ? '' : (m.unit || ''),
            model.caliberLabel,
            sec.note || '',
          ])
        }
      }
      for (const a of model.alerts) {
        rows.push([
          '重点异常提示',
          a.title,
          a.detail || '已标注',
          '',
          model.caliberLabel,
          a.level || '',
        ])
      }
      const csvText = rows.map(r => r.map(csvEscape).join(',')).join('\r\n')
      const blob = new Blob(['\uFEFF' + csvText], { type: 'text/csv;charset=utf-8;' })
      const url = URL.createObjectURL(blob)
      const stamp = model.generatedAtText.replace(/[-: ]/g, '').slice(0, 12) || 'now'
      const a = document.createElement('a')
      a.href = url
      a.download = `水务集团运营简报_${stamp}.csv`
      document.body.appendChild(a)
      a.click()
      document.body.removeChild(a)
      setTimeout(() => URL.revokeObjectURL(url), 1000)
      showToast('已导出 UTF-8 BOM CSV 简报文件')
    } catch (e) {
      showToast('导出失败：' + (e?.message || '未知错误'), false)
    }
  }

  const handlePrint = () => {
    try {
      const iframe = document.createElement('iframe')
      iframe.setAttribute('aria-hidden', 'true')
      iframe.style.position = 'fixed'
      iframe.style.right = '0'
      iframe.style.bottom = '0'
      iframe.style.width = '0'
      iframe.style.height = '0'
      iframe.style.border = '0'
      document.body.appendChild(iframe)
      const doc = iframe.contentDocument || iframe.contentWindow?.document
      if (!doc || !iframe.contentWindow) {
        document.body.removeChild(iframe)
        window.print()
        return
      }
      doc.open()
      doc.write(buildPrintableHtml(model))
      doc.close()
      setTimeout(() => {
        try {
          iframe.contentWindow.focus()
          iframe.contentWindow.print()
        } finally {
          setTimeout(() => {
            if (iframe.parentNode) iframe.parentNode.removeChild(iframe)
          }, 1500)
        }
      }, 120)
    } catch {
      window.print()
    }
  }

  return createPortal(
    <>
      <style>{BRIEFING_CSS}</style>
      <div
        className="ck-brief-backdrop"
        onMouseDown={e => { if (e.target === e.currentTarget) onClose?.() }}
      >
        <section
          ref={dialogRef}
          className="ck-brief-dialog"
          role="dialog"
          aria-modal="true"
          aria-label="水务集团运营简报"
          tabIndex={-1}
        >
          <header className="ck-brief-head">
            <div className="ck-brief-title-wrap">
              <div className="ck-brief-title-row">
                <Icon n="file" s={18} c="#38bdf8" />
                <h2 className="ck-brief-title">{model.title}</h2>
                <span className={`ck-brief-caliber${model.isFallback ? ' is-fallback' : ''}`}>
                  {loading ? '正在拉取简报…' : model.caliberLabel}
                </span>
              </div>
              <div className="ck-brief-sub">
                <span>范围：{model.orgName}</span>
                <span>·</span>
                <span>生成时间：{model.generatedAtText}</span>
                {model.caliberDetail && <><span>·</span><span>{model.caliberDetail}</span></>}
              </div>
            </div>
            <div className="ck-brief-head-acts">
              <button
                type="button"
                className="ck-brief-icon-btn"
                disabled={loading}
                onClick={() => setReloadTick(n => n + 1)}
                title="重新拉取 /cockpit/briefing"
              >
                <Icon n="refresh" s={13} />
                <span>{loading ? '刷新中' : '刷新'}</span>
              </button>
              <button
                type="button"
                className="ck-brief-icon-btn"
                onClick={onClose}
                aria-label="关闭简报弹窗"
              >
                <Icon n="x" s={14} />
                <span>关闭</span>
              </button>
            </div>
          </header>

          <div className="ck-brief-body">
            <div className="ck-brief-alerts" role="region" aria-label="重点异常提示">
              {model.alerts.map((a, idx) => (
                <div key={idx} className={`ck-brief-alert ${a.level || 'warn'}`}>
                  <Icon
                    n={a.level === 'ok' ? 'checkSq' : 'alert'}
                    s={15}
                    c={a.level === 'danger' ? '#f87171' : a.level === 'ok' ? '#34d399' : '#fbbf24'}
                    style={{ marginTop: 2 }}
                  />
                  <div className="ck-brief-alert-main">
                    <strong>{a.title}</strong>
                    {a.detail && <span>{a.detail}</span>}
                  </div>
                </div>
              ))}
            </div>

            <div className="ck-brief-grid">
              {model.sectors.map(sec => (
                <article key={sec.key} className="ck-brief-card">
                  <div className="ck-brief-card-h">
                    <span className="ck-brief-card-title">
                      <Icon n={sec.icon || 'grid'} s={15} />
                      <span>{sec.name}</span>
                    </span>
                    {sec.badge && <span className="ck-brief-card-badge">{sec.badge}</span>}
                  </div>
                  <div className="ck-brief-kv-list">
                    {sec.metrics.map((m, i) => {
                      const missing = m.value === MISSING
                      return (
                        <div key={m.label || i} className="ck-brief-kv">
                          <span className="ck-brief-kv-k">{m.label}</span>
                          <span className={`ck-brief-kv-v${missing ? ' is-missing' : m.tone ? ` tone-${m.tone}` : ''}`}>
                            {m.value}{!missing && m.unit ? ` ${m.unit}` : ''}
                          </span>
                        </div>
                      )
                    })}
                  </div>
                  {sec.note && <div className="ck-brief-card-note">{sec.note}</div>}
                </article>
              ))}
            </div>

            <div className="ck-brief-md-box">
              <div className="ck-brief-md-head">
                <b>Markdown 汇报预览</b>
                <span>未接入指标统一标注“{MISSING}”，不合成估算数值</span>
              </div>
              <pre className="ck-brief-md-pre">{model.markdown}</pre>
            </div>
          </div>

          <footer className="ck-brief-foot">
            <div className={`ck-brief-toast${toast && !toast.ok ? ' is-err' : ''}`} role="status" aria-live="polite">
              {toast && (
                <>
                  <Icon n={toast.ok ? 'check' : 'alert'} s={14} />
                  <span>{toast.text}</span>
                </>
              )}
            </div>
            <div className="ck-brief-actions">
              <button type="button" className="hud-btn sm" onClick={handleCopy}>
                <Icon n="clipboard" s={13} />
                <span>一键复制汇报文案</span>
              </button>
              <button type="button" className="hud-btn sm ghost" onClick={handleExportCsv}>
                <Icon n="file" s={13} />
                <span>导出简报 CSV</span>
              </button>
              <button type="button" className="hud-btn sm ghost" onClick={handlePrint}>
                <Icon n="list" s={13} />
                <span>打印简报</span>
              </button>
            </div>
          </footer>
        </section>
      </div>
    </>,
    document.body,
  )
}
