import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { http } from '../../api'
import {
  biz, useLoad, useAct, useBiz, usePlants, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, Check, PlantSelect, Search, toast, fmtN, BizIcon,
} from './kit'

export const FACILITIES = [
  ['water', '净水厂'],
  ['wastewater', '污水厂'],
  ['drainage', '排水泵站'],
  ['reservoir', '水库闸泵'],
  ['secondary', '二供泵房'],
]
export const FACILITY_NAME = Object.fromEntries(FACILITIES)

export const ASSET_TYPES = [
  ['device', '主设备'],
  ['plant', '厂站/水厂'],
  ['pump', '泵站'],
  ['pipe', '管网管段'],
  ['manhole', '检查井'],
  ['outfall', '排口'],
  ['zone', '排水分区/DMA'],
  ['spare', '备品备件'],
]

const SCENE_OPTIONS = [
  { v: 'wwtp_twin', n: '污水厂3D孪生 (wwtp_twin)' },
  { v: 'city_twin', n: '城市数字孪生 (city_twin)' },
  { v: 'drainage_pump3d', n: '泵站3D孪生 (drainage_pump3d)' },
  { v: 'drainage_net3d', n: '地下管网3D (drainage_net3d)' },
  { v: 'supply_twin', n: '供水厂孪生 (supply_twin)' },
  { v: 'hydro_dam', n: '水利闸坝孪生 (hydro_dam)' },
]

const LAYER_OPTIONS = [
  { v: 'plant_device', n: '厂内设备 (plant_device)' },
  { v: 'plant_site', n: '厂站面/点 (plant_site)' },
  { v: 'pump_station', n: '泵站设施 (pump_station)' },
  { v: 'pipe_segment', n: '排水管段 (pipe_segment)' },
  { v: 'manhole', n: '检查井 (manhole)' },
  { v: 'outfall', n: '排口 (outfall)' },
  { v: 'drain_zone', n: '汇水分区 (drain_zone)' },
]

export const bizDel = path => http.delete('/biz' + path)

export async function downloadAssetCsv(assetType, plantId) {
  try {
    const qs = new URLSearchParams({ assetType: assetType || 'device' })
    if (plantId) qs.set('plantId', plantId)
    const org = localStorage.getItem('sw_org') || ''
    const resp = await fetch(`/api/biz/equip/assets/export?${qs.toString()}`, {
      credentials: 'same-origin',
      headers: {
        ...(org ? { 'X-Org-ID': org } : {}),
      },
    })
    if (resp.status === 401) {
      if (location.pathname !== '/login') location.href = '/login'
      return
    }
    if (!resp.ok) {
      let msg = `导出失败 (${resp.status})`
      try {
        const j = await resp.json()
        if (j?.msg) msg = j.msg
      } catch { /* ignore */ }
      throw new Error(msg)
    }
    const blob = await resp.blob()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `assets_${assetType || 'device'}_${new Date().toISOString().slice(0, 10)}.csv`
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
    toast.ok('CSV 文件已开始下载')
  } catch (e) {
    toast.err(e.message || 'CSV 导出失败')
  }
}

const bindCell = x => (
  <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
    {x.modelRef ? <Tag c="blue" title={`3D 场景: ${x.sceneCode || '--'}`}>3D: {x.modelRef}</Tag> : <span className="biz-muted">未绑 3D</span>}
    {x.gisObjectId ? <Tag c="green" title={`GIS 图层: ${x.gisLayer || '--'}`}>GIS: {x.gisObjectId}</Tag> : <span className="biz-muted">未绑 GIS</span>}
  </div>
)

// ---------------------------------------------------------------- 旋转机械振动标准与非旋转设备点检分类 + 健康度色阶
export const DEVICE_CATEGORY_PRESETS = [
  '水泵', '鼓风机', '风机', '搅拌器', '离心机', '脱水机', '格栅机',
  '加药泵', '加药装置', '阀门', '仪表', '紫外模块', '膜组器', '刮泥机', '吸泥机', '螺旋输送机', '气体检测',
]

export function classifyDeviceStandard(device) {
  const cat = String(device?.category || '').trim()
  const name = String(device?.name || '').trim()
  const text = `${cat} ${name}`.toLowerCase()
  const powerKw = Number(device?.powerKw)
  const validPower = Number.isFinite(powerKw) && powerKw >= 0

  const isRotating = /blower|鼓风|centrifuge|离心|pump|泵|mixer|搅拌|风机/.test(text)
  if (isRotating) {
    if (validPower && powerKw > 300) {
      return {
        isRotating: true,
        standardApplied: true,
        groupKey: 'rotating_g1',
        inspectType: '旋转机械振动标准',
        badge: 'ISO 10816-3 第1组',
        badgeColor: 'blue',
        subBadge: '>300 kW · 刚性支承',
        standardText: 'GB/T 29531-2013 第1组 · A≤2.3 / B≤4.5 / C≤7.1 mm/s',
        thresholds: { aMax: 2.3, bMax: 4.5, cMax: 7.1 },
        checkpoints: '非旋转部件振动速度有效值 (mm/s)、轴承温度、轴系对中',
      }
    }
    if (validPower && powerKw >= 15) {
      return {
        isRotating: true,
        standardApplied: true,
        groupKey: 'rotating_g2',
        inspectType: '旋转机械振动标准',
        badge: 'ISO 10816-3 第2组',
        badgeColor: 'blue',
        subBadge: '15–300 kW · 刚性支承',
        standardText: 'GB/T 29531-2013 第2组 · A≤1.4 / B≤2.8 / C≤4.5 mm/s',
        thresholds: { aMax: 1.4, bMax: 2.8, cMax: 4.5 },
        checkpoints: '非旋转部件振动速度有效值 (mm/s)、轴承温升、机械密封',
      }
    }
    return {
      isRotating: true,
      standardApplied: false,
      groupKey: 'rotating_small',
      inspectType: '小功率旋转机械点检',
      badge: '小功率旋转 (<15kW)',
      badgeColor: 'aqua',
      subBadge: '不套用 ISO 10816-3 大机组区界',
      standardText: '常规旋转点检 · 侧重轴承温升、电流平衡与机封渗漏',
      thresholds: null,
      checkpoints: '轴承温升、运行异响、三相电流、机封渗漏点检',
    }
  }

  if (/格栅|螺旋|砂水|刮泥|吸泥|吸砂|脱水/.test(text)) {
    return {
      isRotating: false,
      standardApplied: false,
      groupKey: 'nonrot_drive',
      inspectType: '非旋转 · 机械传动点检',
      badge: '机械传动点检类',
      badgeColor: 'purple',
      subBadge: '非旋转/低速传动装置',
      standardText: '重点点检链条张紧、耙齿/刮板磨损、减速机油位与滤布状态',
      thresholds: null,
      checkpoints: '耙齿/刮板磨损、链条张紧度、减速机润滑油位、限位保护',
    }
  }
  if (/阀|闸/.test(text)) {
    return {
      isRotating: false,
      standardApplied: false,
      groupKey: 'nonrot_valve',
      inspectType: '非旋转 · 阀门执行器点检',
      badge: '阀门执行机构点检',
      badgeColor: 'purple',
      subBadge: '开关行程与密封专项',
      standardText: '重点点检电动执行器力矩、开度反馈、阀板密封及手自切换',
      thresholds: null,
      checkpoints: '开度反馈精度、行程限位、阀杆密封、接线盒防潮',
    }
  }
  if (/仪表|传感器|气体|分析|监测|探头/.test(text)) {
    return {
      isRotating: false,
      standardApplied: false,
      groupKey: 'nonrot_instrument',
      inspectType: '非旋转 · 在线仪表校验',
      badge: '仪表校验点检类',
      badgeColor: 'green',
      subBadge: '定期标定与耗材效期',
      standardText: '重点点检电极探头清洁、零点/跨度校准、试剂及标定气效期',
      thresholds: null,
      checkpoints: '电极漂移比对、标准液/标定气有效期、中控通讯一致',
    }
  }
  if (/紫外|膜|uv/.test(text)) {
    return {
      isRotating: false,
      standardApplied: false,
      groupKey: 'nonrot_process',
      inspectType: '非旋转 · 膜/紫外耗材点检',
      badge: '工艺组件点检类',
      badgeColor: 'orange',
      subBadge: '透光率 / TMP 跨膜压差',
      standardText: '重点点检紫外灯管累计寿命与石英套管清洗、膜组器压差与反洗',
      thresholds: null,
      checkpoints: '灯管运行时长、石英套管透光率、跨膜压差、密封圈完好',
    }
  }
  return {
    isRotating: false,
    standardApplied: false,
    groupKey: 'nonrot_static',
    inspectType: '非旋转 · 静设备/工艺点检',
    badge: '静态工艺点检类',
    badgeColor: 'gray',
    subBadge: '跑冒滴漏与安全防护',
    standardText: '按工艺巡检清单点检箱体密封、防腐涂层、液位计与安全标识',
    thresholds: null,
    checkpoints: '跑冒滴漏、防腐与紧固件、安全防护与现场标识',
  }
}

