import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../api'
import { Pager, fmt } from '../../components/ui'
import { HudChart, HudDeepLink, HudKpi, HudKpis, HudKv, HudPanel, HudRankBar, HudSeg, HudTag, Icon } from '../../components/hud'
import { aiApi } from './api'
import { P5Overlay, P5Vision } from './P5Catalog'
import { C, EngineBadge, LEG, PageAbility, Verdict, lvTag, tm } from './common'
import { loadVisionEvents, VisionEventLinks } from './pro/Vision'
import { VISION_SCENES, visionScene } from './pro/domain'
import './ai.css'

// T23 · D AI 研判范式：顶部 KPI + 四大专业视觉场景筛选条 + 左栏识别事件队列 + 中央（视觉算法仓 / 事件研判）+ 右栏（识别趋势 / 厂站分布）
// 写操作（均为原页面已有调用）：预警确认（visionEventUpdate confirmed/false，确认属实挂在 AI 卡「一键采纳」上）、
// 一键派单（workorderCreate 草稿 + visionEventUpdate workorder）；其余办理深链业务系统
const ST = { pending: ['amber', '待复核'], confirmed: ['green', '已确认'], false: ['gray', '误报'], workorder: ['cyan', '已转工单'] }
const stTag = s => <HudTag c={ST[s]?.[0] || 'gray'}>{ST[s]?.[1] || s}</HudTag>
const CAT_C = { 安全: 'red', 工艺: 'cyan', 管网: 'orange', 环境: 'amber', 河湖: 'cyan', 防汛: 'blue', 仪表: 'ai' }
const ALGO_C = {
  helmet: C.warn,
  intrusion: C.orange,
  confined: '#f59e0b',
  ppe: C.warn,
  fire: C.danger,
  float: C.primary,
  river: '#22d3ee',
  river_float: '#22d3ee',
  four_chaos: '#06b6d4',
  flood: '#60a5fa',
  waterlogging: '#60a5fa',
  water_gauge: '#38bdf8',
  flood_gauge: '#38bdf8',
  meter: '#c084fc',
  meter_ocr: '#c084fc',
  ocr: '#c084fc',
  liquid_level: '#a78bfa',
  cover: C.ai,
  overflow: C.aqua,
}
const SCENE_META = {
  river: { color: '#22d3ee', short: '河湖四乱/漂浮物' },
  flood: { color: '#60a5fa', short: '内涝积水尺' },
  safety: { color: '#fbbf24', short: '安全着装/围栏' },
  meter: { color: '#c084fc', short: '仪表/液位读取' },
  other: { color: '#2dd4bf', short: '其他工艺/管网' },
}
const FALLBACK_COLORS = [C.primary, C.aqua, C.warn, C.orange, C.ai, C.danger, '#60a5fa', '#c084fc']

function algoColor(code, event) {
  if (code && ALGO_C[code]) return ALGO_C[code]
  const sc = event ? resolveVisionScene(event) : ''
  if (sc && SCENE_META[sc]) return SCENE_META[sc].color
  if (!code) return C.primary
  let h = 0
  for (let i = 0; i < code.length; i++) h = (h * 31 + code.charCodeAt(i)) >>> 0
  return FALLBACK_COLORS[h % FALLBACK_COLORS.length]
}

// 统一水务四大专业视觉场景归属：优先采用后端显式 scene，再按算法标识优先判定，防止摄像头位置关键词误串类（如 flood_gauge 误入 meter）
export function resolveVisionScene(event = {}) {
  const rawScene = String(event.scene || event.sceneCode || '').trim().toLowerCase()
  if (['river', 'flood', 'safety', 'meter', 'other'].includes(rawScene)) return rawScene
  if (/河湖|四乱|水面漂浮/.test(event.scene || '')) return 'river'
  if (/内涝|积水尺/.test(event.scene || '')) return 'flood'
  if (/安全着装|有限空间|电子围栏/.test(event.scene || '')) return 'safety'
  if (/仪表|液位读取/.test(event.scene || '')) return 'meter'

  const algoText = [event.algo, event.algoName].join(' ')
  if (/flood|waterlog|water.?gauge|flood.?gauge|staff.?gauge|ponding|积水|内涝/i.test(algoText)) return 'flood'
  if (/river|four.?chaos|siluan|shoreline|illegal.?dump|river.?float|河湖|河道|岸线|四乱|水面漂浮/i.test(algoText)) return 'river'
  if (/meter|ocr|dial|liquid.?level|water.?level.?read|gauge|仪表|表盘|液位读取|液位计/i.test(algoText)) return 'meter'
  if (/helmet|intrusion|fire|ppe|safety|confined|vest|fence|安全帽|着装|有限空间|电子围栏|烟火|闯入/i.test(algoText)) return 'safety'

  const locText = [event.cameraName, event.location].join(' ')
  if (/flood|waterlog|积水|内涝|积水尺/i.test(locText)) return 'flood'
  if (/河湖|河道|岸线|四乱|river|illegal.?dump/i.test(locText)) return 'river'
  if (/meter|ocr|仪表|表盘|液位读取/i.test(locText)) return 'meter'
  if (/confined|有限空间|电子围栏/i.test(locText)) return 'safety'
  return visionScene(event)
}

// 统一事件研判类别（安全帽 / 井盖缺失 / 溢流 / 河湖漂浮物 / 积水尺 / 仪表 OCR / 电子围栏 / 烟火 / 厂区浮泥）
function eventKind(e = {}) {
  const sc = resolveVisionScene(e)
  const algo = [e.algo, e.algoName].join(' ').toLowerCase()
  if (/fire|烟火|火焰|烟雾/.test(algo)) return 'fire'
  if (/cover|井盖/.test(algo)) return 'cover'
  if (/overflow|溢流|冒溢|漫溢/.test(algo)) return 'overflow'
  if (/helmet|ppe|安全帽|着装|反光衣/.test(algo)) return 'helmet'
  if (/intrusion|confined|fence|闯入|围栏|有限空间/.test(algo)) return 'intrusion'
  if (sc === 'flood' || /flood|waterlog|积水|内涝/.test(algo)) return 'flood'
  if (sc === 'meter' || /meter|ocr|gauge|仪表|表盘|液位/.test(algo)) return 'meter'
  if (sc === 'river' || /river|四乱|岸线/.test(algo)) return 'river'
  if (/float|浮泥|漂浮|泡沫/.test(algo)) return 'float'
  return sc === 'safety' ? 'helmet' : 'overflow'
}

