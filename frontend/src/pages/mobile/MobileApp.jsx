import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { http } from '../../api'
import { useApp } from '../../ctx'
import './mobile.css'

const QUEUE_KEY = 'sw_mobile_offline_queue'
const REPORT_CATEGORIES = ['设备故障', '管网漏损', '水质异常', '安全隐患', '防汛险情']
const PHOTO_TAGS = ['铭牌核验_正常', '仪表读数_正常', '渗漏特写_待修', '异响振动现场', '积水险情留影']
const WELL_CONDS = [
  ['good', '完好正常'],
  ['silted', '井室淤积'],
  ['flooded', '井室积水'],
  ['stuck', '锈死卡涩'],
]

function todayDateStr() {
  const d = new Date()
  const pad = x => String(x).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

function nowMinuteStr() {
  const d = new Date()
  const pad = x => String(x).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function FieldPhotoPicker({ label = '现场拍照 / 选图留证', bizType, bizId, plantId, value, onUploaded, onToast }) {
  const inputRef = useRef(null)
  const [uploading, setUploading] = useState(false)

  const handleFile = async e => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    const fd = new FormData()
    fd.append('file', file)
    if (bizType) fd.append('bizType', bizType)
    if (bizId) fd.append('bizId', String(bizId))
    if (plantId) fd.append('plantId', String(plantId))
    setUploading(true)
    try {
      const org = localStorage.getItem('sw_org')
      const headers = {}
      if (org) headers['X-Org-ID'] = org
      const res = await fetch('/api/biz/files/upload', { method: 'POST', credentials: 'same-origin', headers, body: fd })
      if (res.status === 401) {
        if (location.pathname !== '/login') location.href = '/login'
        return
      }
      const json = await res.json().catch(() => ({}))
      if (!res.ok || (json && json.code !== undefined && json.code !== 0)) {
        throw new Error(json?.msg || `上传失败 (${res.status})`)
      }
      const data = json?.data ?? json
      const ref = data?.fileCode || data?.code || data?.name || data?.filename || (data?.id ? `FILE-${data.id}` : file.name)
      onUploaded(ref, data)
      onToast?.(`影像留证上传成功：${ref}`, 'ok')
    } catch (err) {
      onToast?.(`拍照上传失败：${err.message}`, 'err')
    } finally {
      setUploading(false)
    }
  }

  return (
    <div className="mob-field">
      <label className="mob-label">{label}</label>
      <input
        ref={inputRef}
        type="file"
        accept="image/*"
        capture="environment"
        style={{ display: 'none' }}
        onChange={handleFile}
      />
      <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
        <button
          type="button"
          className="mob-btn mob-btn-sm mob-btn-ghost"
          disabled={uploading}
          onClick={() => inputRef.current?.click()}
        >
          {uploading ? '上传中…' : '拍照 / 选图上传'}
        </button>
        {value ? (
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0, flex: 1 }}>
            <span className="mob-tag mob-tag-green" style={{ maxWidth: 180, overflow: 'hidden', textOverflow: 'ellipsis' }}>
              已上传：{value}
            </span>
            <button type="button" className="mob-btn mob-btn-sm mob-btn-danger-ghost" onClick={() => onUploaded('', null)}>
              清除
            </button>
          </div>
        ) : (
          <span className="mob-card-sub">支持调用相机或相册直传留档</span>
        )}
      </div>
    </div>
  )
}

let mobSeq = 0
function nextTxnId(prefix) {
  mobSeq += 1
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `${prefix}-${crypto.randomUUID().replace(/-/g, '').slice(0, 12).toUpperCase()}`
  }
  return `${prefix}-${Date.now().toString(36).toUpperCase()}-${String(mobSeq).padStart(4, '0')}`
}

function readQueue() {
  try {
    const raw = localStorage.getItem(QUEUE_KEY)
    const arr = raw ? JSON.parse(raw) : []
    return Array.isArray(arr) ? arr : []
  } catch {
    return []
  }
}

function saveQueue(items) {
  try {
    localStorage.setItem(QUEUE_KEY, JSON.stringify(items))
  } catch {
    // 忽略浏览器存储配额异常
  }
}

function fmtVal(v, digits) {
  if (v === null || v === undefined || v === '') return '--'
  const n = Number(v)
  if (Number.isNaN(n)) return '--'
  return typeof digits === 'number' ? n.toFixed(digits) : String(n)
}