export function getHealthTier(health) {
  const v = health == null || health === '' ? NaN : Number(health)
  if (!Number.isFinite(v)) {
    return {
      score: null, label: '缺测', color: '#64748b', bg: '#f1f5f9', border: '#e2e8f0',
      bar: '#cbd5e1', tag: 'gray',
    }
  }
  if (v >= 90) {
    return {
      score: v, label: '优秀', color: '#047857', bg: '#ecfdf5', border: '#a7f3d0',
      bar: 'linear-gradient(90deg, #10b981, #34d399)', tag: 'green',
    }
  }
  if (v >= 75) {
    return {
      score: v, label: '良好', color: '#1d4ed8', bg: '#eff6ff', border: '#bfdbfe',
      bar: 'linear-gradient(90deg, #1677ff, #38bdf8)', tag: 'blue',
    }
  }
  if (v >= 60) {
    return {
      score: v, label: '关注', color: '#b45309', bg: '#fffbeb', border: '#fde68a',
      bar: 'linear-gradient(90deg, #f59e0b, #fbbf24)', tag: 'orange',
    }
  }
  return {
    score: v, label: '预警', color: '#b91c1c', bg: '#fef2f2', border: '#fecaca',
    bar: 'linear-gradient(90deg, #dc2626, #f87171)', tag: 'red',
  }
}

export function HealthScaleCell({ health, critical = false, compact = false }) {
  const t = getHealthTier(health)
  if (t.score == null) return <span className="biz-muted">缺测</span>
  const pct = Math.max(4, Math.min(100, t.score))
  return (
    <div style={{
      minWidth: compact ? 96 : 116,
      padding: critical ? '4px 7px' : '2px 0',
      borderRadius: 7,
      background: critical ? t.bg : 'transparent',
      border: critical ? `1px solid ${t.border}` : 'none',
    }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginBottom: 4 }}>
        <b style={{ color: t.color, fontSize: 13, fontVariantNumeric: 'tabular-nums' }}>{fmtN(t.score, 1)}</b>
        <span style={{
          fontSize: 11, fontWeight: 600, padding: '0 6px', lineHeight: '16px', borderRadius: 4,
          color: t.color, background: critical ? '#fff' : t.bg, border: `1px solid ${t.border}`,
        }}>{t.label}</span>
      </div>
      <div style={{ height: 5, borderRadius: 99, background: '#e2e8f0', overflow: 'hidden', position: 'relative' }}>
        <div style={{ width: `${pct}%`, height: '100%', borderRadius: 99, background: t.bar }} />
      </div>
    </div>
  )
}

