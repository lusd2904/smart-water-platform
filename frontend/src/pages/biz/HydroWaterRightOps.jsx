import React from 'react'
import { biz, useLoad, Card, Table, Tag, Btn } from './kit'

const show = v => v == null || v === '' ? '--' : v
export default function HydroWaterRightOps() {
  const quotas = useLoad(() => biz.get('/t60-hydro-model/water-quotas'), [])
  const taxes = useLoad(() => biz.get('/t60-hydro-model/tax-assessments'), [])
  const trades = useLoad(() => biz.get('/t60-hydro-model/water-trades'), [])
  const areas = useLoad(() => biz.get('/t60-rural-county/service-areas'), [])
  const outages = useLoad(() => biz.get('/t60-rural-county/outage-cases'), [])
  const reuse = useLoad(() => biz.get('/t60-rural-county/reuse-batches'), [])
  const reload = () => [quotas,taxes,trades,areas,outages,reuse].forEach(x=>x.reload())
  return <div>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">水资源与县域农村供水</h2><div className="biz-page-s">水资源双控与水资源税、水权交易撮合、县域农水统管与资源化</div></div><span className="biz-sp"/><Btn sm icon="refresh" onClick={reload}>刷新</Btn></div>
    <Card title="水资源双控与水资源税" sub="缺少有效表计读数时禁止自动核税"><Table loading={quotas.loading} rows={quotas.data?.list || []} columns={[{k:'name',t:'用水户'},{k:'quotaM3',t:'年度指标（立方米）',r:r=>show(r.quotaM3)},{k:'balanceM3',t:'可用余额（立方米）',r:r=>show(r.balanceM3)},{k:'meterM3',t:'表计读数（立方米）',r:r=>show(r.meterM3)},{k:'meterValid',t:'读数状态',r:r=><Tag c={r.meterValid?'green':'orange'}>{r.meterValid?'有效':'待核验'}</Tag>}]}/><Table loading={taxes.loading} rows={taxes.data?.list || []} columns={[{k:'quotaId',t:'额度编号'},{k:'meterM3',t:'计税水量（立方米）',r:r=>show(r.meterM3)},{k:'taxAmount',t:'核定税额',r:r=>show(r.taxAmount)},{k:'status',t:'状态'}]}/></Card>
    <Card title="水权交易撮合" sub="成交需审批，并在事务内原子划转双方水量余额"><Table loading={trades.loading} rows={trades.data?.list || []} columns={[{k:'fromQuotaId',t:'转让额度'},{k:'toQuotaId',t:'受让额度'},{k:'volumeM3',t:'交易水量（立方米）',r:r=>show(r.volumeM3)},{k:'status',t:'交易状态'},{k:'approved',t:'审批',r:r=>r.approved?'已审批':'待审批'}]}/></Card>
    <Card title="县域农水统管与资源化"><Table loading={areas.loading} rows={areas.data?.list || []} columns={[{k:'county',t:'县域'},{k:'name',t:'统管服务区'},{k:'assets',t:'服务区资产'}]}/><Table loading={outages.loading} rows={outages.data?.list || []} columns={[{k:'areaId',t:'服务区'},{k:'status',t:'停水事件状态'},{k:'restoredAt',t:'恢复供水时间',r:r=>show(r.restoredAt)},{k:'waterQualityOk',t:'末梢水质',r:r=>r.waterQualityOk?'检测合格':'待检测'}]}/><Table loading={reuse.loading} rows={reuse.data?.list || []} columns={[{k:'name',t:'回用批次'},{k:'effluentTest',t:'出水检测'},{k:'useLimitOk',t:'用途限值',r:r=>r.useLimitOk?'合规':'待核验'},{k:'receiverSigned',t:'接收方签收',r:r=>r.receiverSigned?'已签收':'待签收'},{k:'status',t:'状态'}]}/></Card>
  </div>
}
