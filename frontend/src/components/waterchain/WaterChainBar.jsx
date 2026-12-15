import React, { useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { http } from '../../api'
import './waterchain.css'

const FALLBACK = [
  { key: 'leak', name: '供水漏损与爆管关阀闭环', description: '监测异常、研判漏点、调度关阀、抢修复核。', steps: [{name:'DMA 漏损监测',route:'/supply/leak'},{name:'AI 漏损研判',route:'/ai/ask'},{name:'供水调度关阀',route:'/supply/dispatch'},{name:'抢修工单',route:'/biz/order/workorders'}] },
  { key: 'flood', name: '暴雨内涝厂站网河联排闭环', description: '汇聚雨情水情、预演联排并完成处置复盘。', steps: [{name:'IoT 雨情',route:'/biz/iot/overview'},{name:'内涝预警',route:'/biz/work/alarms'},{name:'AI 洪涝预演',route:'/ai/ask'},{name:'排水调度',route:'/drainage/dispatch'}] },
  { key: 'outfall', name: '排口异常溯源与工单销号闭环', description: '从排口异常逐级溯源，整改办理后核验销号。', steps: [{name:'排口监测',route:'/drainage/outfall'},{name:'异常预警',route:'/biz/work/alarms'},{name:'排口溯源',route:'/drainage/outfall'},{name:'整改工单',route:'/biz/order/workorders'}] },
]
const PHYSICAL = [['source','水利原水与水库','/hydro/reservoir'],['intake','取水与原水干管','/supply/source'],['treatment','净水厂制水','/supply/overview'],['distribution','供水环网与 DMA','/supply/leak'],['drainage','排水管网与泵站','/drainage/network'],['reuse','污水处理、再生与河湖','/cockpit/overview']]
const OPS = [['IoT 采集监测','/biz/iot/overview'],['异常预警汇聚','/biz/work/alarms'],['AI 根因研判与预演','/ai/ask'],['辅助调度','/drainage/dispatch'],['工单办理','/biz/order/workorders'],['复盘与经营考核','/cockpit/benchmark']]

export default function WaterChainBar({ variant = 'portal' }) {
  const [data,setData]=useState(null),[line,setLine]=useState('physical'),go=useNavigate(),loc=useLocation()
  useEffect(()=>{let alive=true;http.get('/t27/chain/topology').then(d=>alive&&setData(d)).catch(()=>alive&&setData(null));return()=>{alive=false}},[])
  const stages=useMemo(()=>data?.physicalStages||[],[data])
  const items=line==='physical'?PHYSICAL.map((x,i)=>({key:x[0],name:x[1],route:x[2],...(stages[i]||{})})):(data?.opsLoop||[]).map((x,i)=>({...x,name:x.name||OPS[i][0],route:x.route||OPS[i][1]}))
  const scenes=data?.scenarios?.length?data.scenarios:FALLBACK
  if(variant==='cockpit') return <section className="wc-cockpit" aria-label="全链路业务导览"><div className="wc-cockpit-head"><b>水循环 · 运营闭环</b><span>{data?'实时聚合':'数据暂不可用'}</span></div><div className="wc-cockpit-steps">{(stages.length?stages:PHYSICAL.map(x=>({key:x[0],name:x[1],route:x[2],count:null}))).map((s,i)=><button key={s.key||i} onClick={()=>s.sampleEntityId?go(s.route+'?entityType='+encodeURIComponent(s.sampleEntityType)+'&entityId='+s.sampleEntityId+'&from='+encodeURIComponent(loc.pathname)):go(s.route)} title={'进入'+s.name}><span>{s.name}</span><strong>{s.count??'—'}</strong></button>)}</div></section>
  return <section className="wc-portal" aria-label="平台全链路导览"><div className="wc-title"><div><small>END-TO-END WATER OPERATIONS</small><h2>全平台业务主线</h2></div><div className="wc-switch"><button className={line==='physical'?'on':''} onClick={()=>setLine('physical')}>物理水循环</button><button className={line==='ops'?'on':''} onClick={()=>setLine('ops')}>运营闭环</button></div></div><div className="wc-flow">{items.map((x,i)=><button key={x.key||i} onClick={()=>go(x.route)}><i>{String(i+1).padStart(2,'0')}</i><b>{x.name}</b><span>{x.count==null?'查看业务':x.count+' '+(x.metricLabel||'项')}</span></button>)}</div><div className="wc-scenarios"><div className="wc-scenario-label"><b>端到端示范链路</b><small>选择一条业务闭环进入演练</small></div>{scenes.map(s=><article key={s.key}><b>{s.name}</b><p>{s.description}</p><div>{(s.steps||[]).slice(0,5).map((step,i)=><button key={s.key+'-'+i} onClick={()=>go(step.route)}>{step.name}<span>›</span></button>)}</div></article>)}</div>{!data&&<p className="wc-empty">链路统计暂不可用，仍可通过业务入口继续浏览。</p>}</section>
}
