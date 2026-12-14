import React, { useState } from 'react'
import { http } from '../../../api'
import { useLoad, Card, Table, Drawer } from '../kit'

export default function P5Video() {
  const r = useLoad(() => http.get('/p5/iot/video'), [])
  const [sel, setSel] = useState(null)
  const [group, setGroup] = useState('全部')
  const d = r.data
  const rows = (d?.items || []).filter(x => group === '全部' || x.group === group)
  return <>
    <Card title="GB/T 28181 视频通道目录" ext={<span className="biz-muted">在线 {d?.online ?? '--'} / 应接 {d?.expected ?? '--'} · {d?.caliber || '演示口径，非考核'}</span>}>
      <div className="biz-tabs">
        {['全部', '排口', '易涝', '厂区', '农污'].map(x =>
          <button key={x} className={'biz-tab' + (group === x ? ' biz-on' : '')} onClick={() => setGroup(x)}>{x}</button>)}
      </div>
      <Table rows={rows} maxH={320} rowKey="code" onRow={setSel} empty="当前视角无 GB/T 28181 通道"
        columns={[
          { k: 'group', t: '分组' },
          { k: 'name', t: '通道名称' },
          { k: 'code', t: '通道编码' },
          { k: 'online', t: '状态', r: x => x.online ? '在线' : '离线' },
          { k: 'simulation', t: '画面' },
        ]} />
    </Card>
    {sel && <Drawer title={`只读模拟画面 · ${sel.name}`} onClose={() => setSel(null)}>
      <div style={{ height: 300, display: 'grid', placeItems: 'center', background: '#0b1b2c', color: '#9ac7e8', borderRadius: 8 }}>
        只读模拟画面占位 · 不连接摄像头实时流<br />{sel.code}
      </div>
      <p className="biz-muted">GB/T 28181 · {sel.group} · {d?.playback}</p>
    </Drawer>}
  </>
}
