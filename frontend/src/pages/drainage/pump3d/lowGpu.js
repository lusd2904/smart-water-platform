import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'

export function sceneMaterials(source, lowGpu) {
  if (!lowGpu) return source
  return Object.fromEntries(Object.entries(source).map(([key, material]) => {
    if (!material?.isMeshStandardMaterial && !material?.isMeshPhysicalMaterial) return [key, material]
    const copy = new THREE.MeshLambertMaterial({
      color: material.color, emissive: material.emissive, emissiveIntensity: material.emissiveIntensity,
      map: material.map, emissiveMap: material.emissiveMap, alphaMap: material.alphaMap,
      vertexColors: material.vertexColors, transparent: material.transparent, opacity: material.opacity,
      depthWrite: material.depthWrite, side: material.side, blending: material.blending, fog: material.fog,
      toneMapped: material.toneMapped, flatShading: material.flatShading, wireframe: material.wireframe,
    })
    copy.userData = { ...material.userData }
    return [key, copy]
  }))
}

export function sceneLamp(color, lowGpu) {
  const options = { color, emissive: color, emissiveIntensity: 1.2, roughness: .3, transparent: true, opacity: .95 }
  return lowGpu ? new THREE.MeshLambertMaterial(options) : new THREE.MeshStandardMaterial(options)
}

export function sceneSignalTower(group, x, y, z, h, materials) {
  const pole = new THREE.Mesh(new THREE.CylinderGeometry(.012, .012, h, 8), materials.metal)
  pole.position.set(x, y + h / 2, z); pole.castShadow = true; group.add(pole)
  const lamps = {}
  for (const [key, color] of [['green', P.run], ['yellow', P.idle], ['red', P.fault], ['blue', P.maint]]) {
    const material = materials.lampOff.clone()
    const lamp = new THREE.Mesh(new THREE.CylinderGeometry(.03, .03, .055 * .92, 16), material)
    lamp.position.set(x, y + h + .055 * (Object.keys(lamps).length + .5), z)
    lamp.userData.lampColor = color; group.add(lamp); lamps[key] = lamp
  }
  const cap = new THREE.Mesh(new THREE.CylinderGeometry(.026, .03, .02, 16), materials.darkGray)
  cap.position.set(x, y + h + .055 * 4 + .01, z); group.add(cap)
  return lamps
}