// ---------------------------------------------------------------- 主设备新增/编辑弹窗
export function DeviceEditModal({ device, units = [], onClose, onDone }) {
  const plants = usePlants()
  const isEdit = !!(device && device.id)
  const [f, setF] = useState({
    plantId: device?.plantId ? String(device.plantId) : '',
    unitId: device?.unitId ? String(device.unitId) : '',
    stationType: device?.stationType || 'plant',
    facilityType: device?.facilityType || 'wastewater',
    code: device?.code || '',
    name: device?.name || '',
    category: device?.category || '水泵',
    model: device?.model || '',
    maker: device?.maker || '',
    powerKw: device?.powerKw != null ? String(device.powerKw) : '0',
    installYear: device?.installYear ? String(device.installYear) : String(new Date().getFullYear()),
    status: device?.status || 'running',
    health: device?.health != null ? String(device.health) : '95',
    runHours: device?.runHours != null ? String(device.runHours) : '0',
    critical: !!device?.critical,
    modelRef: device?.modelRef || '',
    sceneCode: device?.sceneCode || 'wwtp_twin',
    gisLayer: device?.gisLayer || 'plant_device',
    gisObjectId: device?.gisObjectId || '',
    lng: device?.lng ? String(device.lng) : '',
    lat: device?.lat ? String(device.lat) : '',
  })
  const [run, busy] = useAct()
  useEffect(() => {
    if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) }))
  }, [plants, f.plantId])

  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const plantUnits = useMemo(() => units.filter(u => String(u.plantId) === String(f.plantId)), [units, f.plantId])
  const stdMeta = useMemo(() => classifyDeviceStandard({ category: f.category, name: f.name, powerKw: f.powerKw }), [f.category, f.name, f.powerKw])
  const healthMeta = useMemo(() => getHealthTier(f.health), [f.health])

  const submit = () => {
    if (!f.plantId) return toast.err('请选择所属厂站')
    if (!f.name.trim() || !f.category.trim()) return toast.err('设备名称与类别必填')
    const powerKw = Number(f.powerKw || 0)
    const health = Number(f.health || 95)
    const runHours = Number(f.runHours || 0)
    const installYear = Number(f.installYear || 0)
    if (isNaN(powerKw) || powerKw < 0 || isNaN(runHours) || runHours < 0) return toast.err('功率与累计运行小时不能为负')
    const body = {
      plantId: Number(f.plantId),
      unitId: Number(f.unitId || 0),
      stationType: f.stationType,
      facilityType: f.facilityType,
      code: f.code.trim(),
      name: f.name.trim(),
      category: f.category.trim(),
      model: f.model.trim(),
      maker: f.maker.trim(),
      powerKw,
      installYear,
      status: f.status,
      health,
      runHours,
      critical: f.critical,
      modelRef: f.modelRef.trim(),
      sceneCode: f.sceneCode.trim(),
      gisLayer: f.gisLayer.trim(),
      gisObjectId: f.gisObjectId.trim(),
      lng: Number(f.lng || 0),
      lat: Number(f.lat || 0),
    }
    run(() => isEdit ? biz.put(`/equip/assets/devices/${device.id}`, body) : biz.post('/equip/assets/devices', body),
      isEdit ? '设备信息及关联键已更新' : '主设备已新增')
      .then(r => r && onDone())
  }

  return <Modal title={isEdit ? `编辑设备：${device.name}` : '新增主设备'} width={740} onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存</Btn></>}>
    <div style={{
      display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap',
      padding: '10px 14px', marginBottom: 14, borderRadius: 10,
      background: stdMeta.isRotating ? '#eff6ff' : '#f5f3ff',
      border: `1px solid ${stdMeta.isRotating ? '#bfdbfe' : '#ddd6fe'}`,
    }}>
      <div style={{ minWidth: 0 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <Tag c={stdMeta.badgeColor} dot>{stdMeta.inspectType}</Tag>
          <b style={{ fontSize: 13, color: '#0f172a' }}>{stdMeta.badge}</b>
          <span className="biz-muted" style={{ fontSize: 12 }}>{stdMeta.subBadge}</span>
        </div>
        <div style={{ fontSize: 12, color: '#475569', marginTop: 4 }}>{stdMeta.standardText}</div>
      </div>
      <div style={{ fontSize: 11.5, color: '#64748b', maxWidth: 260 }}>重点：{stdMeta.checkpoints}</div>
    </div>
    <datalist id="biz-dev-cat-presets">
      {DEVICE_CATEGORY_PRESETS.map(c => <option key={c} value={c} />)}
    </datalist>
    <div className="biz-form">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} {...b('plantId')} /></Field>
      <Field label="所属设施分类" req hint="显式落库分类，替代名称猜测">
        <Select {...b('facilityType')} options={FACILITIES.map(([v, n]) => ({ v, n }))} />
      </Field>
      <Field label="设备编码" hint="留空自动生成"><Input {...b('code')} placeholder="如 D-101" /></Field>
      <Field label="设备名称" req><Input {...b('name')} placeholder="如 1# 罗茨鼓风机" /></Field>
      <Field label="设备类别" req hint="支持旋转机械（水泵/鼓风机/搅拌器）与非旋转点检类（格栅/阀门/仪表）">
        <Input list="biz-dev-cat-presets" {...b('category')} placeholder="鼓风机 / 水泵 / 格栅机 / 阀门 / 仪表" />
      </Field>
      <Field label="所在场所">
        <Select {...b('stationType')} options={[{ v: 'plant', n: '厂内' }, { v: 'pump', n: '泵站' }, { v: 'rural', n: '农污站' }]} />
      </Field>
      <Field label="工艺单元">
        <Select {...b('unitId')} all="不关联工艺单元" options={plantUnits.map(u => ({ v: String(u.id), n: `${u.code} ${u.name}` }))} />
      </Field>
      <Field label="设备状态">
        <Select {...b('status')} options={[{ v: 'running', n: '运行' }, { v: 'stopped', n: '停机' }, { v: 'maintain', n: '检修' }, { v: 'fault', n: '故障' }]} />
      </Field>
      <Field label="型号"><Input {...b('model')} /></Field>
      <Field label="厂家"><Input {...b('maker')} /></Field>
      <Field label="功率 (kW)" hint={stdMeta.isRotating ? '≥15 kW 自动匹配 ISO 10816-3 第1/2组区界' : '非旋转设备仅作台账功率记录'}><Input type="number" min="0" step="0.1" {...b('powerKw')} /></Field>
      <Field label="投运年份"><Input type="number" min="1980" max="2099" {...b('installYear')} /></Field>
      <Field label="健康度 (0-100)" hint={<span style={{ color: healthMeta.color }}>当前色阶：{healthMeta.label}（90+优秀 / 75+良好 / 60+关注 / &lt;60预警）</span>}>
        <Input type="number" min="0" max="100" step="0.1" {...b('health')} />
      </Field>
      <Field label="累计运行 (h)"><Input type="number" min="0" step="1" {...b('runHours')} /></Field>
      <Field label="关键设备" full><Check checked={f.critical} onChange={v => setF(x => ({ ...x, critical: v }))}>标记为关键核心设备（纳入关键设备完好率考核）</Check></Field>
      <Field label="3D 模型节点 (modelRef)" hint="如 unit_04/B-01"><Input {...b('modelRef')} placeholder="glTF / Three.js 对象节点键" /></Field>
      <Field label="3D 场景标识"><Select {...b('sceneCode')} all="默认场景" options={SCENE_OPTIONS} /></Field>
      <Field label="GIS 对象 ID"><Input {...b('gisObjectId')} placeholder="如 GIS-DEV-00012" /></Field>
      <Field label="GIS 图层"><Select {...b('gisLayer')} all="默认图层" options={LAYER_OPTIONS} /></Field>
      <Field label="经度 (Lng)"><Input type="number" step="0.000001" {...b('lng')} placeholder="120.73" /></Field>
      <Field label="纬度 (Lat)"><Input type="number" step="0.000001" {...b('lat')} placeholder="31.32" /></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- 3D/GIS 关联键维护弹窗
export function AssetBindingModal({ assetType, asset, onClose, onDone }) {
  const [f, setF] = useState({
    facilityType: asset?.facilityType || (assetType === 'plant' ? 'wastewater' : 'drainage'),
    modelRef: asset?.modelRef || '',
    sceneCode: asset?.sceneCode || (assetType === 'device' ? 'wwtp_twin' : assetType === 'pump' ? 'drainage_pump3d' : 'drainage_net3d'),
    gisLayer: asset?.gisLayer || (assetType === 'device' ? 'plant_device' : assetType === 'plant' ? 'plant_site' : assetType === 'pump' ? 'pump_station' : assetType),
    gisObjectId: asset?.gisObjectId || '',
    lng: asset?.lng ? String(asset.lng) : (asset?.lng1 ? String(asset.lng1) : ''),
    lat: asset?.lat ? String(asset.lat) : (asset?.lat1 ? String(asset.lat1) : ''),
    elevation: asset?.elevation ? String(asset.elevation) : (asset?.groundEl ? String(asset.groundEl) : ''),
    remark: asset?.remark || '',
  })
  const [run, busy] = useAct()
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })

  const submit = () => {
    run(() => biz.put('/equip/assets/bindings', {
      assetType,
      assetId: asset.assetId || asset.id,
      facilityType: f.facilityType,
      modelRef: f.modelRef.trim(),
      sceneCode: f.sceneCode.trim(),
      gisLayer: f.gisLayer.trim(),
      gisObjectId: f.gisObjectId.trim(),
      lng: Number(f.lng || 0),
      lat: Number(f.lat || 0),
      elevation: Number(f.elevation || 0),
      remark: f.remark.trim(),
    }), '3D/GIS 关联键已保存').then(r => r && onDone())
  }

  return <Modal title={`3D / GIS 关联键：${asset?.assetName || asset?.name || asset?.code || ''}`} width={580} onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存关联</Btn></>}>
    <div className="biz-alert">绑定后，驾驶舱 3D 孪生与管网 GIS 地图可通过 <code>modelRef</code> 与 <code>gisObjectId</code> 精准联动至本资产台账。</div>
    <div className="biz-form">
      <Field label="所属设施分类"><Select {...b('facilityType')} all="未分类" options={FACILITIES.map(([v, n]) => ({ v, n }))} /></Field>
      <Field label="3D 场景标识"><Select {...b('sceneCode')} options={SCENE_OPTIONS} /></Field>
      <Field label="3D 模型节点 (modelRef)" full><Input {...b('modelRef')} placeholder="如 unit_04/D-101 或 pump_PS01" /></Field>
      <Field label="GIS 图层"><Select {...b('gisLayer')} options={LAYER_OPTIONS} /></Field>
      <Field label="GIS 对象 ID"><Input {...b('gisObjectId')} placeholder="如 GIS-PIPE-1001" /></Field>
      <Field label="经度 (Lng)"><Input type="number" step="0.000001" {...b('lng')} /></Field>
      <Field label="纬度 (Lat)"><Input type="number" step="0.000001" {...b('lat')} /></Field>
      <Field label="高程 (m)"><Input type="number" step="0.01" {...b('elevation')} /></Field>
      <Field label="备注" full><Input {...b('remark')} maxLength={200} /></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- CSV 批量导入导出弹窗
const CSV_SAMPLES = {
  device: 'plantId,code,name,category,stationType,facilityType,model,maker,powerKw,status,modelRef,gisObjectId\n1,D-NEW-01,示例潜水泵,水泵,plant,wastewater,WQ-200,凯士比,45,running,unit_01/D-NEW-01,GIS-DEV-NEW01',
  pump: 'plantId,code,name,kind,capacity,pumpCount,status,lng,lat,modelRef,gisObjectId\n1,PS-NEW-01,示例雨水泵站,rain,12000,4,running,120.73,31.32,pump_PSNEW01,GIS-PS-NEW01',
  pipe: 'plantId,code,kind,diameter,length,material,road,builtYear,cctvGrade,risk,modelRef,gisObjectId\n1,PIPE-NEW-01,WS,600,150,HDPE,星湖街,2022,1,20,pipe_NEW01,GIS-PIPE-NEW01',
  manhole: 'plantId,code,kind,groundEl,depth,material,road,status,lng,lat,modelRef,gisObjectId\n1,MH-NEW-01,WS,3.2,4.1,钢筋混凝土,星湖街,normal,120.73,31.32,mh_NEW01,GIS-MH-NEW01',
  outfall: 'plantId,code,kind,river,diameter,dryFlow,status,lng,lat,modelRef,gisObjectId\n1,OF-NEW-01,rain,娄江,800,false,normal,120.73,31.32,of_NEW01,GIS-OF-NEW01',
  zone: 'plantId,code,name,district,areaKm2,lng,lat,modelRef,gisObjectId\n1,ZN-NEW-01,湖东片区,工业园区,15.6,120.74,31.33,zone_NEW01,GIS-ZN-NEW01',
  spare: 'plantId,code,name,spec,category,deviceCat,unit,stock,safeStock,price,location,supplier,leadDays\n1,SP-NEW-01,机械密封,Φ45,密封件,水泵,套,2,5,2600,A-01-1,苏州恒通机电,15',
  plant: 'id,code,name,shortName,capacity,process,standard,district,builtYear,status,facilityType,modelRef,gisObjectId\n1,P-JH,金湖水质净化厂,金湖厂,20,AAO_DEEP,苏州特别排放限值,苏州市工业园区,2012,running,wastewater,plant_p-jh,GIS-PL-001',
}