const KIND_SPEC = {
  helmet: {
    tag: 'PPE-安全着装',
    woType: '安全',
    assignee: '安全员',
    basis: e => `YOLOv8 人员与头部安全帽双阶段识别：于${e.cameraName}视野内检出作业人员未规范佩戴安全帽/反光背心，持续越阈触发合规预警。`,
    advice: ['现场广播提醒并通知班组长到场纠正作业着装', '纳入班组安全考核，连续违规进入安全教育与门禁复核'],
  },
  intrusion: {
    tag: 'FENCE-围栏越界',
    woType: '安全',
    assignee: '安全员',
    basis: e => `电子围栏区域越界与有限空间监护判定：${e.cameraName}警戒线内检出未经授权人员轨迹停留，需核对作业票与气体检测状态。`,
    advice: ['立即调取前后 5 分钟录像核实人员身份与有限空间作业票', '无授权进入时通知安保/当班安全员到场，并复核门禁与围栏告警'],
  },
  fire: {
    tag: 'FIRE-烟火监测',
    woType: '安全',
    assignee: '安全员',
    basis: e => `烟雾/火焰双分支特征检测：在${e.cameraName}局部区域检出高温闪烁与烟羽扩散特征，已结合时序连续帧抑制水汽反光误报。`,
    advice: ['立即通知中控室与安全员现场核查，必要时启动消防应急预案', '确认为误报时检查镜头视野内蒸汽、反光或强光干扰源'],
  },
  cover: {
    tag: 'MH-井盖缺失',
    woType: '巡检',
    assignee: '管网养护班',
    basis: e => `道路检查井结构异常检测：${e.cameraName}路面井口呈现盖体缺失/移位裸露暗腔特征，周边未见合规施工围挡，存在坠落隐患。`,
    advice: ['派管网养护班 2 小时内设置安全围挡并核实井号补装防坠网与井盖', '同步上报市政道路协同处置，排查周边关联检查井盗失/沉降风险'],
  },
  overflow: {
    tag: 'OF-溢流预警',
    woType: '巡检',
    assignee: '管网养护班',
    basis: e => `水体越界语义分割与液位联判：${e.cameraName}井口/排口/前池水面像素突破正常边线并呈漫流扩展态势，需复核晴天溢流或外水顶托。`,
    advice: ['核查上游泵站运行负荷、拍门工况与近期降雨，必要时启动应急调蓄/抽排', '对溢流点位取样留证，复核管网淤堵与过流能力'],
  },
  river: {
    tag: 'RIVER-四乱/漂浮',
    woType: '巡检',
    assignee: '河湖巡查班',
    basis: e => `河湖岸线与水面语义分割：${e.cameraName}河道断面检出成片水面漂浮物聚集或岸线“四乱”侵占目标，覆盖比例异常需组织核查清理。`,
    advice: ['派河湖巡查与水面保洁力量核实具体桩号、漂浮物面积及岸线侵占情况', '联动河长办与上游排口监测，溯源垃圾/水草漂浮来向并形成闭环台账'],
  },
  float: {
    tag: 'SLUDGE-工艺浮泥',
    woType: '工艺调整',
    assignee: '工艺班组',
    basis: e => `工艺池水面语义分割：${e.cameraName}池面检出浮泥或异常泡沫片区，特征纹理与正常清水面差异显著，提示需核查泥水分离与排泥工况。`,
    advice: ['检查二沉池排泥阀、刮泥机运行与 SV30/DO 指标，排查反硝化浮泥', '持续异常时核查污泥膨胀风险，按工艺规程微调回流比或投加药剂'],
  },
  flood: {
    tag: 'FLOOD-积水尺识别',
    woType: '防汛',
    assignee: '防汛抢险班',
    basis: e => `内涝水面分割与水尺刻度联检：${e.cameraName}道路积水漫过基准水尺零点并触发淹没深度阈值，水尺刻度与倒影特征稳定，需联动防汛研判。`,
    advice: ['结合排水防汛驾驶舱核查立交/易涝点涨水速率与下游雨水管网水位', '积水超警戒深度时通知防汛抢险班前置移动泵车、设置交通警示并启动强排'],
  },
  meter: {
    tag: 'OCR-仪表/液位读取',
    woType: '巡检',
    assignee: '仪表运维班',
    basis: e => `表计目标定位与 OCR 读数校验：${e.cameraName}完成表盘/液位尺区域精确定位与刻度字符识别，读数超出预设稳态区间或与在线远传存在偏差。`,
    advice: ['核对视觉 OCR 读数与 SCADA 在线遥测值偏差，排查表计结垢、遮挡或指针卡涩', '确认为真实工况偏离时通知工艺/设备人员现场复核阀门与液位控制'],
  },
}

const STATUS = [{ k: '', t: '全部' }, { k: 'pending', t: '待复核' }, { k: 'confirmed', t: '已确认' }, { k: 'false', t: '误报' }, { k: 'workorder', t: '转工单' }]
const SIZE = 16
const LV_NAME = { 1: '紧急', 2: '重要', 3: '一般' }

