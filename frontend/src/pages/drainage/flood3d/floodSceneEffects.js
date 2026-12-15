import * as THREE from 'three'

export const FLOOD_LEVELS = [
  { cm: 15, label: '关注', color: '#fbbf24' },
  { cm: 27, label: '封道', color: '#ef4444' },
  { cm: 50, label: '高危', color: '#ef4444' },
  { cm: 88, label: '极危', color: '#b91c1c' },
]

// 水尺和积水面使用相同的纵向展示比例，警戒线与淹没高度始终对齐。
export const floodWaterY = cm => .1 + THREE.MathUtils.clamp(cm, 0, 100) * .01
export const floodLevel = cm => cm >= 27 ? 'danger' : cm >= 15 ? 'watch' : 'normal'

// Six rainfall bands drive the local underpass surface, runoff, and rain curtain.
export const underpassRainBand = rain => rain <= 0 ? 0 : rain < 5 ? 1 : rain < 15 ? 2 : rain < 30 ? 3 : rain < 60 ? 4 : 5
export const underpassRainIntensity = rain => [0, 0.04, 0.12, 0.3, 0.64, 1][underpassRainBand(rain)]

export function riverFlowState({ backwater = 0, rain = 0, cso = 0, kind, dryFlow = false }) {
  const back = THREE.MathUtils.clamp(backwater, 0, 2.2)
  // 本地推演的顶托阈值；不代表现场拍门已发生失效。
  const backflow = back >= 1.2
  const dryPollution = !!dryFlow && kind !== 'plant' && rain <= .1
  const wetPlume = kind === 'cso' && rain > .1
  const plumeIntensity = backflow ? 0 : wetPlume ? Math.min(2.5, Math.max(.25, cso) + rain / 90) : dryPollution ? .65 : 0
  const outflowIntensity = backflow ? 0 : Math.max(plumeIntensity, kind === 'plant' ? .35 : dryFlow || rain > .1 ? .2 : 0)
  return { back, backflow, dryPollution, plumeIntensity, outflowIntensity }
}

export function createPollutionPlume(root, lowGpu = false) {
  const canvas = document.createElement('canvas'); canvas.width = canvas.height = 64
  const context = canvas.getContext('2d'), gradient = context.createRadialGradient(32, 32, 0, 32, 32, 32)
  gradient.addColorStop(0, 'rgba(255,255,255,.9)'); gradient.addColorStop(.45, 'rgba(255,255,255,.5)'); gradient.addColorStop(1, 'rgba(255,255,255,0)')
  context.fillStyle = gradient; context.fillRect(0, 0, 64, 64)
  const texture = new THREE.CanvasTexture(canvas), geometry = new THREE.PlaneGeometry(2, 2)
  geometry.rotateX(-Math.PI / 2)
  const group = new THREE.Group(); group.name = 'PollutionDiffusion'; group.userData.materialMutable = true; root.add(group)
  const count = lowGpu ? 8 : 18
  const puffs = Array.from({ length: count }, (_, index) => {
    const material = new THREE.MeshBasicMaterial({ map: texture, transparent: true, opacity: 0, depthWrite: false, side: THREE.DoubleSide })
    const mesh = new THREE.Mesh(geometry, material); mesh.renderOrder = 2; group.add(mesh)
    return { mesh, age: index / count, phase: index * 2.4 }
  })
  const source = new THREE.Color(), river = new THREE.Color()
  let strength = 0
  return { group, update(t, dt, { intensity, level, sourceColor, waterColor }) {
    const delta = Math.max(0, Math.min(dt, .1))
    strength += (intensity - strength) * (1 - Math.exp(-delta * 2.8))
    source.setHex(sourceColor); river.setHex(waterColor)
    group.visible = strength > .005
    for (const puff of puffs) {
      puff.age = (puff.age + delta * (.11 + Math.min(1, strength) * .05)) % 1
      const age = puff.age, drift = Math.sin(puff.phase + t * .45) * age
      puff.mesh.position.set(-4 + age * 17, level + .1 + .015 * Math.sin(puff.phase), -4.1 + age * 7 + drift * .7)
      puff.mesh.scale.set(.65 + age * 3.4, 1, .45 + age * 2.25)
      puff.mesh.material.color.copy(source).lerp(river, age * .85)
      puff.mesh.material.opacity = Math.min(1, strength) * .42 * Math.pow(1 - age, 1.7)
    }
  } }
}
