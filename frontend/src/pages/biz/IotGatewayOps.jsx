// T43-01 IoT 多协议网关解析、告警风暴抑制与离线自动派单闭环
// 严格遵循 kit.jsx 契约，所有接口仅使用 GET / POST / PUT，禁止 DELETE / PATCH。
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, usePlants, Card, Stat, Tag, Btn, Tabs, Table, Pager,
  Modal, Field, Input, Area, Select, PlantSelect, Search, FilterBar, BizChart, BizIcon,
  toast, fmtN, fmtT,
} from './kit'

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const PAGE_SIZE = 12

const PROTOCOLS = ['SL651-2014', 'SZY206', 'Modbus-TCP', 'HJ212-2017']
const MAINT_TYPES = ['洗池冲洗', '仪表校准', '设备大修', '停电检修']

const GW_STATUS_META = {
  online: ['green', '在线'],
  degraded: ['orange', '链路抖动'],
  offline: ['red', '离线'],
}

const MAINT_STATUS_META = {
  active: ['blue', '生效中'],
  cancelled: ['gray', '已取消'],
  expired: ['orange', '已过期'],
}

const STORM_ACTION_META = {
  masked_maint: ['purple', '维护窗全屏蔽'],
  suppressed_storm: ['orange', '风暴归并抑制'],
  passed: ['green', '正常直通放行'],
}

const OFFLINE_STATUS_META = {
  open: ['red', '待派单'],
  dispatched: ['green', '已派单'],
  recovered: ['gray', '已恢复'],
}

const FALLBACK_FRAMES = {
  'SL651-2014': '7E 7E 01 00 32 05 00 01 00 01 32 00 15 02 00 01 26 12 18 10 30 00 39 23 00 00 35 80 20 19 00 01 25 38 12 12 45 03',
  SZY206: '68 13 68 B0 32 05 01 00 01 C0 00 01 25 00 00 01 23 45 60 00 04 25 C1 16',
  'Modbus-TCP': '00 01 00 00 00 09 01 03 06 01 81 00 8E 01 6D',
  'HJ212-2017': '##0128QN=20261218103000001;ST=32;CN=2011;PW=123456;MN=SZ_WWTP01_001;Flag=5;CP=&&DataTime=20261218103000;w01018-Rtd=26.8&&0000',
}

function pad2(n) {
  return String(n).padStart(2, '0')
}

function toId(v) {
  const n = Number(v)
  return Number.isFinite(n) && n > 0 ? n : 0
}