const csvCell = v => {
  const s = v == null || v === '' || (typeof v === 'number' && !Number.isFinite(v)) ? '--' : String(v)
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

function downloadVisionCsv(headers, rows, prefix) {
  const lines = [headers.map(csvCell).join(','), ...rows.map(r => r.map(csvCell).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\n')], { type: 'text/csv;charset=utf-8' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = `${prefix}_${new Date().toISOString().slice(0, 10)}.csv`
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

export default function Vision() {
  const [ov, setOv] = useState(null)
  const [err, setErr] = useState('')
  const [algo, setAlgo] = useState('')
  const [status, setStatus] = useState('')
  const [scene, setScene] = useState('')
  const [page, setPage] = useState(1)
  const [ev, setEv] = useState(null)
  const [allEvents, setAllEvents] = useState(null)
  const [cur, setCur] = useState(null)
  const [showCatalog, setShowCatalog] = useState(false)

  const loadOv = () => aiApi.visionOverview().then(setOv).catch(e => setErr(e.message))
  useEffect(() => { loadOv() }, [])

  // 按复核状态拉取全量事件，确保顶栏四大场景卡片计数始终与当前状态联动且准确
  useEffect(() => {
    let active = true
    setAllEvents(null)
    loadVisionEvents({ status: status || undefined }, () => active).then(list => {
      if (active) { setAllEvents(list); setErr('') }
    }).catch(e => { if (active) { setErr(e.message); setAllEvents([]) } })
    return () => { active = false }
  }, [status])

  const algos = ov?.algos || []
  const avgAcc = algos.length ? algos.reduce((a, x) => a + x.accuracy, 0) / algos.length : null
  const fr = (() => {
    let f = 0, n = 0
    algos.forEach(a => {
      const reviewed = Math.max(0, (a.week || 0) - (a.pending || 0))
      f += a.falseRate * reviewed
      n += reviewed
    })
    return n ? f / n : 0
  })()

  // 右上「近 7 天识别趋势」：禁用动画 + 图例清爽换行防贴边
  const trendOpt = useMemo(() => {
    if (!ov) return null
    const count = ov.algos?.length || 0
    const legendRows = Math.max(1, Math.ceil(count / 3))
    const gridTop = Math.min(72, 22 + legendRows * 18)
    return {
      animation: false,
      grid: { left: 8, right: 12, top: gridTop, bottom: 6, containLabel: true },
      legend: {
        ...LEG,
        top: 2,
        left: 6,
        right: 6,
        itemWidth: 10,
        itemHeight: 8,
        itemGap: 10,
        padding: [2, 4, 4, 4],
        textStyle: { color: '#b7d7f5', fontSize: 11 },
      },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, confine: true },
      xAxis: { type: 'category', data: ov.days, axisLabel: { color: '#9ec5e6', fontSize: 11 } },
      yAxis: { type: 'value', minInterval: 1, axisLabel: { color: '#9ec5e6', fontSize: 11 } },
      series: ov.algos.map(a => ({
        name: a.name.replace(/识别|佩戴/g, ''),
        type: 'bar',
        stack: 'a',
        barWidth: 12,
        color: algoColor(a.code, a),
        data: a.trend,
      })),
    }
  }, [ov])

  const sceneCounts = useMemo(() => {
    const out = { river: 0, flood: 0, safety: 0, meter: 0, other: 0 }
    if (!allEvents) return out
    for (const e of allEvents) {
      const k = resolveVisionScene(e)
      out[k] = (out[k] || 0) + 1
    }
    return out
  }, [allEvents])

  const sceneEvents = useMemo(() => {
    if (!allEvents) return null
    return allEvents.filter(e => {
      if (scene && resolveVisionScene(e) !== scene) return false
      if (algo && e.algo !== algo) return false
      return true
    })
  }, [allEvents, scene, algo])

  const pageEvents = useMemo(() => sceneEvents?.slice((page - 1) * SIZE, page * SIZE) || [], [sceneEvents, page])

  useEffect(() => {
    if (!sceneEvents) return
    setEv({ list: pageEvents, total: sceneEvents.length })
    setCur(current => pageEvents.find(e => e.id === current?.id) || pageEvents[0] || null)
  }, [sceneEvents, pageEvents])

  const pickAlgo = code => {
    setAlgo(code)
    if (code && scene && allEvents) {
      const hasMatch = allEvents.some(e => e.algo === code && resolveVisionScene(e) === scene)
      if (!hasMatch) setScene('')
    }
    setPage(1)
  }
  const pickStatus = s => { setStatus(s); setPage(1) }
  const pickScene = value => {
    const next = value === scene && value !== '' ? '' : value
    setScene(next)
    if (next && algo && allEvents) {
      const hasMatch = allEvents.some(e => e.algo === algo && resolveVisionScene(e) === next)
      if (!hasMatch) setAlgo('')
    }
    setPage(1)
  }
  const onUpdated = e => {
    setCur(e)
    setAllEvents(list => list?.map(y => y.id === e.id ? e : y) || list)
    loadOv()
  }
  const lv = ov?.levels || {}
  const activeAlgoName = algo ? (algos.find(a => a.code === algo)?.name || algo) : ''
  const activeSceneName = scene ? (VISION_SCENES.find(s => s.key === scene)?.name || (scene === 'other' ? '其他工艺管网事件' : scene)) : '全部四大场景'

  const exportLedgerCsv = () => {
    if (!sceneEvents?.length) return
    const headers = ['事件ID', '视觉场景', '场景编码', '算法名称', '算法编码', '厂站/区域', '位置分类', '摄像头', '告警等级', '复核状态', '识别置信度(%)', '识别时间', '复核人', '关联预警ID', '关联工单ID']
    const rows = sceneEvents.map(e => {
      const scKey = resolveVisionScene(e)
      const scInfo = VISION_SCENES.find(s => s.key === scKey)
      const scLabel = scInfo?.name || (scKey === 'other' ? '其他工艺/管网事件' : '--')
      return [
        e.id,
        scLabel,
        scKey,
        e.algoName,
        e.algo,
        e.plantName,
        e.location,
        e.cameraName,
        LV_NAME[e.level] || e.level,
        ST[e.status]?.[1] || e.status,
        e.confidence != null && Number.isFinite(e.confidence) ? Math.round(e.confidence * 100) : null,
        tm(e.createdAt),
        e.reviewer || '待人工复核',
        e.alarmId > 0 ? e.alarmId : null,
        e.woId > 0 ? e.woId : null,
      ]
    })
    downloadVisionCsv(headers, rows, `AI视觉识别告警事件台账_${activeSceneName}`)
  }

  return <><div className="grid ai-stage ai-pro-page" style={{ gridTemplateRows: 'auto auto minmax(0,1fr)' }}>
    <HudKpis>
      <HudKpi k="接入摄像头" icon="camera" v={ov ? `${ov.cameras.online}/${ov.cameras.total}` : null}
        sub={ov ? `在线率 ${fmt(ov.cameras.online / Math.max(1, ov.cameras.total) * 100, 1)}%` : '加载中…'} />
      <HudKpi k="识别事件" icon="eye" kind="dual" title={ov ? `近7天：紧急 ${lv[1] || 0} · 重要 ${lv[2] || 0} · 一般 ${lv[3] || 0}` : undefined}
        sv={[{ k: '今日', v: ov?.today, unit: '起', n: 0 }, { k: '近7天', v: ov?.week, unit: '起', n: 0 }]} />
      <HudKpi k="待人工复核" icon="checkSq" v={ov?.pending} n={0} unit="起" sub="AI 识别结果需人工确认"
        glow={ov?.pending ? 'warn' : undefined} color={ov?.pending ? 'var(--hud-warn)' : undefined} />
      <HudKpi k="算法平均准确率" icon="target" kind="gauge" v={avgAcc != null ? avgAcc * 100 : null} n={1} unit="%"
        pct={avgAcc != null ? avgAcc * 100 : 0} ringColor="var(--hud-ok)" sub={`${algos.length} 个算法在线`} />
      <HudKpi k="近7天误报率" icon="shield" v={ov ? fr * 100 : null} n={1} unit="%" sub="误报 ÷ 已复核" />
    </HudKpis>

    <section className="ai-pro-context ai-vision-scenes" aria-label="水务四大专业视觉场景">
      <div className="ai-pro-heading">
        <strong>水务四大专业视觉场景</strong>
        <HudTag c="cyan">专业分组筛选</HudTag>
        {activeAlgoName && <button type="button" className="hud-btn ghost sm ai-scene-clear" onClick={() => pickAlgo('')}>
          <Icon n="x" s={12} />算法：{activeAlgoName}
        </button>}
        <span className="ai-pro-note ai-vision-scene-hint">计数实时联动当前复核状态；点击卡片过滤左侧事件队列</span>
        <button type="button" className="hud-btn ghost sm" disabled={!sceneEvents?.length}
          title={sceneEvents?.length ? `导出当前筛选「${activeSceneName}」告警事件台账（${sceneEvents.length} 条，UTF-8 CSV）` : '当前筛选下暂无识别事件可导出'}
          onClick={exportLedgerCsv}>
          <Icon n="file" s={13} />导出事件台账 CSV{sceneEvents?.length ? `（${sceneEvents.length}）` : ''}
        </button>
      </div>
      <div className="ai-pro-scenes" role="group" aria-label="选择视觉场景">
        <button type="button" aria-pressed={!scene} className={!scene ? 'is-selected' : ''} onClick={() => pickScene('')}>
          <div className="ai-sc-top"><span className="ai-sc-dot" style={{ background: 'var(--hud-primary)' }} /><strong>全部场景</strong></div>
          <span>全视角视觉事件汇总</span>
          <b>{allEvents == null ? '…' : allEvents.length}<small>起</small></b>
        </button>
        {VISION_SCENES.map(sc => {
          const meta = SCENE_META[sc.key] || SCENE_META.other
          const cnt = allEvents == null ? null : sceneCounts[sc.key]
          return <button type="button" key={sc.key} aria-pressed={scene === sc.key}
            className={(scene === sc.key ? 'is-selected' : '') + (cnt === 0 ? ' is-zero' : '')}
            style={{ '--sc-accent': meta.color }}
            onClick={() => pickScene(sc.key)}>
            <div className="ai-sc-top"><span className="ai-sc-dot" style={{ background: meta.color }} /><strong>{sc.name}</strong></div>
            <span>{sc.note}</span>
            <b>{cnt == null ? '…' : cnt}<small>起</small></b>
          </button>
        })}
        <button type="button" aria-pressed={scene === 'other'}
          className={(scene === 'other' ? 'is-selected' : '') + (allEvents != null && sceneCounts.other === 0 ? ' is-zero' : '')}
          style={{ '--sc-accent': SCENE_META.other.color }}
          onClick={() => pickScene('other')}>
          <div className="ai-sc-top"><span className="ai-sc-dot" style={{ background: SCENE_META.other.color }} /><strong>其他工艺 / 管网事件</strong></div>
          <span>厂区浮泥 / 井盖 / 排口溢流</span>
          <b>{allEvents == null ? '…' : sceneCounts.other}<small>起</small></b>
        </button>
      </div>
    </section>

    <div className="grid ai-fill" style={{ gridTemplateColumns: '300px minmax(0,1fr) 380px' }}>
      <HudPanel title="识别事件队列" icon="list" ext={<div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
        <HudTag c="cyan"><span className="num">{sceneEvents?.length ?? 0}</span> 起</HudTag>
        <button type="button" className="hud-btn ghost sm" disabled={!sceneEvents?.length}
          title={sceneEvents?.length ? '导出当前队列告警事件台账 CSV' : '暂无可导出事件'}
          onClick={exportLedgerCsv}><Icon n="file" s={12} />导出 CSV</button>
      </div>}>
        <div style={{ marginBottom: 10 }}><HudSeg value={status} onChange={pickStatus} items={STATUS} /></div>
        <div className="ai-scroll">
          {!ev ? <div className="hud-empty">{err || '加载中…'}</div> : !ev.list.length ? <div className="hud-empty">没有符合条件的识别事件</div> :
            <div className="hud-alerts">{ev.list.map(e => {
              const dotColor = algoColor(e.algo, e)
              const scMeta = SCENE_META[resolveVisionScene(e)] || SCENE_META.other
              return <div key={e.id} className={`hud-alert-row click lv${e.level || 4} ai-qrow${cur?.id === e.id ? ' on' : ''}`} onClick={() => setCur(e)} title={e.cameraName}>
                <div className="ai-qrow-b">
                  <div className="h"><i className="ai-dot" style={{ background: dotColor }} /><span className="hud-alert-title">{e.algoName}</span>{lvTag(e.level)}{stTag(e.status)}</div>
                  <div className="m"><span>{e.plantName}</span><span className="ell">{e.cameraName}</span><span className="num">{tm(e.createdAt)}</span><span className="num">{Math.round(e.confidence * 100)}%</span></div>
                  <div className="ai-qrow-scene"><span className="ai-qscene-pill" style={{ '--sc-c': scMeta.color }}>{scMeta.short}</span><VisionEventLinks event={e} compact /></div>
                </div>
              </div>
            })}</div>}
        </div>
        {sceneEvents?.length > SIZE && <div className="ai-pager"><Pager page={page} size={SIZE} total={sceneEvents.length} onChange={setPage} /></div>}
      </HudPanel>

      <div className="ai-col">
        <HudPanel ai title={<>视觉算法仓<EngineBadge suffix="视觉 AI" /></>} style={{ flex: '0 1 206px', minHeight: 0, maxHeight: 206 }}
          ext={<>{algo ? <button className="hud-btn ghost sm" onClick={() => pickAlgo('')}><Icon n="x" s={12} />全部算法</button> : <PageAbility nav2="视觉算法" />}
            <button className="hud-btn ghost sm" onClick={() => setShowCatalog(true)}>完整场景目录</button><HudDeepLink inline to="/biz/config/ai-models">管理视觉算法</HudDeepLink></>}>
          {err && !ov ? <div className="hud-empty">{err}</div> : !ov ? <div className="hud-empty">加载中…</div> : !algos.length ? <div className="hud-empty">暂无接入的视觉算法</div> :
            <div className={'ai-algos' + (algos.length > 6 ? ' scroll-x' : '')}
              style={{ gridTemplateColumns: algos.length > 6 ? `repeat(${algos.length}, minmax(158px, 1fr))` : `repeat(${Math.max(algos.length, 1)}, minmax(0, 1fr))` }}>
              {algos.map(a => {
                const matchScene = !scene || resolveVisionScene(a) === scene
                return <AlgoCard key={a.code} a={a} on={algo === a.code} dim={!matchScene} onClick={() => pickAlgo(algo === a.code ? '' : a.code)} />
              })}</div>}
        </HudPanel>
        <EventDetail e={cur} algos={algos} onUpdated={onUpdated} />
      </div>

      <div className="ai-col">
        <HudPanel title="近7天识别趋势" icon="chart" ext="按算法堆叠" flex={1}>
          {trendOpt ? <HudChart option={trendOpt} /> : <div className="hud-empty">{err || '加载中…'}</div>}
        </HudPanel>
        <HudPanel title="各厂事件分布" icon="factory" ext={<span>近7天 · <b className="num">{ov?.byPlant?.length || 0}</b> 座厂</span>} flex={1}>
          <HudRankBar items={ov ? (ov.byPlant || []).map(p => ({ name: p.name, v: p.count })) : null} unit="起" n={0} avg limit={8} empty="近7天无识别事件" />
        </HudPanel>
      </div>
    </div>
  </div>{showCatalog && <P5Overlay onClose={() => setShowCatalog(false)}><P5Vision /></P5Overlay>}</>
}

function AlgoCard({ a, on, dim, onClick }) {
  const color = algoColor(a.code, a)
  const opt = useMemo(() => ({
    animation: false,
    grid: { left: 0, right: 0, top: 4, bottom: 0 },
    xAxis: { type: 'category', show: false, data: a.trend.map((_, i) => i) },
    yAxis: { type: 'value', show: false },
    tooltip: { show: false },
    series: [{ type: 'bar', data: a.trend, barWidth: '55%', itemStyle: { color, opacity: .82, borderRadius: [2, 2, 0, 0] } }],
  }), [a, color])
  return <div className={'ai-algo' + (on ? ' on' : '') + (dim ? ' dim' : '')} onClick={onClick} title={`${a.algorithm} · ${a.version}\n${a.scene}`}>
    <div className="h"><b>{a.name}</b><HudTag c={CAT_C[a.category] || 'gray'}>{a.category}</HudTag></div>
    <div className="acc num">{(a.accuracy * 100).toFixed(1)}<small>% 准确率</small></div>
    <div className="g"><div>摄像头<b className="num">{a.online}/{a.cameras}</b></div><div>今日<b className={'num' + (a.today ? ' t-warn' : '')}>{a.today}</b></div><div>误报率<b className="num">{(a.falseRate * 100).toFixed(0)}%</b></div></div>
    <div className="sp">{a.trend?.length ? <HudChart option={opt} /> : null}</div>
  </div>
}

function EventDetail({ e, algos, onUpdated }) {
  const [busy, setBusy] = useState(false)
  const [draft, setDraft] = useState(null)
  const [msg, setMsg] = useState(null)
  useEffect(() => { setDraft(null); setMsg(null) }, [e?.id])
  if (!e) return <HudPanel ai title="事件研判" icon="eye" flex={1}><div className="hud-empty">选择一条识别事件</div></HudPanel>
  const a = algos.find(x => x.code === e.algo)
  const kind = eventKind(e)
  const spec = KIND_SPEC[kind] || KIND_SPEC.overflow
  const scKey = resolveVisionScene(e)
  const scInfo = VISION_SCENES.find(s => s.key === scKey)
  const scMeta = SCENE_META[scKey] || SCENE_META.other

  // 预警确认：确认属实 / 标记误报（失败时抛出，供 HudAiCard 保持未采纳）
  const review = async st => {
    setBusy(true); setMsg(null)
    try { onUpdated(await aiApi.visionEventUpdate(e.id, { status: st })) } catch (er) { setMsg({ ok: false, t: er.message }); throw er } finally { setBusy(false) }
  }
  const makeDraft = () => setDraft({
    plantId: e.plantId,
    type: spec.woType || '巡检',
    priority: e.level,
    status: 'draft',
    fromAi: true,
    assignee: spec.assignee || (e.location === '厂区' ? '安全员' : '管网养护班'),
    title: `[视觉AI] ${e.plantName} ${e.cameraName} ${e.algoName}`,
    content: `【场景】${scInfo?.name || '其他工艺/管网'}\n【识别】${e.algoName}，置信度 ${Math.round(e.confidence * 100)}%，${tm(e.createdAt)}\n【位置】${e.cameraName}\n【研判依据】${spec.basis(e)}\n【建议】${spec.advice.join('；')}\n【说明】AI 生成草稿，需人工确认后派发。`,
  })
  // 一键派单：生成工单草稿并关联事件
  const createWo = async () => {
    setBusy(true); setMsg(null)
    try {
      const wo = await api.workorderCreate(draft)
      onUpdated(await aiApi.visionEventUpdate(e.id, { status: 'workorder', woId: wo.id }))
      setDraft(null); setMsg({ ok: true, t: `已生成工单草稿 ${wo.code}，请到业务系统工单管理确认派发` })
    } catch (er) { setMsg({ ok: false, t: er.message }) } finally { setBusy(false) }
  }
  const done = e.status === 'confirmed' || e.status === 'workorder'
  const canReview = e.status !== 'false' && e.status !== 'workorder'
  const basisList = [
    `${a?.algorithm || e.algoName} ${a?.version || ''}（评估准确率 ${a ? (a.accuracy * 100).toFixed(1) : '--'}% · 分组：${scInfo?.name || '工艺/管网'}）`,
    spec.basis(e),
    `抓拍点位：${e.plantName} · ${e.location || scMeta.short} · ${tm(e.createdAt)}`,
  ]
  return <HudPanel ai title={`事件研判 · #${e.id}`} icon="eye" flex={1} ext={<><HudTag c={scKey === 'safety' ? 'amber' : scKey === 'meter' ? 'ai' : 'cyan'}>{scInfo?.name || '工艺 / 管网'}</HudTag>{lvTag(e.level)}{stTag(e.status)}</>}>
    <div className="ai-evgrid">
      <div className="ai-evl">
        <Snapshot e={e} kind={kind} spec={spec} />
        <HudKv cols={3} items={[
          { k: '厂站', v: e.plantName }, { k: '位置', v: e.location }, { k: '识别时间', v: tm(e.createdAt) },
          { k: '摄像头', v: e.cameraName }, { k: '算法版本', v: a ? `${a.algorithm} ${a.version}` : null }, { k: '复核人', v: e.reviewer || '待人工复核' },
        ]} />
      </div>
      <div className="ai-evr">
        <Verdict title={`AI 研判 · ${a?.name || e.algoName}`} conclusion={`${e.cameraName} 识别到「${e.algoName}」`} confidence={e.confidence} confLabel="识别置信度"
          basis={basisList}
          advice={spec.advice}
          onAdopt={e.status === 'false' ? undefined : () => review('confirmed')} adoptText="确认属实" adopted={done}
          extra={<>
            {canReview && <button className="hud-btn ghost sm" disabled={busy} onClick={() => review('false').catch(() => {})}><Icon n="x" s={13} />标记误报</button>}
            <HudDeepLink inline to="/biz/work/alarms" params={{ id: e.id, plantId: e.plantId }}>预警处置 · 去业务系统办理</HudDeepLink>
          </>} />

        <div className="ai-draft">
          <div className="dh"><Icon n="clipboard" s={14} c="var(--hud-ai)" /><b>处置工单</b><HudTag c="ai">AI 生成 · 需人工确认</HudTag></div>
          {e.woId > 0 ? <div className="ai-wo"><Icon n="check" s={14} c="var(--hud-ok)" />已关联工单 <b className="num">#{e.woId}</b>
            <HudDeepLink inline to="/biz/order/workorders" params={{ id: e.woId, plantId: e.plantId }}>查看工单流转</HudDeepLink></div>
            : e.status === 'false' ? <div className="ai-tip">已标记为误报，无需派单。</div>
              : draft ? <div className="ai-wo draft">
                <div className="dt">{draft.title}</div>
                <div className="dm"><span>{draft.type}</span><span>优先级 <b className="num">{draft.priority}</b></span><span>处理人 {draft.assignee}</span></div>
                <div className="da"><button className="hud-btn ghost sm" onClick={() => setDraft(null)}>取消</button>
                  <button className="hud-btn sm" disabled={busy} onClick={createWo}><Icon n="dispatch" s={13} />确认生成草稿</button></div>
              </div>
                : <div className="da"><span className="ai-tip" style={{ margin: 0 }}>根据识别结果与处置建议预填工单，确认后进入业务系统待办。</span>
                  <button className="hud-btn sm" disabled={busy} onClick={makeDraft}><Icon n="clipboard" s={13} />转工单草稿</button></div>}
          {msg && <div className={msg.ok ? 'ai-okmsg' : 'ai-err'}><Icon n={msg.ok ? 'check' : 'alert'} s={13} />{msg.t}
            {msg.ok && <HudDeepLink inline to="/biz/order/workorders" params={{ plantId: e.plantId }}>去业务系统办理</HudDeepLink>}</div>}
        </div>
      </div>
    </div>
  </HudPanel>
}

// 截图占位：按水务四大专业场景与事件类别绘制工程底图 + 专业目标框角标（演示数据无真实视频）
function Snapshot({ e, kind, spec }) {
  const bb = (() => {
    try {
      const p = JSON.parse(e.bbox)
      return Array.isArray(p) && p.length === 4 ? p : [0.36, 0.24, 0.26, 0.38]
    } catch { return [0.36, 0.24, 0.26, 0.38] }
  })()
  const W = 440, H = 248, c = algoColor(e.algo, e)
  const x = Math.max(8, Math.min(W - 88, bb[0] * W))
  const y = Math.max(20, Math.min(H - 54, bb[1] * H))
  const w = Math.max(66, Math.min(W - x - 8, bb[2] * W))
  const h = Math.max(46, Math.min(H - y - 18, bb[3] * H))
  const confPct = Math.round((e.confidence || 0) * 100)
  const shortName = (e.algoName || '').replace(/识别|佩戴/g, '') || spec.tag
  const labelText = `${shortName} ${confPct}%`
  const badgeW = Math.max(96, Math.min(W - x - 4, labelText.length * 10 + 18))
  const badgeY = y >= 22 ? y - 18 : y + h + 2
  const cx = x + w / 2, cy = y + h / 2
  const L = Math.min(12, w * 0.26, h * 0.26)
  const reading = (0.18 + ((e.id || 1) % 7) * 0.08).toFixed(2)
  const pressure = (0.32 + ((e.id || 1) % 9) * 0.05).toFixed(2)

  // 背景环境按事件类别 / 位置匹配
  const bgScene = (() => {
    if (kind === 'river') {
      return <g>
        <path d="M0 78 L440 94 L440 248 L0 248 Z" fill="#092c46" />
        <path d="M0 78 L440 94 L440 106 L0 90 Z" fill="#1b4d3e" opacity=".75" />
        <path d="M0 54 L440 68 L440 94 L0 78 Z" fill="#16293d" />
        <path d="M18 138 q45 -10 90 0 t90 0 t90 0 t90 0" stroke="#38bdf8" strokeWidth="1.2" fill="none" opacity=".32" />
        <path d="M36 184 q55 9 110 0 t110 0 t110 0" stroke="#2dd4bf" strokeWidth="1.2" fill="none" opacity=".28" />
      </g>
    }
    if (kind === 'flood') {
      return <g>
        <rect x="0" y="0" width={W} height="118" fill="#102238" />
        <rect x="0" y="118" width={W} height="130" fill="#0a2742" />
        <path d="M0 164 L190 118 L250 118 L440 164" stroke="#334b66" strokeWidth="2" fill="none" />
        <path d="M210 124 L204 236 M230 124 L236 236" stroke="#94a3b8" strokeDasharray="8 10" strokeWidth="1.5" opacity=".45" />
        <path d="M0 176 q55 -6 110 0 t110 0 t110 0 t110 0" stroke="#60a5fa" strokeWidth="1.5" fill="none" opacity=".45" />
        <path d="M0 206 q55 6 110 0 t110 0 t110 0 t110 0" stroke="#38bdf8" strokeWidth="1.3" fill="none" opacity=".35" />
      </g>
    }
    if (kind === 'meter') {
      return <g>
        <rect x="0" y="0" width={W} height={H} fill="#0a1c33" />
        <rect x="28" y="34" width={W - 56} height={H - 68} rx="6" fill="#0d2645" stroke="#1e4d7a" />
        <path d="M40 172 L400 172" stroke="#1e4d7a" strokeWidth="2" />
        <circle cx="88" cy="112" r="24" fill="#081a30" stroke="#285c8f" strokeWidth="2" />
        <rect x="332" y="64" width="26" height="108" fill="#081a30" stroke="#285c8f" />
      </g>
    }
    if (kind === 'cover') {
      return <g>
        <rect x="0" y="0" width={W} height={H} fill="#111d2b" />
        <path d="M0 210 L440 112" stroke="#263648" strokeWidth="112" />
        <path d="M0 210 L440 112" stroke="#c9b458" strokeWidth="2" strokeDasharray="16 14" opacity=".55" />
      </g>
    }
    if (kind === 'overflow') {
      return <g>
        <rect x="0" y="130" width={W} height="118" fill="#0b314d" />
        <path d="M0 140 q55 -10 110 0 t110 0 t110 0 t110 0" stroke={C.aqua} fill="none" opacity=".4" />
        <rect x="0" y="38" width={W} height="94" fill="#13263a" />
        <circle cx="220" cy="122" r="22" fill="#05101c" stroke="#4a6a8a" strokeWidth="4" />
      </g>
    }
    if (e.location === '泵站') {
      return <g>
        <rect x="0" y="160" width={W} height="88" fill="#0b2442" />
        <rect x="52" y="58" width="200" height="112" fill="#13385d" stroke="#24639a" />
        <rect x="118" y="118" width="44" height="52" fill="#0a1f36" />
        <rect x="276" y="148" width="132" height="44" fill="#0e3a5a" stroke="#2a6fa8" />
        <path d="M276 170 q33 -8 66 0 t66 0" stroke={C.aqua} fill="none" opacity=".5" />
      </g>
    }
    return <g>
      <rect x="0" y="150" width={W} height="98" fill="#0a2240" />
      <rect x="30" y="68" width="142" height="92" fill="#123a63" stroke="#1d5a8f" />
      <rect x="42" y="82" width="30" height="20" fill="#1e5fa0" />
      <rect x="92" y="82" width="30" height="20" fill="#1e5fa0" />
      <ellipse cx="320" cy="170" rx="100" ry="26" fill="#0f3b5e" stroke="#2a6fa8" />
      <ellipse cx="320" cy="166" rx="84" ry="19" fill="#1a5a7a" />
      <path d="M0 150 L440 150" stroke="#2a5d8f" />
    </g>
  })()

  const gradId = `skyg-${e.id || 0}`
  return <div className="ai-snap">
    <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none">
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#08172d" />
          <stop offset="1" stopColor="#040d1b" />
        </linearGradient>
      </defs>
      <rect width={W} height={H} fill={`url(#${gradId})`} />
      {bgScene}

      {/* 类别专属视觉目标特征 */}
      {kind === 'fire' && <g opacity=".9">
        <ellipse cx={cx} cy={y + h * 0.72} rx={w * 0.34} ry={h * 0.30} fill={C.orange} opacity=".6" />
        <ellipse cx={cx} cy={y + h * 0.60} rx={w * 0.20} ry={h * 0.24} fill={C.warn} />
        <path d={`M${cx - w * 0.16} ${y + h * 0.42} q${w * 0.12} -${h * 0.24} ${w * 0.26} -${h * 0.30}`} stroke="#cbd5e1" strokeWidth="4" strokeLinecap="round" fill="none" opacity=".45" />
      </g>}

      {kind === 'helmet' && <g>
        <circle cx={cx} cy={y + h * 0.22} r={Math.min(w, h) * 0.14} fill="#b8cde0" />
        <circle cx={cx} cy={y + h * 0.22} r={Math.min(w, h) * 0.22} fill="none" stroke={C.danger} strokeWidth="1.6" strokeDasharray="4 3" />
        <rect x={x + w * 0.28} y={y + h * 0.38} width={w * 0.44} height={h * 0.56} rx="6" fill="#94b2d0" />
        <rect x={x + w * 0.32} y={y + h * 0.46} width={w * 0.36} height={h * 0.12} rx="2" fill={C.warn} opacity=".8" />
      </g>}

      {kind === 'intrusion' && <g>
        <line x1={Math.max(12, x - 26)} y1={y + h * 0.88} x2={Math.min(W - 12, x + w + 26)} y2={y + h * 0.88} stroke={C.danger} strokeWidth="2" strokeDasharray="6 4" />
        <line x1={Math.max(12, x - 26)} y1={y + h * 0.62} x2={Math.min(W - 12, x + w + 26)} y2={y + h * 0.62} stroke={C.orange} strokeWidth="1.2" strokeDasharray="4 4" opacity=".7" />
        <circle cx={cx} cy={y + h * 0.22} r={Math.min(w, h) * 0.13} fill="#b8cde0" />
        <rect x={x + w * 0.30} y={y + h * 0.36} width={w * 0.40} height={h * 0.56} rx="6" fill="#9bb6cf" />
      </g>}

      {kind === 'cover' && <g>
        <ellipse cx={cx} cy={cy + h * 0.06} rx={w * 0.34} ry={h * 0.22} fill="#04080f" stroke={C.danger} strokeWidth="2" />
        <ellipse cx={cx} cy={cy + h * 0.06} rx={w * 0.25} ry={h * 0.15} fill="none" stroke="#64748b" strokeDasharray="4 3" />
        <line x1={cx - 8} y1={cy + h * 0.06 - 6} x2={cx + 8} y2={cy + h * 0.06 + 6} stroke={C.danger} strokeWidth="2" />
        <line x1={cx + 8} y1={cy + h * 0.06 - 6} x2={cx - 8} y2={cy + h * 0.06 + 6} stroke={C.danger} strokeWidth="2" />
      </g>}

      {kind === 'overflow' && <g>
        <path d={`M${x + 4} ${y + h * 0.58} q${w / 4} -${h * 0.18} ${w / 2} 0 t${w / 2 - 4} 0 V${y + h - 4} H${x + 4}Z`} fill={C.aqua} opacity=".4" />
        <line x1={x} y1={y + h * 0.46} x2={x + w} y2={y + h * 0.46} stroke={C.danger} strokeWidth="1.4" strokeDasharray="4 3" />
      </g>}

      {(kind === 'river' || kind === 'float') && <g>
        {[0, 1, 2, 3, 4].map(i => (
          <ellipse key={i} cx={x + w * (0.18 + i * 0.16)} cy={y + h * (0.36 + (i % 2) * 0.24)}
            rx={w * 0.10} ry={h * 0.08}
            fill={kind === 'river' ? '#6ee7b7' : '#d9b970'} opacity=".72" />
        ))}
        {kind === 'river' && <path d={`M${x + 6} ${y + h * 0.22} L${x + w * 0.65} ${y + h * 0.22}`} stroke={C.warn} strokeWidth="1.5" strokeDasharray="4 3" />}
      </g>}

      {kind === 'flood' && <g>
        {/* 积水尺刻度 */}
        <rect x={cx - 8} y={y + 8} width="16" height={h - 16} fill="#e2e8f0" stroke="#1e293b" strokeWidth="1" />
        {[0, 1, 2, 3, 4].map(i => (
          <rect key={i} x={cx - 8} y={y + 12 + i * ((h - 24) / 5)} width="8" height={(h - 24) / 10} fill={i < 2 ? '#ef4444' : '#0284c7'} />
        ))}
        <rect x={x + 4} y={y + h * 0.56} width={w - 8} height={h * 0.40} fill="#38bdf8" opacity=".32" />
        <line x1={x + 4} y1={y + h * 0.56} x2={x + w - 4} y2={y + h * 0.56} stroke="#7dd3fc" strokeWidth="1.8" />
        <text x={cx + 12} y={y + h * 0.54} fontSize="10" fill="#bae6fd" fontWeight="600">{reading}m</text>
      </g>}

      {kind === 'meter' && <g>
        <circle cx={cx} cy={cy} r={Math.min(w, h) * 0.34} fill="#071528" stroke="#c084fc" strokeWidth="2" />
        <path d={`M${cx - Math.min(w, h) * 0.24} ${cy + 4} A20 20 0 1 1 ${cx + Math.min(w, h) * 0.24} ${cy + 4}`} fill="none" stroke="#38bdf8" strokeWidth="1.5" />
        <line x1={cx} y1={cy} x2={cx + Math.min(w, h) * 0.22} y2={cy - Math.min(w, h) * 0.16} stroke={C.warn} strokeWidth="2" />
        <circle cx={cx} cy={cy} r="3" fill="#f8fafc" />
        <rect x={x + 6} y={y + h - 18} width={Math.max(46, w - 12)} height="14" rx="2" fill="rgba(192,132,252,.22)" stroke="#c084fc" strokeWidth="1" />
        <text x={cx} y={y + h - 8} fontSize="9.5" fill="#f3e8ff" textAnchor="middle">{pressure} MPa</text>
      </g>}

      {/* 目标识别框 + HUD 角标 */}
      <rect x={x} y={y} width={w} height={h} fill={c} fillOpacity=".10" stroke={c} strokeOpacity=".45" strokeWidth="1" strokeDasharray="4 3" />
      <path d={`M${x} ${y + L} V${y} H${x + L} M${x + w - L} ${y} H${x + w} V${y + L} M${x} ${y + h - L} V${y + h} H${x + L} M${x + w - L} ${y + h} H${x + w} V${y + h - L}`}
        fill="none" stroke={c} strokeWidth="2.4" strokeLinecap="square" />
      <line x1={cx - 6} y1={cy} x2={cx + 6} y2={cy} stroke={c} strokeOpacity=".6" strokeWidth="1" />
      <line x1={cx} y1={cy - 6} x2={cx} y2={cy + 6} stroke={c} strokeOpacity=".6" strokeWidth="1" />

      <rect x={x} y={badgeY} width={badgeW} height="17" rx="2" fill={c} />
      <text x={x + 5} y={badgeY + 12.5} fontSize="10.5" fontWeight="600" fill="#04101f">{labelText}</text>
    </svg>
    <span className="rec num"><i />REC {tm(e.createdAt)} · {spec.tag}</span>
    <span className="cam">{e.cameraName}</span>
  </div>
}
