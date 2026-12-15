import * as THREE from 'three'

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

export function sceneMaterial(options, lowGpu) {
  return lowGpu ? new THREE.MeshLambertMaterial(options) : new THREE.MeshStandardMaterial(options)
}
