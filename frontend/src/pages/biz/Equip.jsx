// T22-2 设备资产：设备台账（详情含 PHM 研判、BOM 部件寿命、维保记录）、备品备件（出入库登记）、巡检计划（启停、执行记录、异常转工单）、设备 BOM 标准库
// 来源：驾驶舱 污水厂 › 设备运维 的台账与办理部分；驾驶舱侧保留态势、监测与预测性维护研判
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { http } from '../../api'
import { Chart } from '../../components/ui'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Select, PlantSelect, Search, fmtN, fmtT, light, BizIcon } from './kit'
import {
  FACILITIES, FACILITY_NAME, bizDel,
  DeviceEditModal, AssetBindingModal, AssetCsvModal, AssetLedgerDrawer,
  SpareEditModal, SpareToPurchaseModal, AvailabilityStatsCard,
} from './EquipAssetsModal'
import { T29B5_NOT_FOUND, t29b5FindPumpDevice } from './t29b5DeepLinks'
import './t29b5-deep-link.css'

export default function Equip({ sub }) {
  const [qs] = useQS()
  const stationId = qs('stationId')
  const location = useLocation(), navigate = useNavigate()
  const needsLedger = Boolean(stationId && ((sub && sub !== 'ledger') || qs('tab')))
  const handledStationId = useRef('')
  const redirectStation = needsLedger && handledStationId.current !== stationId
  useEffect(() => {
    if (!stationId) {
      handledStationId.current = ''
      return
    }
    if (handledStationId.current === stationId) return
    handledStationId.current = stationId
    if (!needsLedger) return
    const params = new URLSearchParams(location.search)
    params.delete('tab')
    navigate('/biz/equip/ledger?' + params, { replace: true })
  }, [stationId, needsLedger, location.search, navigate])
  if (redirectStation) return <div role="status" className="biz-muted">正在定位泵站设备…</div>
  if (sub === 'spares') return <Spares key={['plantId', 'category', 'deviceCat', 'kw', 'low'].map(qs).join('|')} />
  if (sub === 'inspect') return <Inspect />
  if (sub === 'bom') return <Bom />
  if (qs('tab') === 'records' || qs('tab') === 'plans') return <Inspect />
  // URL 深链或浏览器返回改变筛选时重新分页，打开设备抽屉不重置页码。
  return <Ledger key={['plantId', 'category', 'status', 'stationType', 'kw', 'critical', 'low', 'facility', 'kind', 'unitId', 'bound'].map(qs).join('|')} initialStationId={qs('stationId')} />
}

const devStatus = { running: ['运行', 'green'], stopped: ['停机', 'gray'], fault: ['故障', 'red'], maintain: ['检修', 'orange'] }
const stTag = s => { const [n, c] = devStatus[s] || [s || '--', 'gray']; return <Tag c={c}>{n}</Tag> }
const stationName = { plant: '厂内', pump: '泵站', rural: '农污站' }
const healthColor = v => v == null ? undefined : v < 60 ? '#dc2626' : v < 75 ? '#d97706' : '#16a34a'
const yuan = v => '¥ ' + fmtN(v, 2)
const usePlantName = () => {
  const ps = usePlants()
  return useMemo(() => Object.fromEntries(ps.map(p => [p.id, p.shortName || p.name])), [ps])
}

function SpareWarning({ stats, plantId, onFilter, onToPurchase }) {
  if (!(stats?.low > 0)) return null
  const to = `/biz/equip/spares?${new URLSearchParams({ low: '1', ...(plantId ? { plantId } : {}) })}`
  return <Card title={<><BizIcon n="alert" /> 备品备件低库存自动警示 <Tag c="red">{stats.low} 类</Tag></>}
    ext={<div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
      {onToPurchase && <Btn sm kind="pri" onClick={onToPurchase}>低库存一键转请购</Btn>}
      {onFilter ? <Btn sm onClick={onFilter}>查看全部低库存备件 ›</Btn> : <Link to={to}>查看全部低库存备件 ›</Link>}
    </div>}>
    <div role="status" className="biz-alert biz-warn">当前{plantId ? '厂站' : '权限范围内'}有 {stats.low} 类备件低于安全库存，零库存共 {stats.zero || 0} 类；请结合采购周期及时补货。</div>
    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12 }}>{(stats.lowList || []).slice(0, 3).map(p => <div key={p.id}>
      <Tag c={p.stock <= 0 ? 'red' : 'orange'}>{p.stock <= 0 ? '缺货' : '低库存'}</Tag> {p.name}（{p.code}） · 库存 {fmtN(p.stock)} / 安全库存 {fmtN(p.safeStock)} {p.unit}
      <span className="biz-over"> · 缺口 {fmtN(Math.max(0, p.safeStock - p.stock))} {p.unit}</span>{p.leadDays > 0 && ` · 采购周期 ${p.leadDays} 天`}
    </div>)}</div>
  </Card>
}