function fmtLocalInput(d) {
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}`
}

function tamperSampleFrame(protocol, raw) {
  const frame = String(raw ?? '').trim()
  if (!frame) return 'FF FF 00 00'
  if (protocol === 'HJ212-2017') {
    return frame.includes('w01018-Rtd=26.8')
      ? frame.replace('w01018-Rtd=26.8', 'w01018-Rtd=99.9')
      : frame.slice(0, Math.max(4, frame.length - 4)) + 'DEAD'
  }
  if (protocol === 'Modbus-TCP') {
    const parts = frame.split(/\s+/)
    if (parts.length >= 4) {
      parts[2] = '00'
      parts[3] = '01' // 篡改 ProtocolID != 0000
      return parts.join(' ')
    }
  }
  const parts = frame.split(/\s+/)
  if (parts.length >= 2) {
    parts[parts.length - 1] = parts[parts.length - 1] === 'FF' ? 'EE' : 'FF'
    return parts.join(' ')
  }
  return frame + 'FF'
}

export default function IotGatewayOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('iot.bind.edit')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = rawTab === 'storm' || rawTab === 'offline' ? rawTab : 'gateways'
  const focusId = Number(qs('id')) || null
  const [plantId, setPlantId] = useState('')
  const plants = usePlants()
  const [run, busy] = useAct()

  const overview = useLoad(() => biz.get('/t43-iot/overview', { plantId }), [plantId])
  const ov = overview.data

  const calibrateDemo = () => {
    run(async () => {
      await biz.post('/t43-iot/calibrate', {})
      overview.reload()
    }, '已完成 IoT 多协议网关与抑制流水演示校准')
  }

  return (
    <>
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">IoT 多协议网关解码、告警风暴抑制与离线派单</h2>
          <div className="biz-page-s">
            SL651-2014 / SZY206 / Modbus-TCP / HJ212-2017 真校验解码 · ≤72h 维护屏蔽窗与两级风暴归并 · 持续离线设备自动派单闭环
          </div>
        </div>
        <span className="biz-sp" />
        <PlantSelect value={plantId} onChange={v => setPlantId(v)} />
        {canEdit && <Btn sm kind="soft" icon="cpu" loading={busy} onClick={calibrateDemo}>校准演示样本</Btn>}
        <Btn sm icon="refresh" loading={overview.loading} onClick={overview.reload}>刷新总览</Btn>
      </div>

      {focusId > 0 && (
        <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <BizIcon n="pin" s={15} c="#1677ff" />
            当前定位单据 <b>#{focusId}</b>
          </span>
          <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
        </div>
      )}

      <div className="biz-stats">
        <Stat
          k="接入网关 / 在线"
          v={ov ? `${fmtN(ov.gatewayTotal ?? 0, 0)} / ${fmtN(ov.gatewayOnline ?? 0, 0)}` : null}
          unit="台"
          icon="cpu"
          tone="blue"
          sub={ov ? `离线 ${fmtN(ov.gatewayOffline ?? 0, 0)} 台 · CRC错帧 ${fmtN(ov.crcErrorTotal ?? 0, 0)} 次` : undefined}
          onClick={() => setQs({ tab: 'gateways' })}
        />
        <Stat
          k="生效维护屏蔽窗"
          v={ov ? fmtN(ov.activeMaintCount ?? 0, 0) : null}
          unit="个"
          icon="shield"
          tone="purple"
          sub="硬门禁：单次窗长严格 ≤ 72 小时"
          onClick={() => setQs({ tab: 'storm' })}
        />
        <Stat
          k="告警风暴抑制率"
          v={ov ? fmtN(ov.suppressionRate ?? 0, 1) : null}
          unit="%"
          icon="zap"
          tone="green"
          sub={ov ? `原始 ${fmtN(ov.stormRawTotal ?? 0, 0)} → 实发 ${fmtN(ov.stormEmittedTotal ?? 0, 0)} 条` : undefined}
          onClick={() => setQs({ tab: 'storm' })}
        />
        <Stat
          k="离线待派 / 已派单"
          v={ov ? `${fmtN(ov.offlineOpenCount ?? 0, 0)} / ${fmtN(ov.offlineDispatched ?? 0, 0)}` : null}
          unit="台"
          icon="wrench"
          tone={(ov?.offlineOpenCount ?? 0) > 0 ? 'red' : 'aqua'}
          sub="自动跳过维护屏蔽期内终端"
          onClick={() => setQs({ tab: 'offline' })}
        />
      </div>

      <Tabs
        value={tab}
        onChange={k => setQs({ tab: k })}
        items={[
          { k: 'gateways', n: '多协议网关与报文解码沙箱', icon: 'cpu', c: ov?.gatewayTotal ?? 0 },
          { k: 'storm', n: '维护屏蔽窗与风暴抑制演练', icon: 'shield', c: ov?.stormTotalEvents ?? 0 },
          { k: 'offline', n: '持续离线扫描与自动派单', icon: 'wrench', c: ov?.offlineOpenCount ?? 0 },
        ]}
      />

      {tab === 'gateways' && (
        <GatewaysTab plantId={plantId} plants={plants} ov={ov} onChanged={overview.reload} canEdit={canEdit} focusId={focusId} />
      )}
      {tab === 'storm' && (
        <StormTab plantId={plantId} plants={plants} ov={ov} onChanged={overview.reload} canEdit={canEdit} focusId={focusId} />
      )}
      {tab === 'offline' && (
        <OfflineTab plantId={plantId} onChanged={overview.reload} canEdit={canEdit} focusId={focusId} />
      )}
    </>
  )
}

// ---------------------------------------------------------------- Tab 1：多协议网关与报文解码沙箱

function GatewaysTab({ plantId, plants, ov, onChanged, canEdit, focusId }) {
  const [protoFilter, setProtoFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [showCreate, setShowCreate] = useState(false)
  const [selectedGwId, setSelectedGwId] = useState(null)
  const [rawFrame, setRawFrame] = useState('')
  const [decodeErr, setDecodeErr] = useState('')
  const [decodeOut, setDecodeOut] = useState(null)
  const [decoding, setDecoding] = useState(false)
  const [run, busy] = useAct()

  const defaultPlant = plants[0]?.id ? String(plants[0].id) : ''
  const [form, setForm] = useState({
    plantId: '',
    name: '',
    protocol: 'SL651-2014',
    endpointAddr: '10.32.10.88:5020',
    stationCode: '0032050088',
    heartbeatSec: '60',
    subDeviceCount: '8',
    onlineStatus: 'online',
  })

  const st = useLoad(
    () => biz.get('/t43-iot/gateways', { plantId, protocol: protoFilter, onlineStatus: statusFilter, kw, page, size: PAGE_SIZE }),
    [plantId, protoFilter, statusFilter, kw, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0

  const selectedGw = useMemo(() => {
    const found = rows.find(r => r.id === selectedGwId)
    return found || rows[0] || null
  }, [rows, selectedGwId])

  const protoChartOpt = useMemo(() => {
    const items = ov?.protocolDist || []
    if (!items.length) return null
    return {
      tooltip: { trigger: 'axis' },
      grid: { left: 48, right: 20, top: 30, bottom: 28, containLabel: true },
      xAxis: { type: 'category', data: items.map(x => x.name) },
      yAxis: { type: 'value', name: '台', minInterval: 1 },
      series: [{
        name: '网关数量',
        type: 'bar',
        barMaxWidth: 34,
        itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] },
        data: items.map(x => x.count),
      }],
    }
  }, [ov])

  const openCreateModal = () => {
    setForm({
      plantId: plantId || defaultPlant,
      name: '',
      protocol: 'SL651-2014',
      endpointAddr: '10.32.10.88:5020',
      stationCode: '0032050088',
      heartbeatSec: '60',
      subDeviceCount: '8',
      onlineStatus: 'online',
    })
    setShowCreate(true)
  }

  const submitCreate = () => {
    if (!form.name.trim()) {
      toast.err('请输入网关名称')
      return
    }
    run(async () => {
      const gw = await biz.post('/t43-iot/gateways', {
        plantId: toId(form.plantId || plantId || defaultPlant),
        name: form.name.trim(),
        protocol: form.protocol,
        endpointAddr: form.endpointAddr.trim(),
        stationCode: form.stationCode.trim(),
        heartbeatSec: Number(form.heartbeatSec) > 0 ? Number(form.heartbeatSec) : 60,
        subDeviceCount: Number(form.subDeviceCount) >= 0 ? Number(form.subDeviceCount) : 0,
        onlineStatus: form.onlineStatus,
      })
      setShowCreate(false)
      if (gw?.id) setSelectedGwId(gw.id)
      st.reload()
      onChanged?.()
    }, '网关注册成功')
  }

  const fillSample = gw => {
    const target = gw || selectedGw
    if (!target) return
    setSelectedGwId(target.id)
    setRawFrame(target.sampleFrame || FALLBACK_FRAMES[target.protocol] || '')
    setDecodeErr('')
    setDecodeOut(null)
  }

  const fillTampered = () => {
    if (!selectedGw) return
    const base = rawFrame.trim() || selectedGw.sampleFrame || FALLBACK_FRAMES[selectedGw.protocol] || ''
    setRawFrame(tamperSampleFrame(selectedGw.protocol, base))
    setDecodeErr('')
    setDecodeOut(null)
  }

  const executeDecode = async () => {
    if (!selectedGw || decoding) return
    if (!rawFrame.trim()) {
      toast.err('请先填入或输入待校验协议报文')
      return
    }
    setDecoding(true)
    setDecodeErr('')
    try {
      const res = await biz.post(`/t43-iot/gateways/${selectedGw.id}/decode`, { rawFrame })
      setDecodeOut(res?.decoded || null)
      toast.ok('协议帧结构与 CRC/校验和验证通过')
      st.reload()
      onChanged?.()
    } catch (e) {
      const msg = e?.message || '报文校验失败'
      setDecodeOut(null)
      setDecodeErr(msg)
      toast.err(msg)
      st.reload()
      onChanged?.()
    } finally {
      setDecoding(false)
    }
  }

  return (
    <>
      <div className="biz-grid2" style={{ marginBottom: 12 }}>
        <Card title="多协议网关分布" sub="水文 SL651-2014 · 水资源 SZY206 · PLC Modbus-TCP · 环保 HJ212-2017" icon="chart">
          <BizChart option={protoChartOpt} height={240} />
        </Card>

        <Card
          title={selectedGw ? `报文真解码沙箱 · ${selectedGw.name}` : '报文真解码沙箱'}
          sub={selectedGw ? `协议 ${selectedGw.protocol} · 站号 ${selectedGw.stationCode || '--'} · 错帧计数 ${selectedGw.CrcErrorCount ?? selectedGw.crcErrorCount ?? 0}` : '请在下方列表选择一台网关'}
          icon="cpu"
          ext={selectedGw && (
            <div style={{ display: 'flex', gap: 6 }}>
              <Btn sm kind="soft" onClick={() => fillSample(selectedGw)}>填入合法样例帧</Btn>
              <Btn sm kind="danger" onClick={fillTampered}>故意篡改帧(测CRC 400)</Btn>
            </div>
          )}
        >
          {!selectedGw ? (
            <div className="biz-muted" style={{ padding: '24px 0', textAlign: 'center' }}>暂无选中网关，请先新建或点击校准演示样本</div>
          ) : (
            <>
              <Field label={`原始协议报文（${selectedGw.protocol}）`} full>
                <Area
                  rows={3}
                  value={rawFrame}
                  onChange={setRawFrame}
                  placeholder={`点击右上角「填入合法样例帧」或粘贴 ${selectedGw.protocol} 十六进制/ASCII 帧`}
                  style={{ fontFamily: 'monospace', fontSize: 12 }}
                />
              </Field>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 8, gap: 10 }}>
                <span className="biz-muted" style={{ fontSize: 12 }}>
                  校验失败将严格返回 HTTP 400 并累加网关错帧计数
                </span>
                {canEdit ? <Btn sm kind="pri" icon="play" loading={decoding} onClick={executeDecode}>执行真解码校验</Btn> : <span className="biz-muted">只读</span>}
              </div>

              {decodeErr && (
                <div className="biz-alert biz-err" style={{ marginTop: 10 }}>
                  <b>协议帧/CRC 拦截（HTTP 400）：</b>{decodeErr}
                </div>
              )}

              {decodeOut && (
                <div style={{ marginTop: 10, padding: 10, borderRadius: 8, background: '#f0fdf4', border: '1px solid #bbf7d0' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 6, flexWrap: 'wrap' }}>
                    <Tag c="green" dot>校验通过</Tag>
                    <Tag c="blue">{decodeOut.protocol}</Tag>
                    <span style={{ fontSize: 12, fontWeight: 600 }}>站号：{decodeOut.station}</span>
                    <span className="biz-muted" style={{ fontSize: 12 }}>功能码：{decodeOut.funcCode}</span>
                    <span className="biz-muted" style={{ fontSize: 12 }}>校验码：{decodeOut.crcValue}</span>
                    <span className="biz-muted" style={{ fontSize: 12 }}>帧长：{decodeOut.byteLength} 字节</span>
                  </div>
                  <div style={{ fontSize: 12, color: '#166534', marginBottom: 6 }}>{decodeOut.summary}</div>
                  <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 6 }}>
                    {Object.entries(decodeOut.metrics || {}).map(([k, v]) => (
                      <div key={k} style={{ background: '#fff', padding: '6px 8px', borderRadius: 6, border: '1px solid #dcfce7' }}>
                        <div className="biz-muted" style={{ fontSize: 11 }}>{k}</div>
                        <div style={{ fontWeight: 600, fontSize: 13 }}>{Array.isArray(v) ? v.join(', ') : String(v)}</div>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </>
          )}
        </Card>
      </div>

      <Card title="多协议网关台账" sub="点击任意网关行可联动右侧报文真解码沙箱" icon="list">
        <FilterBar
          right={
            <>
              <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
              {canEdit && <Btn sm kind="pri" icon="plus" onClick={openCreateModal}>+ 新建网关</Btn>}
            </>
          }
        >
          <Select
            value={protoFilter}
            onChange={v => { setProtoFilter(v); setPage(1) }}
            all="全部协议"
            options={PROTOCOLS}
          />
          <Select
            value={statusFilter}
            onChange={v => { setStatusFilter(v); setPage(1) }}
            all="全部状态"
            options={[
              { v: 'online', n: '在线' },
              { v: 'degraded', n: '链路抖动' },
              { v: 'offline', n: '离线' },
            ]}
          />
          <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="网关编码/名称/测站号" />
        </FilterBar>

        {st.error && !st.data && <div className="biz-alert biz-err">加载失败：{st.error}</div>}
        <Table
          loading={st.loading}
          rows={sortFocusTop(rows, focusId)}
          selected={focusId || selectedGw?.id}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          onRow={r => { setSelectedGwId(r.id); setDecodeErr('') }}
          empty="暂无多协议网关，可点击右上角「+ 新建网关」或顶部「校准演示样本」"
          columns={[
            { k: 'gatewayCode', t: '网关编码', w: 170, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.gatewayCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'name', t: '网关名称', w: 175 },
            { k: 'plantName', t: '所属厂站', w: 110 },
            { k: 'protocol', t: '协议类型', w: 115, r: r => <Tag c="blue">{r.protocol}</Tag> },
            { k: 'stationCode', t: '测站/MN号', w: 120 },
            { k: 'endpointAddr', t: '通信地址', w: 140 },
            { k: 'onlineStatus', t: '链路状态', w: 96, r: r => { const m = GW_STATUS_META[r.onlineStatus] || ['gray', r.onlineStatus]; return <Tag c={m[0]} dot>{m[1]}</Tag> } },
            { k: 'crcErrorCount', t: '错帧数', num: true, w: 76, r: r => <Tag c={(r.crcErrorCount ?? 0) > 0 ? 'red' : 'gray'}>{r.crcErrorCount ?? 0}</Tag> },
            { k: 'lastPacketAt', t: '最近报文', w: 145, r: r => fmtT(r.lastPacketAt, true) },
            { k: 'lastDecodeSummary', t: '最近解码摘要', w: 230 },
            {
              k: 'op',
              t: '操作',
              w: 120,
              r: r => (
                <Btn sm kind="soft" onClick={e => { e.stopPropagation(); fillSample(r) }}>
                  载入沙箱帧
                </Btn>
              ),
            },
          ]}
        />
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </Card>

      {showCreate && (
        <Modal
          title="新建 IoT 多协议网关"
          onClose={() => setShowCreate(false)}
          width={560}
          footer={
            <>
              <Btn onClick={() => setShowCreate(false)}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitCreate}>确认创建</Btn>
            </>
          }
        >
          <div className="biz-form">
            <Field label="所属厂站" req>
              <PlantSelect value={form.plantId} onChange={v => setForm(x => ({ ...x, plantId: v }))} all={false} plants={plants} />
            </Field>
            <Field label="通信协议" req>
              <Select value={form.protocol} onChange={v => setForm(x => ({ ...x, protocol: v }))} options={PROTOCOLS} />
            </Field>
            <Field label="网关名称" req full>
              <Input value={form.name} onChange={v => setForm(x => ({ ...x, name: v }))} placeholder="例如：城东厂进水遥测 RTU 网关" />
            </Field>
            <Field label="通信地址 / 端口">
              <Input value={form.endpointAddr} onChange={v => setForm(x => ({ ...x, endpointAddr: v }))} placeholder="10.32.10.88:5020" />
            </Field>
            <Field label="测站编码 / MN 号">
              <Input value={form.stationCode} onChange={v => setForm(x => ({ ...x, stationCode: v }))} placeholder="0032050088" />
            </Field>
            <Field label="心跳周期（秒）">
              <Input type="number" value={form.heartbeatSec} onChange={v => setForm(x => ({ ...x, heartbeatSec: v }))} />
            </Field>
            <Field label="初始链路状态">
              <Select
                value={form.onlineStatus}
                onChange={v => setForm(x => ({ ...x, onlineStatus: v }))}
                options={[
                  { v: 'online', n: '在线 (online)' },
                  { v: 'degraded', n: '链路抖动 (degraded)' },
                  { v: 'offline', n: '离线 (offline)' },
                ]}
              />
            </Field>
          </div>
        </Modal>
      )}
    </>
  )
}

// ---------------------------------------------------------------- Tab 2：维护屏蔽窗与风暴抑制演练

function StormTab({ plantId, plants, ov, onChanged, canEdit, focusId }) {
  const [mwPage, setMwPage] = useState(1)
  const [evPage, setEvPage] = useState(1)
  const [evAction, setEvAction] = useState('')
  const [showMwModal, setShowMwModal] = useState(false)
  const [mwGateErr, setMwGateErr] = useState('')
  const [lastStormRes, setLastStormRes] = useState(null)
  const [run, busy] = useAct()

  const defaultPlant = plants[0]?.id ? String(plants[0].id) : ''
  const gwListSt = useLoad(() => biz.get('/t43-iot/gateways', { plantId, size: 50 }), [plantId])
  const gwList = gwListSt.data?.list || []

  const mwSt = useLoad(() => biz.get('/t43-iot/maint-windows', { plantId, page: mwPage, size: 8 }), [plantId, mwPage])
  const evSt = useLoad(() => biz.get('/t43-iot/storm/events', { plantId, action: evAction, page: evPage, size: 10 }), [plantId, evAction, evPage])

  const nowDate = useMemo(() => new Date(), [])
  const [mwForm, setMwForm] = useState({
    plantId: '',
    gatewayId: '',
    deviceCode: 'IOT-COD-OUT-01',
    windowType: '仪表校准',
    startAt: fmtLocalInput(nowDate),
    endAt: fmtLocalInput(new Date(nowDate.getTime() + 6 * 3600 * 1000)),
    reason: '出水仪表标液校准与清洗',
  })

  const [drill, setDrill] = useState({
    plantId: '',
    gatewayId: '',
    scenario: 'storm5',
    deviceCode: 'IOT-COD-OUT-01',
  })

  const actionChartOpt = useMemo(() => {
    const items = ov?.actionDist || []
    if (!items.length) return null
    return {
      tooltip: { trigger: 'axis' },
      grid: { left: 48, right: 20, top: 30, bottom: 28, containLabel: true },
      xAxis: { type: 'category', data: items.map(x => x.name) },
      yAxis: { type: 'value', name: '次', minInterval: 1 },
      series: [{
        name: '处理批次数',
        type: 'bar',
        barMaxWidth: 36,
        itemStyle: { color: '#10b981', borderRadius: [4, 4, 0, 0] },
        data: items.map(x => x.count),
      }],
    }
  }, [ov])

  const openCreateMw = () => {
    const base = new Date()
    setMwGateErr('')
    setMwForm({
      plantId: plantId || defaultPlant,
      gatewayId: '',
      deviceCode: 'IOT-COD-OUT-01',
      windowType: '仪表校准',
      startAt: fmtLocalInput(base),
      endAt: fmtLocalInput(new Date(base.getTime() + 6 * 3600 * 1000)),
      reason: '出水仪表标液校准与管路清洗',
    })
    setShowMwModal(true)
  }

  const applyMwHours = hours => {
    const base = mwForm.startAt ? new Date(mwForm.startAt) : new Date()
    const validBase = isNaN(base.getTime()) ? new Date() : base
    setMwForm(x => ({
      ...x,
      startAt: fmtLocalInput(validBase),
      endAt: fmtLocalInput(new Date(validBase.getTime() + hours * 3600 * 1000)),
    }))
    setMwGateErr('')
  }

  const submitMw = async () => {
    setMwGateErr('')
    try {
      await biz.post('/t43-iot/maint-windows', {
        plantId: toId(mwForm.plantId || plantId || defaultPlant),
        gatewayId: toId(mwForm.gatewayId),
        deviceCode: mwForm.deviceCode.trim(),
        windowType: mwForm.windowType,
        startAt: mwForm.startAt,
        endAt: mwForm.endAt,
        reason: mwForm.reason.trim(),
      })
      toast.ok('已创建维护屏蔽窗口')
      setShowMwModal(false)
      mwSt.reload()
      onChanged?.()
    } catch (e) {
      const msg = e?.message || '维护窗口校验失败'
      setMwGateErr(msg)
      toast.err(msg)
    }
  }

  const cancelMw = row => {
    run(async () => {
      await biz.post(`/t43-iot/maint-windows/${row.id}/cancel`, {})
      mwSt.reload()
      onChanged?.()
    }, `已取消维护屏蔽窗 ${row.windowCode}`)
  }

  const runStormDrill = () => {
    const pid = toId(drill.plantId || plantId || defaultPlant)
    const gwId = toId(drill.gatewayId)
    const code = drill.deviceCode.trim() || 'IOT-COD-OUT-01'

    let items = []
    if (drill.scenario === 'maint') {
      items = [
        { deviceCode: code, deviceName: '在线分析仪', level: 1, category: '水质', title: '校准标液瞬态超限', valueNote: '999 mg/L' },
        { deviceCode: code, deviceName: '在线分析仪', level: 2, category: '设备', title: '清洗阀动作信号', valueNote: 'MAINT' },
      ]
    } else if (drill.scenario === 'storm5') {
      items = [
        { deviceCode: code, deviceName: 'PLC总站通信模块', level: 1, category: '设备', title: '网关总线瞬断', valueNote: 'CRC Timeout' },
        { deviceCode: 'IOT-DO-01', deviceName: '好氧池溶氧仪', level: 2, category: '水质', title: '溶氧读数掉零', valueNote: '0.00 mg/L' },
        { deviceCode: 'IOT-MLSS-01', deviceName: '污泥浓度计', level: 2, category: '工艺', title: '采样帧丢失', valueNote: 'NaN' },
        { deviceCode: 'IOT-PH-01', deviceName: '生化池pH计', level: 3, category: '水质', title: '通信心跳超时', valueNote: 'Timeout' },
        { deviceCode: 'IOT-FLOW-02', deviceName: '回流泵流量计', level: 2, category: '设备', title: '从站无应答', valueNote: 'NoResp' },
      ]
    } else {
      items = [
        { deviceCode: 'IOT-SINGLE-01', deviceName: '出水浊度仪', level: 2, category: '水质', title: '出水浊度轻度偏高', valueNote: '2.8 NTU' },
      ]
    }

    run(async () => {
      const res = await biz.post('/t43-iot/storm/ingest', {
        plantId: pid,
        gatewayId: gwId,
        items,
      })
      setLastStormRes(res?.event || null)
      evSt.reload()
      onChanged?.()
      return res
    }, '已完成告警风暴抑制引擎演练')
  }

  return (
    <>
      <div className="biz-grid2" style={{ marginBottom: 12 }}>
        <Card title="两级抑制动作分布" sub={`累计抑制率 ${fmtN(ov?.suppressionRate ?? 0, 1)}%（屏蔽或归并次生告警不写入预警表）`} icon="chart">
          <BizChart option={actionChartOpt} height={225} />
        </Card>

        <Card title="风暴抑制引擎一键演练（Storm Ingest）" sub="一级：命中生效维护窗 0 告警写入；二级：离线或 ≥3 条并发归并为 1 条根因告警" icon="zap">
          <div className="biz-form">
            <Field label="演练厂站">
              <PlantSelect value={drill.plantId || plantId} onChange={v => setDrill(x => ({ ...x, plantId: v }))} all={false} plants={plants} />
            </Field>
            <Field label="关联网关（可选）">
              <Select
                value={drill.gatewayId}
                onChange={v => setDrill(x => ({ ...x, gatewayId: v }))}
                all="不绑定网关"
                options={gwList.map(g => ({ v: String(g.id), n: `${g.name} (${g.onlineStatus})` }))}
              />
            </Field>
            <Field label="演练场景">
              <Select
                value={drill.scenario}
                onChange={v => setDrill(x => ({ ...x, scenario: v }))}
                options={[
                  { v: 'storm5', n: '二级抑制：单批 5 条并发告警归并为 1 条根因' },
                  { v: 'maint', n: '一级抑制：命中生效维护窗 0 条告警写入' },
                  { v: 'single', n: '常规放行：1 条零星告警正常写入' },
                ]}
              />
            </Field>
            <Field label="演练设备码">
              <Input value={drill.deviceCode} onChange={v => setDrill(x => ({ ...x, deviceCode: v }))} />
            </Field>
          </div>

          <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: 10 }}>
            {canEdit ? <Btn sm kind="pri" icon="play" loading={busy} onClick={runStormDrill}>触发风暴抑制演练</Btn> : <span className="biz-muted">只读</span>}
          </div>

          {lastStormRes && (
            <div className="biz-alert" style={{ marginTop: 10 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 4, flexWrap: 'wrap' }}>
                <Tag c={(STORM_ACTION_META[lastStormRes.action] || ['gray'])[0]}>
                  {(STORM_ACTION_META[lastStormRes.action] || ['gray', lastStormRes.action])[1]}
                </Tag>
                <span>原始 <b>{lastStormRes.rawCount}</b> 条</span>
                <span>→ 实发 <b>{lastStormRes.emittedCount}</b> 条</span>
                <span>· 抑制 <b>{lastStormRes.suppressedCount}</b> 条</span>
                {lastStormRes.rootAlarmId > 0 && <span>· 根因告警ID #{lastStormRes.rootAlarmId}</span>}
              </div>
              <div style={{ fontSize: 12 }}>{lastStormRes.summary}</div>
            </div>
          )}
        </Card>
      </div>

      <Card
        title="维护屏蔽窗口台账（硬门禁：单次窗长 ≤ 72 小时）"
        sub="洗池冲洗 / 仪表校准 / 设备大修 / 停电检修期间屏蔽次生告警与离线扫描"
        icon="shield"
        style={{ marginBottom: 12 }}
      >
        <FilterBar
          right={
            <>
              <Btn sm icon="refresh" onClick={mwSt.reload}>刷新</Btn>
              {canEdit && <Btn sm kind="pri" icon="plus" onClick={openCreateMw}>+ 新建维护屏蔽窗</Btn>}
            </>
          }
        >
          <span className="biz-muted" style={{ fontSize: 12 }}>
            说明：窗口到期自动失效，严禁设置超过 72 小时的永久静音窗口。
          </span>
        </FilterBar>
        <Table
          loading={mwSt.loading}
          rows={sortFocusTop(mwSt.data?.list || [], focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无维护屏蔽窗口"
          columns={[
            { k: 'windowCode', t: '窗口编号', w: 170, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.windowCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'plantName', t: '厂站', w: 110 },
            { k: 'windowType', t: '维护类型', w: 96, r: r => <Tag c="purple">{r.windowType}</Tag> },
            { k: 'deviceCode', t: '屏蔽设备码', w: 135, r: r => r.deviceCode || <span className="biz-muted">整站/网关</span> },
            { k: 'startAt', t: '开始时间', w: 140, r: r => fmtT(r.startAt) },
            { k: 'endAt', t: '结束时间', w: 140, r: r => fmtT(r.endAt) },
            { k: 'status', t: '状态', w: 88, r: r => { const m = MAINT_STATUS_META[r.status] || ['gray', r.status]; return <Tag c={m[0]} dot>{m[1]}</Tag> } },
            { k: 'reason', t: '原因说明', w: 220 },
            {
              k: 'op',
              t: '操作',
              w: 100,
              r: r => r.status === 'active'
                ? (canEdit
                  ? <Btn sm kind="danger" loading={busy} onClick={() => cancelMw(r)}>取消屏蔽</Btn>
                  : <span className="biz-muted">只读</span>)
                : <span className="biz-muted">--</span>,
            },
          ]}
        />
        <Pager page={mwPage} size={8} total={mwSt.data?.total ?? 0} onChange={setMwPage} />
      </Card>

      <Card title="告警风暴抑制与归并审计流水" sub="全量留痕每批次抑制/归并/放行轨迹" icon="list">
        <FilterBar right={<Btn sm icon="refresh" onClick={evSt.reload}>刷新</Btn>}>
          <Select
            value={evAction}
            onChange={v => { setEvAction(v); setEvPage(1) }}
            all="全部抑制动作"
            options={[
              { v: 'masked_maint', n: '维护窗全屏蔽' },
              { v: 'suppressed_storm', n: '风暴归并抑制' },
              { v: 'passed', n: '正常直通放行' },
            ]}
          />
        </FilterBar>
        <Table
          loading={evSt.loading}
          rows={evSt.data?.list || []}
          empty="暂无风暴抑制流水记录"
          columns={[
            { k: 'eventCode', t: '事件编号', w: 150 },
            { k: 'plantName', t: '厂站', w: 110 },
            { k: 'gatewayName', t: '关联网关', w: 165 },
            { k: 'action', t: '处理动作', w: 120, r: r => { const m = STORM_ACTION_META[r.action] || ['gray', r.action]; return <Tag c={m[0]} dot>{m[1]}</Tag> } },
            { k: 'rawCount', t: '原始条数', num: true, w: 86 },
            { k: 'emittedCount', t: '实发告警', num: true, w: 86 },
            { k: 'suppressedCount', t: '抑制条数', num: true, w: 86 },
            { k: 'rootAlarmId', t: '根因ID', num: true, w: 80, r: r => (r.rootAlarmId ?? 0) > 0 ? `#${r.rootAlarmId}` : '--' },
            { k: 'summary', t: '处理摘要', w: 280 },
            { k: 'occurredAt', t: '发生时间', w: 145, r: r => fmtT(r.occurredAt, true) },
          ]}
        />
        <Pager page={evPage} size={10} total={evSt.data?.total ?? 0} onChange={setEvPage} />
      </Card>

      {showMwModal && (
        <Modal
          title="新建维护屏蔽窗口（硬门禁 ≤ 72h）"
          onClose={() => setShowMwModal(false)}
          width={580}
          footer={
            <>
              <Btn onClick={() => setShowMwModal(false)}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitMw}>确认创建</Btn>
            </>
          }
        >
          <div style={{ display: 'flex', gap: 6, marginBottom: 10, flexWrap: 'wrap' }}>
            <Btn sm kind="soft" onClick={() => applyMwHours(6)}>快捷：6 小时</Btn>
            <Btn sm kind="soft" onClick={() => applyMwHours(24)}>快捷：24 小时</Btn>
            <Btn sm kind="soft" onClick={() => applyMwHours(72)}>边界：72 小时</Btn>
            <Btn sm kind="danger" onClick={() => applyMwHours(80)}>测试超限：80 小时(必拦截400)</Btn>
          </div>
          <div className="biz-form">
            <Field label="所属厂站" req>
              <PlantSelect value={mwForm.plantId} onChange={v => setMwForm(x => ({ ...x, plantId: v }))} all={false} plants={plants} />
            </Field>
            <Field label="维护类型" req>
              <Select value={mwForm.windowType} onChange={v => setMwForm(x => ({ ...x, windowType: v }))} options={MAINT_TYPES} />
            </Field>
            <Field label="关联网关（可选）">
              <Select
                value={mwForm.gatewayId}
                onChange={v => setMwForm(x => ({ ...x, gatewayId: v }))}
                all="不限网关"
                options={gwList.map(g => ({ v: String(g.id), n: g.name }))}
              />
            </Field>
            <Field label="屏蔽设备码（留空=整站/网关）">
              <Input value={mwForm.deviceCode} onChange={v => setMwForm(x => ({ ...x, deviceCode: v }))} placeholder="例如 IOT-COD-OUT-01" />
            </Field>
            <Field label="开始时间" req>
              <Input type="datetime-local" value={mwForm.startAt} onChange={v => setMwForm(x => ({ ...x, startAt: v }))} />
            </Field>
            <Field label="结束时间（须晚于开始且 ≤ 72h）" req>
              <Input type="datetime-local" value={mwForm.endAt} onChange={v => setMwForm(x => ({ ...x, endAt: v }))} />
            </Field>
            <Field label="维护原因说明" full>
              <Input value={mwForm.reason} onChange={v => setMwForm(x => ({ ...x, reason: v }))} placeholder="例如：好氧池在线仪表标液校准" />
            </Field>
          </div>
          {mwGateErr && (
            <div className="biz-alert biz-err" style={{ marginTop: 10 }}>
              <b>维护窗硬门禁拦截（HTTP 400）：</b>{mwGateErr}
            </div>
          )}
        </Modal>
      )}
    </>
  )
}

