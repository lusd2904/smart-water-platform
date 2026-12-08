// 模型接口样例：每个模型文件导出 meta 与 build(opts)，build 必须直接返回 THREE.Group
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
export const meta = { type: '_sample', name: '样例水池', refs: [], size: { w: 10, d: 6, h: 3 } }
export function build(opts = {}) {
  const g = new THREE.Group(); g.name = opts.id || '_sample'
  const pb = new PartBuilder()
  pb.box(10, 3, 0.3, 0, 0, -2.85, M.concrete); pb.box(10, 3, 0.3, 0, 0, 2.85, M.concrete)
  pb.box(0.3, 3, 6, -4.85, 0, 0, M.concrete); pb.box(0.3, 3, 6, 4.85, 0, 0, M.concrete)
  pb.box(9.4, 0.05, 5.4, 0, 2.5, 0, M.water)
  pb.build(g)
  g.userData.size = meta.size
  g.userData.animate = () => {}
  return g
}
