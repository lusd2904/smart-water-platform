import React from 'react'
import { biz, useLoad, Card, Table, Tag, Btn } from './kit'

const show = v => v == null || v === '' ? '--' : v
export default function HydroModelThreeLinesOps() {
  const forecast = useLoad(() => biz.get('/t60-hydro-model/three-line-runs'), [])
  const xaj = useLoad(() => biz.get('/t60-hydro-model/xaj-scenarios'), [])
  const termite = useLoad(() => biz.get('/t60-hydro-model/termite-hazards'), [])
  const reload = () => { forecast.reload(); xaj.reload(); termite.reload() }
  return <div>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">水利模型与小水库安全</h2><div className="biz-page-s">三道防线雨洪预报、新安江与溃坝推演、小水库白蚁隐患巡查</div></div><span className="biz-sp"/><Btn sm icon="refresh" onClick={reload}>刷新</Btn></div>
    <Card title="三道防线雨洪预报" sub="低覆盖率预报自动降级，拦截确定性预警发布"><Table loading={forecast.loading} rows={forecast.data?.list || []} columns={[{k:'name',t:'预报名称'},{k:'radarCoverage',t:'雷达覆盖率',r:r=>show(r.radarCoverage)},{k:'rainGaugeOnline',t:'雨量站在线率',r:r=>show(r.rainGaugeOnline)},{k:'hydroQc',t:'水文质控率',r:r=>show(r.hydroQc)},{k:'runoffMm',t:'径流深（毫米）',r:r=>show(r.runoffMm)},{k:'status',t:'状态',r:r=><Tag c={r.status==='degraded'?'orange':'green'}>{r.status==='degraded'?'降级':'可用'}</Tag>}]}/></Card>
    <Card title="新安江与溃坝推演" sub="未经专家复核审签，不得作为撤离依据"><Table loading={xaj.loading} rows={xaj.data?.list || []} columns={[{k:'name',t:'场景'},{k:'peakM3s',t:'洪峰流量（立方米/秒）',r:r=>show(r.peakM3s)},{k:'volumeM3',t:'洪量（立方米）',r:r=>show(r.volumeM3)},{k:'inundationKm2',t:'预估淹没面积（平方公里）',r:r=>show(r.inundationKm2)},{k:'population',t:'影响人口',r:r=>show(r.population)},{k:'reviewed',t:'专家复核',r:r=>r.reviewed?'已审签':'待审签'}]}/></Card>
    <Card title="小水库白蚁隐患巡查" sub="高风险隐患派单并复查后方可销号"><Table loading={termite.loading} rows={termite.data?.list || []} columns={[{k:'damSection',t:'坝段'},{k:'antTrail',t:'蚁路与危害描述'},{k:'riskLevel',t:'风险等级'},{k:'owner',t:'责任人'},{k:'dispatched',t:'派单',r:r=>r.dispatched?'已派单':'待派单'},{k:'rechecked',t:'复查',r:r=>r.rechecked?'已复查':'待复查'}]}/></Card>
  </div>
}