function fmtTime(iso) {
  if (!iso) return '--'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return String(iso)
  const pad = x => String(x).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function plantLabel(p) {
  if (!p) return '--'
  return p.shortName || p.name || `厂站#${p.id}`
}

function priorityTag(prio) {
  if (prio === 1) return { cls: 'mob-tag-red', label: '紧急' }
  if (prio === 2) return { cls: 'mob-tag-amber', label: '重要' }
  return { cls: 'mob-tag-slate', label: '一般' }
}

function woStatusLabel(st) {
  if (st === 'pending') return { cls: 'mob-tag-amber', label: '待接单' }
  if (st === 'processing') return { cls: 'mob-tag-blue', label: '处置中' }
  if (st === 'review') return { cls: 'mob-tag-green', label: '待审核' }
  if (st === 'done') return { cls: 'mob-tag-green', label: '已结案' }
  return { cls: 'mob-tag-slate', label: st || '--' }
}

function devStatusLabel(st) {
  if (st === 'running') return { cls: 'mob-tag-green', label: '运行中' }
  if (st === 'stopped') return { cls: 'mob-tag-slate', label: '停机' }
  if (st === 'fault') return { cls: 'mob-tag-red', label: '故障' }
  if (st === 'maintain') return { cls: 'mob-tag-amber', label: '检修' }
  return { cls: 'mob-tag-slate', label: st || '--' }
}

function TabIcon({ name }) {
  const common = { width: 18, height: 18, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', strokeWidth: 2, strokeLinecap: 'round', strokeLinejoin: 'round' }
  switch (name) {
    case 'home':
      return <svg {...common}><path d="M3 10.5 12 3l9 7.5" /><path d="M5 9.5V21h14V9.5" /></svg>
    case 'checkin':
      return <svg {...common}><path d="M12 21s7-4.5 7-11a7 7 0 1 0-14 0c0 6.5 7 11 7 11z" /><circle cx="12" cy="10" r="2.5" /></svg>
    case 'orders':
      return <svg {...common}><rect x="4" y="3" width="16" height="18" rx="2" /><path d="M8 8h8M8 12h8M8 16h5" /></svg>
    case 'scan':
      return <svg {...common}><path d="M4 8V5a1 1 0 0 1 1-1h3M16 4h3a1 1 0 0 1 1 1v3M20 16v3a1 1 0 0 1-1 1h-3M8 20H5a1 1 0 0 1-1-1v-3" /><path d="M4 12h16" /></svg>
    case 'field':
      return <svg {...common}><path d="M12 3l8 4v6c0 4.5-3.4 7.8-8 9-4.6-1.2-8-4.5-8-9V7l8-4z" /><path d="M9 12l2 2 4-4" /></svg>
    case 'sync':
      return <svg {...common}><path d="M21 12a9 9 0 0 1-15 6.7L3 16" /><path d="M3 12A9 9 0 0 1 18 5.3L21 8" /><path d="M3 21v-5h5M21 3v5h-5" /></svg>
    default:
      return null
  }
}

export default function MobileApp() {
  const navigate = useNavigate()
  const appCtx = useApp() || {}
  const { me, org, ver } = appCtx

  const [tab, setTab] = useState('home')
  const [offlineMode, setOfflineMode] = useState(false)
  const [queue, setQueue] = useState(() => readQueue())
  const [summary, setSummary] = useState(null)
  const [checkins, setCheckins] = useState([])
  const [reports, setReports] = useState([])
  const [loading, setLoading] = useState(true)
  const [toast, setToast] = useState(null)
  const toastTimerRef = useRef(null)

  // 巡检打卡表单
  const [chkPlantId, setChkPlantId] = useState('')
  const [chkMode, setChkMode] = useState('qr')
  const [chkDeviceCode, setChkDeviceCode] = useState('')
  const [chkDeviceName, setChkDeviceName] = useState('')
  const [chkPointLabel, setChkPointLabel] = useState('')
  const [chkLat, setChkLat] = useState('')
  const [chkLng, setChkLng] = useState('')
  const [chkCondition, setChkCondition] = useState('normal')
  const [chkCreateWO, setChkCreateWO] = useState(true)
  const [chkNote, setChkNote] = useState('')
  const [chkPhotoTag, setChkPhotoTag] = useState('')
  const [chkBusy, setChkBusy] = useState(false)

  // 工单快办状态
  const [orderFilter, setOrderFilter] = useState('all')
  const [finishWoId, setFinishWoId] = useState(null)
  const [finishRemark, setFinishRemark] = useState('')
  const [orderBusyId, setOrderBusyId] = useState(null)

  // 扫码直查与随手拍快报
  const [scanCode, setScanCode] = useState('')
  const [scanResult, setScanResult] = useState(null)
  const [scanError, setScanError] = useState('')
  const [scanBusy, setScanBusy] = useState(false)

  const [rptPlantId, setRptPlantId] = useState('')
  const [rptCategory, setRptCategory] = useState('设备故障')
  const [rptSeverity, setRptSeverity] = useState('normal')
  const [rptLocation, setRptLocation] = useState('')
  const [rptDesc, setRptDesc] = useState('')
  const [rptPhoto, setRptPhoto] = useState('')
  const [rptAutoWO, setRptAutoWO] = useState(true)
  const [rptBusy, setRptBusy] = useState(false)

  // 离线同步状态
  const [syncBusy, setSyncBusy] = useState(false)
  const [syncResult, setSyncResult] = useState(null)

  // T51-06 专项现场作业状态
  const [fieldKind, setFieldKind] = useState('sec')
  const [fieldTargets, setFieldTargets] = useState({ secRooms: [], valves: [], tpSites: [], damPoints: [] })
  const [fieldBusy, setFieldBusy] = useState(false)
  const [fieldResult, setFieldResult] = useState(null)

  const [secForm, setSecForm] = useState({
    roomId: '', cleanDate: todayDateStr(), drainConfirmed: true, scrubConfirmed: true,
    soakClMgL: '60', soakMinutes: '45', rinseTurbidityNtu: '0.35', rinseClMgL: '0.65',
    coliformPass: true, labReportNo: '', note: '', photoRef: '',
  })
  const [valveForm, setValveForm] = useState({
    valveId: '', currentTurns: '20', wellCondition: 'good', exerciseDate: todayDateStr(), note: '', photoRef: '',
  })
  const [tpForm, setTpForm] = useState({
    protId: '', guardianName: '', settlementMm: '3.2', pipeIntact: true, photoVoucherNo: '', findingNote: '',
  })
  const [damForm, setDamForm] = useState({
    pointId: '', sampleTime: nowMinuteStr(), measuredValue: '', reservoirLevelM: '3.45', floodLimitLevelM: '3.80', remark: '', photoRef: '',
  })

  const showToast = useCallback((msg, kind = 'ok') => {
    if (toastTimerRef.current) clearTimeout(toastTimerRef.current)
    setToast({ msg, kind })
    toastTimerRef.current = setTimeout(() => setToast(null), kind === 'err' ? 4200 : 2800)
  }, [])

  useEffect(() => {
    return () => {
      if (toastTimerRef.current) clearTimeout(toastTimerRef.current)
    }
  }, [])

  const updateQueue = useCallback(updater => {
    setQueue(prev => {
      const next = typeof updater === 'function' ? updater(prev) : updater
      saveQueue(next)
      return next
    })
  }, [])

  const loadAll = useCallback(async () => {
    setLoading(true)
    try {
      const [sumData, chkData, rptData, ftData] = await Promise.all([
        http.get('/biz/t45-mobile/summary'),
        http.get('/biz/t45-mobile/checkins', { params: { limit: 15 } }),
        http.get('/biz/t45-mobile/reports', { params: { limit: 15 } }),
        http.get('/biz/t45-mobile/field-targets').catch(() => ({ secRooms: [], valves: [], tpSites: [], damPoints: [] })),
      ])
      setSummary(sumData)
      setCheckins(chkData?.list || [])
      setReports(rptData?.list || [])
      const nextTargets = {
        secRooms: ftData?.secRooms || [],
        valves: ftData?.valves || [],
        tpSites: ftData?.tpSites || [],
        damPoints: ftData?.damPoints || [],
      }
      setFieldTargets(nextTargets)
      if (nextTargets.secRooms[0]) {
        setSecForm(prev => prev.roomId ? prev : { ...prev, roomId: String(nextTargets.secRooms[0].id) })
      }
      if (nextTargets.valves[0]) {
        setValveForm(prev => prev.valveId ? prev : {
          ...prev,
          valveId: String(nextTargets.valves[0].id),
          currentTurns: String(nextTargets.valves[0].currentTurns ?? 0),
          wellCondition: nextTargets.valves[0].wellCondition || 'good',
        })
      }
      if (nextTargets.tpSites[0]) {
        setTpForm(prev => prev.protId ? prev : {
          ...prev,
          protId: String(nextTargets.tpSites[0].id),
          guardianName: nextTargets.tpSites[0].guardianName || '',
        })
      }
      if (nextTargets.damPoints[0]) {
        setDamForm(prev => prev.pointId ? prev : { ...prev, pointId: String(nextTargets.damPoints[0].id) })
      }
      const firstPlant = sumData?.plants?.[0]?.id
      if (firstPlant) {
        setChkPlantId(prev => prev || String(firstPlant))
        setRptPlantId(prev => prev || String(firstPlant))
      }
    } catch (e) {
      showToast('加载移动端数据失败：' + e.message, 'err')
    } finally {
      setLoading(false)
    }
  }, [showToast])

  useEffect(() => {
    loadAll()
  }, [loadAll, ver])

  const plants = summary?.plants || []
  const recDevices = summary?.recommendedDevices || []
  const alarms = summary?.alarms || []
  const flashAlerts = summary?.flashAlerts || []
  const pendingOrders = summary?.pendingWorkOrders || []

  const filteredOrders = useMemo(() => {
    if (orderFilter === 'all') return pendingOrders
    return pendingOrders.filter(o => o.status === orderFilter)
  }, [pendingOrders, orderFilter])

  const actorDisplay = useMemo(() => {
    const a = summary?.actor
    const name = a?.name || me?.name || me?.username || '外勤账号'
    const orgName = a?.orgName || org?.name || '当前组织'
    const roleLabel = a?.roleLabel ? ` · ${a.roleLabel}` : ''
    return `${orgName} / ${name}${roleLabel}`
  }, [summary, me, org])

  // 定位辅助
  const handleLocate = () => {
    if (typeof navigator === 'undefined' || !navigator.geolocation) {
      showToast('当前终端不支持 GPS 定位，请手动输入坐标', 'warn')
      return
    }
    navigator.geolocation.getCurrentPosition(
      pos => {
        setChkLat(pos.coords.latitude.toFixed(6))
        setChkLng(pos.coords.longitude.toFixed(6))
        setChkMode('gps')
        showToast('已获取当前定位坐标', 'ok')
      },
      () => {
        showToast('定位权限未开启或获取失败，可手动填写坐标', 'warn')
      },
      { timeout: 6000 }
    )
  }

  // 提交巡检打卡（在线直传 / 弱网本地入队）
  const handleCheckinSubmit = async e => {
    e.preventDefault()
    const plantIdNum = Number(chkPlantId)
    if (!plantIdNum) {
      showToast('请选择巡检厂站', 'warn')
      return
    }
    if (!chkDeviceCode.trim() && !chkPointLabel.trim()) {
      showToast('请填写设备编码或巡检点位', 'warn')
      return
    }
    const clientTxnId = nextTxnId('MOB-CHK')
    const nowIso = new Date().toISOString()
    const payload = {
      clientTxnId,
      plantId: plantIdNum,
      deviceCode: chkDeviceCode.trim(),
      deviceName: chkDeviceName.trim(),
      pointLabel: chkPointLabel.trim(),
      scanMode: chkMode,
      lat: chkLat === '' ? 0 : Number(chkLat),
      lng: chkLng === '' ? 0 : Number(chkLng),
      condition: chkCondition,
      note: chkNote.trim(),
      photoTag: chkPhotoTag.trim(),
      createWorkOrder: chkCondition === 'abnormal' && chkCreateWO,
      offlineCreatedAt: nowIso,
    }

    if (offlineMode) {
      const targetPlant = plants.find(p => Number(p.id) === plantIdNum)
      const item = {
        kind: 'checkin',
        clientTxnId,
        createdAt: nowIso,
        summary: `${plantLabel(targetPlant)} · ${payload.pointLabel || payload.deviceCode} (${payload.condition === 'abnormal' ? '异常' : '正常'})`,
        payload,
      }
      updateQueue(prev => [item, ...prev])
      setChkNote('')
      showToast('弱网模式：打卡已暂存至本地离线队列', 'warn')
      return
    }

    setChkBusy(true)
    try {
      const res = await http.post('/biz/t45-mobile/checkin', payload)
      if (res?.duplicateSkipped) {
        showToast('重复流水号已幂等跳过', 'warn')
      } else if (res?.workOrderCode) {
        showToast(`打卡成功，已自动派单 ${res.workOrderCode}`, 'ok')
      } else {
        showToast('巡检打卡已提交入库', 'ok')
      }
      setChkNote('')
      setChkPhotoTag('')
      loadAll()
    } catch (err) {
      showToast(err.message || '打卡提交失败', 'err')
    } finally {
      setChkBusy(false)
    }
  }

  // 工单快捷动作
  const handleWoAction = async (wo, action) => {
    if (action === 'finish') {
      if (!finishRemark.trim()) {
        showToast('完工提交审核必须填写处置说明', 'warn')
        return
      }
    }
    setOrderBusyId(wo.id)
    try {
      const body = action === 'accept'
        ? { action: 'accept', remark: '移动端一键接单处置' }
        : { action: 'finish', remark: finishRemark.trim() }
      await http.post(`/biz/t45-mobile/workorders/${wo.id}/quick-action`, body)
      showToast(action === 'accept' ? `已接单：${wo.code}` : `已提交审核：${wo.code}`, 'ok')
      setFinishWoId(null)
      setFinishRemark('')
      loadAll()
    } catch (err) {
      showToast(err.message || '工单操作失败', 'err')
    } finally {
      setOrderBusyId(null)
    }
  }

  // 设备扫码直查
  const handleDeviceScan = async codeArg => {
    const code = String(codeArg ?? scanCode).trim()
    if (!code) {
      showToast('请输入设备编码或点击推荐设备', 'warn')
      return
    }
    setScanCode(code)
    setScanBusy(true)
    setScanError('')
    try {
      const data = await http.get(`/biz/t45-mobile/device-scan/${encodeURIComponent(code)}`)
      setScanResult(data)
    } catch (err) {
      setScanResult(null)
      setScanError(err.message || '查询设备失败')
    } finally {
      setScanBusy(false)
    }
  }

  // 将扫码设备一键带入隐患快报
  const handleCarryToReport = () => {
    if (!scanResult?.device) return
    const d = scanResult.device
    if (d.plantId) setRptPlantId(String(d.plantId))
    setRptCategory('设备故障')
    setRptSeverity(d.status === 'fault' ? 'urgent' : 'normal')
    setRptLocation(`${d.name || d.code}（${d.code}）`)
    setRptDesc(`扫码发现设备 ${d.code} 异常，当前状态：${devStatusLabel(d.status).label}，请安排检修排查。`)
    showToast('已将设备信息带入下方随手拍快报表单', 'ok')
  }

  // 将扫码设备一键带入巡检打卡
  const handleCarryToCheckin = () => {
    if (!scanResult?.device) return
    const d = scanResult.device
    if (d.plantId) setChkPlantId(String(d.plantId))
    setChkMode('qr')
    setChkDeviceCode(d.code || '')
    setChkDeviceName(d.name || '')
    setChkPointLabel(d.name || d.code || '')
    setTab('checkin')
    showToast('已带入设备信息至巡检打卡页', 'ok')
  }

  // 提交隐患/故障随手拍快报
  const handleReportSubmit = async e => {
    e.preventDefault()
    const plantIdNum = Number(rptPlantId)
    if (!plantIdNum) {
      showToast('请选择上报厂站', 'warn')
      return
    }
    if (!rptLocation.trim() || !rptDesc.trim()) {
      showToast('请填写隐患位置和问题描述', 'warn')
      return
    }
    const clientTxnId = nextTxnId('MOB-RPT')
    const nowIso = new Date().toISOString()
    const payload = {
      clientTxnId,
      plantId: plantIdNum,
      category: rptCategory,
      severity: rptSeverity,
      location: rptLocation.trim(),
      description: rptDesc.trim(),
      photoSummary: rptPhoto.trim(),
      autoWorkOrder: rptAutoWO,
      reportedAt: nowIso,
    }

    if (offlineMode) {
      const targetPlant = plants.find(p => Number(p.id) === plantIdNum)
      const item = {
        kind: 'report',
        clientTxnId,
        createdAt: nowIso,
        summary: `[${rptCategory}] ${plantLabel(targetPlant)} · ${payload.location}`,
        payload,
      }
      updateQueue(prev => [item, ...prev])
      setRptDesc('')
      setRptPhoto('')
      showToast('弱网模式：快报已暂存至本地离线队列', 'warn')
      return
    }

    setRptBusy(true)
    try {
      const res = await http.post('/biz/t45-mobile/quick-report', payload)
      if (res?.duplicateSkipped) {
        showToast('重复快报已幂等跳过', 'warn')
      } else if (res?.workOrderCode) {
        showToast(`快报已提交并派单 ${res.workOrderCode}`, 'ok')
      } else {
        showToast('隐患快报已提交入库', 'ok')
      }
      setRptLocation('')
      setRptDesc('')
      setRptPhoto('')
      loadAll()
    } catch (err) {
      showToast(err.message || '快报提交失败', 'err')
    } finally {
      setRptBusy(false)
    }
  }

  // 删除单条离线记录
  const handleRemoveQueueItem = txnId => {
    updateQueue(prev => prev.filter(x => x.clientTxnId !== txnId))
  }

  // 一键批量同步离线队列
  const handleBatchSync = async () => {
    if (queue.length === 0) {
      showToast('当前离线队列为空', 'warn')
      return
    }
    if (offlineMode) {
      showToast('当前处于「模拟弱网离线」状态，请先切回在线后再同步', 'warn')
      return
    }
    setSyncBusy(true)
    try {
      const items = queue.map(q => ({
        kind: q.kind,
        clientTxnId: q.clientTxnId,
        payload: q.payload,
      }))
      const res = await http.post('/biz/t45-mobile/offline-sync', { items })
      setSyncResult(res)
      const doneSet = new Set(
        (res?.results || [])
          .filter(r => r.status === 'accepted' || r.status === 'duplicate_skipped')
          .map(r => r.clientTxnId)
      )
      if (doneSet.size > 0) {
        updateQueue(prev => prev.filter(q => !doneSet.has(q.clientTxnId)))
      }
      showToast(
        `同步完成：入库 ${fmtVal(res?.accepted)} / 跳过 ${fmtVal(res?.duplicateSkipped)} / 失败 ${fmtVal(res?.failed)}`,
        res?.failed > 0 ? 'warn' : 'ok'
      )
      loadAll()
    } catch (err) {
      showToast('批量同步失败：' + err.message, 'err')
    } finally {
      setSyncBusy(false)
    }
  }

  const pickRecDevice = dev => {
    setChkPlantId(String(dev.plantId))
    setChkDeviceCode(dev.code)
    setChkDeviceName(dev.name || '')
    setChkPointLabel(dev.name || dev.code)
  }

  const activeSecRoom = fieldTargets.secRooms.find(x => String(x.id) === String(secForm.roomId))
  const activeValve = fieldTargets.valves.find(x => String(x.id) === String(valveForm.valveId))
  const activeTpSite = fieldTargets.tpSites.find(x => String(x.id) === String(tpForm.protId))
  const activeDamPoint = fieldTargets.damPoints.find(x => String(x.id) === String(damForm.pointId))

  const handleSecCleanSubmit = async e => {
    e.preventDefault()
    if (!secForm.roomId) { showToast('请选择二供泵房', 'warn'); return }
    setFieldBusy(true)
    setFieldResult(null)
    try {
      const res = await http.post('/biz/t45-mobile/sec-clean', {
        roomId: Number(secForm.roomId),
        cleanDate: secForm.cleanDate,
        drainConfirmed: secForm.drainConfirmed,
        scrubConfirmed: secForm.scrubConfirmed,
        soakClMgL: Number(secForm.soakClMgL),
        soakMinutes: Number(secForm.soakMinutes),
        rinseTurbidityNtu: Number(secForm.rinseTurbidityNtu),
        rinseClMgL: Number(secForm.rinseClMgL),
        coliformPass: secForm.coliformPass,
        labReportNo: secForm.labReportNo.trim(),
        note: secForm.note.trim(),
        photoRef: secForm.photoRef,
      })
      const okMsg = res?.qualified
        ? `洗消合格！已自动刷新 180 天周期至 ${res.nextCleanDueDate || '--'}`
        : `已留档（未达标）：${(res?.failReasons || []).join('；')}`
      setFieldResult({ ok: !!res?.qualified, text: okMsg })
      showToast(okMsg, res?.qualified ? 'ok' : 'warn')
      setSecForm(prev => ({ ...prev, labReportNo: '', note: '', photoRef: '' }))
      loadAll()
    } catch (err) {
      showToast('二供洗消提交失败：' + err.message, 'err')
    } finally {
      setFieldBusy(false)
    }
  }

  const handleValveSubmit = async e => {
    e.preventDefault()
    if (!valveForm.valveId) { showToast('请选择管网阀门', 'warn'); return }
    setFieldBusy(true)
    setFieldResult(null)
    try {
      const res = await http.post('/biz/t45-mobile/valve-exercise', {
        valveId: Number(valveForm.valveId),
        currentTurns: Number(valveForm.currentTurns),
        wellCondition: valveForm.wellCondition,
        exerciseDate: valveForm.exerciseDate,
        note: valveForm.note.trim(),
        photoRef: valveForm.photoRef,
      })
      const v = res?.valve
      const msg = `阀门 ${v?.valveCode || ''} 保养已更新（开度 ${fmtVal(v?.openPct, 1)}% · ${v?.wellCondName || v?.wellCondition || '--'}）`
      setFieldResult({ ok: true, text: msg })
      showToast(msg, 'ok')
      setValveForm(prev => ({ ...prev, note: '', photoRef: '' }))
      loadAll()
    } catch (err) {
      showToast('阀门保养提交失败：' + err.message, 'err')
    } finally {
      setFieldBusy(false)
    }
  }

  const handleTpCheckinSubmit = async e => {
    e.preventDefault()
    if (!tpForm.protId) { showToast('请选择第三方施工保护点', 'warn'); return }
    setFieldBusy(true)
    setFieldResult(null)
    try {
      const res = await http.post('/biz/t45-mobile/tp-checkin', {
        protId: Number(tpForm.protId),
        guardianName: tpForm.guardianName.trim(),
        checkinDate: nowMinuteStr(),
        settlementMm: tpForm.settlementMm === '' ? null : Number(tpForm.settlementMm),
        pipeIntact: tpForm.pipeIntact,
        photoVoucherNo: tpForm.photoVoucherNo.trim(),
        findingNote: tpForm.findingNote.trim(),
      })
      const msg = res?.overLimit
        ? `警告：已签到（第 ${fmtVal(res?.site?.checkinCount)} 次），实测沉降超 20mm 警戒！`
        : `旁站签到成功！累计第 ${fmtVal(res?.site?.checkinCount)} 次`
      setFieldResult({ ok: !res?.overLimit, text: msg })
      showToast(msg, res?.overLimit ? 'warn' : 'ok')
      setTpForm(prev => ({ ...prev, findingNote: '', photoVoucherNo: '' }))
      loadAll()
    } catch (err) {
      showToast('旁站签到提交失败：' + err.message, 'err')
    } finally {
      setFieldBusy(false)
    }
  }

  const handleDamReadingSubmit = async e => {
    e.preventDefault()
    if (!damForm.pointId) { showToast('请选择大坝监测测点', 'warn'); return }
    if (damForm.measuredValue === '') { showToast('请输入实测读数', 'warn'); return }
    setFieldBusy(true)
    setFieldResult(null)
    try {
      const res = await http.post('/biz/t45-mobile/dam-reading', {
        pointId: Number(damForm.pointId),
        sampleTime: damForm.sampleTime.trim() || nowMinuteStr(),
        measuredValue: Number(damForm.measuredValue),
        reservoirLevelM: Number(damForm.reservoirLevelM),
        floodLimitLevelM: Number(damForm.floodLimitLevelM),
        remark: damForm.remark.trim(),
        photoRef: damForm.photoRef,
      })
      const msg = res?.triggerIncident
        ? `险情告警！状态：${res.safetyStatus} · ${(res.triggerReasons || []).join('；')}`
        : `大坝巡测读数已入库，当前安全定级：${res?.safetyStatus || 'normal'}`
      setFieldResult({ ok: !res?.triggerIncident, text: msg })
      showToast(msg, res?.triggerIncident ? 'err' : 'ok')
      setDamForm(prev => ({ ...prev, measuredValue: '', remark: '', photoRef: '' }))
      loadAll()
    } catch (err) {
      showToast('大坝巡测提交失败：' + err.message, 'err')
    } finally {
      setFieldBusy(false)
    }
  }

  return (
    <div className="mob-shell">
      <div className="mob-device">
        {/* 顶栏 */}
        <header className="mob-topbar">
          <div className="mob-topbar-row">
            <div className="mob-brand">
              <h1 className="mob-brand-title">
                <span className={`mob-brand-dot${offlineMode ? ' mob-dot-off' : ''}`} />
                外勤移动端
              </h1>
              <div className="mob-brand-sub" title={actorDisplay}>{actorDisplay}</div>
            </div>
            <div className="mob-top-links">
              <button type="button" className="mob-top-link" onClick={() => navigate('/biz')}>业务端</button>
              <button type="button" className="mob-top-link" onClick={() => navigate('/')}>大屏门户</button>
            </div>
          </div>
          <div className="mob-net-row">
            <span className={`mob-net-badge ${offlineMode ? 'mob-offline' : 'mob-online'}`}>
              {offlineMode ? '离线暂存模式（弱网模拟）' : '在线直连模式'}
            </span>
            <button
              type="button"
              className={`mob-switch${offlineMode ? ' mob-switch-on' : ''}`}
              onClick={() => setOfflineMode(v => !v)}
              aria-pressed={offlineMode}
            >
              <span>模拟弱网离线</span>
              <span className="mob-switch-pill"><span className="mob-switch-knob" /></span>
            </button>
          </div>
        </header>

        {offlineMode && (
          <div className="mob-offline-banner">
            <span>弱网离线模拟已开启，巡检与快报将暂存本地队列</span>
            <button type="button" className="mob-btn mob-btn-sm mob-btn-ghost" onClick={() => setTab('sync')}>
              队列 {queue.length}
            </button>
          </div>
        )}

        {toast && (
          <div className={`mob-toast mob-toast-${toast.kind}`}>
            <span>{toast.msg}</span>
          </div>
        )}

        {/* 主内容区 */}
        <main className="mob-body">
          {/* Tab 1: 工作台 */}
          {tab === 'home' && (
            <>
              <div className="mob-kpi-grid">
                <button type="button" className="mob-kpi mob-kpi-blue" onClick={() => setTab('checkin')}>
                  <span className="mob-kpi-label">今日巡检打卡</span>
                  <span className="mob-kpi-val">{loading ? '--' : fmtVal(summary?.todayCheckins)}</span>
                  <span className="mob-kpi-hint">近7天快报 {fmtVal(summary?.recentReports7d)} 条</span>
                </button>
                <button type="button" className="mob-kpi mob-kpi-amber" onClick={() => setTab('orders')}>
                  <span className="mob-kpi-label">待办工单</span>
                  <span className="mob-kpi-val">{loading ? '--' : fmtVal(summary?.pendingWorkOrderCount)}</span>
                  <span className="mob-kpi-hint">点击一键接单/完工</span>
                </button>
                <button type="button" className="mob-kpi mob-kpi-red" onClick={() => setTab('scan')}>
                  <span className="mob-kpi-label">未确认预警</span>
                  <span className="mob-kpi-val">{loading ? '--' : fmtVal(summary?.alarmCount)}</span>
                  <span className="mob-kpi-hint">当前权限厂站范围</span>
                </button>
                <button type="button" className="mob-kpi mob-kpi-green" onClick={() => setTab('sync')}>
                  <span className="mob-kpi-label">山洪叫应 / 离线</span>
                  <span className="mob-kpi-val">
                    {loading ? '--' : `${fmtVal(flashAlerts.length)} / ${queue.length}`}
                  </span>
                  <span className="mob-kpi-hint">待响应叫应 / 待同步</span>
                </button>
              </div>

              {/* 山洪叫应提醒卡 */}
              <section className="mob-flash-card">
                <div className="mob-flash-hd">
                  <span className="mob-flash-title">山洪叫应提醒</span>
                  <span className={`mob-tag ${flashAlerts.length > 0 ? 'mob-tag-red' : 'mob-tag-green'}`}>
                    {flashAlerts.length > 0 ? `${flashAlerts.length} 单待响应` : '当前无险情'}
                  </span>
                </div>
                {flashAlerts.length === 0 ? (
                  <div className="mob-card-sub">当前权限范围内暂无待响应山洪叫应单。</div>
                ) : (
                  flashAlerts.map(a => (
                    <div key={`${a.sourceTable}-${a.id}`} className="mob-flash-item">
                      <div className="mob-flash-row">
                        <span>{a.townName || '--'}{a.villageName || ''} · {a.alertCode || `#${a.id}`}</span>
                        <span className={`mob-tag ${a.isTimeout ? 'mob-tag-red' : 'mob-tag-amber'}`}>
                          {a.isTimeout ? '已超时' : (a.statusName || a.status)}
                        </span>
                      </div>
                      <div className="mob-flash-meta">
                        降雨量：{fmtVal(a.rainfallMm, 1)} mm · 时限：{fmtVal(a.responseDeadlineMin)} 分钟<br />
                        组织人：{a.whoOrganize || '--'} · 转移去向：{a.whereToGo || '--'}
                      </div>
                    </div>
                  ))
                )}
              </section>

              {/* 4 个大按钮快捷入口 */}
              <section className="mob-card">
                <div className="mob-card-hd">
                  <h2 className="mob-card-title">外勤快捷入口</h2>
                  <button type="button" className="mob-btn mob-btn-sm mob-btn-ghost" onClick={loadAll}>刷新</button>
                </div>
                <div className="mob-quick-grid">
                  <button type="button" className="mob-quick-btn" onClick={() => setTab('checkin')}>
                    <span className="mob-quick-icon mob-qi-blue">巡</span>
                    <span className="mob-quick-name">巡检打卡</span>
                    <span className="mob-quick-desc">扫码 / NFC / GPS</span>
                  </button>
                  <button type="button" className="mob-quick-btn" onClick={() => setTab('orders')}>
                    <span className="mob-quick-icon mob-qi-amber">单</span>
                    <span className="mob-quick-name">工单快办</span>
                    <span className="mob-quick-desc">一键接单与完工</span>
                  </button>
                  <button type="button" className="mob-quick-btn" onClick={() => setTab('scan')}>
                    <span className="mob-quick-icon mob-qi-emerald">码</span>
                    <span className="mob-quick-name">扫码与快报</span>
                    <span className="mob-quick-desc">直查档案 / 随手拍</span>
                  </button>
                  <button type="button" className="mob-quick-btn" onClick={() => setTab('field')}>
                    <span className="mob-quick-icon mob-qi-indigo">专</span>
                    <span className="mob-quick-name">专项作业</span>
                    <span className="mob-quick-desc">洗消 / 阀门 / 旁站 / 大坝</span>
                  </button>
                  <button type="button" className="mob-quick-btn" onClick={() => setTab('sync')}>
                    <span className="mob-quick-icon mob-qi-blue">同</span>
                    <span className="mob-quick-name">离线同步</span>
                    <span className="mob-quick-desc">待传 {queue.length} 条记录</span>
                  </button>
                </div>
              </section>

              {/* 未确认预警列表 */}
              <section className="mob-card">
                <div className="mob-card-hd">
                  <h2 className="mob-card-title">未确认监测预警</h2>
                  <span className="mob-card-sub">最多显示 10 条</span>
                </div>
                {alarms.length === 0 ? (
                  <div className="mob-empty">暂无未确认预警</div>
                ) : (
                  alarms.map(al => (
                    <div key={al.id} className="mob-list-item">
                      <div className="mob-item-hd">
                        <span className="mob-item-title">{al.title || al.category || `预警#${al.id}`}</span>
                        <span className={`mob-tag ${al.level === 1 ? 'mob-tag-red' : al.level === 2 ? 'mob-tag-amber' : 'mob-tag-blue'}`}>
                          {al.level === 1 ? '紧急' : al.level === 2 ? '重要' : '一般'}
                        </span>
                      </div>
                      <div className="mob-item-meta">
                        {al.plantName || '--'} · {al.category || '--'} · {fmtTime(al.createdAt)}
                      </div>
                    </div>
                  ))
                )}
              </section>
            </>
          )}

          {/* Tab 2: 巡检打卡 */}
          {tab === 'checkin' && (
            <>
              <form className="mob-card" onSubmit={handleCheckinSubmit}>
                <div className="mob-card-hd">
                  <h2 className="mob-card-title">移动巡检打卡</h2>
                  <span className={`mob-tag ${offlineMode ? 'mob-tag-amber' : 'mob-tag-green'}`}>
                    {offlineMode ? '本地暂存' : '在线直传'}
                  </span>
                </div>

                <div className="mob-field">
                  <label className="mob-label">所属厂站</label>
                  <select className="mob-select" value={chkPlantId} onChange={e => setChkPlantId(e.target.value)}>
                    <option value="">请选择厂站</option>
                    {plants.map(p => (
                      <option key={p.id} value={p.id}>{plantLabel(p)}</option>
                    ))}
                  </select>
                </div>

                <div className="mob-field">
                  <label className="mob-label">打卡核验模式</label>
                  <div className="mob-seg">
                    {[['qr', '扫码 QR'], ['nfc', 'NFC 碰触'], ['gps', 'GPS 定位']].map(([k, n]) => (
                      <button
                        key={k}
                        type="button"
                        className={`mob-seg-btn${chkMode === k ? ' mob-seg-on' : ''}`}
                        onClick={() => setChkMode(k)}
                      >
                        {n}
                      </button>
                    ))}
                  </div>
                </div>

                <div className="mob-field">
                  <label className="mob-label">设备编码（可选填点位）</label>
                  <input
                    className="mob-input"
                    placeholder="如 DEV-BLW-01"
                    value={chkDeviceCode}
                    onChange={e => setChkDeviceCode(e.target.value)}
                  />
                  {recDevices.length > 0 && (
                    <div className="mob-chip-row">
                      {recDevices.slice(0, 4).map(d => (
                        <button key={d.id} type="button" className="mob-chip" onClick={() => pickRecDevice(d)}>
                          {d.code}
                        </button>
                      ))}
                    </div>
                  )}
                </div>

                <div className="mob-field">
                  <label className="mob-label">巡检点位名称</label>
                  <input
                    className="mob-input"
                    placeholder="如 1#提升泵井值守点"
                    value={chkPointLabel}
                    onChange={e => setChkPointLabel(e.target.value)}
                  />
                </div>

                <div className="mob-field">
                  <div className="mob-card-hd" style={{ marginBottom: 4 }}>
                    <label className="mob-label" style={{ marginBottom: 0 }}>定位坐标（纬度 / 经度）</label>
                    <button type="button" className="mob-btn mob-btn-sm mob-btn-ghost" onClick={handleLocate}>
                      获取定位
                    </button>
                  </div>
                  <div className="mob-row-2">
                    <input className="mob-input" placeholder="纬度 Lat" value={chkLat} onChange={e => setChkLat(e.target.value)} />
                    <input className="mob-input" placeholder="经度 Lng" value={chkLng} onChange={e => setChkLng(e.target.value)} />
                  </div>
                </div>

                <div className="mob-field">
                  <label className="mob-label">现场状态判定</label>
                  <div className="mob-seg">
                    <button
                      type="button"
                      className={`mob-seg-btn${chkCondition === 'normal' ? ' mob-seg-ok' : ''}`}
                      onClick={() => setChkCondition('normal')}
                    >
                      正常（normal）
                    </button>
                    <button
                      type="button"
                      className={`mob-seg-btn${chkCondition === 'abnormal' ? ' mob-seg-danger' : ''}`}
                      onClick={() => setChkCondition('abnormal')}
                    >
                      异常（abnormal）
                    </button>
                  </div>
                </div>

                {chkCondition === 'abnormal' && (
                  <label className="mob-check">
                    <input
                      type="checkbox"
                      checked={chkCreateWO}
                      onChange={e => setChkCreateWO(e.target.checked)}
                    />
                    异常自动创建维修工单（事务幂等建单）
                  </label>
                )}

                <div className="mob-field">
                  <label className="mob-label">现场说明 / 测值备注</label>
                  <textarea
                    className="mob-textarea"
                    placeholder="填写设备运行电流、渗漏位置、异响情况等"
                    value={chkNote}
                    onChange={e => setChkNote(e.target.value)}
                  />
                </div>

                <div className="mob-field">
                  <label className="mob-label">影像标记（模拟拍照标签）</label>
                  <input
                    className="mob-input"
                    placeholder="如 铭牌核验_正常"
                    value={chkPhotoTag}
                    onChange={e => setChkPhotoTag(e.target.value)}
                  />
                  <div className="mob-chip-row">
                    {PHOTO_TAGS.slice(0, 4).map(t => (
                      <button key={t} type="button" className="mob-chip" onClick={() => setChkPhotoTag(t)}>{t}</button>
                    ))}
                  </div>
                </div>

                <button
                  type="submit"
                  disabled={chkBusy}
                  className={`mob-btn mob-btn-block ${offlineMode ? 'mob-btn-warn' : 'mob-btn-pri'}`}
                >
                  {chkBusy ? '提交中…' : offlineMode ? '暂存至离线队列' : '实时提交巡检打卡'}
                </button>
              </form>

              <section className="mob-card">
                <div className="mob-card-hd">
                  <h2 className="mob-card-title">最近打卡记录</h2>
                  <span className="mob-card-sub">共 {checkins.length} 条</span>
                </div>
                {checkins.length === 0 ? (
                  <div className="mob-empty">暂无打卡记录</div>
                ) : (
                  checkins.map(c => (
                    <div key={c.id} className="mob-list-item">
                      <div className="mob-item-hd">
                        <span className="mob-item-title">{c.pointLabel || c.deviceName || c.deviceCode || '--'}</span>
                        <span className={`mob-tag ${c.condition === 'abnormal' ? 'mob-tag-red' : 'mob-tag-green'}`}>
                          {c.condition === 'abnormal' ? '异常' : '正常'}
                        </span>
                      </div>
                      <div className="mob-item-meta">
                        {c.plantName || '--'} · {String(c.scanMode || '').toUpperCase()} · {c.operator || '--'} · {fmtTime(c.syncedAt)}
                        {c.note ? <><br />备注：{c.note}</> : null}
                        {c.workOrderCode ? <><br />关联工单：<span className="mob-mono">{c.workOrderCode}</span></> : null}
                      </div>
                    </div>
                  ))
                )}
              </section>
            </>
          )}

          {/* Tab 3: 工单快办 */}
          {tab === 'orders' && (
            <section className="mob-card">
              <div className="mob-card-hd">
                <h2 className="mob-card-title">待办工单快办</h2>
                <button type="button" className="mob-btn mob-btn-sm mob-btn-ghost" onClick={loadAll}>刷新</button>
              </div>
              <div className="mob-seg" style={{ marginBottom: 10 }}>
                {[['all', `全部 (${pendingOrders.length})`], ['pending', '待接单'], ['processing', '处置中']].map(([k, n]) => (
                  <button
                    key={k}
                    type="button"
                    className={`mob-seg-btn${orderFilter === k ? ' mob-seg-on' : ''}`}
                    onClick={() => setOrderFilter(k)}
                  >
                    {n}
                  </button>
                ))}
              </div>
              {filteredOrders.length === 0 ? (
                <div className="mob-empty">当前筛选下无待办工单</div>
              ) : (
                filteredOrders.map(wo => {
                  const pt = priorityTag(wo.priority)
                  const st = woStatusLabel(wo.status)
                  const isFinishing = finishWoId === wo.id
                  return (
                    <div key={wo.id} className="mob-list-item">
                      <div className="mob-item-hd">
                        <span className="mob-item-title">{wo.title || wo.code}</span>
                        <span className={`mob-tag ${st.cls}`}>{st.label}</span>
                      </div>
                      <div className="mob-item-meta">
                        <span className={`mob-tag ${pt.cls}`} style={{ marginRight: 6 }}>{pt.label}</span>
                        <span className="mob-mono">{wo.code}</span> · {wo.plantName || '--'} · {wo.type || '--'}<br />
                        责任人：{wo.assignee || '--'} · 时限：{fmtTime(wo.dueAt)}
                        {wo.content ? <><br />{wo.content}</> : null}
                      </div>

                      {wo.status === 'pending' && (
                        <div className="mob-item-actions">
                          <button
                            type="button"
                            disabled={orderBusyId === wo.id}
                            className="mob-btn mob-btn-sm mob-btn-pri"
                            onClick={() => handleWoAction(wo, 'accept')}
                          >
                            {orderBusyId === wo.id ? '处理中…' : '接单处置'}
                          </button>
                        </div>
                      )}

                      {wo.status === 'processing' && !isFinishing && (
                        <div className="mob-item-actions">
                          <button
                            type="button"
                            className="mob-btn mob-btn-sm mob-btn-ok"
                            onClick={() => { setFinishWoId(wo.id); setFinishRemark('') }}
                          >
                            完工提交审核
                          </button>
                        </div>
                      )}

                      {wo.status === 'processing' && isFinishing && (
                        <div style={{ marginTop: 8 }}>
                          <textarea
                            className="mob-textarea"
                            placeholder="必填：请输入现场处置结果与复核情况"
                            value={finishRemark}
                            onChange={e => setFinishRemark(e.target.value)}
                          />
                          <div className="mob-item-actions">
                            <button
                              type="button"
                              disabled={orderBusyId === wo.id}
                              className="mob-btn mob-btn-sm mob-btn-ok"
                              onClick={() => handleWoAction(wo, 'finish')}
                            >
                              {orderBusyId === wo.id ? '提交中…' : '确认完工'}
                            </button>
                            <button
                              type="button"
                              className="mob-btn mob-btn-sm mob-btn-ghost"
                              onClick={() => { setFinishWoId(null); setFinishRemark('') }}
                            >
                              取消
                            </button>
                          </div>
                        </div>
                      )}
                    </div>
                  )
                })
              )}
            </section>
          )}

          {/* Tab 4: 扫码与快报 */}
          {tab === 'scan' && (
            <>
              <section className="mob-card">
                <div className="mob-card-hd">
                  <h2 className="mob-card-title">设备二维码扫码直查</h2>
                  <span className="mob-card-sub">实时档案与履历</span>
                </div>
                <div style={{ display: 'flex', gap: 8 }}>
                  <input
                    className="mob-input"
                    placeholder="输入设备编码（如 EQ-...）"
                    value={scanCode}
                    onChange={e => setScanCode(e.target.value)}
                    onKeyDown={e => { if (e.key === 'Enter') handleDeviceScan() }}
                  />
                  <button
                    type="button"
                    disabled={scanBusy}
                    className="mob-btn mob-btn-pri"
                    style={{ flex: 'none' }}
                    onClick={() => handleDeviceScan()}
                  >
                    {scanBusy ? '查询…' : '直查'}
                  </button>
                </div>

                {recDevices.length > 0 && (
                  <div className="mob-field" style={{ marginTop: 8, marginBottom: 0 }}>
                    <span className="mob-card-sub">一键扫码体验（当前厂区真实设备码）：</span>
                    <div className="mob-chip-row">
                      {recDevices.map(d => (
                        <button
                          key={d.id}
                          type="button"
                          className="mob-chip"
                          onClick={() => handleDeviceScan(d.code)}
                        >
                          {d.code} · {d.name}
                        </button>
                      ))}
                    </div>
                  </div>
                )}

                {scanError && (
                  <div className="mob-item-meta" style={{ color: '#b91c1c', marginTop: 8, fontWeight: 700 }}>
                    {scanError}
                  </div>
                )}

                {scanResult?.device && (
                  <div className="mob-dev-card">
                    <div className="mob-item-hd">
                      <span className="mob-item-title">{scanResult.device.name || scanResult.device.code}</span>
                      <span className={`mob-tag ${devStatusLabel(scanResult.device.status).cls}`}>
                        {devStatusLabel(scanResult.device.status).label}
                      </span>
                    </div>
                    <div className="mob-item-meta">
                      编码：<span className="mob-mono">{scanResult.device.code}</span> · {scanResult.plantName || '--'} · {scanResult.device.category || '--'}
                    </div>
                    <div className="mob-dev-metrics">
                      <div className="mob-dev-metric">
                        <div className="mob-dev-metric-k">健康评分</div>
                        <div className="mob-dev-metric-v">{fmtVal(scanResult.device.health, 1)}</div>
                      </div>
                      <div className="mob-dev-metric">
                        <div className="mob-dev-metric-k">运行时长(h)</div>
                        <div className="mob-dev-metric-v">{fmtVal(scanResult.device.runHours, 0)}</div>
                      </div>
                      <div className="mob-dev-metric">
                        <div className="mob-dev-metric-k">功率(kW)</div>
                        <div className="mob-dev-metric-v">{fmtVal(scanResult.device.powerKw, 1)}</div>
                      </div>
                    </div>
                    <div className="mob-item-meta">
                      最近打卡：{Array.isArray(scanResult.recentCheckins) ? scanResult.recentCheckins.length : '--'} 条 · 关联工单：{Array.isArray(scanResult.relatedWorkOrders) ? scanResult.relatedWorkOrders.length : '--'} 单
                    </div>
                    {(scanResult.recentCheckins || []).slice(0, 3).map(ck => (
                      <div key={ck.id} className="mob-item-meta" style={{ marginTop: 4 }}>
                        • {fmtTime(ck.syncedAt)} [{ck.condition === 'abnormal' ? '异常' : '正常'}] {ck.note || ck.pointLabel || '--'}
                      </div>
                    ))}
                    <div className="mob-item-actions">
                      <button type="button" className="mob-btn mob-btn-sm mob-btn-warn" onClick={handleCarryToReport}>
                        一键带入故障报修
                      </button>
                      <button type="button" className="mob-btn mob-btn-sm mob-btn-ghost" onClick={handleCarryToCheckin}>
                        带入巡检打卡
                      </button>
                    </div>
                  </div>
                )}
              </section>

              <form className="mob-card" onSubmit={handleReportSubmit}>
                <div className="mob-card-hd">
                  <h2 className="mob-card-title">隐患 / 故障随手拍快报</h2>
                  <span className={`mob-tag ${offlineMode ? 'mob-tag-amber' : 'mob-tag-green'}`}>
                    {offlineMode ? '本地暂存' : '在线直传'}
                  </span>
                </div>

                <div className="mob-field">
                  <label className="mob-label">所属厂站</label>
                  <select className="mob-select" value={rptPlantId} onChange={e => setRptPlantId(e.target.value)}>
                    <option value="">请选择厂站</option>
                    {plants.map(p => (
                      <option key={p.id} value={p.id}>{plantLabel(p)}</option>
                    ))}
                  </select>
                </div>

                <div className="mob-field">
                  <label className="mob-label">隐患类别</label>
                  <div className="mob-chip-row">
                    {REPORT_CATEGORIES.map(cat => (
                      <button
                        key={cat}
                        type="button"
                        className={`mob-seg-btn${rptCategory === cat ? ' mob-seg-on' : ''}`}
                        style={{ flex: 'none', padding: '5px 10px', fontSize: 11 }}
                        onClick={() => setRptCategory(cat)}
                      >
                        {cat}
                      </button>
                    ))}
                  </div>
                </div>

                <div className="mob-field">
                  <label className="mob-label">紧急程度</label>
                  <div className="mob-seg">
                    <button
                      type="button"
                      className={`mob-seg-btn${rptSeverity === 'normal' ? ' mob-seg-on' : ''}`}
                      onClick={() => setRptSeverity('normal')}
                    >
                      常规（normal）
                    </button>
                    <button
                      type="button"
                      className={`mob-seg-btn${rptSeverity === 'urgent' ? ' mob-seg-danger' : ''}`}
                      onClick={() => setRptSeverity('urgent')}
                    >
                      紧急（urgent）
                    </button>
                  </div>
                </div>

                <div className="mob-field">
                  <label className="mob-label">隐患位置 / 设备</label>
                  <input
                    className="mob-input"
                    placeholder="如 南门主管 DN400 阀门井旁"
                    value={rptLocation}
                    onChange={e => setRptLocation(e.target.value)}
                  />
                </div>

                <div className="mob-field">
                  <label className="mob-label">问题描述</label>
                  <textarea
                    className="mob-textarea"
                    placeholder="简述现场隐患现象、影响范围与初步判断"
                    value={rptDesc}
                    onChange={e => setRptDesc(e.target.value)}
                  />
                </div>

                <FieldPhotoPicker
                  label="现场照片留证（直传附件库）"
                  bizType="mobile_report"
                  plantId={rptPlantId}
                  value={rptPhoto}
                  onUploaded={ref => setRptPhoto(ref)}
                  onToast={showToast}
                />

                <div className="mob-field">
                  <label className="mob-label">现场照片摘要 / 凭证号（可选）</label>
                  <input
                    className="mob-input"
                    placeholder="如 已拍全景与近景特写 2 张"
                    value={rptPhoto}
                    onChange={e => setRptPhoto(e.target.value)}
                  />
                </div>

                <label className="mob-check">
                  <input type="checkbox" checked={rptAutoWO} onChange={e => setRptAutoWO(e.target.checked)} />
                  同步自动创建抢修 / 整改工单
                </label>

                <button
                  type="submit"
                  disabled={rptBusy}
                  className={`mob-btn mob-btn-block ${offlineMode ? 'mob-btn-warn' : 'mob-btn-pri'}`}
                >
                  {rptBusy ? '提交中…' : offlineMode ? '暂存快报至离线队列' : '立即提交随手拍快报'}
                </button>
              </form>

              <section className="mob-card">
                <div className="mob-card-hd">
                  <h2 className="mob-card-title">近期快报台账</h2>
                  <span className="mob-card-sub">共 {reports.length} 条</span>
                </div>
                {reports.length === 0 ? (
                  <div className="mob-empty">暂无快报记录</div>
                ) : (
                  reports.map(r => (
                    <div key={r.id} className="mob-list-item">
                      <div className="mob-item-hd">
                        <span className="mob-item-title">[{r.category}] {r.location}</span>
                        <span className={`mob-tag ${r.severity === 'urgent' ? 'mob-tag-red' : 'mob-tag-blue'}`}>
                          {r.severity === 'urgent' ? '紧急' : '常规'}
                        </span>
                      </div>
                      <div className="mob-item-meta">
                        {r.plantName || '--'} · {r.reporter || '--'} · {fmtTime(r.reportedAt)}<br />
                        {r.description}
                        {r.workOrderCode ? <><br />已派工单：<span className="mob-mono">{r.workOrderCode}</span></> : null}
                      </div>
                    </div>
                  ))
                )}
              </section>
            </>
          )}

          {/* Tab 5: 专项作业 */}
          {tab === 'field' && (
            <>
              <section className="mob-card">
                <div className="mob-card-hd">
                  <h2 className="mob-card-title">现场专项作业闭环</h2>
                  <button type="button" className="mob-btn mob-btn-sm mob-btn-ghost" onClick={loadAll}>刷新对象</button>
                </div>
                <div className="mob-seg">
                  {[
                    ['sec', '二供洗消'],
                    ['valve', '阀门保养'],
                    ['tp', '旁站签到'],
                    ['dam', '大坝巡测'],
                  ].map(([k, n]) => (
                    <button
                      key={k}
                      type="button"
                      className={`mob-seg-btn${fieldKind === k ? ' mob-seg-on' : ''}`}
                      style={{ fontSize: 11, padding: '7px 4px' }}
                      onClick={() => { setFieldKind(k); setFieldResult(null) }}
                    >
                      {n}
                    </button>
                  ))}
                </div>
                {fieldResult && (
                  <div
                    className="mob-item-meta"
                    style={{
                      marginTop: 8, padding: '8px 10px', borderRadius: 8, fontWeight: 700,
                      background: fieldResult.ok ? '#ecfdf5' : '#fef2f2',
                      color: fieldResult.ok ? '#065f46' : '#991b1b',
                      border: `1px solid ${fieldResult.ok ? '#a7f3d0' : '#fecaca'}`,
                    }}
                  >
                    {fieldResult.text}
                  </div>
                )}
              </section>

              {fieldKind === 'sec' && (
                <form className="mob-card" onSubmit={handleSecCleanSubmit}>
                  <div className="mob-card-hd">
                    <h2 className="mob-card-title">① 二供水箱五步洗消</h2>
                    <span className="mob-tag mob-tag-blue">180天周期联动</span>
                  </div>
                  <div className="mob-field">
                    <label className="mob-label">二供加压泵房</label>
                    <select className="mob-select" value={secForm.roomId} onChange={e => setSecForm(x => ({ ...x, roomId: e.target.value }))}>
                      <option value="">请选择泵房</option>
                      {fieldTargets.secRooms.map(r => (
                        <option key={r.id} value={r.id}>{r.roomCode} · {r.communityName}（{r.plantName || '--'}）</option>
                      ))}
                    </select>
                    {activeSecRoom && (
                      <div className="mob-card-sub" style={{ marginTop: 4 }}>
                        上次洗消：{activeSecRoom.lastCleanDate || '--'} · 下次到期：{activeSecRoom.nextCleanDueDate || '--'}
                      </div>
                    )}
                  </div>
                  <div className="mob-row-2">
                    <div className="mob-field">
                      <label className="mob-label">洗消日期</label>
                      <input type="date" className="mob-input" value={secForm.cleanDate} onChange={e => setSecForm(x => ({ ...x, cleanDate: e.target.value }))} />
                    </div>
                    <div className="mob-field">
                      <label className="mob-label">CMA 复检报告号</label>
                      <input className="mob-input" placeholder="如 CMA-2026-018" value={secForm.labReportNo} onChange={e => setSecForm(x => ({ ...x, labReportNo: e.target.value }))} />
                    </div>
                  </div>
                  <div className="mob-row-2">
                    <div className="mob-field">
                      <label className="mob-label">消毒液氯(mg/L, ≥50)</label>
                      <input type="number" step="0.1" className="mob-input" value={secForm.soakClMgL} onChange={e => setSecForm(x => ({ ...x, soakClMgL: e.target.value }))} />
                    </div>
                    <div className="mob-field">
                      <label className="mob-label">浸泡时长(min, ≥30)</label>
                      <input type="number" className="mob-input" value={secForm.soakMinutes} onChange={e => setSecForm(x => ({ ...x, soakMinutes: e.target.value }))} />
                    </div>
                  </div>
                  <div className="mob-row-2">
                    <div className="mob-field">
                      <label className="mob-label">冲洗浊度(NTU, ≤1.0)</label>
                      <input type="number" step="0.01" className="mob-input" value={secForm.rinseTurbidityNtu} onChange={e => setSecForm(x => ({ ...x, rinseTurbidityNtu: e.target.value }))} />
                    </div>
                    <div className="mob-field">
                      <label className="mob-label">冲洗余氯(0.3~2.0)</label>
                      <input type="number" step="0.01" className="mob-input" value={secForm.rinseClMgL} onChange={e => setSecForm(x => ({ ...x, rinseClMgL: e.target.value }))} />
                    </div>
                  </div>
                  <label className="mob-check">
                    <input type="checkbox" checked={secForm.drainConfirmed} onChange={e => setSecForm(x => ({ ...x, drainConfirmed: e.target.checked }))} />
                    ① 已彻底放空水箱并关闭进水阀
                  </label>
                  <label className="mob-check">
                    <input type="checkbox" checked={secForm.scrubConfirmed} onChange={e => setSecForm(x => ({ ...x, scrubConfirmed: e.target.checked }))} />
                    ② 已完成内壁机械刷洗清垢
                  </label>
                  <label className="mob-check">
                    <input type="checkbox" checked={secForm.coliformPass} onChange={e => setSecForm(x => ({ ...x, coliformPass: e.target.checked }))} />
                    ⑤ 总大肠菌群复检合格
                  </label>
                  <FieldPhotoPicker
                    bizType="sec_clean"
                    bizId={secForm.roomId}
                    plantId={activeSecRoom?.plantId}
                    value={secForm.photoRef}
                    onUploaded={ref => setSecForm(x => ({ ...x, photoRef: ref }))}
                    onToast={showToast}
                  />
                  <div className="mob-field">
                    <label className="mob-label">现场备注</label>
                    <input className="mob-input" placeholder="记录作业班组、水箱编号等" value={secForm.note} onChange={e => setSecForm(x => ({ ...x, note: e.target.value }))} />
                  </div>
                  <button type="submit" disabled={fieldBusy} className="mob-btn mob-btn-block mob-btn-pri">
                    {fieldBusy ? '提交中…' : '提交二供五步洗消'}
                  </button>
                </form>
              )}

              {fieldKind === 'valve' && (
                <form className="mob-card" onSubmit={handleValveSubmit}>
                  <div className="mob-card-hd">
                    <h2 className="mob-card-title">② 管网阀门启闭保养</h2>
                    <span className="mob-tag mob-tag-blue">防卡涩核验</span>
                  </div>
                  <div className="mob-field">
                    <label className="mob-label">目标关键阀门</label>
                    <select
                      className="mob-select"
                      value={valveForm.valveId}
                      onChange={e => {
                        const hit = fieldTargets.valves.find(v => String(v.id) === e.target.value)
                        setValveForm(x => ({
                          ...x,
                          valveId: e.target.value,
                          currentTurns: hit ? String(hit.currentTurns ?? 0) : x.currentTurns,
                          wellCondition: hit?.wellCondition || x.wellCondition,
                        }))
                      }}
                    >
                      <option value="">请选择阀门</option>
                      {fieldTargets.valves.map(v => (
                        <option key={v.id} value={v.id}>{v.valveCode} · DN{v.pipeDn} {v.roadSection}</option>
                      ))}
                    </select>
                    {activeValve && (
                      <div className="mob-card-sub" style={{ marginTop: 4 }}>
                        满开总圈数：{activeValve.fullTurns} 圈 · 当前开度：{fmtVal(activeValve.openPct, 1)}% · 上次保养：{activeValve.lastExerciseDate || '--'}
                      </div>
                    )}
                  </div>
                  <div className="mob-row-2">
                    <div className="mob-field">
                      <label className="mob-label">实测圈数</label>
                      <input type="number" className="mob-input" value={valveForm.currentTurns} onChange={e => setValveForm(x => ({ ...x, currentTurns: e.target.value }))} />
                    </div>
                    <div className="mob-field">
                      <label className="mob-label">保养日期</label>
                      <input type="date" className="mob-input" value={valveForm.exerciseDate} onChange={e => setValveForm(x => ({ ...x, exerciseDate: e.target.value }))} />
                    </div>
                  </div>
                  <div className="mob-field">
                    <label className="mob-label">井室及阀体状态</label>
                    <div className="mob-row-2">
                      {WELL_CONDS.map(([k, n]) => (
                        <button
                          key={k}
                          type="button"
                          className={`mob-seg-btn${valveForm.wellCondition === k ? (k === 'stuck' ? ' mob-seg-danger' : ' mob-seg-ok') : ''}`}
                          onClick={() => setValveForm(x => ({ ...x, wellCondition: k }))}
                        >
                          {n}
                        </button>
                      ))}
                    </div>
                  </div>
                  <FieldPhotoPicker
                    bizType="pipe_valve"
                    bizId={valveForm.valveId}
                    plantId={activeValve?.plantId}
                    value={valveForm.photoRef}
                    onUploaded={ref => setValveForm(x => ({ ...x, photoRef: ref }))}
                    onToast={showToast}
                  />
                  <div className="mob-field">
                    <label className="mob-label">保养备注</label>
                    <input className="mob-input" placeholder="如：盘根微渗已紧固、丝杆加注黄油" value={valveForm.note} onChange={e => setValveForm(x => ({ ...x, note: e.target.value }))} />
                  </div>
                  <button type="submit" disabled={fieldBusy} className="mob-btn mob-btn-block mob-btn-pri">
                    {fieldBusy ? '提交中…' : '保存阀门保养结果'}
                  </button>
                </form>
              )}

              {fieldKind === 'tp' && (
                <form className="mob-card" onSubmit={handleTpCheckinSubmit}>
                  <div className="mob-card-hd">
                    <h2 className="mob-card-title">③ 第三方施工旁站沉降签到</h2>
                    <span className="mob-tag mob-tag-amber">20mm 警戒</span>
                  </div>
                  <div className="mob-field">
                    <label className="mob-label">涉管保护工点</label>
                    <select className="mob-select" value={tpForm.protId} onChange={e => setTpForm(x => ({ ...x, protId: e.target.value }))}>
                      <option value="">请选择施工工点</option>
                      {fieldTargets.tpSites.map(s => (
                        <option key={s.id} value={s.id}>{s.protCode} · {s.projectName}（累计{s.checkinCount ?? 0}次）</option>
                      ))}
                    </select>
                    {activeTpSite && (
                      <div className="mob-card-sub" style={{ marginTop: 4 }}>
                        施工方：{activeTpSite.constructorOrg || '--'} · 当前沉降：{fmtVal(activeTpSite.settlementMm, 2)} mm
                      </div>
                    )}
                  </div>
                  <div className="mob-row-2">
                    <div className="mob-field">
                      <label className="mob-label">现场监护人</label>
                      <input className="mob-input" placeholder="留空取当前账号" value={tpForm.guardianName} onChange={e => setTpForm(x => ({ ...x, guardianName: e.target.value }))} />
                    </div>
                    <div className="mob-field">
                      <label className="mob-label">实测管线沉降(mm)</label>
                      <input type="number" step="0.1" className="mob-input" value={tpForm.settlementMm} onChange={e => setTpForm(x => ({ ...x, settlementMm: e.target.value }))} />
                    </div>
                  </div>
                  <label className="mob-check">
                    <input type="checkbox" checked={tpForm.pipeIntact} onChange={e => setTpForm(x => ({ ...x, pipeIntact: e.target.checked }))} />
                    现场核查受影响排水管线结构完好无变形
                  </label>
                  <FieldPhotoPicker
                    bizType="tp_checkin"
                    bizId={tpForm.protId}
                    plantId={activeTpSite?.plantId}
                    value={tpForm.photoVoucherNo}
                    onUploaded={ref => setTpForm(x => ({ ...x, photoVoucherNo: ref }))}
                    onToast={showToast}
                  />
                  <div className="mob-field">
                    <label className="mob-label">巡查发现与交底备注</label>
                    <input className="mob-input" placeholder="记录支护状态、降水及开挖距管距离" value={tpForm.findingNote} onChange={e => setTpForm(x => ({ ...x, findingNote: e.target.value }))} />
                  </div>
                  <button type="submit" disabled={fieldBusy} className="mob-btn mob-btn-block mob-btn-ok">
                    {fieldBusy ? '提交中…' : '提交旁站沉降签到'}
                  </button>
                </form>
              )}

              {fieldKind === 'dam' && (
                <form className="mob-card" onSubmit={handleDamReadingSubmit}>
                  <div className="mob-card-hd">
                    <h2 className="mob-card-title">④ 大坝人工巡测录数</h2>
                    <span className="mob-tag mob-tag-red">超限预警联动</span>
                  </div>
                  <div className="mob-field">
                    <label className="mob-label">监测测点</label>
                    <select className="mob-select" value={damForm.pointId} onChange={e => setDamForm(x => ({ ...x, pointId: e.target.value }))}>
                      <option value="">请选择大坝测点</option>
                      {fieldTargets.damPoints.map(p => (
                        <option key={p.id} value={p.id}>{p.pointCode} · {p.damName}（警戒 {p.alertUpper}{p.unit}）</option>
                      ))}
                    </select>
                    {activeDamPoint && (
                      <div className="mob-card-sub" style={{ marginTop: 4 }}>
                        正常上限：{activeDamPoint.normalUpper} {activeDamPoint.unit} · 警戒上限：{activeDamPoint.alertUpper} {activeDamPoint.unit} · 上次：{fmtVal(activeDamPoint.latestValue, 2)} {activeDamPoint.unit}
                      </div>
                    )}
                  </div>
                  <div className="mob-row-2">
                    <div className="mob-field">
                      <label className="mob-label">实测值（{activeDamPoint?.unit || '单位'}）</label>
                      <input type="number" step="0.01" className="mob-input" placeholder="必填" value={damForm.measuredValue} onChange={e => setDamForm(x => ({ ...x, measuredValue: e.target.value }))} />
                    </div>
                    <div className="mob-field">
                      <label className="mob-label">观测时间</label>
                      <input className="mob-input" value={damForm.sampleTime} onChange={e => setDamForm(x => ({ ...x, sampleTime: e.target.value }))} />
                    </div>
                  </div>
                  <div className="mob-row-2">
                    <div className="mob-field">
                      <label className="mob-label">同期库水位(m)</label>
                      <input type="number" step="0.01" className="mob-input" value={damForm.reservoirLevelM} onChange={e => setDamForm(x => ({ ...x, reservoirLevelM: e.target.value }))} />
                    </div>
                    <div className="mob-field">
                      <label className="mob-label">汛限水位(m)</label>
                      <input type="number" step="0.01" className="mob-input" value={damForm.floodLimitLevelM} onChange={e => setDamForm(x => ({ ...x, floodLimitLevelM: e.target.value }))} />
                    </div>
                  </div>
                  <FieldPhotoPicker
                    bizType="dam_reading"
                    bizId={damForm.pointId}
                    plantId={activeDamPoint?.plantId}
                    value={damForm.photoRef}
                    onUploaded={ref => setDamForm(x => ({ ...x, photoRef: ref }))}
                    onToast={showToast}
                  />
                  <div className="mob-field">
                    <label className="mob-label">现场巡查备注</label>
                    <input className="mob-input" placeholder="如：渗水清澈无泥沙、坝肩无裂缝" value={damForm.remark} onChange={e => setDamForm(x => ({ ...x, remark: e.target.value }))} />
                  </div>
                  <button type="submit" disabled={fieldBusy} className="mob-btn mob-btn-block mob-btn-pri">
                    {fieldBusy ? '提交中…' : '录入巡测并自动定级'}
                  </button>
                </form>
              )}
            </>
          )}

          {/* Tab 6: 离线同步 */}
          {tab === 'sync' && (
            <>
              <section className="mob-card">
                <div className="mob-card-hd">
                  <h2 className="mob-card-title">本地离线待同步队列</h2>
                  <span className={`mob-tag ${queue.length > 0 ? 'mob-tag-amber' : 'mob-tag-green'}`}>
                    {queue.length} 条待传
                  </span>
                </div>
                <div className="mob-item-meta" style={{ marginBottom: 10 }}>
                  存储键：<span className="mob-mono">{QUEUE_KEY}</span> · 批量同步具备流水号幂等去重能力，单条异常不会阻塞合法条目。
                </div>
                <div style={{ display: 'flex', gap: 8 }}>
                  <button
                    type="button"
                    disabled={syncBusy || queue.length === 0}
                    className="mob-btn mob-btn-pri"
                    style={{ flex: 1 }}
                    onClick={handleBatchSync}
                  >
                    {syncBusy ? '同步中…' : `一键批量同步 (${queue.length})`}
                  </button>
                  {syncResult && (
                    <button
                      type="button"
                      className="mob-btn mob-btn-ghost"
                      onClick={() => setSyncResult(null)}
                    >
                      清除结果
                    </button>
                  )}
                </div>
                {offlineMode && (
                  <div className="mob-item-meta" style={{ color: '#b45309', marginTop: 8, fontWeight: 700 }}>
                    提示：当前仍开启「模拟弱网离线」，请先关闭顶部开关恢复在线后再执行批量同步。
                  </div>
                )}
              </section>

              {syncResult && (
                <section className="mob-card">
                  <div className="mob-card-hd">
                    <h2 className="mob-card-title">最近一次批量同步结果</h2>
                    <span className="mob-card-sub">共 {Array.isArray(syncResult.results) ? syncResult.results.length : '--'} 条</span>
                  </div>
                  <div className="mob-sync-stats">
                    <div className="mob-sync-stat mob-st-ok">
                      <div className="mob-sync-stat-v">{fmtVal(syncResult.accepted)}</div>
                      <div className="mob-sync-stat-k">成功入库</div>
                    </div>
                    <div className="mob-sync-stat mob-st-dup">
                      <div className="mob-sync-stat-v">{fmtVal(syncResult.duplicateSkipped)}</div>
                      <div className="mob-sync-stat-k">幂等跳过</div>
                    </div>
                    <div className="mob-sync-stat mob-st-fail">
                      <div className="mob-sync-stat-v">{fmtVal(syncResult.failed)}</div>
                      <div className="mob-sync-stat-k">失败保留</div>
                    </div>
                  </div>
                  {(syncResult.results || []).map((r, idx) => (
                    <div key={`${r.clientTxnId || idx}-${idx}`} className="mob-list-item">
                      <div className="mob-item-hd">
                        <span className="mob-mono">{r.clientTxnId || `#${idx + 1}`}</span>
                        <span className={`mob-tag ${r.status === 'accepted' ? 'mob-tag-green' : r.status === 'duplicate_skipped' ? 'mob-tag-amber' : 'mob-tag-red'}`}>
                          {r.status === 'accepted' ? '已入库' : r.status === 'duplicate_skipped' ? '幂等跳过' : '失败'}
                        </span>
                      </div>
                      <div className="mob-item-meta">
                        类型：{r.kind === 'checkin' ? '巡检打卡' : r.kind === 'report' ? '隐患快报' : r.kind} · {r.message}
                        {r.workOrderCode ? <> · 工单 <span className="mob-mono">{r.workOrderCode}</span></> : null}
                      </div>
                    </div>
                  ))}
                </section>
              )}

              <section className="mob-card">
                <div className="mob-card-hd">
                  <h2 className="mob-card-title">待同步条目明细</h2>
                </div>
                {queue.length === 0 ? (
                  <div className="mob-empty">暂无待同步离线数据。开启顶部「模拟弱网离线」后提交打卡或快报即可体验队列暂存。</div>
                ) : (
                  queue.map(item => (
                    <div key={item.clientTxnId} className="mob-list-item">
                      <div className="mob-item-hd">
                        <span className={`mob-tag ${item.kind === 'checkin' ? 'mob-tag-blue' : 'mob-tag-amber'}`}>
                          {item.kind === 'checkin' ? '巡检打卡' : '隐患快报'}
                        </span>
                        <span className="mob-card-sub">{fmtTime(item.createdAt)}</span>
                      </div>
                      <div className="mob-item-title" style={{ marginTop: 4 }}>{item.summary || '--'}</div>
                      <div className="mob-item-meta mob-mono">{item.clientTxnId}</div>
                      <div className="mob-item-actions">
                        <button
                          type="button"
                          className="mob-btn mob-btn-sm mob-btn-danger-ghost"
                          onClick={() => handleRemoveQueueItem(item.clientTxnId)}
                        >
                          删除
                        </button>
                      </div>
                    </div>
                  ))
                )}
              </section>
            </>
          )}
        </main>

        {/* 底部固定 6 Tab 导航 */}
        <nav className="mob-tabbar" aria-label="外勤移动端导航" style={{ gridTemplateColumns: 'repeat(6, 1fr)' }}>
          {[
            ['home', '工作台', 0],
            ['checkin', '巡检打卡', 0],
            ['orders', '工单快办', summary?.pendingWorkOrderCount ?? 0],
            ['scan', '扫码快报', 0],
            ['field', '专项作业', 0],
            ['sync', '离线同步', queue.length],
          ].map(([key, label, badge]) => (
            <button
              key={key}
              type="button"
              className={`mob-tab-btn${tab === key ? ' mob-tab-on' : ''}`}
              onClick={() => setTab(key)}
            >
              <span className="mob-tab-ico"><TabIcon name={key} /></span>
              <span>{label}</span>
              {badge > 0 && <span className="mob-tab-badge">{badge > 99 ? '99+' : badge}</span>}
            </button>
          ))}
        </nav>
      </div>
    </div>
  )
}
