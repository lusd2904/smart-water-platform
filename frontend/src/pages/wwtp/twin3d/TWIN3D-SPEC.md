# 污水厂三维孪生 · 设备/构筑物模型规范（模型组使用）

目标质量参照用户提供的 demo（/workspace/work/erp3d/erp-3d-demo，three.js 精细设备建模，截图 /workspace/work/erp3d/s2.png）：
“起码做成 demo 这样”——不能是方块堆砌，要一眼认出是什么构筑物/设备。建模前先上网查真实设备/构筑物照片与资料（web_search / image_search，例如“回转式格栅除污机”“周边传动刮吸泥机 二沉池”“AAO 生物池 微孔曝气 走道板”“磁悬浮鼓风机”“叠螺/离心脱水机 污泥脱水机房”“紫外消毒 明渠 模块”“V型滤池/深床滤池 反冲洗”），把参考写进 meta.refs。
参考 demo 的写法：/workspace/work/erp3d/erp-3d-demo/src/three/（smt.js、backend.js、devices/*.js 都是很好的精细建模范例）。

## 文件位置与接口
- 每个模型一个文件：/workspace/work/sw/code/sw-platform/frontend/src/pages/wwtp/twin3d/models/<type>.js，只写你分到的文件，不改别人的，不改 core/。
- 共享库（只读）：`../core/materials.js`（M 材质库，含水务材质 concrete/water/waterClear/waterMixed/sludge/railing/grating/pipeBlue/pipeGreen/motorBlue/wallPanel/roof/uvGlow/membrane 等，需要新材质在自己文件里建）、`../core/builder.js`（PartBuilder 合并网格、roundedBoxGeo、textTexture）、`../core/common.js`（signalTower、applyLamps、statusRing、setRingStatus、feet、vents、estop、handle）。样例：models/_sample.js。
```js
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../core/builder.js'
export const meta = { type: '<type>', name: '中文名', refs: ['参考资料链接'], size: { w, d, h } }   // 米
export function build(opts = {}) {   // opts = { id, name, status: 'run'|'idle'|'fault'|'maint', code, scale? }
  const group = new THREE.Group(); group.name = opts.id || meta.type
  // 静态结构用 PartBuilder 合并（池壁、走道、栏杆、管道…）；运动部件单独 Mesh/Group
  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, h + 1, 0)        // 标签挂点（局部坐标）
  group.userData.equip = [ { key: 'blower-1', category: '鼓风机', object: someGroup }, ... ]  // 可点击的主要设备，category 用下表设备类别
  group.userData.animate = (t, dt, status) => { /* status==='run' 时转动/流动；fault 时停转 */ }
  group.userData.setStatus = (status) => { /* 可选：改变指示灯/光环颜色 */ }
  return group
}
```
## 坐标与尺寸
- 单位米，原点在构筑物底面中心，地面 y=0；水流方向 +X（进水在 -X 侧，出水在 +X 侧），检修/操作面朝 +Z。
- 尺寸取中型厂（10 万 m³/d 级）真实量级，但可适度压缩以便一屏展示（下表为建议外包络，允许 ±30%）。
- 网格：合并后每个模型 draw call ≤ 60（PartBuilder 按材质合并；运动部件、可点击设备单独）。水面可用半透明平面，水流用贴图 offset 动画或小粒子；曝气气泡用 InstancedMesh 或 Points。
- 不依赖外网资源（不加载外部贴图/模型文件，全部程序化生成；贴图用 canvas 生成）。不能有 console 报错。

## 设备类别（数据库 devices.category，用于 equip[].category 绑定）
格栅机、水泵、螺旋输送机、砂水分离器、吸砂机、鼓风机、搅拌器、刮泥机、吸泥机、加药泵、加药装置、膜组器、紫外模块、离心机、脱水机、储泥仓、风机、阀门、仪表、气体检测、冲洗泵

## 模型清单（type → 内容要点 → 建议外包络 w×d×h）
- bar_screen 粗格栅及进水泵房：进水渠 2–3 道 + 回转式/钢丝绳格栅除污机（齿耙链条运动）、皮带/螺旋输送机+压榨机、渣斗；后接进水泵房（半地下湿井+潜污泵 3–4 台+出水管+电动葫芦/起重梁，泵房上部厂房可做半剖开）≈ 30×18×9
- fine_screen_grit 细格栅及曝气沉砂池：转鼓/阶梯式细格栅 2–3 台 + 曝气沉砂池两格（桥式吸砂机往复行走、曝气气泡）+ 砂水分离器 ≈ 40×14×6
- membrane_screen 膜格栅（MBR 前）：内进流孔板格栅 2–3 台、冲洗、渠道 ≈ 16×8×5
- deodor 除臭系统：生物滤池箱体/化学洗涤塔 + 离心风机 + 玻璃钢风管 + 排气筒 ≈ 20×10×15
- aao_tank AAO 生物池：多廊道矩形池（厌氧/缺氧/好氧分区隔墙），潜水搅拌器（叶轮转动）、好氧区微孔曝气（气泡）、空气总管与支管、内回流泵、走道板+黄色栏杆、出水堰 ≈ 60×36×7
- ifas_tank IFAS/MBBR 生物池：同 AAO 结构，好氧区有悬浮填料（大量小圆柱随水翻滚）+ 拦截筛网 ≈ 56×32×7
- ags_reactor AGS（好氧颗粒污泥）反应池：多格 SBR 式反应池，滗水器、曝气、液位周期变化动画 ≈ 48×30×8
- mbr_tank MBR 膜池：多廊道，膜组器框架（帘式膜片阵列）、产水管与抽吸泵、吹扫气泡、膜清洗加药 ≈ 36×22×6
- blower_house 鼓风机房：厂房（可半透明/剖开屋顶）+ 磁悬浮/单级离心鼓风机 4–6 台 + 空气总管引出 + 控制柜 ≈ 24×12×8
- circular_clarifier 圆形沉淀池（初沉/二沉通用，opts.variant='primary'|'secondary'）：圆池+中心配水筒+周边/中心传动刮吸泥桥（旋转）、出水三角堰槽、浮渣挡板 ≈ 直径 36，h 5
- high_eff_sed 高效沉淀池/磁混凝沉淀池：混合池+絮凝池（搅拌器）+ 斜管/斜板沉淀区 + 刮泥机 + 加药 ≈ 30×16×7
- buffer_tank 缓冲池：矩形池+潜水搅拌+提升泵 ≈ 20×12×5
- deep_bed_filter 深床滤池/反硝化滤池：6–8 格滤池+管廊（反冲洗泵/风机、大量阀门管道）+ 出水渠 ≈ 40×20×7
- uv_channel 紫外消毒：明渠 + 紫外灯管模块组（发紫光）+ 控制柜 + 巴氏计量槽 ≈ 18×6×3
- hypo_disinfect 次氯酸钠消毒：接触池（折流廊道）+ 储罐 + 加药泵撬 ≈ 22×12×5
- sludge_dewater 污泥脱水机房：厂房剖开 + 离心脱水机/带式压滤机 2–3 台 + 螺旋输送机 + 储泥仓（料仓）+ 运泥车位 ≈ 28×16×10
- dosing_house 加药间：PAC/碳源储罐 + 计量泵撬 + 管道 ≈ 16×10×7

## 自测（必须）
1. 启动自己的 vite 开发服务（端口见你的任务）：`cd /workspace/work/sw/code/sw-platform/frontend && npx vite --port <端口> --strictPort > /tmp/vite_<端口>.log 2>&1 &`
2. 预览页：`http://localhost:<端口>/twin-preview.html?type=<type>&view=iso|front|top|side&status=run|fault`
3. 截图：`python3 /workspace/work/sw/shot_model.py <端口> <type> [status]` → /workspace/work/sw/shots/models/<type>-{iso,front,top}.png，打印网格数与 console 错误（必须为 0）。用 read_file 亲自看图，不像就改，直到能一眼认出。
## 交付
回复：每个模型的文件路径、截图路径、参考资料、网格数、动画说明、已知问题。不要改 frontend 其他文件，不要打包上传。
