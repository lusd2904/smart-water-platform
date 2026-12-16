import SceneIntroButton from '../../../components/twin3d/intro/SceneIntroButton.jsx'
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects, ModelBreakdownTrigger } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { buildEmergencyPumpTruck } from '../../../components/twin3d/assets/pumpTruck.js'
import { FLOOD_LEVELS, floodLevel, floodWaterY, underpassRainBand, underpassRainIntensity } from './floodSceneEffects.js'
import './flood3d.css'

const box = (pb, w, h, d, x, y, z, mat) => pb.box(w, h, d, x, y, z, mat)
const makeTexture = (text, color = '#fbbf24') => {
  const c = document.createElement('canvas'); c.width = 768; c.height = 192
  const g = c.getContext('2d'); g.fillStyle = '#10243c'; g.fillRect(0, 0, c.width, c.height)
  g.strokeStyle = color; g.lineWidth = 8; g.strokeRect(5, 5, c.width - 10, c.height - 10)
  g.fillStyle = color; g.font = 'bold 88px sans-serif'; g.textAlign = 'center'; g.textBaseline = 'middle'; g.fillText(text, c.width / 2, c.height / 2)
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; return t
}
function addBillboard(root, text, position, size, color) {
  const texture = makeTexture(text, color), material = new THREE.MeshBasicMaterial({ map: texture, side: THREE.DoubleSide })
  const mesh = new THREE.Mesh(new THREE.PlaneGeometry(...size), material); mesh.position.set(...position); root.add(mesh); return mesh
}
function buildRoadTasks(engine, fx) {
  const root = engine.root, lowGpu = engine.lowGpu
  return [
    { name: '道路桥面与立交主体', build: () => {
      const pb = new PartBuilder()
      box(pb, 48, .35, 29, 0, -.35, 0, M.concreteDark)
      for (const direction of [-1, 1]) for (let segment = 0; segment < 4; segment++) {
        const x = direction * (segment * 5.5 + 2.75), slope = direction * .055
        const road = new THREE.Mesh(new THREE.BoxGeometry(5.58, .28, 18), M.asphalt)
        road.position.set(x, -.18 + Math.abs(x) * .055, 0); road.rotation.z = Math.atan(slope); root.add(road)
      }
      // Markings follow both descending approaches into the low point.
      for (const direction of [-1, 1]) {
        for (let index = 0; index < 7; index++) {
          const x = direction * (7.5 + index * 2.15), y = -.015 + Math.abs(x) * .055
          box(pb, 1.18, .035, .13, x, y, 0, M.white)
        }
        for (let arrowIndex = 0; arrowIndex < 3; arrowIndex++) {
          const x = direction * (14.5 + arrowIndex * 3.1), y = -.005 + Math.abs(x) * .055
          const arrow = new THREE.Mesh(new THREE.ConeGeometry(.38, 1.55, 3), M.white)
          arrow.rotation.set(Math.PI / 2, direction * Math.PI / 2, 0); arrow.position.set(x, y, direction * 4.3); root.add(arrow)
        }
      }
      for (const x of [-16, -14.8, 14.8, 16]) box(pb, .34, .07, 17.6, x, -.015 + Math.abs(x) * .055, 0, M.yellow)
      box(pb, 44, .2, 2.2, 0, .02, -10.1, M.concreteLight); box(pb, 44, .2, 2.2, 0, .02, 10.1, M.concreteLight)
      for (const side of [-1, 1]) {
        box(pb, 46, 2.7, .9, 0, 1.15, side * 9.55, M.concrete)
        box(pb, 46, .22, 1.15, 0, 2.62, side * 9.55, M.concreteTop)
        for (let x = -22; x <= 22; x += 2) {
          box(pb, .96, .55, .06, x, .22, side * 9.08, M.brick)
          box(pb, .96, .55, .06, x + 1, .8, side * 9.08, M.concreteDark)
        }
      }
      for (let z = -6.8; z <= 6.81; z += 4.5) for (let x = -20; x <= 20; x += 4.2) box(pb, 2.1, .035, .12, x, .12, z, M.white)
      for (const z of [-8.95, 8.95]) { box(pb, 44, .24, .22, 0, .1, z, M.yellow); for (let x = -21; x <= 21; x += 2) pb.cyl(.055, .82, x, .52, z, M.steel, 12) }
      for (const x of [-19, -10, 0, 10, 19]) { box(pb, 2.3, .1, .8, x, .14, -8.1, M.graphite); box(pb, 2.1, .07, .62, x, .24, -8.1, M.grating); for (let i = -5; i <= 5; i++) box(pb, .035, .03, .6, x + i * .17, .3, -8.1, M.steel) }
      // 横截沟：full-width trench drain at the low point, with a recessed channel and removable grate bars.
      const crossDrain = new PartBuilder()
      crossDrain.boxC(.96, .36, 17.4, 0, -.18, 0, M.graphite)
      crossDrain.boxC(.16, .08, 17.6, -.52, .15, 0, M.steel); crossDrain.boxC(.16, .08, 17.6, .52, .15, 0, M.steel)
      crossDrain.boxC(1.2, .12, .18, 0, .08, -8.7, M.concreteTop); crossDrain.boxC(1.2, .12, .18, 0, .08, 8.7, M.concreteTop)
      crossDrain.build(root)
      const grateBars = new THREE.InstancedMesh(new THREE.BoxGeometry(.82, .045, .05), M.grating, lowGpu ? 18 : 34), grateDummy = new THREE.Object3D()
      for (let i = 0; i < grateBars.count; i++) { grateDummy.position.set(0, .13, -8.25 + i * 16.5 / (grateBars.count - 1)); grateDummy.updateMatrix(); grateBars.setMatrixAt(i, grateDummy.matrix) }
      grateBars.instanceMatrix.needsUpdate = true; grateBars.castShadow = !lowGpu; root.add(grateBars)
      for (const side of [-1, 1]) { pb.boxC(54, 3.6, 10, 0, .85, side * 15.6, M.sludgeCake); pb.boxC(54, .28, 10.1, 0, 2.72, side * 15.6, M.grass); pb.boxC(50, .22, 3.4, 0, 2.65, side * 10.9, M.grass, side * -.19); pb.boxC(46, .7, .45, 0, .62, side * 8.7, M.concreteLight); pb.boxC(46, .12, .62, 0, 1.03, side * 8.7, M.white) }
      for (const x of [-4.8, 4.8]) pb.boxC(2.8, 1.3, 42, x, 7.65, 0, M.concrete)
      // The flyover crosses the depressed roadway at a right angle along the Z axis.
      box(pb, 15, .65, 42, 0, 8.15, 0, M.concreteLight); box(pb, 10.8, .18, 42, 0, 8.58, 0, M.asphalt)
      for (const x of [-5.9, -3.9, -1.95, 0, 1.95, 3.9, 5.9]) box(pb, .42, .52, 41.5, x, 7.57, 0, M.concreteDark)
      for (const x of [-7.5, 7.5]) { box(pb, .28, .72, 42, x, 8.78, 0, M.white); box(pb, .2, .18, 42, x, 9.22, 0, M.steel) }
      for (const x of [-7.15, 7.15]) {
        box(pb, .12, 1.65, 41.2, x, 10.05, 0, M.steel)
        for (let z = -19.5; z <= 19.5; z += 1.3) box(pb, .07, 1.46, .055, x, 10.05, z, M.graphite)
        box(pb, .2, .12, 41.2, x, 10.88, 0, M.concreteTop)
      }
      for (const x of [-4.1, -1.35, 1.35, 4.1]) for (let z = -19; z < 19; z += 4.4) box(pb, .1, .035, 2.1, x, 8.7, z, M.white)
      for (const z of [-12, 12]) {
        for (const x of [-4.8, 4.8]) pb.cyl(.82, 7.5, x, 4.15, z, M.concrete, 24)
        box(pb, 12, .38, 2.4, 0, 7.25, z, M.concreteDark)
      }
      for (const z of [-18, -12, -6, 0, 6, 12, 18]) for (const x of [-7.5, 7.5]) { box(pb, .16, .72, .2, x, 8.83, z, M.yellow); box(pb, .13, .11, .13, x, 9.24, z, M.white) }
      for (const z of [-18, -9, 0, 9, 18]) { pb.cyl(.09, 3.4, -6.3, 10.35, z, M.steel, 12); box(pb, .12, .12, .8, -6.3, 12.1, z, M.steel); const lamp = new THREE.Mesh(new THREE.SphereGeometry(.16, 12, 8), new THREE.MeshStandardMaterial({ color: 0xffdf9a, emissive: 0xffbb55, emissiveIntensity: .55 })); lamp.position.set(-6.3, 12, z + .3); root.add(lamp); fx.lamps.push(lamp) }
      for (const x of [-13, 13]) { box(pb, .36, 5.1, .36, x, .55, -11.8, M.steel); box(pb, .65, .18, .65, x, .55, -11.8, M.graphite) }
      box(pb, 26.4, .42, .42, 0, 5.35, -11.8, M.steel)
      for (let x = -12.4; x <= 12.4; x += 1.15) { pb.boxC(.32, .52, .5, x, 5.35, -11.8, Math.round((x + 13) / 1.15) % 2 ? M.graphite : M.yellow, 0, 0, .38) }
      // Guide channels and anchor plates remain visible while the removable flood boards are stowed.
      for (const direction of [-1, 1]) {
        const x = direction * 21.5, surfaceY = -.18 + Math.abs(x) * .055 + .14
        for (const z of [-8.62, 8.62]) {
          pb.boxC(.16, 1.28, .18, x, surfaceY + .64, z, M.steel)
          pb.boxC(.2, 1.02, .045, x + direction * .1, surfaceY + .64, z, M.graphite)
          pb.boxC(.42, .09, .42, x, surfaceY + .045, z, M.concreteTop)
        }
      }
      const barrierGroup = new THREE.Group(), barrierParts = new PartBuilder()
      for (const direction of [-1, 1]) {
        const x = direction * 21.5, surfaceY = -.18 + Math.abs(x) * .055 + .14
        for (let level = 0; level < 3; level++) {
          const y = surfaceY + .19 + level * .36
          barrierParts.boxC(.15, .34, 16.8, x, y, 0, M.orange)
          for (let stripe = 0; stripe < 12; stripe++) barrierParts.boxC(.17, .25, .12, x + direction * .09, y, -7.7 + stripe * 1.4, M.yellow)
        }
        for (const z of [-8.25, 8.25]) for (let level = 0; level < 3; level++) barrierParts.cyl(.07, .34, x, surfaceY + .19 + level * .36, z, M.chrome, lowGpu ? 6 : 8)
      }
      barrierParts.build(barrierGroup); barrierGroup.visible = false; root.add(barrierGroup); fx.floodBarriers = barrierGroup
      // A boxed LED warning board sits above the clearance marker on the gantry.
      const warningCase = new PartBuilder()
      warningCase.boxC(8.7, 1.52, .34, 0, 6.55, -11.83, M.graphite)
      warningCase.boxC(8.38, 1.2, .08, 0, 6.55, -11.62, M.screen)
      warningCase.boxC(8.85, .08, .4, 0, 5.78, -11.8, M.yellow)
      warningCase.boxC(.12, .48, .12, -3.9, 5.96, -11.8, M.steel); warningCase.boxC(.12, .48, .12, 3.9, 5.96, -11.8, M.steel)
      warningCase.boxC(3.9, .78, .28, 0, 4.55, -11.82, M.graphite)
      warningCase.build(root)
      addBillboard(root, '限高 4.5m', [0, 4.55, -11.52], [3.5, .62], '#fbbf24')
      for (const x of [-1.7, 1.7]) pb.boxC(.08, .2, .08, x, 5.04, -11.78, M.steel)
      const stage = new THREE.Group(); pb.build(stage); root.add(stage); return stage
    } },
    { name: '水尺、排水管与检查井', build: () => {
      fx.message = addBillboard(root, '积水 0cm 正常通行', [0, 6.55, -11.5], [8.2, 1.1], '#34d399')
      const ruler = new PartBuilder(); ruler.boxC(.28, 4.7, .3, -20.5, 2.5, 0, M.graphite); ruler.box(.75, .1, .75, -20.5, .24, 0, M.steel)
      for (let cm = 0; cm <= 100; cm += 5) { const material = cm >= 27 ? M.red : cm >= 15 ? M.yellow : M.white; ruler.boxC(cm % 10 ? .4 : .75, .035, .08, -20.1, floodWaterY(cm), .2, material) }
      ruler.build(root)
      addBillboard(root, '电子水尺', [-20.15, 5.5, .2], [2.8, .6], '#7dd3fc')
      fx.rulerLabel = addBillboard(root, '0 cm', [-20.15, 4.85, .2], [2.8, .6], '#34d399')
      fx.rulerLabel.userData.materialMutable = true
      fx.thresholdMarkers = FLOOD_LEVELS.map(({ cm, label, color }) => {
        const marker = new THREE.Mesh(new THREE.BoxGeometry(1.05, .07, .12), new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: .08 }))
        marker.position.set(-20.05, floodWaterY(cm), .28); marker.userData.materialMutable = true; root.add(marker)
        addBillboard(root, cm + ' cm ' + label, [-17.7, floodWaterY(cm) + .12, .23], [3.3, .5], color)
        return { cm, marker }
      })
      fx.rulerCursor = new THREE.Mesh(new THREE.BoxGeometry(1.25, .055, .15), new THREE.MeshBasicMaterial({ color: 0xe6faff }))
      fx.rulerCursor.position.set(-20.05, floodWaterY(0), .4); root.add(fx.rulerCursor)
      for (const [cm, color, text] of [[15, '#fbbf24', '15cm 关注'], [27, '#ef4444', '27cm 封道'], [45, '#60a5fa', '45cm 高危']]) addBillboard(root, text, [-18.1, floodWaterY(cm) + .08, .22], [2.1, .42], color)
      fx.pipe = WaterEffects.createFlowPipe([[-20, .5, -8.1], [-12, .42, -8.1], [-8, .35, -6], [-4, .32, -6]], { radius: .23, color: P.steelDark, arrowColor: P.cyan, speed: .28 }); root.add(fx.pipe.mesh)
      const manhole = new PartBuilder(); manhole.cyl(.72, .09, -4.5, .35, -7.9, M.graphite, 32); manhole.cyl(.58, .035, -4.5, .42, -7.9, M.steel, 32); manhole.build(root)
      const bolts = new PartBuilder()
      for (let i = 0; i < 12; i++) { const a = i * Math.PI / 6; bolts.cyl(.045, .035, -4.5 + Math.cos(a) * .49, .45, -7.9 + Math.sin(a) * .49, M.chrome, 8) }
      bolts.build(root)
      fx.beacon = WaterEffects.createBeaconRing({ radius: 2.3, height: 12, color: P.fault }); fx.beacon.group.position.set(-4.5, .1, -7.9); root.add(fx.beacon.group); return null
    } },
    { name: '固定式集水泵井与泵房', build: () => {
      const fixed = new PartBuilder()
      // Open wet well at the curb exposes the paired submersible pumps and guide pipes.
      fixed.boxC(1.42, .12, 1.32, 2.1, .2, 8.25, M.concreteDark)
      fixed.boxC(.16, .68, 1.32, 1.47, .56, 8.25, M.concrete); fixed.boxC(.16, .68, 1.32, 2.73, .56, 8.25, M.concrete)
      fixed.boxC(1.42, .68, .16, 2.1, .56, 7.67, M.concrete); fixed.boxC(1.42, .68, .16, 2.1, .56, 8.83, M.concrete)
      fixed.boxC(1.66, .12, 1.56, 2.1, .94, 8.25, M.concreteTop)
      fixed.boxC(.7, .055, 1.05, 2.1, 1.03, 8.25, M.grating)
      for (const x of [1.82, 2.38]) {
        fixed.cyl(.16, .38, x, .48, 8.25, M.motorBlue, lowGpu ? 8 : 12)
        fixed.cyl(.075, .78, x, .82, 8.25, M.pipeBlue, lowGpu ? 8 : 12)
        fixed.cyl(.13, .08, x, .7, 8.25, M.steel, lowGpu ? 8 : 12)
      }
      fixed.box(4.9, .2, 4.8, 1, 2.66, 14.15, M.concreteDark)
      fixed.box(4.25, 2.62, 4.15, 1, 2.86, 14.15, M.concreteLight)
      fixed.boxC(4.55, .2, 4.5, 1, 5.57, 14.15, M.roofLight)
      fixed.boxC(1.18, 2.05, .08, 1, 3.91, 12.04, M.graphite)
      fixed.boxC(1.02, 1.87, .045, 1, 3.91, 11.98, M.steelBlue)
      fixed.boxC(.06, .28, .04, 1.42, 3.88, 11.94, M.chrome)
      fixed.boxC(.94, .7, .08, 2.25, 3.58, 12.03, M.graphite)
      const louverCount = lowGpu ? 5 : 9, louvers = new THREE.InstancedMesh(new THREE.BoxGeometry(.76, .045, .04), M.steel, louverCount), louverDummy = new THREE.Object3D()
      for (let i = 0; i < louvers.count; i++) { louverDummy.position.set(2.25, 3.3 + i * .075, 11.96); louverDummy.rotation.x = -.2; louverDummy.updateMatrix(); louvers.setMatrixAt(i, louverDummy.matrix) }
      louvers.instanceMatrix.needsUpdate = true; root.add(louvers)
      fixed.boxC(1.9, .08, .08, 1.75, 4.6, 12.0, M.concreteTop)
      fixed.cyl(.2, 1.25, 2.65, 6.28, 14.75, M.steel, lowGpu ? 8 : 12)
      fixed.cyl(.26, .1, 2.65, 6.3, 14.75, M.concreteDark, lowGpu ? 8 : 12)
      // A discharge riser links the pit to the pump room; flanges mark service joints.
      fixed.cyl(.16, 3.35, 2.1, 1.42, 10.0, M.pipeBlue, lowGpu ? 8 : 12, Math.PI / 2)
      fixed.cyl(.16, 2.3, 2.1, 2.35, 11.72, M.pipeBlue, lowGpu ? 8 : 12)
      for (const z of [8.55, 11.45]) fixed.cyl(.23, .12, 2.1, 1.42, z, M.steel, lowGpu ? 8 : 12, Math.PI / 2)
      fixed.build(root)
      addBillboard(root, '固定排水泵房', [1, 5.05, 11.96], [2.8, .42], '#7dd3fc')
      return null
    } },
    { name: '应急泵车与抽排软管', build: () => {
      fx.pumpTruck = buildEmergencyPumpTruck({ lowGpu: engine.lowGpu, position: [13, 0, 5] }); root.add(fx.pumpTruck)
      const crane = new PartBuilder()
      crane.cyl(.38, .3, 12.1, 2.73, 5, M.steel, 20)
      crane.boxC(1.7, .2, .22, 12.35, 3.18, 5, M.orange, 0, 0, -.24)
      crane.cyl(.16, .3, 13.15, 3.38, 5, M.chrome, 16)
      crane.boxC(1.35, .16, .18, 13.68, 3.58, 5, M.yellow, 0, 0, .08)
      crane.cyl(.055, .95, 14.3, 3.13, 5, M.steel, 12)
      crane.cyl(.2, .12, 14.3, 2.65, 5, M.graphite, 16)
      crane.boxC(.32, .13, .16, 12.72, 2.96, 5, M.chrome, 0, 0, .48)
      crane.build(root)
      fx.beaconLamp = new THREE.Mesh(new THREE.SphereGeometry(.25, 16, 12), new THREE.MeshStandardMaterial({ color: P.heat, emissive: P.heat, emissiveIntensity: 1.6 })); fx.beaconLamp.position.set(14.6, 3.55, 5); root.add(fx.beaconLamp)
      fx.beaconLamp.userData.materialMutable = true
      fx.beacons = [fx.beaconLamp]
      fx.hose = WaterEffects.createFlowPipe([[3, .42, -4], [5, .45, 2], [8, .9, 5], [11, 1.3, 5.9]], { radius: .16, color: P.orange, arrowColor: P.yellow, speed: .55 }); root.add(fx.hose.mesh)
      fx.discharge = WaterEffects.createFlowPipe([[11.5, 1.3, 4], [17, 1.8, 2], [20, 2.6, -3], [22, 3.2, -8]], { radius: .14, color: P.blue, arrowColor: P.cyan, speed: .65 }); root.add(fx.discharge.mesh)
      const ends = new PartBuilder(); ends.cyl(.38, .25, 3, .4, -4, M.grating, 16); ends.box(1.4, .15, 1.8, 20, .25, -9.2, M.grating); ends.build(root)
      addBillboard(root, '积水吸入 → 泵车', [7, 2.3, 6.4], [4.5, .65], '#fbbf24')
      addBillboard(root, '泵车 → 路侧排水', [18.4, 2.1, -7.8], [4.5, .65], '#7dd3fc')
      fx.spray = WaterEffects.createSprayJet({ count: engine.lowGpu ? 36 : 120, origin: [22, 3.2, -8], dir: [.1, .25, -1], spread: .18, speed: 3.2, width: 1.05, color: P.effluentHi }); root.add(fx.spray.points); return null
    } },
    { name: '积水水面与气象效果', build: () => {
      fx.water = WaterEffects.createWaterSurface({ width: 44, depth: 15.5, color: P.clarified, opacity: .72, segX: lowGpu ? 28 : 44, segZ: lowGpu ? 16 : 24, waveAmp: .065 }); fx.water.mesh.position.set(0, floodWaterY(0), 0); root.add(fx.water.mesh)
      fx.weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [110, 110], height: 38, count: engine.lowGpu ? 120 : 360 }); fx.weather?.group?.removeFromParent(); if (fx.weather?.group) root.add(fx.weather.group)
      let lastMessage = ''
      fx.setMessage = state => { if (state === lastMessage) return; lastMessage = state; const [text, color] = state === 'danger' ? ['积水 >27cm 禁止通行！', '#ff3333'] : state === 'watch' ? ['积水 15cm 请谨慎通行', '#fbbf24'] : ['积水 0cm 正常通行', '#34d399']; const t = makeTexture(text, color); fx.message.material.map.dispose(); fx.message.material.map = t; fx.message.material.needsUpdate = true }
      return null
    } },
  ]
}