// ---------------------------------------------------------------- 设备台账
function Ledger({ initialStationId = '' }) {
  const { can } = useBiz()
  const canEdit = can('equip.asset.edit') || can('equip.inspect.edit')
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), category = qs('category'), status = qs('status'), stationType = qs('stationType'), kw = qs('kw'), id = qs('id')
  const facility = qs('facility') || (qs('kind') === 'gate' ? 'reservoir' : ''), unitId = qs('unitId'), bound = qs('bound')
  const critical = qs('critical') === '1', low = qs('low') === '1'
  const [page, setPage] = useState(() => {
    const deepPage = Number(qs('t29b5Page'))
    return Number.isInteger(deepPage) && deepPage > 0 ? deepPage : 1
  })
  const [deepLinkNotice, setDeepLinkNotice] = useState(false)
  const userChanged = useRef(false)
  const [editDev, setEditDev] = useState(null)
  const [bindDev, setBindDev] = useState(null)
  const [csvOpen, setCsvOpen] = useState(false)
  const [assetsOpen, setAssetsOpen] = useState(false)
  const [run, busy] = useAct()

  const sts = useLoad(() => biz.get('/equip/ledger/stats', { plantId }), [plantId])
  const availSt = useLoad(() => biz.get('/equip/assets/availability', { plantId, facilityType: facility }), [plantId, facility])
  const spares = useLoad(() => biz.get('/equip/spares/stats', { plantId }), [plantId])
  const unitsSt = useLoad(() => biz.get('/equip/assets/units', { plantId }), [plantId])
  const st = useLoad(() => biz.get('/equip/assets/devices', {
    plantId, facilityType: facility, unitId, category, status, stationType, keyword: kw, critical, low, bound, page, size: 20,
  }), [plantId, facility, unitId, category, status, stationType, kw, critical, low, bound, page])

  const s = sts.data, d = st.data
  const pick = p => {
    userChanged.current = true
    setDeepLinkNotice(false)
    setPage(1)
    setQs({ ...p, id: '', stationId: '', t29b5Page: '' })
  }
  const toggle = (k, v) => pick({ [k]: qs(k) === v ? '' : v })
  const reloadAll = () => { st.reload(); sts.reload(); availSt.reload() }
  const selectedRow = useMemo(() => (d?.list || []).find(x => String(x.id) === String(id)) || null, [d, id])
  const setQsRef = useRef(setQs)
  setQsRef.current = setQs
  const deepPageParam = qs('t29b5Page')
  useEffect(() => {
    const deepPage = Number(deepPageParam)
    if (!Number.isInteger(deepPage) || deepPage < 1) return
    setPage(deepPage)
    setQsRef.current({ t29b5Page: '' })
  }, [deepPageParam])
  useEffect(() => {
    if (!initialStationId) return
    userChanged.current = false
    setDeepLinkNotice(false)
    let alive = true
    t29b5FindPumpDevice(initialStationId, biz.get, () => alive && !userChanged.current)
      .then(found => {
        if (!alive || userChanged.current) return
        if (!found) {
          setQsRef.current({ stationId: '', id: '' })
          setDeepLinkNotice(true)
          return
        }
        const targetPage = Math.floor(found.index / 20) + 1
        setDeepLinkNotice(false)
        setQsRef.current({
          id: String(found.device.id), stationType: 'pump', facility: 'drainage', stationId: '', plantId: '', kind: '',
          category: '', status: '', kw: '', critical: '', low: '', bound: '', unitId: '',
          t29b5Page: String(targetPage),
        })
      })
      .catch(() => {
        if (alive && !userChanged.current) {
          setQsRef.current({ stationId: '', id: '' })
          setDeepLinkNotice(true)
        }
      })
    return () => { alive = false }
  }, [initialStationId])
  const deepSelectedId = stationType === 'pump' && facility === 'drainage' ? id : ''
  useEffect(() => {
    if (!deepSelectedId || !(d?.list || []).some(x => String(x.id) === deepSelectedId)) return
    const timer = setTimeout(() => {
      document.querySelector('.biz-row-on')?.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
    }, 0)
    return () => clearTimeout(timer)
  }, [deepSelectedId, d?.list])

  const delDev = x => {
    if (!window.confirm(`确定删除设备「${x.name} (${x.code})」？`)) return
    run(() => bizDel(`/equip/assets/devices/${x.id}`), '设备已删除').then(r => {
      if (!r) return
      if (String(id) === String(x.id)) setQs({ id: '' })
      reloadAll()
    })
  }

  return <>
    {deepLinkNotice && <div role="status" className="biz-alert biz-warn">{T29B5_NOT_FOUND}</div>}
    {availSt.data && <AvailabilityStatsCard data={availSt.data} onFilterStatus={v => pick({ status: v })} />}
    {s && <div className="biz-stats">
      <Stat k="设备总数" v={s.total} unit="台" onClick={() => pick({ status: '', critical: '', low: '' })} />
      <Stat k="检修中" v={s.byStatus?.maintain || 0} color={s.byStatus?.maintain ? '#d97706' : undefined} onClick={() => toggle('status', 'maintain')} />
      <Stat k="关键设备" v={s.critical} unit={s.criticalFault ? `台 · 故障 ${s.criticalFault}` : '台'} onClick={() => toggle('critical', '1')} />
      <Stat k="健康度低于 60" v={s.low} color={s.low ? '#dc2626' : '#16a34a'} onClick={() => toggle('low', '1')} />
      <Stat k="平均健康度" v={fmtN(s.avgHealth, 1)} color={healthColor(s.avgHealth)} />
      <Stat k="近 30 天维保" v={s.maint30} unit="次" />
    </div>}
    <SpareWarning stats={!spares.loading && !spares.error ? spares.data : null} plantId={plantId} />
    <Card title="设备所属分类" ext={<div style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
      <Btn sm icon="layers" onClick={() => setAssetsOpen(true)}>全要素资产管理（厂站/泵站/管网/3D-GIS）</Btn>
      <Link to="/wwtp/equipment">PHM 振动健康研判 ›</Link>
    </div>}>
      <div role="group" aria-label="设备所属分类筛选" style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
        {[['', '全部设备'], ...FACILITIES].map(([v, n]) => <button key={v} type="button" className={'biz-chip-f' + (facility === v ? ' biz-on' : '')}
          aria-pressed={facility === v} onClick={() => pick({ facility: v, kind: '', id: '' })}>{n}</button>)}
      </div>
    </Card>
    <Card flush title="设备台账" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={stationType} onChange={v => pick({ stationType: v })} all="全部场所" options={Object.entries(stationName).map(([v, n]) => ({ v, n }))} />
      <Select value={category} onChange={v => pick({ category: v })} all="全部类别" options={(s?.byCategory || []).map(x => x.category).filter(Boolean)} />
      <Select value={status} onChange={v => pick({ status: v })} all="全部状态" options={Object.entries(devStatus).map(([v, [n]]) => ({ v, n }))} />
      <Select value={bound} onChange={v => pick({ bound: v })} all="3D/GIS 全部" options={[{ v: '1', n: '已关联 3D/GIS' }, { v: '0', n: '未关联 3D/GIS' }]} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编码/名称/型号/3D节点/GIS ID" />
      {(critical || low) && <Btn sm onClick={() => pick({ critical: '', low: '' })}>清除快捷筛选 ×</Btn>}
      {unitId && <Btn sm onClick={() => pick({ unitId: '', id: '' })}>工艺单元 #{unitId} ×</Btn>}
      <Btn icon="file" onClick={() => setCsvOpen(true)}>导入 / 导出</Btn>
      {canEdit && <Btn kind="pri" icon="plus" onClick={() => setEditDev({})}>新增设备</Btn>}
    </>}>
      {st.loading || !d ? <Loading st={st} /> : st.error ? <div className="biz-alert biz-err">加载失败：{st.error}</div> : <>
        <Table rows={d.list} empty={facility ? `当前筛选范围暂无${FACILITY_NAME[facility] || '该分类'}设备档案` : '暂无符合条件的设备'} selected={Number(id)} onRow={x => { userChanged.current = true; setQs({ id: x.id, stationId: '' }) }} rowClass={x => x.status === 'fault' && 'biz-row-over'} columns={[
          { k: 'code', t: '编码' },
          { k: 'name', t: '名称', r: x => <>{x.critical && <Tag c="purple">关键</Tag>} {x.name}</> },
          { k: 'plantName', t: '厂站' }, { k: 'stationType', t: '场所', r: x => stationName[x.stationType] || x.stationType },
          { k: 'facilityType', t: '所属分类', r: x => FACILITY_NAME[x.facilityType] || '未分类' },
          { k: 'category', t: '类别' }, { k: 'model', t: '型号' },
          { k: 'bind', t: '3D / GIS 关联键', r: x => <div onClick={e => e.stopPropagation()} style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
            {x.modelRef ? <Tag c="blue">{x.modelRef}</Tag> : <span className="biz-muted">未绑 3D</span>}
            {x.gisObjectId ? <Tag c="green">{x.gisObjectId}</Tag> : <span className="biz-muted">未绑 GIS</span>}
          </div> },
          { k: 'powerKw', t: '功率', num: true, r: x => `${fmtN(x.powerKw, 1)} kW` },
          { k: 'status', t: '状态', r: x => stTag(x.status) },
          { k: 'health', t: '健康度', num: true, r: x => <b style={{ color: healthColor(x.health) }}>{fmtN(x.health, 1)}</b> },
          { k: 'phm', t: 'PHM 振动健康', r: x => <PhmBadge id={x.id} /> },
          { k: 'runHours', t: '累计运行', num: true, r: x => `${fmtN(x.runHours, 0)} h` },
          { k: 'op', t: '操作', r: x => <span style={{ display: 'flex', gap: 4 }} onClick={e => e.stopPropagation()}>
            {canEdit && <>
              <Btn sm kind="link" onClick={() => setBindDev(x)}>3D/GIS</Btn>
              <Btn sm kind="link" onClick={() => setEditDev(x)}>编辑</Btn>
              <Btn sm kind="link" disabled={busy} onClick={() => delDev(x)}>删除</Btn>
            </>}
          </span> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={next => {
          userChanged.current = true
          setQs({ stationId: '' })
          setPage(next)
        }} />
      </>}
    </Card>
    {id && <DeviceDrawer id={id} row={selectedRow} canEdit={canEdit} onEdit={dv => setEditDev(dv)} onBind={dv => setBindDev(dv)} onClose={() => setQs({ id: '' })} />}
    {editDev && <DeviceEditModal device={editDev} units={unitsSt.data || []} onClose={() => setEditDev(null)} onDone={() => { setEditDev(null); reloadAll() }} />}
    {bindDev && <AssetBindingModal assetType="device" asset={bindDev} onClose={() => setBindDev(null)} onDone={() => { setBindDev(null); reloadAll() }} />}
    {csvOpen && <AssetCsvModal defaultType="device" plantId={plantId} onClose={() => setCsvOpen(false)} onDone={reloadAll} />}
    {assetsOpen && <AssetLedgerDrawer plantId={plantId} onClose={() => setAssetsOpen(false)} onChanged={reloadAll} />}
  </>
}

const phmLv = { normal: ['良好', 'green'], attention: ['关注', 'blue'], warning: ['预警', 'orange'], danger: ['危险', 'red'] }
const maintColor = { 巡检: 'blue', 保养: 'green', 维修: 'orange', 大修: 'red' }

function PhmBadge({ id }) {
  const st = useLoad(() => http.get(`/devices/${id}/phm`), [id])
  const phm = !st.loading && !st.error ? st.data : null
  const [name, color] = phmLv[phm?.level] || ['暂无研判', 'gray']
  const label = st.loading ? '研判中…' : st.error ? '研判不可用' : phm?.hasData === false ? '未接入振动' : name
  return <Link to="/wwtp/equipment" onClick={e => e.stopPropagation()} title={phm?.conclusion || '前往 PHM 振动健康研判'}>
    <Tag c={st.loading || st.error || phm?.hasData === false ? 'gray' : color}>{label}{phm?.hasData && phm.current != null ? ` · ${fmtN(phm.current, 2)} mm/s` : ''}</Tag>
  </Link>
}

function DeviceDrawer({ id, row, canEdit, onEdit, onBind, onClose }) {
  const nav = useNavigate()
  const st = useLoad(() => biz.get(`/equip/devices/${id}`), [id])
  const bom = useLoad(() => biz.get(`/equip/devices/${id}/bom`), [id])
  const d = st.data, dv = d?.device ? { ...(row || {}), ...d.device } : row, phm = d?.phm
  const [ln, lc] = phmLv[phm?.level] || ['--', 'gray']
  return <Drawer title={dv ? `${dv.name}（${dv.code}）` : '设备详情'} width={860} onClose={onClose}
    footer={dv && <div style={{ display: 'flex', gap: 8 }}>
      {canEdit && <><Btn onClick={() => onBind?.(dv)}>维护 3D/GIS 关联</Btn><Btn onClick={() => onEdit?.(dv)}>编辑设备</Btn></>}
      <Btn kind="pri" onClick={() => nav(`/biz/equip/spares?plantId=${dv.plantId}&deviceCat=${encodeURIComponent(dv.category || '')}`)}>查看本类备件 ›</Btn>
    </div>}>
    {!d ? <Loading st={st} /> : <>
      <dl className="biz-desc">
        <div><dt>厂站</dt><dd>{dv.plantName}</dd></div>
        <div><dt>所属分类</dt><dd>{FACILITY_NAME[dv.facilityType] || '未分类'}</dd></div>
        <div><dt>工艺单元</dt><dd>{dv.unitName || (dv.unitId ? `#${dv.unitId}` : '--')}</dd></div>
        <div><dt>状态</dt><dd>{stTag(dv.status)} {dv.critical && <Tag c="purple">关键设备</Tag>}</dd></div>
        <div><dt>类别</dt><dd>{dv.category || '--'}</dd></div>
        <div><dt>场所</dt><dd>{stationName[dv.stationType] || dv.stationType || '--'}</dd></div>
        <div><dt>型号</dt><dd>{dv.model || '--'}</dd></div>
        <div><dt>厂家</dt><dd>{dv.maker || '--'}</dd></div>
        <div><dt>功率</dt><dd>{fmtN(dv.powerKw, 1)} kW</dd></div>
        <div><dt>投运年份</dt><dd>{dv.installYear || '--'}</dd></div>
        <div><dt>健康度</dt><dd><b style={{ color: healthColor(dv.health) }}>{fmtN(dv.health, 1)}</b></dd></div>
        <div><dt>累计运行</dt><dd>{fmtN(dv.runHours, 0)} h</dd></div>
        <div><dt>3D 模型节点</dt><dd>{dv.modelRef ? <code>{dv.modelRef}</code> : '--'}{dv.sceneCode ? ` (${dv.sceneCode})` : ''}</dd></div>
        <div><dt>GIS 对象</dt><dd>{dv.gisObjectId ? <code>{dv.gisObjectId}</code> : '--'}{dv.gisLayer ? ` (${dv.gisLayer})` : ''}</dd></div>
      </dl>
      {phm && <>
        <h4 style={{ margin: '16px 0 8px' }}>PHM 健康研判 <Tag c={lc}>{ln}</Tag> <Link to="/wwtp/equipment">查看振动趋势 ›</Link></h4>
        <div className={'biz-alert' + (phm.level === 'danger' ? ' biz-err' : '')}>{phm.conclusion || '--'}</div>
        {!!phm.advice?.length && <ul style={{ margin: '8px 0', paddingLeft: 20 }}>{phm.advice.map(a => <li key={a}>{a}</li>)}</ul>}
        {phm.method && <div className="biz-muted">研判方法：{phm.method}</div>}
      </>}
      <h4 style={{ margin: '16px 0 8px' }}>部件寿命（BOM）{bom.data?.dueCount > 0 && <Tag c="red">{bom.data.dueCount} 项临近更换</Tag>}</h4>
      {!bom.data ? <Loading st={bom} /> : <>
        <Table rowKey="i" rows={(bom.data.items || []).map((x, i) => ({ ...x, i }))} empty="该类设备暂无标准 BOM" columns={[
          { k: 'name', t: '部件', r: x => <>{x.due && <Tag c="red">待更换</Tag>} {x.item?.partName}</> },
          { k: 'spec', t: '规格', r: x => x.item?.spec },
          { k: 'qty', t: '用量', num: true, r: x => `${fmtN(x.item?.qty)} ${x.item?.unit || ''}` },
          { k: 'life', t: '更换周期', num: true, r: x => x.item?.lifeHours ? `${fmtN(x.item.lifeHours, 0)} h` : '按状态' },
          { k: 'used', t: '已运行', num: true, r: x => x.item?.lifeHours ? `${fmtN(x.usedHours, 0)} h` : '--' },
          { k: 'remain', t: '剩余寿命', num: true, r: x => x.item?.lifeHours ? <span className={x.due ? 'biz-over' : ''}>{fmtN(x.remainHours, 0)} h（{fmtN(x.remainPct, 1)}%）</span> : '--' },
          { k: 'spare', t: '对应备件', r: x => x.spare?.id
            ? <span className={x.spare.stock < x.spare.safeStock ? 'biz-over' : ''}>{x.spare.code} · 库存 {fmtN(x.spare.stock)} {x.spare.unit}{x.spare.location ? ` · ${x.spare.location}` : ''}</span>
            : <span className="biz-muted">未建备件档案</span> },
        ]} />
        {bom.data.method && <div className="biz-muted" style={{ marginTop: 6 }}>{bom.data.method}</div>}
      </>}
      <h4 style={{ margin: '16px 0 8px' }}>维保记录</h4>
      <Table rows={d.maint} empty="暂无维保记录" columns={[
        { k: 'doneAt', t: '完成时间', r: m => fmtT(m.doneAt) },
        { k: 'kind', t: '类型', r: m => <Tag c={maintColor[m.kind] || 'gray'}>{m.kind}</Tag> },
        { k: 'content', t: '内容' }, { k: 'operator', t: '执行人' },
        { k: 'cost', t: '费用', num: true, r: m => m.cost ? yuan(m.cost) : '--' },
      ]} />
    </>}
  </Drawer>
}

// ---------------------------------------------------------------- 备品备件
function Spares() {
  const { can } = useBiz()
  const canEditSpare = can('equip.spare.edit') || can('equip.spare.txn')
  const canDeleteSpare = can('equip.spare.edit') || can('equip.inspect.edit')
  const canPurchase = can('material.purchase.apply') || can('equip.spare.txn')
  const pn = usePlantName()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), category = qs('category'), deviceCat = qs('deviceCat'), kw = qs('kw'), low = qs('low') === '1'
  const [page, setPage] = useState(1)
  const [txn, setTxn] = useState(null)
  const [flow, setFlow] = useState(null)
  const [editSpare, setEditSpare] = useState(null)
  const [csvOpen, setCsvOpen] = useState(false)
  const [buySpares, setBuySpares] = useState(null)
  const [run, busy] = useAct()

  const sts = useLoad(() => biz.get('/equip/spares/stats', { plantId }), [plantId])
  const st = useLoad(() => biz.get('/equip/spares', { plantId, category, deviceCat, keyword: kw, low, page, size: 20 }), [plantId, category, deviceCat, kw, low, page])
  const s = sts.data, d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { st.reload(); sts.reload() }
  const isLow = p => p.stock < p.safeStock

  const delSpare = p => {
    if (!window.confirm(`确定删除备件「${p.name} (${p.code})」？`)) return
    run(() => bizDel(`/equip/assets/spares/${p.id}?force=1`), '备件已删除').then(r => r && reload())
  }

  const openLowPurchase = () => {
    const lowItems = (s?.lowList && s.lowList.length ? s.lowList : (d?.list || []).filter(isLow))
    if (!lowItems.length) return window.alert('当前筛选范围内暂无低于安全库存的备件')
    setBuySpares(lowItems)
  }

  return <>
    {s && <div className="biz-stats">
      <Stat k="备件品类" v={s.kinds} />
      <Stat k="库存金额" v={fmtN(s.value, 0)} unit="元" />
      <Stat k="低于安全库存" v={s.low} color={s.low ? '#dc2626' : '#16a34a'} onClick={() => pick({ low: low ? '' : '1' })} />
      <Stat k="零库存" v={s.zero} color={s.zero ? '#dc2626' : undefined} />
      <Stat k="近 30 天入库" v={s.in30} unit="笔" />
      <Stat k="近 30 天领用" v={s.out30} unit="笔" />
    </div>}
    <SpareWarning stats={!sts.loading && !sts.error ? s : null} plantId={plantId}
      onFilter={() => pick({ low: '1', category: '', deviceCat: '', kw: '' })}
      onToPurchase={canPurchase ? openLowPurchase : null} />
    <Card flush title="备品备件台账" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={category} onChange={v => pick({ category: v })} all="全部类别" options={(s?.byCategory || []).map(x => x.category).filter(Boolean)} />
      {deviceCat && <Btn sm onClick={() => pick({ deviceCat: '' })}>适用设备：{deviceCat} ×</Btn>}
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编码/名称/规格" />
      <Btn kind={low ? 'pri' : undefined} onClick={() => pick({ low: low ? '' : '1' })}>只看预警</Btn>
      {canPurchase && s?.low > 0 && <Btn onClick={openLowPurchase}>低库存一键转请购</Btn>}
      <Btn icon="file" onClick={() => setCsvOpen(true)}>导入 / 导出</Btn>
      {canEditSpare && <Btn kind="pri" icon="plus" onClick={() => setEditSpare({})}>新增备件</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} rowClass={p => isLow(p) && 'biz-row-over'} columns={[
          { k: 'code', t: '编码' },
          { k: 'name', t: '名称', r: p => <>{isLow(p) && <Tag c="red">{p.stock <= 0 ? '缺货' : '预警'}</Tag>} {p.name}</> },
          { k: 'spec', t: '规格' }, { k: 'category', t: '类别' }, { k: 'deviceCat', t: '适用设备' },
          { k: 'plant', t: '厂站', r: p => pn[p.plantId] || '--' },
          { k: 'stock', t: '库存', num: true, r: p => <span className={isLow(p) ? 'biz-over' : ''}>{fmtN(p.stock)} {p.unit}</span> },
          { k: 'safeStock', t: '安全库存', num: true, r: p => `${fmtN(p.safeStock)} ${p.unit}` },
          { k: 'price', t: '单价', num: true, r: p => yuan(p.price) }, { k: 'location', t: '库位' },
          { k: 'supplier', t: '供应商' }, { k: 'leadDays', t: '采购周期', num: true, r: p => p.leadDays ? `${p.leadDays} 天` : '--' },
          { k: 'op', t: '操作', r: p => <span style={{ display: 'flex', gap: 4 }}>
            <Btn sm kind="link" onClick={() => setFlow(p)}>流水</Btn>
            {can('equip.spare.txn') && <><Btn sm kind="link" onClick={() => setTxn({ p, kind: 'in' })}>入库</Btn>
              <Btn sm kind="link" disabled={p.stock <= 0} onClick={() => setTxn({ p, kind: 'out' })}>领用</Btn></>}
            {canPurchase && isLow(p) && <Btn sm kind="link" onClick={() => setBuySpares([p])}>转请购</Btn>}
            {canEditSpare && <Btn sm kind="link" onClick={() => setEditSpare(p)}>编辑</Btn>}
            {canDeleteSpare && <Btn sm kind="link" disabled={busy} onClick={() => delSpare(p)}>删除</Btn>}
          </span> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {txn && <SpareTxnDlg {...txn} onClose={() => setTxn(null)} onDone={() => { setTxn(null); reload() }} />}
    {flow && <SpareFlow p={flow} onClose={() => setFlow(null)} />}
    {editSpare && <SpareEditModal spare={editSpare} onClose={() => setEditSpare(null)} onDone={() => { setEditSpare(null); reload() }} />}
    {csvOpen && <AssetCsvModal defaultType="spare" plantId={plantId} onClose={() => setCsvOpen(false)} onDone={reload} />}
    {buySpares && <SpareToPurchaseModal spares={buySpares} plantId={plantId} onClose={() => setBuySpares(null)} onDone={() => reload()} />}
  </>
}

function SpareTxnDlg({ p, kind, onClose, onDone }) {
  const [f, setF] = useState({ qty: '', deviceId: '', remark: '' })
  const [run, busy] = useAct()
  const devs = useLoad(() => kind === 'out' ? biz.get('/equip/ledger', { plantId: p.plantId, size: 200 }) : Promise.resolve(null), [p.id, kind])
  const all = devs.data?.list || []
  const same = all.filter(x => x.category === p.deviceCat)
  const opts = (same.length ? same : all).map(x => ({ v: String(x.id), n: `${x.code} ${x.name}` }))
  const qty = Number(f.qty)
  const submit = () => {
    if (!(qty > 0)) return window.alert('数量须大于 0')
    if (kind === 'out' && qty > p.stock) return window.alert(`领用数量不能超过当前库存 ${p.stock} ${p.unit}`)
    run(() => biz.post(`/equip/spares/${p.id}/txn`, { kind, qty, deviceId: Number(f.deviceId || 0), remark: f.remark.trim() }), kind === 'in' ? '入库已登记' : '领用已登记')
      .then(r => r && onDone())
  }
  return <Modal title={`${kind === 'in' ? '备件入库' : '备件领用'}：${p.name}`} width={480} onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>确定</Btn></>}>
    <div className="biz-alert">当前库存 {fmtN(p.stock)} {p.unit}，安全库存 {fmtN(p.safeStock)} {p.unit}</div>
    <div className="biz-form biz-one">
      <Field label={`数量（${p.unit}）`} req><Input type="number" min="0" value={f.qty} onChange={v => setF(x => ({ ...x, qty: v }))} /></Field>
      {kind === 'out' && <Field label="领用设备" hint={same.length ? `仅列出「${p.deviceCat}」类设备` : '本厂站设备'}>
        <Select value={f.deviceId} onChange={v => setF(x => ({ ...x, deviceId: v }))} all="不关联设备" options={opts} /></Field>}
      <Field label={kind === 'in' ? '来源说明' : '领用说明'}><Input value={f.remark} maxLength={200} onChange={v => setF(x => ({ ...x, remark: v }))} /></Field>
      {qty > 0 && <div className="biz-muted">变动后库存：{fmtN(kind === 'in' ? p.stock + qty : p.stock - qty)} {p.unit}</div>}
    </div>
  </Modal>
}

function SpareFlow({ p, onClose }) {
  const st = useLoad(() => biz.get(`/equip/spares/${p.id}/txns`), [p.id])
  return <Drawer title={`出入库流水：${p.name}（${p.code}）`} width={720} onClose={onClose}>
    {!st.data ? <Loading st={st} /> : <>
      <div className="biz-muted" style={{ marginBottom: 8 }}>最近 100 条</div>
      <Table rows={st.data.list} empty="暂无出入库记录" columns={[
        { k: 'ts', t: '时间', r: x => fmtT(x.ts) },
        { k: 'kind', t: '类型', r: x => x.kind === 'in' ? <Tag c="green">入库</Tag> : <Tag c="orange">领用</Tag> },
        { k: 'qty', t: '数量', num: true, r: x => `${fmtN(x.qty)} ${p.unit}` },
        { k: 'deviceId', t: '领用设备', r: x => x.deviceId ? `#${x.deviceId}` : '--' },
        { k: 'operator', t: '经办人' }, { k: 'remark', t: '说明' },
      ]} />
    </>}
  </Drawer>
}

// ---------------------------------------------------------------- 巡检计划
const recColor = { done: ['已完成', 'green'], abnormal: ['有异常', 'red'], missed: ['逾期 / 漏检', 'orange'], doing: ['进行中', 'blue'] }
const recordStatus = s => s === 'overdue' ? 'missed' : s
const recTag = s => { const [n, c] = recColor[s] || [s, 'gray']; return <Tag c={c}>{n}</Tag> }

function Inspect() {
  const [qs, setQs] = useQS()
  const status = recordStatus(qs('status')), planId = qs('planId')
  const tab = qs('tab') === 'records' || (!qs('tab') && (status || planId)) ? 'records' : 'plans', plantId = qs('plantId')
  const recordsRef = useRef(null)
  const sts = useLoad(() => biz.get('/equip/inspect/stats', { plantId, days: 14 }), [plantId])
  const s = sts.data
  useEffect(() => {
    if (tab !== 'records') return
    recordsRef.current?.scrollIntoView({ block: 'start' })
    recordsRef.current?.focus({ preventScroll: true })
  }, [tab, plantId, status, planId, sts.loading])
  const chart = s?.byDay?.length ? light({
    tooltip: { trigger: 'axis' }, legend: { data: ['完成', '异常', '漏检', '进行中'] },
    xAxis: { type: 'category', data: s.byDay.map(x => String(x.date).slice(5)) }, yAxis: { type: 'value', minInterval: 1 },
    series: [['完成', 'done', '#52c41a'], ['异常', 'abnormal', '#f5222d'], ['漏检', 'missed', '#faad14'], ['进行中', 'doing', '#1677ff']]
      .map(([name, k, color]) => ({ name, type: 'bar', stack: 'a', barMaxWidth: 22, itemStyle: { color }, data: s.byDay.map(x => x[k] || 0) })),
  }) : null
  return <>
    {s && <div className="biz-stats">
      <Stat k="巡检计划" v={s.plans} unit={`个 · 启用 ${s.enabled ?? '--'}`} onClick={() => setQs({ tab: 'plans', status: '', planId: '' })} />
      <Stat k={`近 ${s.days} 天应检`} v={s.total} unit="次" />
      <Stat k="完成率" v={fmtN(s.rate, 1)} unit="%" color={s.rate < 90 ? '#d97706' : '#16a34a'} />
      <Stat k="逾期 / 漏检" v={s.missed} color={s.missed ? '#d97706' : undefined} onClick={() => setQs({ tab: 'records', status: 'missed', planId: '' })} />
      <Stat k="发现异常" v={s.abnormal} unit={`次 · 问题 ${s.issues ?? 0} 项`} color={s.abnormal ? '#dc2626' : undefined} onClick={() => setQs({ tab: 'records', status: 'abnormal' })} />
      <Stat k="异常未转工单" v={s.unhandled} color={s.unhandled ? '#dc2626' : '#16a34a'} onClick={() => setQs({ tab: 'records', status: 'abnormal' })} />
    </div>}
    <Tabs value={tab} onChange={k => setQs({ tab: k, status: '', planId: '' })} items={[{ k: 'plans', n: '巡检计划' }, { k: 'records', n: '执行记录', c: s?.unhandled }]} />
    {tab === 'records' ? <div ref={recordsRef} tabIndex={-1} aria-label="巡检执行记录" style={{ scrollMarginTop: 'calc(var(--biz-top, 56px) + 16px)' }}>
      <Records key={[plantId, status, planId].join('|')} onChanged={sts.reload} />
    </div> : <Plans onChanged={sts.reload} />}
    {chart && <Card title={`近 ${s.days} 天巡检执行`}><div className="biz-chart" style={{ height: 220 }}><Chart option={chart} /></div></Card>}
  </>
}

function Plans({ onChanged }) {
  const { can } = useBiz()
  const pn = usePlantName()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const st = useLoad(() => biz.get('/equip/inspect/plans', { plantId }), [plantId])
  const [run, busy] = useAct()
  const toggle = p => {
    const to = p.status === 'enabled' ? 'paused' : 'enabled'
    if (to === 'paused' && !window.confirm(`暂停「${p.name}」后将不再按周期生成巡检任务，确定？`)) return
    run(() => biz.post(`/equip/inspect/plans/${p.id}/status`, { status: to }), to === 'paused' ? '计划已暂停' : '计划已启用').then(r => r && (st.reload(), onChanged()))
  }
  const rows = (st.data || []).map(x => ({ ...x.plan, count14: x.count14, missed14: x.missed14, abnormal14: x.abnormal14, rate14: x.rate14 }))
  return <Card flush title="巡检计划" ext={<PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />}>
    {!st.data ? <Loading st={st} /> : <Table rows={rows} rowClass={p => p.status !== 'enabled' && 'biz-muted'} columns={[
      { k: 'code', t: '编号' }, { k: 'name', t: '计划名称' }, { k: 'kind', t: '类型' },
      { k: 'plant', t: '厂站', r: p => pn[p.plantId] || '--' },
      { k: 'route', t: '巡检路线', r: p => <span title={p.items}>{p.route}</span> },
      { k: 'cycle', t: '周期' }, { k: 'points', t: '点位', num: true }, { k: 'team', t: '班组' }, { k: 'owner', t: '负责人' },
      { k: 'count14', t: '近 14 天', num: true, r: p => <a onClick={() => setQs({ tab: 'records', planId: p.id, status: '' })}>{p.count14} 次</a> },
      { k: 'rate14', t: '完成率', num: true, r: p => <span className={p.rate14 < 90 ? 'biz-over' : ''}>{fmtN(p.rate14, 1)}%</span> },
      { k: 'abn', t: '漏检/异常', num: true, r: p => `${p.missed14 || 0} / ${p.abnormal14 || 0}` },
      { k: 'nextAt', t: '下次', r: p => p.status === 'enabled' ? fmtT(p.nextAt) : '--' },
      { k: 'status', t: '状态', r: p => p.status === 'enabled' ? <Tag c="green">启用</Tag> : <Tag c="gray">已暂停</Tag> },
      { k: 'op', t: '操作', r: p => can('equip.inspect.edit') && <Btn sm kind={p.status === 'enabled' ? 'link' : 'link'} disabled={busy} onClick={() => toggle(p)}>{p.status === 'enabled' ? '暂停' : '启用'}</Btn> },
    ]} />}
  </Card>
}

function Records({ onChanged }) {
  const { can } = useBiz()
  const nav = useNavigate()
  const pn = usePlantName()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), status = recordStatus(qs('status')), planId = qs('planId')
  const [page, setPage] = useState(1)
  const st = useLoad(() => biz.get('/equip/inspect/records', { plantId, planId, status, page, size: 20 }), [plantId, planId, status, page])
  const [run, busy] = useAct()
  const d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const toWO = r => window.confirm(`将「${r.planName}」${fmtT(r.startAt)} 的巡检异常转为维修工单？`) &&
    run(() => biz.post(`/equip/inspect/records/${r.id}/workorder`)).then(w => {
      if (!w) return
      st.reload(); onChanged()
      if (w.id && window.confirm(`已生成工单 ${w.code || ''}，是否前往工单中心查看？`)) nav(`/biz/order/workorders?id=${w.id}`)
    })
  return <Card flush title="巡检执行记录" ext={<>
    <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
    <Select value={status} onChange={v => pick({ status: v })} all="全部结果" options={Object.entries(recColor).map(([v, [n]]) => ({ v, n }))} />
    {status && <Btn sm onClick={() => pick({ status: '' })}>清除结果筛选 ×</Btn>}
    {planId && <Btn sm onClick={() => pick({ planId: '' })}>清除计划筛选 ×</Btn>}
  </>}>
    {status === 'missed' && <div role="status" className="biz-alert biz-warn" style={{ margin: 12 }}>已定位逾期 / 漏检巡检记录；匹配项已高亮，可切换厂站或清除结果筛选查看其他记录。</div>}
    {st.loading || !d ? <Loading st={st} /> : st.error ? <div className="biz-alert biz-err">加载失败：{st.error}</div> : <>
      <Table rows={d.list} empty={status === 'missed' ? '当前筛选范围暂无逾期 / 漏检记录' : '暂无符合条件的巡检记录'} rowClass={r => (recordStatus(r.status) === 'missed' || (r.status === 'abnormal' && !r.workOrderId)) && 'biz-row-over'} columns={[
        { k: 'startAt', t: '开始时间', r: r => fmtT(r.startAt) }, { k: 'planName', t: '巡检计划' },
        { k: 'plant', t: '厂站', r: r => pn[r.plantId] || '--' }, { k: 'executor', t: '执行人' },
        { k: 'checked', t: '已检/点位', num: true, r: r => `${r.checked} / ${r.points}` },
        { k: 'abnormal', t: '异常项', num: true, r: r => r.abnormal ? <span className="biz-over">{r.abnormal}</span> : 0 },
        { k: 'status', t: '结果', r: r => recTag(recordStatus(r.status)) },
        { k: 'findings', t: '发现问题', r: r => r.findings || '--' },
        { k: 'wo', t: '工单', r: r => r.workOrderId
          ? <a onClick={() => nav(`/biz/order/workorders?id=${r.workOrderId}`)}>已转工单<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a>
          : r.status === 'abnormal' && can('equip.inspect.towo') ? <Btn sm kind="link" disabled={busy} onClick={() => toWO(r)}>转工单</Btn> : '--' },
      ]} />
      <Pager page={page} size={20} total={d.total} onChange={setPage} />
    </>}
  </Card>
}

// ---------------------------------------------------------------- 设备 BOM 标准库
function Bom() {
  const [qs, setQs] = useQS()
  const cat = qs('cat')
  const st = useLoad(() => biz.get('/equip/bom', { deviceCat: cat }), [cat])
  const d = st.data
  const cats = d?.categories || []
  const items = d?.items || []
  const total = items.reduce((s, x) => s + (x.qty || 0) * (x.price || 0), 0)
  return <div className="biz-grid2" style={{ gridTemplateColumns: 'minmax(320px, 2fr) 3fr' }}>
    <Card flush title="设备类别" ext={<span className="biz-muted">集团级标准库</span>}>
      {!d ? <Loading st={st} /> : <Table rowKey="deviceCat" rows={cats} selected={cat} onRow={c => setQs({ cat: c.deviceCat })} columns={[
        { k: 'deviceCat', t: '设备类别' }, { k: 'items', t: '部件数', num: true },
        { k: 'value', t: '一套金额', num: true, r: c => yuan(c.value) }, { k: 'devices', t: '在用台数', num: true },
      ]} />}
    </Card>
    <Card flush title={cat ? `${cat} · 标准 BOM` : '标准 BOM'} ext={cat && <span className="biz-muted">合计 {yuan(total)}</span>}>
      {!cat ? <div className="biz-empty">在左侧选择设备类别查看部件清单</div> : !d ? <Loading st={st} /> : <>
        <Table rows={items} empty="该类别暂无部件" columns={[
          { k: 'partName', t: '部件' }, { k: 'spec', t: '规格' }, { k: 'partCat', t: '部件类别' },
          { k: 'qty', t: '用量', num: true, r: x => `${fmtN(x.qty)} ${x.unit || ''}` },
          { k: 'lifeHours', t: '更换周期', num: true, r: x => x.lifeHours ? `${fmtN(x.lifeHours, 0)} h` : '按状态更换' },
          { k: 'price', t: '单价', num: true, r: x => yuan(x.price) },
          { k: 'amt', t: '小计', num: true, r: x => yuan((x.qty || 0) * (x.price || 0)) },
        ]} />
        {d.method && <div className="biz-muted" style={{ padding: '8px 12px' }}>{d.method}</div>}
      </>}
    </Card>
  </div>
}