// ---------------------------------------------------------------- Tab 3：持续离线扫描与自动派单

function OfflineTab({ plantId, onChanged, canEdit, focusId }) {
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [thresholdHours, setThresholdHours] = useState('4')
  const [scanSummary, setScanSummary] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t43-iot/offline/tasks', { plantId, status: statusFilter, kw, page, size: PAGE_SIZE }),
    [plantId, statusFilter, kw, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0

  const runScan = () => {
    const hrs = Number(thresholdHours)
    const validHrs = Number.isFinite(hrs) && hrs > 0 ? hrs : 4
    run(async () => {
      const res = await biz.post('/t43-iot/offline/scan', {
        plantId: toId(plantId),
        thresholdHours: validHrs,
      })
      setScanSummary(res)
      st.reload()
      onChanged?.()
      return res
    }, '已完成离线设备扫描')
  }

  const dispatchWO = row => {
    if (row.workOrderId > 0 || row.status !== 'open') return
    run(async () => {
      const res = await biz.post(`/t43-iot/offline/${row.id}/to-wo`, {})
      toast.ok(`已生成维修工单 ${res?.workOrder?.code ?? ''}`)
      st.reload()
      onChanged?.()
      return res
    })
  }

  return (
    <Card title="持续离线设备扫描与自动派单闭环" sub="扫描 iot_device 离线超阈值终端，自动跳过生效维护窗并支持幂等派发维修工单" icon="wrench">
      <FilterBar
        right={
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <span className="biz-muted" style={{ fontSize: 12 }}>离线阈值(小时)</span>
            <Input
              type="number"
              style={{ width: 78 }}
              value={thresholdHours}
              onChange={setThresholdHours}
            />
            {canEdit && <Btn sm kind="pri" icon="zap" loading={busy} onClick={runScan}>扫描持续离线设备</Btn>}
            <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
          </div>
        }
      >
        <Select
          value={statusFilter}
          onChange={v => { setStatusFilter(v); setPage(1) }}
          all="全部状态"
          options={[
            { v: 'open', n: '待派单' },
            { v: 'dispatched', n: '已派单' },
            { v: 'recovered', n: '已恢复' },
          ]}
        />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="任务号/设备码/工单号" />
      </FilterBar>

      {scanSummary && (
        <div className="biz-alert" style={{ marginBottom: 10 }}>
          <BizIcon n="info" s={15} />{' '}
          扫描完成（阈值 ≥ {scanSummary.thresholdHours}h）：新登记 <b>{scanSummary.created ?? 0}</b> 条 · 刷新时长{' '}
          <b>{scanSummary.updated ?? 0}</b> 条 · 维护窗跳过 <b>{scanSummary.skippedMaint ?? 0}</b> 台 · 自动恢复{' '}
          <b>{scanSummary.recovered ?? 0}</b> 台
        </div>
      )}

      {st.error && !st.data && <div className="biz-alert biz-err">加载失败：{st.error}</div>}
      <Table
        loading={st.loading}
        rows={sortFocusTop(rows, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        empty="暂无持续离线待办任务，可点击右上角「扫描持续离线设备」"
        columns={[
          { k: 'taskCode', t: '任务编号', w: 170, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.taskCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'plantName', t: '所属厂站', w: 110 },
          { k: 'iotCode', t: '设备编码', w: 145 },
          { k: 'deviceName', t: '设备名称', w: 175 },
          { k: 'targetType', t: '挂载类型', w: 100 },
          { k: 'offlineHours', t: '离线时长(h)', num: true, w: 105, r: r => fmtN(r.offlineHours, 1) },
          { k: 'lastSeenAt', t: '最后心跳', w: 145, r: r => fmtT(r.lastSeenAt, true) },
          { k: 'status', t: '闭环状态', w: 96, r: r => { const m = OFFLINE_STATUS_META[r.status] || ['gray', r.status]; return <Tag c={m[0]} dot>{m[1]}</Tag> } },
          { k: 'workOrderCode', t: '关联维修工单', w: 165, r: r => r.workOrderCode ? <Tag c="blue">{r.workOrderCode}</Tag> : <span className="biz-muted">未派单</span> },
          { k: 'note', t: '扫描说明', w: 230 },
          {
            k: 'op',
            t: '操作',
            w: 145,
            r: r => (r.status === 'open' && !(r.workOrderId > 0))
              ? (canEdit
                ? <Btn sm kind="pri" loading={busy} onClick={() => dispatchWO(r)}>一键派发维修工单</Btn>
                : <span className="biz-muted">只读</span>)
              : <Tag c={r.status === 'recovered' ? 'gray' : 'green'}>{r.status === 'recovered' ? '已恢复' : '已派单'}</Tag>,
          },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
    </Card>
  )
}