const views = { all: { label: '立交全景', position: new THREE.Vector3(30, 24, 34), target: new THREE.Vector3(0, 2.2, 0) }, underpass: { label: '桥洞水尺', position: new THREE.Vector3(-25, 7, 13), target: new THREE.Vector3(-18.4, 2.7, 0) }, pump: { label: '应急抽排', position: new THREE.Vector3(26, 12, 17), target: new THREE.Vector3(12, 1.5, 0) } }

export default function UnderpassFlood3D({ point, depthCm = 0, rainMmH = 0, manhole, onClose }) {
  const engineRef = useRef(null), fxRef = useRef(null), loaderRef = useRef(null), [sceneReady, setSceneReady] = useState(false), [view, setView] = useState('all'), [depth, setDepth] = useState(Math.max(0, Math.min(100, +depthCm || 0))), [night, setNight] = useState(false), [explodeOpen, setExplodeOpen] = useState(false)
  const storm = useStormSim({ scope: 'flood', rainMmH }), stormRain = Number(storm?.state?.rainMmH ?? storm?.rainMmH ?? storm?.rain ?? rainMmH) || 0
  const simulatedDepth = Math.min(100, Math.max(depth, Number(storm?.hydraulics?.flood?.underpassDepthCm) || 0)), state = floodLevel(simulatedDepth)
  const pumpPower = simulatedDepth > 8 ? Math.min(1, .45 + simulatedDepth / 160 + stormRain / 180) : 0
  const rainBand = underpassRainBand(stormRain)
  const engineOpts = useMemo(() => ({ background: 0x0b1f38, shadowRadius: 52 }), [])
  const onEngineReady = useCallback(engine => {
    engineRef.current = engine; setSceneReady(false); const fx = fxRef.current = { lamps: [] }
    loaderRef.current = engine.mountProgressive(buildRoadTasks(engine, fx), { onePerFrame: true, onDone: () => setSceneReady(true) })
  }, [])
  useEffect(() => setDepth(Math.max(0, Math.min(100, +depthCm || 0))), [depthCm])
  useEffect(() => {
    const onTheme = event => setNight(event.detail?.theme === 'night' || event.detail?.mode === 'night' || event.detail === 'night')
    window.addEventListener('sw:twin3d-theme', onTheme); return () => window.removeEventListener('sw:twin3d-theme', onTheme)
  }, [])
  useEffect(() => {
    const engine = engineRef.current; if (!engine) return
    const background = night ? 0x040b16 : 0x0b1f38
    engine.scene.background?.set(background); engine.renderer.setClearColor(background, 1)
    if (engine.sun) engine.sun.intensity = night ? .28 : 1.65
    engine.scene.traverse(object => { if (object.isHemisphereLight) object.intensity = night ? .35 : 1.2 })
    for (const lamp of fxRef.current?.lamps || []) lamp.material.emissiveIntensity = night ? 1.8 : .55
  }, [night, sceneReady])
  useEffect(() => {
    const engine = engineRef.current, fx = fxRef.current
    if (!sceneReady || !engine || !fx?.water) return
    const color = state === 'danger' ? '#ef4444' : state === 'watch' ? '#fbbf24' : '#34d399'
    fx.water.mesh.visible = simulatedDepth > 0
    fx.water.mesh.position.y = floodWaterY(simulatedDepth)
    fx.water.mesh.material.color.setHex(state === 'danger' ? P.fault : P.clarified)
    fx.water.mesh.material.opacity = .58 + simulatedDepth / 320
    fx.setMessage(state)
    const readout = Math.round(simulatedDepth) + ' cm'
    if (fx.readout !== readout || fx.readoutState !== state) {
      fx.readout = readout; fx.readoutState = state; fx.rulerLabel.material.map.dispose()
      fx.rulerLabel.material.map = makeTexture(readout, color); fx.rulerLabel.material.needsUpdate = true
    }
    fx.rulerCursor.position.y = floodWaterY(simulatedDepth)
    const alert = !!manhole?.warnAhead || simulatedDepth >= 15 || rainBand >= 4
    if (fx.floodBarriers) fx.floodBarriers.visible = !!manhole?.warnAhead || simulatedDepth >= 27 || rainBand >= 5
    fx.beacon.group.visible = alert
    fx.hose.mesh.material.emissiveIntensity = pumpPower ? .4 + pumpPower : .03
    fx.discharge.mesh.material.emissiveIntensity = pumpPower ? .4 + pumpPower : .03
    const update = (t, dt) => {
      fx.water.update?.(t); fx.pipe.update(simulatedDepth > 0 ? dt : 0)
      fx.hose.update(dt * pumpPower); fx.discharge.update(dt * pumpPower)
      fx.spray.points.visible = pumpPower > 0; fx.spray.update(dt, pumpPower); fx.beacon.update(t, alert)
      for (const { cm, marker } of fx.thresholdMarkers) marker.material.emissiveIntensity = simulatedDepth >= cm ? 1.1 + .45 * Math.sin(t * 5) : .08
      fx.beaconLamp.material.emissiveIntensity = pumpPower ? 1.1 + Math.sin(t * 7) * .7 : .08
      fx.pumpTruck?.userData.animate?.(t, dt); fx.pumpTruck?.userData.setActive?.(pumpPower > 0, pumpPower)
      fx.weather?.update?.(t, dt, underpassRainIntensity(stormRain))
      const sky = night ? 0x040b16 : 0x0b1f38
      engine.scene.background?.set(sky); engine.renderer.setClearColor(sky, 1)
    }
    update(engine.t, 0); engine.setTick(update)
  }, [sceneReady, simulatedDepth, state, pumpPower, stormRain, rainBand, manhole?.warnAhead, night])
  useEffect(() => { const engine = engineRef.current; if (engine) engine.goView(view); else if (view !== 'all') setView('all') }, [view])
  useEffect(() => () => { loaderRef.current?.cancel?.(); fxRef.current?.weather?.dispose?.(); engineRef.current?.dispose?.(); loaderRef.current = null; fxRef.current = null; engineRef.current = null }, [])
  return <section className="f3d-shell underpass-f3d"><TwinCanvas className="f3d-twin-canvas" engineOpts={engineOpts} views={views} activeView={view} onView={setView} introScene="underpass" explodeScene="underpass" explodeOpen={explodeOpen} onExplodeOpenChange={setExplodeOpen} onEngineReady={onEngineReady}/><header className="f3d-head"><div><span className="f3d-kicker">URBAN FLOOD RESPONSE · 3D SCENE</span><h2>{point?.name || '下凹式立交内涝实景'}</h2><p>{point?.plant || '城市排水防汛'} · {point?.pumpName || '应急移动排涝泵车'} · {stormRain} mm/h</p></div><button className="f3d-close" onClick={onClose}>×</button></header><nav className="f3d-viewbar"><SceneIntroButton scene="underpass" />{Object.entries(views).map(([key, item]) => <button key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{item.label}</button>)}<ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(v => !v)} /></nav><aside className={'f3d-card f3d-flood-card ' + state}><span>实时积水深度</span><strong>{Math.round(simulatedDepth)}<small> cm</small></strong><b>{state === 'danger' ? '禁止通行 · 红色警戒' : state === 'watch' ? '关注水位' : '正常通行'}</b><div className="f3d-gauges"><i style={{ height: 4, marginLeft: simulatedDepth + '%' }}/></div>{(manhole?.warnAhead || simulatedDepth >= 27) && <em>窨井预警 · 井口涌水</em>}<em>{pumpPower > 0 ? '泵车抽排 · ' + Math.round(pumpPower * 100) + '% 功率（推演）' : '泵车待命 · 无积水'}</em></aside><div className="f3d-dock"><footer className="f3d-simbar"><label htmlFor="flood-depth">本地积水演进推演 <b>{depth} cm</b></label><input id="flood-depth" type="range" min="0" max="100" value={depth} onChange={e => setDepth(+e.target.value)}/><div><span>0 cm</span><span>15 警示</span><span>27 封道</span><span>50 高危</span><span>100 cm</span></div></footer><div className="f3d-storm-control"><StormSimBar scope="flood"/><small>晴天 / 小雨 / 中雨 / 大雨 / 暴雨 / 特大暴雨 · 本地抽排推演</small></div></div><div className="f3d-legend"><i className="watch"/>15 cm 警示线 <i className="close"/>27 cm 封道线 <i className="danger"/>88 cm 极危线</div></section>
}
