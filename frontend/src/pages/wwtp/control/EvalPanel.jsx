import React, { useEffect, useState } from 'react'
import { fmt, DataTable } from '../../../components/ui'
import { HudKv } from '../../../components/hud'
import { wapi } from '../shared/wapi'
import { Loading, Empty } from '../shared/hud'

// X29 控制效果评估。节电节药为演示口径，采纳仍只写控制日志。
export default function EvalPanel({ pid }) {
  const [d, setD] = useState(null)
  useEffect(() => {
    if (!pid) return
    setD(null)
    wapi.controlEval(pid).then(setD).catch(() => setD(false))
  }, [pid])
  if (d === null) return <Loading text="汇总近 14 天控制效果…" />
  if (!d) return <Empty text="效果评估加载失败" />
  if (d.empty || !(d.summary?.logCount > 0)) return <Empty text={d.message || '暂无真实控制采纳/调整日志，无法评估前后效果'} />
  const s = d.summary || {}
  return <div className="ww-scroll">
    <div className="ck-note">{s.caliberNote}</div>
    <HudKv cols={3} items={[
      { k: '采纳率', v: s.adoptRate, unit: '%', n: 1 },
      { k: '跟随率', v: s.avgFollowRate, unit: '%', n: 1 },
      { k: '节电', v: s.savedPowerKwh, unit: 'kWh', n: 0 },
      { k: '节药 PAC', v: s.savedPacKg, unit: 'kg', n: 1 },
      { k: '节碳源', v: s.savedCarbonKg, unit: 'kg', n: 1 },
      { k: '减泥', v: s.savedSludgeT, unit: 't', n: 1 },
    ]} />
    <DataTable rows={d.byLoop || []} rowKey="loop" columns={[
      { k: 'name', t: '回路' },
      { k: 'followRate', t: '跟随%', r: x => <span className="num">{fmt(x.followRate, 1)}</span> },
      { k: 'mae', t: 'MAE', r: x => <span className="num">{fmt(x.mae, 3)}</span> },
      { k: 'savePct', t: '节省%', r: x => <span className="num">{fmt(x.savePct, 1)}</span> },
    ]} />
    <div className="ck-note">保护限：{(d.protections || []).map(p => `${p.name} ${p.lo}–${p.hi}${p.unit}`).join('；')}。超限只记日志，不向 PLC 下发。</div>
  </div>
}