export function AssetCsvModal({ defaultType = 'device', plantId = '', onClose, onDone }) {
  const [assetType, setAssetType] = useState(defaultType)
  const [csv, setCsv] = useState('')
  const [result, setResult] = useState(null)
  const [run, busy] = useAct()

  const onFile = e => {
    const file = e.target.files?.[0]
    if (!file) return
    const reader = new FileReader()
    reader.onload = () => setCsv(String(reader.result || ''))
    reader.readAsText(file, 'utf-8')
  }

  const doImport = () => {
    if (!csv.trim()) return toast.err('请先上传 CSV 文件或粘贴 CSV 文本')
    run(() => biz.post('/equip/assets/import', { assetType, csv }), '批量导入处理完成').then(r => {
      if (!r) return
      setResult(r)
      if ((r.created || 0) + (r.updated || 0) > 0) onDone?.()
    })
  }

  return <Modal title="资产台账 CSV 导入 / 导出" width={720} onClose={onClose}
    footer={<><Btn onClick={onClose}>关闭</Btn><Btn kind="pri" loading={busy} onClick={doImport}>开始导入</Btn></>}>
    <div className="biz-form">
      <Field label="资产类型" req>
        <Select value={assetType} onChange={v => { setAssetType(v); setResult(null) }} options={ASSET_TYPES.map(([v, n]) => ({ v, n }))} />
      </Field>
      <Field label="导出当前台账">
        <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
          <Btn icon="file" onClick={() => downloadAssetCsv(assetType, plantId)}>导出 {ASSET_TYPES.find(([k]) => k === assetType)?.[1]} CSV</Btn>
          <Btn sm onClick={() => setCsv(CSV_SAMPLES[assetType] || '')}>填入示例模板</Btn>
        </div>
      </Field>
      <Field label="选择本地 CSV 文件 (UTF-8)" full>
        <input type="file" accept=".csv,text/csv" onChange={onFile} />
      </Field>
      <Field label="CSV 文本内容（第一行为字段表头，按编码幂等新增/更新，并校验厂站数据权限）" full>
        <Area rows={8} value={csv} onChange={setCsv} placeholder="可先点击「导出 CSV」或「填入示例模板」查看列格式…" style={{ fontFamily: 'monospace', fontSize: 12 }} />
      </Field>
    </div>
    {result && <div className={'biz-alert ' + (result.failed ? 'biz-warn' : '')} style={{ marginTop: 12 }}>
      导入结果：共 {result.total} 行，新增 <b>{result.created}</b> 条，更新 <b>{result.updated}</b> 条，失败 <b>{result.failed}</b> 条。
      {!!result.errors?.length && <ul style={{ margin: '6px 0 0', paddingLeft: 18 }}>
        {result.errors.slice(0, 8).map((er, i) => <li key={i}>{er}</li>)}
      </ul>}
    </div>}
  </Modal>
}

