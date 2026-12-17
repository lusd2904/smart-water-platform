import React, { useState } from 'react'
import { http } from '../../../api'
import { useLoad, Card, Table, Drawer, Tag, Btn, Loading } from '../kit'

const destinations = [
  { label: '工艺单元', path: '/wwtp/twin' },
  { label: '河湖点位', path: '/hydro/levee' },
  { label: '排口点位', path: '/drainage/outfall' },
]

export default function P5Video() {
  const r = useLoad(() => http.get('/p5/iot/video'), [])
  const [selectedCode, setSelectedCode] = useState(null)
  const [group, setGroup] = useState('全部')
  const d = r.data
  const sel = (d?.items || []).find(x => x.code === selectedCode)
  const rows = (d?.items || []).filter(x => group === '全部' || x.group === group)
  return <>
    <Card title="GB/T 28181 视频通道目录" sub="保留目录原始通道编码，点击查看诊断" ext={<><span className="biz-muted">在线 {d?.online ?? '--'} / 应接 {d?.expected ?? '--'} · {d?.caliber || '演示口径，非考核'}</span><Btn sm icon="refresh" loading={r.loading} onClick={r.reload}>刷新目录</Btn></>}>
      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginBottom: 10, alignItems: 'center' }}>
        <span className="biz-muted">目录 {d?.registeredGBChannels ?? d?.items?.length ?? 0} 条 · {d?.expectedBasis || '应接数按摄像点类设备统计'}</span>
        <span style={{ flex: 1 }} />{['全部', '排口', '易涝', '厂区', '农污'].map(x =>
          <button type="button" key={x} className={'biz-tab' + (group === x ? ' biz-on' : '')} onClick={() => setGroup(x)}>{x}</button>)}
      </div>
      {r.error && <div role="alert" style={{ color: '#b45309', marginBottom: 8 }}>目录状态更新失败：{r.error}；已有状态可能过期，请重新检查。</div>}
      {!d ? <Loading st={r} /> : <Table rows={rows} maxH={320} rowKey="code" onRow={x => setSelectedCode(x.code)} empty="当前视角无 GB/T 28181 通道"
        columns={[
          { k: 'group', t: '分组' },
          { k: 'name', t: '通道名称', r: x => <span className="iot-cell-clip" title={x.name}>{x.name}</span> },
          { k: 'code', t: 'GB/T 28181 通道编码', r: x => <code className="iot-cell-clip" title={x.code}>{x.code}</code> },
          { k: 'plantName', t: '厂站', r: x => x.plantName || x.plantId || '--' },
          { k: 'online', t: '状态', r: x => <Tag c={x.online ? 'green' : 'red'}>{x.online ? '在线' : '离线'}</Tag> },
          { k: 'simulation', t: '画面', r: x => x.simulation || '只读模拟画面' },
        ]} />}
    </Card>
    {sel && <Drawer title={`通道诊断 · ${sel.name}`} onClose={() => setSelectedCode(null)}>
      {r.error && <div role="alert" style={{ color: '#b45309', marginBottom: 10 }}>目录刷新失败，当前为上次状态：{r.error}</div>}
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 12 }}><Tag c={sel.online ? 'green' : 'red'}>{sel.online ? '在线' : '离线'}</Tag><span className="biz-muted">{sel.group} · 厂站 {sel.plantName || sel.plantId || '--'}</span></div>
      <Card title="通道编码"><code style={{ overflowWrap: 'anywhere' }}>{sel.code}</code><p className="biz-muted">{d?.standard || 'GB/T 28181'} · {d?.playback || '只读模拟画面，不连接视频流'}</p></Card>
      {!sel.online && <Card title="离线重连排查" style={{ marginTop: 12 }}>
        <ol style={{ margin: 0, paddingLeft: 20, lineHeight: 1.8 }}><li>核对设备供电、网络连通和最后心跳。</li><li>核对 SIP 服务器地址、端口、设备 ID 与注册密码。</li><li>确认注册有效后刷新目录；仍离线时检查网关日志与传输链路。</li></ol>
        <p className="biz-muted">接口未提供注册失败原因或重连结果；以下为排查建议，需运维在网关侧恢复连接。</p>
        <Btn sm icon="refresh" loading={r.loading} style={{ marginTop: 10 }} onClick={r.reload}>重新检查目录状态</Btn>
        <a className="biz-btn biz-sm" style={{ marginLeft: 8 }} href={'/biz/iot/device?code=' + encodeURIComponent(sel.code)}>设备心跳与报文 →</a>
      </Card>}
      <Card title="工艺单元 / 河湖点位联动入口" style={{ marginTop: 12 }}>
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>{destinations.map(x => <a key={x.path} className="biz-btn biz-sm" href={x.path}>{x.label}驾驶舱 →</a>)}</div>
        <p className="biz-muted">当前目录未提供单元或河湖点位绑定 ID，入口进入对应驾驶舱；请按通道所属厂站选择目标，暂不定位具体点位。</p>
      </Card>
      <div style={{ height: 220, marginTop: 12, display: 'grid', placeItems: 'center', background: '#0b1b2c', color: '#9ac7e8', borderRadius: 8 }}>只读模拟画面占位 · 不连接摄像头实时流</div>
    </Drawer>}
  </>
}
