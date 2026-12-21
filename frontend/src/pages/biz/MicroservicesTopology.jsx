import React, { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { http } from '../../api'
import { Card, Stat, Tag } from './kit'

const show = value => value == null || value === '' ? '--' : value
const STATUS_META = {
  up: ['green', '运行正常'],
  degraded: ['orange', '降级运行'],
  down: ['red', '已离线'],
  unconfigured: ['gray', '单体兼容'],
}
const SERVICE_SECTOR = {
  supply: 'supply',
  cis: 'cis',
  wwtp: 'wwtp',
  drainage: 'drainage',
  hydro: 'hydro',
  rural: 'rural',
  'eam-scm': 'eam',
  'hse-env': 'hse',
  'finance-proj': 'finance',
  dataplatform: 'platform',
}
export default function MicroservicesTopology() {
  const [topology, setTopology] = useState(null), [error, setError] = useState('')
  const [path, setPath] = useState('/api/supply/overview'), [resolved, setResolved] = useState(null), [resolveError, setResolveError] = useState('')
  useEffect(() => {
    let alive = true
    const load = () => http.get('/biz/system/microservices').then(data => { if (alive) { setTopology(data); setError('') } }).catch(err => { if (alive) setError(err.message || '拓扑信息读取失败') })
    load()
    const timer = setInterval(load, 15000)
    return () => { alive = false; clearInterval(timer) }
  }, [])
  useEffect(() => {
    const value = path.trim()
    if (!value.startsWith('/')) { setResolved(null); setResolveError(value ? '路径必须以 / 开头' : '请输入 /api/... 路径'); return undefined }
    let alive = true
    const timer = setTimeout(() => http.get('/biz/system/microservices/resolve', { params: { path: value } }).then(data => { if (alive) { setResolved(data); setResolveError('') } }).catch(err => { if (alive) { setResolved(null); setResolveError(err.message || '路由解析失败') } }), 180)
    return () => { alive = false; clearTimeout(timer) }
  }, [path])
  const services = topology?.services || []
  const online = useMemo(() => services.filter(item => item.ready || item.status === 'up').length, [services])
  const goCount = services.filter(item => String(item.techStack).toLowerCase() === 'go').length
  const rustCount = services.filter(item => String(item.techStack).toLowerCase() === 'rust').length
  const modeName = topology?.mode === 'microservices' ? '微服务集群' : topology?.mode === 'monolith' ? '单体兼容' : '--'
  return <div style={{ display: 'grid', gap: 18, padding: '20px 24px' }}>
    <div><div style={{ color: '#102a43', fontSize: 24, fontWeight: 700 }}>微服务集群实时拓扑监控中心</div><div style={{ color: '#627d98', marginTop: 5 }}>服务目录、网关健康快照与 API 路由归属</div></div>
    {error && <div role="alert" style={{ padding: 12, color: '#9b2c2c', background: '#fff5f5', borderRadius: 8 }}>{error}</div>}
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(180px,1fr))', gap: 12 }}>
      <Stat k="微服务总数" v={topology ? services.length : '--'} icon="grid" /><Stat k="健康在线数" v={topology ? online : '--'} icon="checkCircle" />
      <Stat k="技术栈分布" v={topology ? goCount + ' Go / ' + rustCount + ' Rust' : '--'} icon="cpu" /><Stat k="当前运行模式" v={modeName} icon="activity" />
    </div>
    {topology?.gatewayStatus && <div style={{ color: '#486581', background: '#f0f7ff', border: '1px solid #d9eaff', borderRadius: 8, padding: '10px 14px' }}>{topology.gatewayStatus}</div>}
    <Card title="API 路由归属在线解析"><div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 12 }}>
      <input aria-label="API 路径" value={path} onChange={event => setPath(event.target.value)} placeholder="/api/..." style={{ minWidth: 260, flex: 1, padding: '10px 12px', border: '1px solid #bcccdc', borderRadius: 7 }} />
      {resolved && <div style={{ color: '#243b53' }}><b>{resolved.name}</b><span style={{ marginLeft: 10 }}>{resolved.id}</span><Tag c="blue">端口 {resolved.defaultPort}</Tag><span style={{ marginLeft: 10 }}>{resolved.matchedPrefix ? '命中明确 API 前缀' : '默认归属'}</span></div>}
      {resolveError && <span role="status" style={{ color: '#9b2c2c' }}>{resolveError}</span>}
    </div></Card>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(300px,1fr))', gap: 14 }}>
      {services.map(service => {
        const [tagColor, tagText] = STATUS_META[service.status] || ['gray', service.status || '--']
        const sectorCode = SERVICE_SECTOR[service.id]
        return <Card key={service.id} title={service.name} ext={<Tag c={service.ready ? 'green' : tagColor}>{tagText}</Tag>}>
          <div style={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 8, color: '#486581', fontSize: 13 }}><code>{service.id}</code><Tag c={String(service.techStack).toLowerCase() === 'rust' ? 'orange' : 'blue'}>{show(service.techStack).toUpperCase()}</Tag><span>默认端口 {show(service.defaultPort)}</span><span>延迟 {service.latencyMs == null ? '--' : service.latencyMs + ' ms'}</span></div>
          <div style={{ marginTop: 12, color: '#334e68', fontSize: 13 }}><b>归属业务菜单组</b><div style={{ marginTop: 5 }}>{(service.menuGroups || []).length ? service.menuGroups.join('、') : '--'}</div></div>
          <div style={{ marginTop: 12, color: '#334e68', fontSize: 13 }}><b>精确 API 前缀</b><div style={{ display: 'flex', flexWrap: 'wrap', gap: 5, marginTop: 6 }}>{(service.prefixes || []).length ? service.prefixes.map(prefix => <code key={prefix} style={{ background: '#f0f4f8', padding: '3px 6px', borderRadius: 4 }}>{prefix}</code>) : '--'}</div></div>
          {sectorCode && <div style={{ marginTop: 12, display: 'flex', justifyContent: 'flex-end' }}><Link to={'/sys/' + sectorCode} style={{ color: '#1769aa', fontSize: 13, fontWeight: 600, textDecoration: 'none', padding: '5px 10px', border: '1px solid #b6d4f0', borderRadius: 6, background: '#f0f7ff' }}>进入独立工作区</Link></div>}
        </Card>
      })}
    </div>
    {topology && services.length === 0 && <div style={{ color: '#627d98' }}>暂无服务目录信息。</div>}
  </div>
}