// ---------------------------------------------------------------- 全要素资产配置表（厂站/泵站/管段/检查井/排口/分区）
const ASSET_SPECS = {
  plant: {
    label: '厂站 / 水厂',
    path: '/equip/assets/plants',
    cols: [
      { k: 'orgCode', t: '编码' },
      { k: 'name', t: '全称' },
      { k: 'shortName', t: '简称' },
      { k: 'facilityName', t: '分类', r: x => <Tag c="blue">{x.facilityName || '未分类'}</Tag> },
      { k: 'capacity', t: '规模 (万m³/d)', num: true, r: x => fmtN(x.capacity, 1) },
      { k: 'process', t: '工艺路线' },
      { k: 'district', t: '行政区' },
      { k: 'status', t: '状态', r: x => <Tag c={x.status === 'running' ? 'green' : 'orange'}>{x.status || 'running'}</Tag> },
      { k: 'bind', t: '3D / GIS 关联', r: bindCell },
    ],
    fields: [
      { k: 'code', label: '厂站编码', hint: '新建时留空自动生成' },
      { k: 'name', label: '厂站全称', req: true },
      { k: 'shortName', label: '简称' },
      { k: 'facilityType', label: '设施分类', type: 'select', options: FACILITIES.map(([v, n]) => ({ v, n })), def: 'wastewater' },
      { k: 'capacity', label: '设计规模 (万m³/d)', type: 'number', def: '5' },
      { k: 'process', label: '工艺路线', def: 'AAO_DEEP' },
      { k: 'standard', label: '排放/出厂标准', def: '苏州特别排放限值' },
      { k: 'district', label: '行政区' },
      { k: 'builtYear', label: '投运年份', type: 'number', def: '2020' },
      { k: 'status', label: '状态', type: 'select', options: [{ v: 'running', n: '在运' }, { v: 'building', n: '在建' }, { v: 'stopped', n: '停运' }], def: 'running' },
      { k: 'modelRef', label: '3D 模型节点' },
      { k: 'gisObjectId', label: 'GIS 对象 ID' },
      { k: 'lng', label: '经度', type: 'number' },
      { k: 'lat', label: '纬度', type: 'number' },
    ],
  },
  pump: {
    label: '泵站台账',
    path: '/equip/assets/pumps',
    cols: [
      { k: 'code', t: '编码' },
      { k: 'name', t: '名称' },
      { k: 'plantName', t: '归属厂站' },
      { k: 'kind', t: '类型', r: x => ({ sewage: '污水提升', rain: '雨水排涝', integrated: '合流一体化', storage: '调蓄池' }[x.kind] || x.kind) },
      { k: 'capacity', t: '规模 (m³/h)', num: true, r: x => fmtN(x.capacity, 0) },
      { k: 'pumpCount', t: '水泵台数', num: true },
      { k: 'status', t: '状态', r: x => <Tag c={x.status === 'running' ? 'green' : x.status === 'fault' ? 'red' : 'gray'}>{x.status}</Tag> },
      { k: 'bind', t: '3D / GIS 关联', r: bindCell },
    ],
    fields: [
      { k: 'plantId', label: '归属厂站', type: 'plant', req: true },
      { k: 'code', label: '泵站编码' },
      { k: 'name', label: '泵站名称', req: true },
      { k: 'kind', label: '泵站类型', type: 'select', options: [{ v: 'sewage', n: '污水提升' }, { v: 'rain', n: '雨水排涝' }, { v: 'integrated', n: '合流一体化' }, { v: 'storage', n: '调蓄池' }], def: 'sewage' },
      { k: 'capacity', label: '设计能力 (m³/h)', type: 'number', def: '3600' },
      { k: 'pumpCount', label: '水泵台数', type: 'number', def: '4' },
      { k: 'status', label: '状态', type: 'select', options: [{ v: 'running', n: '运行' }, { v: 'standby', n: '备用' }, { v: 'fault', n: '故障' }, { v: 'offline', n: '离线' }], def: 'running' },
      { k: 'level', label: '前池液位 (m)', type: 'number', def: '1.8' },
      { k: 'unmanned', label: '无人值守', type: 'check', def: true },
      { k: 'modelRef', label: '3D 模型节点' },
      { k: 'gisObjectId', label: 'GIS 对象 ID' },
      { k: 'lng', label: '经度', type: 'number' },
      { k: 'lat', label: '纬度', type: 'number' },
    ],
  },
  pipe: {
    label: '管网管段',
    path: '/equip/assets/pipes',
    cols: [
      { k: 'code', t: '管段编码' },
      { k: 'plantName', t: '归属厂站' },
      { k: 'kind', t: '类别', r: x => ({ WS: '污水', YS: '雨水', HL: '合流' }[x.kind] || x.kind) },
      { k: 'diameter', t: '管径 (mm)', num: true },
      { k: 'length', t: '长度 (m)', num: true, r: x => fmtN(x.length, 1) },
      { k: 'material', t: '管材' },
      { k: 'road', t: '所在道路' },
      { k: 'risk', t: '风险分', num: true, r: x => <Tag c={x.risk >= 70 ? 'red' : x.risk >= 40 ? 'orange' : 'green'}>{fmtN(x.risk, 0)}</Tag> },
      { k: 'bind', t: '3D / GIS 关联', r: bindCell },
    ],
    fields: [
      { k: 'plantId', label: '归属厂站', type: 'plant', req: true },
      { k: 'code', label: '管段编码' },
      { k: 'kind', label: '管类', type: 'select', options: [{ v: 'WS', n: '污水 WS' }, { v: 'YS', n: '雨水 YS' }, { v: 'HL', n: '合流 HL' }], def: 'WS' },
      { k: 'diameter', label: '管径 (mm)', type: 'number', req: true, def: '600' },
      { k: 'length', label: '管长 (m)', type: 'number', def: '80' },
      { k: 'material', label: '管材', def: 'HDPE' },
      { k: 'road', label: '所在道路' },
      { k: 'builtYear', label: '建设年份', type: 'number', def: '2020' },
      { k: 'cctvGrade', label: 'CCTV 缺陷等级 (0-4)', type: 'number', def: '0' },
      { k: 'risk', label: '风险分 (0-100)', type: 'number', def: '15' },
      { k: 'modelRef', label: '3D 模型节点' },
      { k: 'gisObjectId', label: 'GIS 对象 ID' },
      { k: 'lng1', label: '起点经度', type: 'number' },
      { k: 'lat1', label: '起点纬度', type: 'number' },
    ],
  },
  manhole: {
    label: '检查井',
    path: '/equip/assets/manholes',
    cols: [
      { k: 'code', t: '井号' },
      { k: 'plantName', t: '归属厂站' },
      { k: 'kind', t: '类别' },
      { k: 'groundEl', t: '地面高程 (m)', num: true, r: x => fmtN(x.groundEl, 2) },
      { k: 'depth', t: '井深 (m)', num: true, r: x => fmtN(x.depth, 2) },
      { k: 'material', t: '井体材质' },
      { k: 'road', t: '所在道路' },
      { k: 'status', t: '状态', r: x => <Tag c={x.status === 'normal' ? 'green' : 'red'}>{x.status}</Tag> },
      { k: 'bind', t: '3D / GIS 关联', r: bindCell },
    ],
    fields: [
      { k: 'plantId', label: '归属厂站', type: 'plant', req: true },
      { k: 'code', label: '井号' },
      { k: 'kind', label: '管类', type: 'select', options: [{ v: 'WS', n: '污水 WS' }, { v: 'YS', n: '雨水 YS' }, { v: 'HL', n: '合流 HL' }], def: 'WS' },
      { k: 'groundEl', label: '地面高程 (m)', type: 'number', def: '3.2' },
      { k: 'depth', label: '井深 (m)', type: 'number', def: '3.5' },
      { k: 'material', label: '井体材质', def: '钢筋混凝土' },
      { k: 'road', label: '所在道路' },
      { k: 'status', label: '状态', type: 'select', options: [{ v: 'normal', n: '正常' }, { v: 'damaged', n: '破损' }, { v: 'missing_cover', n: '缺井盖' }, { v: 'silted', n: '淤积' }], def: 'normal' },
      { k: 'modelRef', label: '3D 模型节点' },
      { k: 'gisObjectId', label: 'GIS 对象 ID' },
      { k: 'lng', label: '经度', type: 'number' },
      { k: 'lat', label: '纬度', type: 'number' },
    ],
  },
  outfall: {
    label: '排口',
    path: '/equip/assets/outfalls',
    cols: [
      { k: 'code', t: '排口编码' },
      { k: 'plantName', t: '归属厂站' },
      { k: 'kind', t: '类型', r: x => ({ rain: '雨水排口', cso: '合流溢流口', plant: '厂尾水排口' }[x.kind] || x.kind) },
      { k: 'river', t: '受纳水体' },
      { k: 'diameter', t: '口径 (mm)', num: true },
      { k: 'dryFlow', t: '晴天有水', r: x => x.dryFlow ? <Tag c="red">疑似混接</Tag> : <Tag c="green">正常</Tag> },
      { k: 'bind', t: '3D / GIS 关联', r: bindCell },
    ],
    fields: [
      { k: 'plantId', label: '归属厂站', type: 'plant', req: true },
      { k: 'code', label: '排口编码' },
      { k: 'kind', label: '类型', type: 'select', options: [{ v: 'rain', n: '雨水排口' }, { v: 'cso', n: '合流溢流口' }, { v: 'plant', n: '厂尾水排口' }], def: 'rain' },
      { k: 'river', label: '受纳河道/水体' },
      { k: 'diameter', label: '口径 (mm)', type: 'number', def: '800' },
      { k: 'dryFlow', label: '晴天有水', type: 'check', def: false },
      { k: 'status', label: '状态', type: 'select', options: [{ v: 'normal', n: '正常' }, { v: 'abnormal', n: '异常' }], def: 'normal' },
      { k: 'modelRef', label: '3D 模型节点' },
      { k: 'gisObjectId', label: 'GIS 对象 ID' },
      { k: 'lng', label: '经度', type: 'number' },
      { k: 'lat', label: '纬度', type: 'number' },
    ],
  },
  zone: {
    label: '排水分区 / DMA',
    path: '/equip/assets/zones',
    cols: [
      { k: 'code', t: '分区编码' },
      { k: 'name', t: '分区名称' },
      { k: 'plantName', t: '归属厂站' },
      { k: 'district', t: '行政区' },
      { k: 'areaKm2', t: '汇水面积 (km²)', num: true, r: x => fmtN(x.areaKm2, 2) },
      { k: 'bind', t: '3D / GIS 关联', r: bindCell },
    ],
    fields: [
      { k: 'plantId', label: '归属厂站', type: 'plant', req: true },
      { k: 'code', label: '分区编码' },
      { k: 'name', label: '分区名称', req: true },
      { k: 'district', label: '行政区' },
      { k: 'areaKm2', label: '面积 (km²)', type: 'number', def: '8.5' },
      { k: 'modelRef', label: '3D 模型节点' },
      { k: 'gisObjectId', label: 'GIS 对象 ID' },
      { k: 'lng', label: '经度', type: 'number' },
      { k: 'lat', label: '纬度', type: 'number' },
    ],
  },
}

function GenericAssetFormModal({ assetType, item, defaultPlantId, onClose, onDone }) {
  const spec = ASSET_SPECS[assetType]
  const plants = usePlants()
  const isEdit = !!(item && item.id)
  const [f, setF] = useState(() => {
    const init = {}
    spec.fields.forEach(fd => {
      let v = item?.[fd.k]
      if (v === undefined || v === null) v = fd.def ?? ''
      if (fd.k === 'code' && !v && assetType === 'plant') v = item?.orgCode || ''
      if (fd.k === 'plantId' && !v) v = defaultPlantId || (plants[0] ? String(plants[0].id) : '')
      init[fd.k] = fd.type === 'check' ? !!v : String(v)
    })
    return init
  })
  const [run, busy] = useAct()

  useEffect(() => {
    if ('plantId' in f && !f.plantId && plants[0]) {
      setF(x => ({ ...x, plantId: String(plants[0].id) }))
    }
  }, [plants, f.plantId])

  const submit = () => {
    for (const fd of spec.fields) {
      if (fd.req && !String(f[fd.k] ?? '').trim()) {
        return toast.err(`${fd.label}必填`)
      }
    }
    const body = {}
    spec.fields.forEach(fd => {
      if (fd.type === 'number') body[fd.k] = Number(f[fd.k] || 0)
      else if (fd.type === 'plant') body[fd.k] = Number(f[fd.k] || 0)
      else if (fd.type === 'check') body[fd.k] = !!f[fd.k]
      else body[fd.k] = String(f[fd.k] ?? '').trim()
    })
    run(() => isEdit ? biz.put(`${spec.path}/${item.id}`, body) : biz.post(spec.path, body),
      isEdit ? `${spec.label}已更新` : `${spec.label}已新建`).then(r => r && onDone())
  }

  return <Modal title={`${isEdit ? '编辑' : '新增'}${spec.label}`} width={680} onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      {spec.fields.map(fd => (
        <Field key={fd.k} label={fd.label} req={fd.req} hint={fd.hint} full={fd.type === 'check'}>
          {fd.type === 'plant' ? <PlantSelect plants={plants} all={false} value={String(f[fd.k] || '')} onChange={v => setF(x => ({ ...x, [fd.k]: v }))} />
            : fd.type === 'select' ? <Select value={f[fd.k]} onChange={v => setF(x => ({ ...x, [fd.k]: v }))} options={fd.options} />
              : fd.type === 'check' ? <Check checked={!!f[fd.k]} onChange={v => setF(x => ({ ...x, [fd.k]: v }))}>{fd.label}</Check>
                : <Input type={fd.type === 'number' ? 'number' : 'text'} step="any" value={f[fd.k]} onChange={v => setF(x => ({ ...x, [fd.k]: v }))} />}
        </Field>
      ))}
    </div>
  </Modal>
}

// ---------------------------------------------------------------- 全要素资产台账管理大抽屉
export function AssetLedgerDrawer({ initialTab = 'plant', plantId: initPlantId = '', onClose, onChanged }) {
  const { can } = useBiz()
  const canEdit = can('equip.asset.edit') || can('equip.inspect.edit')
  const [tab, setTab] = useState(initialTab)
  const [plantId, setPlantId] = useState(initPlantId)
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [edit, setEdit] = useState(null)
  const [bindItem, setBindItem] = useState(null)
  const [csvOpen, setCsvOpen] = useState(false)
  const [boundFilter, setBoundFilter] = useState('')
  const [bindTypeFilter, setBindTypeFilter] = useState('')
  const [run, busy] = useAct()

  const metaSt = useLoad(() => biz.get('/equip/assets/meta', { plantId }), [plantId])
  const isBindings = tab === 'bindings'
  const spec = ASSET_SPECS[tab]
  const listSt = useLoad(() => isBindings
    ? biz.get('/equip/assets/bindings', { plantId, assetType: bindTypeFilter, bound: boundFilter, keyword: kw, page, size: 15 })
    : biz.get(spec.path, { plantId, keyword: kw, page, size: 15 }),
  [tab, plantId, kw, page, boundFilter, bindTypeFilter])

  const reloadAll = () => {
    listSt.reload()
    metaSt.reload()
    onChanged?.()
  }

  const doDel = row => {
    if (!window.confirm(`确定删除「${row.name || row.code}」？此操作会记录进审计日志。`)) return
    const path = isBindings ? `/equip/assets/bindings/${row.id}` : `${spec.path}/${row.id}`
    run(() => bizDel(path), '已删除').then(r => r && reloadAll())
  }

  const doBatchBind = () => {
    run(() => biz.post('/equip/assets/bindings/batch', { assetType: 'device' }), '已批量补齐设备默认 3D/GIS 关联键')
      .then(r => r && reloadAll())
  }

  const counts = metaSt.data?.counts || {}
  const tabItems = [
    ...Object.entries(ASSET_SPECS).map(([k, v]) => ({ k, n: v.label, c: counts[k] })),
    { k: 'bindings', n: '3D / GIS 关联键总览' },
  ]

  const rows = listSt.data?.list || []
  const cols = isBindings ? [
    { k: 'assetTypeName', t: '资产类型', r: x => <Tag c="blue">{x.assetTypeName || x.assetType}</Tag> },
    { k: 'plantName', t: '归属厂站' },
    { k: 'assetCode', t: '资产编码' },
    { k: 'assetName', t: '资产名称' },
    { k: 'facilityName', t: '设施分类' },
    { k: 'modelRef', t: '3D 节点 (modelRef)', r: x => x.modelRef ? <code>{x.modelRef}</code> : <span className="biz-muted">--</span> },
    { k: 'sceneCode', t: '3D 场景' },
    { k: 'gisObjectId', t: 'GIS 对象 ID', r: x => x.gisObjectId ? <code>{x.gisObjectId}</code> : <span className="biz-muted">--</span> },
    { k: 'gisLayer', t: 'GIS 图层' },
    { k: 'op', t: '操作', r: x => canEdit && <span style={{ display: 'flex', gap: 4 }}>
      <Btn sm kind="link" onClick={() => setBindItem({ assetType: x.assetType, asset: x })}>编辑</Btn>
      <Btn sm kind="link" onClick={() => doDel(x)}>解绑</Btn>
    </span> },
  ] : [
    ...spec.cols,
    { k: 'op', t: '操作', r: x => <span style={{ display: 'flex', gap: 4 }}>
      {canEdit && <>
        <Btn sm kind="link" onClick={() => setBindItem({ assetType: tab, asset: x })}>3D/GIS</Btn>
        <Btn sm kind="link" onClick={() => setEdit(x)}>编辑</Btn>
        <Btn sm kind="link" disabled={busy} onClick={() => doDel(x)}>删除</Btn>
      </>}
    </span> },
  ]

  return <Drawer title="全要素资产台账与 3D/GIS 关联管理" sub="覆盖厂站、泵站、管段、检查井、排口、分区台账及空间孪生关联键" width={1080} onClose={onClose}>
    <Tabs value={tab} onChange={k => { setTab(k); setPage(1); setKw('') }} items={tabItems} />
    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center', margin: '12px 0' }}>
      <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
      {isBindings && <>
        <Select value={bindTypeFilter} onChange={v => { setBindTypeFilter(v); setPage(1) }} all="全部资产类型"
          options={ASSET_TYPES.filter(([k]) => k !== 'spare').map(([v, n]) => ({ v, n }))} />
        <Select value={boundFilter} onChange={v => { setBoundFilter(v); setPage(1) }} all="全部绑定状态"
          options={[{ v: '1', n: '3D+GIS 已完整绑定' }, { v: '0', n: '待补全关联键' }]} />
      </>}
      <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编码/名称/3D节点/GIS ID" />
      <span className="biz-sp" />
      {isBindings && canEdit && <Btn icon="layers" loading={busy} onClick={doBatchBind}>一键补全设备关联键</Btn>}
      {!isBindings && <Btn icon="file" onClick={() => setCsvOpen(true)}>导入 / 导出 CSV</Btn>}
      {!isBindings && canEdit && <Btn kind="pri" icon="plus" onClick={() => setEdit({})}>新增{spec.label}</Btn>}
    </div>

    {listSt.loading || !listSt.data ? <Loading st={listSt} /> : <>
      <Table rows={rows} empty={`暂无${isBindings ? '关联键' : spec.label}记录`} columns={cols} />
      <Pager page={page} size={15} total={listSt.data.total} onChange={setPage} />
    </>}

    {edit && <GenericAssetFormModal assetType={tab} item={edit} defaultPlantId={plantId} onClose={() => setEdit(null)}
      onDone={() => { setEdit(null); reloadAll() }} />}
    {bindItem && <AssetBindingModal {...bindItem} onClose={() => setBindItem(null)} onDone={() => { setBindItem(null); reloadAll() }} />}
    {csvOpen && <AssetCsvModal defaultType={isBindings ? 'device' : tab} plantId={plantId} onClose={() => setCsvOpen(false)} onDone={reloadAll} />}
  </Drawer>
}

// ---------------------------------------------------------------- 备品备件新增/编辑弹窗
export function SpareEditModal({ spare, onClose, onDone }) {
  const plants = usePlants()
  const isEdit = !!(spare && spare.id)
  const [f, setF] = useState({
    plantId: spare?.plantId ? String(spare.plantId) : '',
    code: spare?.code || '',
    name: spare?.name || '',
    spec: spare?.spec || '',
    category: spare?.category || '易损件',
    deviceCat: spare?.deviceCat || '水泵',
    unit: spare?.unit || '个',
    stock: spare?.stock != null ? String(spare.stock) : '0',
    safeStock: spare?.safeStock != null ? String(spare.safeStock) : '2',
    price: spare?.price != null ? String(spare.price) : '0',
    location: spare?.location || '',
    supplier: spare?.supplier || '',
    leadDays: spare?.leadDays != null ? String(spare.leadDays) : '15',
  })
  const [run, busy] = useAct()
  useEffect(() => {
    if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) }))
  }, [plants, f.plantId])

  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const submit = () => {
    if (!f.plantId) return toast.err('请选择厂站')
    if (!f.name.trim() || !f.unit.trim()) return toast.err('备件名称和单位必填')
    const nums = { stock: Number(f.stock || 0), safeStock: Number(f.safeStock || 0), price: Number(f.price || 0), leadDays: Number(f.leadDays || 0) }
    if (Object.values(nums).some(v => isNaN(v) || v < 0)) return toast.err('数值不能为负')
    const body = { ...f, ...nums, plantId: Number(f.plantId), code: f.code.trim(), name: f.name.trim(), unit: f.unit.trim() }
    run(() => isEdit ? biz.put(`/equip/assets/spares/${spare.id}`, body) : biz.post('/equip/assets/spares', body),
      isEdit ? '备件档案已更新' : '备件已新增').then(r => r && onDone())
  }

  return <Modal title={isEdit ? `编辑备件：${spare.name}` : '新增备品备件'} width={640} onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} {...b('plantId')} /></Field>
      <Field label="备件编码" hint="留空自动生成"><Input {...b('code')} /></Field>
      <Field label="备件名称" req><Input {...b('name')} /></Field>
      <Field label="规格型号"><Input {...b('spec')} /></Field>
      <Field label="备件类别"><Select {...b('category')} options={['密封件', '轴承', '易损件', '电气', '仪表耗材', '膜/灯管', '润滑油品']} /></Field>
      <Field label="适用设备类别"><Input {...b('deviceCat')} placeholder="水泵 / 鼓风机 / 搅拌器" /></Field>
      <Field label="计量单位" req><Input {...b('unit')} placeholder="套 / 个 / 支 / kg" /></Field>
      {!isEdit && <Field label="期初库存"><Input type="number" min="0" {...b('stock')} /></Field>}
      <Field label="安全库存"><Input type="number" min="0" {...b('safeStock')} /></Field>
      <Field label="参考单价 (元)"><Input type="number" min="0" step="0.01" {...b('price')} /></Field>
      <Field label="库位"><Input {...b('location')} /></Field>
      <Field label="供应商"><Input {...b('supplier')} /></Field>
      <Field label="采购周期 (天)"><Input type="number" min="0" {...b('leadDays')} /></Field>
    </div>
    {isEdit && <div className="biz-muted" style={{ marginTop: 8 }}>当前库存通过「入库/领用」流水维护，如需调整安全库存可直接在此修改。</div>}
  </Modal>
}

// ---------------------------------------------------------------- 低库存备件一键转请购弹窗
export function SpareToPurchaseModal({ spares = [], plantId = '', onClose, onDone }) {
  const nav = useNavigate()
  const [title, setTitle] = useState('')
  const [reason, setReason] = useState('设备备品备件低于安全库存，发起补货请购')
  const [rows, setRows] = useState(() => spares.map(s => ({
    spareId: s.id,
    plantId: s.plantId,
    code: s.code,
    name: s.name,
    spec: s.spec,
    unit: s.unit,
    stock: s.stock,
    safeStock: s.safeStock,
    qty: String(Math.max(1, Math.ceil((s.safeStock || 1) - (s.stock || 0)))),
    price: String(s.price || 0),
  })))
  const [created, setCreated] = useState(null)
  const [run, busy] = useAct()

  const totalAmt = rows.reduce((sum, r) => sum + (Number(r.qty || 0) * Number(r.price || 0)), 0)

  const submit = () => {
    if (rows.length === 0) return toast.err('至少保留一项请购备件')
    for (const r of rows) {
      if (!(Number(r.qty) > 0) || Number(r.price) < 0) return toast.err(`「${r.name}」的申购数量须大于 0，单价不能为负`)
    }
    run(() => biz.post('/equip/assets/spares/to-purchase', {
      plantId: plantId ? Number(plantId) : 0,
      title: title.trim(),
      reason: reason.trim(),
      items: rows.map(r => ({ spareId: r.spareId, qty: Number(r.qty), price: Number(r.price || 0) })),
    }), '已生成采购申请单').then(res => {
      if (!res) return
      setCreated(res.list || [])
      onDone?.(res)
    })
  }

  return <Modal title="低库存备件一键转请购" width={780} onClose={onClose}
    footer={created ? <>
      <Btn onClick={onClose}>关闭</Btn>
      <Btn kind="pri" onClick={() => nav(created[0]?.id ? `/biz/material/purchase?id=${created[0].id}` : '/biz/material/purchase')}>前往采购申请查看 ›</Btn>
    </> : <>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submit}>提交采购申请（¥ {fmtN(totalAmt, 2)}）</Btn>
    </>}>
    {created ? <div className="biz-alert">
      已成功生成 <b>{created.length}</b> 份采购申请单并发送审批通知：
      <ul style={{ margin: '8px 0 0', paddingLeft: 18 }}>
        {created.map(p => <li key={p.id}><b>{p.code}</b> · {p.title}（{p.plantName} · ¥ {fmtN(p.amount, 2)} · {p.statusName}）</li>)}
      </ul>
    </div> : <>
      <div className="biz-alert">将按备件所属厂站自动归并生成采购申请（进入「物资采购 › 采购申请」两级审批流，批准入库后自动记账）。</div>
      <div className="biz-form" style={{ marginBottom: 12 }}>
        <Field label="请购标题（留空按厂站自动生成）"><Input value={title} onChange={setTitle} placeholder="如 金湖厂低库存备件季度补货" /></Field>
        <Field label="请购事由"><Input value={reason} onChange={setReason} /></Field>
      </div>
      <Table rowKey="spareId" rows={rows} empty="暂无可请购的备件" columns={[
        { k: 'code', t: '编码' },
        { k: 'name', t: '名称', r: r => <>{r.name} <span className="biz-muted">{r.spec}</span></> },
        { k: 'stock', t: '当前/安全库存', num: true, r: r => <span className="biz-over">{fmtN(r.stock)} / {fmtN(r.safeStock)} {r.unit}</span> },
        { k: 'qty', t: '申购数量', r: (r) => <Input type="number" min="1" style={{ width: 90 }} value={r.qty}
          onChange={v => setRows(list => list.map(x => x.spareId === r.spareId ? { ...x, qty: v } : x))} /> },
        { k: 'price', t: '参考单价', r: (r) => <Input type="number" min="0" step="0.01" style={{ width: 100 }} value={r.price}
          onChange={v => setRows(list => list.map(x => x.spareId === r.spareId ? { ...x, price: v } : x))} /> },
        { k: 'amt', t: '小计', num: true, r: r => `¥ ${fmtN(Number(r.qty || 0) * Number(r.price || 0), 2)}` },
        { k: 'op', t: '操作', r: r => <Btn sm kind="link" onClick={() => setRows(list => list.filter(x => x.spareId !== r.spareId))}>移除</Btn> },
      ]} />
    </>}
  </Modal>
}

// ---------------------------------------------------------------- 设备完好率与全生命周期统计卡片组
function MiniMeterBar({ pct, color = '#1677ff', markPct }) {
  const w = Math.max(0, Math.min(100, Number(pct) || 0))
  return (
    <div style={{ position: 'relative', height: 6, borderRadius: 99, background: '#e2e8f0', marginTop: 8, overflow: 'visible' }}>
      <div style={{ width: `${w}%`, height: '100%', borderRadius: 99, background: color, transition: 'width .2s ease' }} />
      {markPct != null && (
        <span title={`考核达标线 ${markPct}%`} style={{
          position: 'absolute', left: `${markPct}%`, top: -2, bottom: -2, width: 2, background: '#64748b', borderRadius: 1,
        }} />
      )}
    </div>
  )
}

export function AvailabilityStatsCard({ data, ledgerStats, onFilterStatus, onToggleCritical, onToggleLow }) {
  if (!data) return null
  const availColor = data.availabilityPct == null ? undefined : data.availabilityPct >= 95 ? '#059669' : data.availabilityPct >= 85 ? '#d97706' : '#dc2626'
  const critAvailColor = data.criticalAvailabilityPct == null ? undefined : data.criticalAvailabilityPct >= 95 ? '#059669' : data.criticalAvailabilityPct >= 85 ? '#d97706' : '#dc2626'
  const avgTier = getHealthTier(ledgerStats?.avgHealth)
  const totalDev = Number(data.total || 0)
  const runCount = Number(data.running ?? ledgerStats?.byStatus?.running ?? 0)
  const stopCount = Number(data.stopped ?? ledgerStats?.byStatus?.stopped ?? 0)
  const maintCount = Number(data.maintain ?? ledgerStats?.byStatus?.maintain ?? 0)
  const faultCount = Number(data.fault ?? ledgerStats?.byStatus?.fault ?? 0)
  const denom = totalDev > 0 ? totalDev : 1

  return (
    <div style={{
      display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: 12, marginBottom: 16,
    }}>
      <div className="biz-stat biz-click" onClick={() => onFilterStatus?.('')}>
        <div className="biz-stat-top">
          <span className="biz-stat-k">在册设备完好率</span>
          <span className="biz-stat-ico" style={{ background: '#ecfdf5', color: '#059669' }}><BizIcon n="checkCircle" s={17} /></span>
        </div>
        <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 8, marginTop: 4 }}>
          <div className="biz-stat-v" style={availColor ? { color: availColor } : null}>
            {data.availabilityPct != null ? fmtN(data.availabilityPct, 1) : '--'}
            {data.availabilityPct != null && <small>%</small>}
          </div>
          <span className="biz-muted" style={{ fontSize: 12 }}>{data.source === 'missing' ? '暂无台账' : `${data.intact} / ${data.total} 台`}</span>
        </div>
        <MiniMeterBar pct={data.availabilityPct} color={availColor || '#94a3b8'} markPct={95} />
        <div className="biz-stat-sub" style={{ marginTop: 6 }}>
          运行 {runCount} · 停机 {stopCount} · 检修 {maintCount} · 故障 {faultCount}
        </div>
      </div>

      <div className={'biz-stat' + (onToggleCritical ? ' biz-click' : '')} onClick={() => onToggleCritical?.()}>
        <div className="biz-stat-top">
          <span className="biz-stat-k">关键核心设备完好率</span>
          <span className="biz-stat-ico" style={{ background: '#f5f3ff', color: '#7c3aed' }}><BizIcon n="shield" s={17} /></span>
        </div>
        <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 8, marginTop: 4 }}>
          <div className="biz-stat-v" style={critAvailColor ? { color: critAvailColor } : null}>
            {data.criticalAvailabilityPct != null ? fmtN(data.criticalAvailabilityPct, 1) : '--'}
            {data.criticalAvailabilityPct != null && <small>%</small>}
          </div>
          <span className="biz-muted" style={{ fontSize: 12 }}>关键 {data.criticalIntact ?? 0} / {data.criticalTotal ?? 0} 台</span>
        </div>
        <MiniMeterBar pct={data.criticalAvailabilityPct} color={critAvailColor || '#94a3b8'} markPct={95} />
        <div className="biz-stat-sub" style={{ marginTop: 6 }}>
          {ledgerStats?.criticalFault ? <span className="biz-over">关键设备故障 {ledgerStats.criticalFault} 台</span> : '关键核心设备无故障 · 点击筛选'}
        </div>
      </div>

      <div className="biz-stat">
        <div className="biz-stat-top">
          <span className="biz-stat-k">全生命周期健康度色阶</span>
          <span className="biz-stat-ico" style={{ background: avgTier.bg, color: avgTier.color }}><BizIcon n="gauge" s={17} /></span>
        </div>
        <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 8, marginTop: 4 }}>
          <div className="biz-stat-v" style={{ color: avgTier.color }}>
            {ledgerStats?.avgHealth != null ? fmtN(ledgerStats.avgHealth, 1) : '--'}
            {ledgerStats?.avgHealth != null && <small>分</small>}
          </div>
          <Tag c={avgTier.tag}>{avgTier.label}</Tag>
        </div>
        <MiniMeterBar pct={ledgerStats?.avgHealth ?? data.availabilityPct} color={avgTier.bar} />
        <div className="biz-stat-sub" style={{ marginTop: 6, display: 'flex', justifyContent: 'space-between', gap: 6 }}>
          <span onClick={e => { if (onToggleLow) { e.stopPropagation(); onToggleLow() } }} style={onToggleLow ? { cursor: 'pointer', color: ledgerStats?.low ? '#dc2626' : undefined, fontWeight: ledgerStats?.low ? 600 : 400 } : undefined}>
            &lt;60 预警 {ledgerStats?.low ?? 0} 台
          </span>
          <span>30天维保 {ledgerStats?.maint30 ?? 0} 次</span>
        </div>
      </div>

      <div className="biz-stat">
        <div className="biz-stat-top">
          <span className="biz-stat-k">生命周期可靠性 (MTBF / MTTR)</span>
          <span className="biz-stat-ico" style={{ background: '#eff6ff', color: '#1677ff' }}><BizIcon n="activity" s={17} /></span>
        </div>
        <div style={{ display: 'flex', alignItems: 'baseline', gap: 12, marginTop: 4 }}>
          <div className="biz-stat-v" style={{ fontSize: 22 }}>
            {data.mtbfHours != null ? fmtN(data.mtbfHours, 0) : '--'}
            {data.mtbfHours != null && <small>h</small>}
          </div>
          <span className="biz-muted" style={{ fontSize: 12 }}>/</span>
          <div className="biz-stat-v" style={{ fontSize: 20, color: '#475569' }}>
            {data.mttrHours != null ? fmtN(data.mttrHours, 1) : '--'}
            {data.mttrHours != null && <small>h</small>}
          </div>
        </div>
        <div style={{ display: 'flex', height: 6, borderRadius: 99, overflow: 'hidden', background: '#e2e8f0', marginTop: 8 }}>
          <div title={`运行 ${runCount} 台`} style={{ width: `${(runCount / denom) * 100}%`, background: '#10b981' }} />
          <div title={`停机 ${stopCount} 台`} style={{ width: `${(stopCount / denom) * 100}%`, background: '#94a3b8' }} />
          <div title={`检修 ${maintCount} 台`} style={{ width: `${(maintCount / denom) * 100}%`, background: '#f59e0b' }} />
          <div title={`故障 ${faultCount} 台`} style={{ width: `${(faultCount / denom) * 100}%`, background: '#ef4444' }} />
        </div>
        <div className="biz-stat-sub" style={{ marginTop: 6 }}>
          {data.mtbfSource === 'missing' ? '缺维修记录' : `近维修 ${data.repairCount} 次 · 估算`} · {data.mttrSource === 'missing' ? '未采停机时长' : 'MTTR 已采集'}
        </div>
      </div>

      <div className={'biz-stat' + (data.fault ? ' biz-click' : '')} onClick={() => onFilterStatus?.('fault')}>
        <div className="biz-stat-top">
          <span className="biz-stat-k">空间孪生与异常处置</span>
          <span className="biz-stat-ico" style={{ background: data.fault ? '#fef2f2' : '#ecfeff', color: data.fault ? '#dc2626' : '#0891b2' }}><BizIcon n="layers" s={17} /></span>
        </div>
        <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 8, marginTop: 4 }}>
          <div className="biz-stat-v" style={data.fault ? { color: '#dc2626' } : null}>
            {data.fault ?? 0} <small>/ {data.maintain ?? 0}</small>
          </div>
          <span className="biz-muted" style={{ fontSize: 12 }}>故障 / 检修</span>
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 6, marginTop: 8 }}>
          <div>
            <div style={{ fontSize: 11, color: '#64748b', display: 'flex', justifyContent: 'space-between' }}><span>3D</span><b>{fmtN(data.bound3dPct, 0)}%</b></div>
            <div style={{ height: 4, borderRadius: 99, background: '#e2e8f0', overflow: 'hidden', marginTop: 2 }}><div style={{ width: `${Math.min(100, Number(data.bound3dPct) || 0)}%`, height: '100%', background: '#1677ff' }} /></div>
          </div>
          <div>
            <div style={{ fontSize: 11, color: '#64748b', display: 'flex', justifyContent: 'space-between' }}><span>GIS</span><b>{fmtN(data.boundGisPct, 0)}%</b></div>
            <div style={{ height: 4, borderRadius: 99, background: '#e2e8f0', overflow: 'hidden', marginTop: 2 }}><div style={{ width: `${Math.min(100, Number(data.boundGisPct) || 0)}%`, height: '100%', background: '#10b981' }} /></div>
          </div>
        </div>
        <div className="biz-stat-sub" style={{ marginTop: 6 }}>
          3D {data.bound3d ?? 0} · GIS {data.boundGis ?? 0} · 点击筛选故障
        </div>
      </div>
    </div>
  )
}
