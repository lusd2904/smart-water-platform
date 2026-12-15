import React, { useEffect, useMemo, useRef, useState } from 'react';
import * as THREE from 'three';
import { TwinEngine, TwinCanvas, WaterEffects } from '../../../components/twin3d';
import { useStormSim } from '../../../components/twin3d/stormSim';
import StormSimBar from '../../../components/twin3d/StormSimBar';
import { createSceneLabels, watchModelFrame } from '../twin3d/sceneLayout.js';
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js';
import './safety3d.css';
const EMPTY_POINTS = Object.freeze([]);
const VIEWS = {
  all: {
    position: new THREE.Vector3(36, 25, 43),
    target: new THREE.Vector3(0, 0, 0),
    label: '工程 X 光全景'
  },
  crest: {
    position: new THREE.Vector3(15, 10, 18),
    target: new THREE.Vector3(0, 3.2, 0),
    label: '坝顶位移区'
  },
  base: {
    position: new THREE.Vector3(12, 5, 15),
    target: new THREE.Vector3(0, .1, 0),
    label: '坝基渗压廊道'
  }
};
const mat = (color, opacity = 1, extra = {}) => new THREE.MeshStandardMaterial({
  color,
  roughness: .62,
  metalness: .08,
  transparent: opacity < 1,
  opacity,
  depthWrite: opacity >= 1,
  side: THREE.DoubleSide,
  ...extra
});
const dispose = objects => {
  const geometries = new Set(), materials = new Set(), textures = new Set();
  for (const object of Array.isArray(objects) ? objects : [objects]) object?.traverse?.(node => {
    if (node.geometry) geometries.add(node.geometry);
    for (const material of [node.material].flat()) if (material) materials.add(material);
  });
  for (const material of materials) { for (const value of Object.values(material)) if (value?.isTexture) textures.add(value); material.dispose() }
  geometries.forEach(geometry => geometry.dispose()); textures.forEach(texture => texture.dispose());
};
const colorFor = p => p?.exceeded ? 0xff554e : 0x49baff;
const escapeHtml = value => String(value ?? '').replace(/[&<>"']/g, char => ({
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;'
})[char]);
function damParts(gate, pressureObjects) {
  const shell = mat(0x9fb6c6, .5), concrete = mat(0x91a7b4, .88), stone = mat(0x455e70), gallery = mat(0x142c3a)
  const cyan = mat(0x42d8e9, .8, { emissive: 0x0b8191, emissiveIntensity: .7 }); shell.userData.shell = true
  const unitBox = new THREE.BoxGeometry(1, 1, 1)
  const boxes = build => () => {
    const group = new THREE.Group(), batches = new Map()
    const box = (sx, sy, sz, x, y, z, material) => {
      let transforms = batches.get(material); if (!transforms) batches.set(material, transforms = [])
      transforms.push([sx, sy, sz, x, y, z])
    }
    build(box, group)
    for (const [material, transforms] of batches) {
      const mesh = new THREE.InstancedMesh(unitBox, material, transforms.length), object = new THREE.Object3D()
      for (let index = 0; index < transforms.length; index++) {
        const [sx, sy, sz, x, y, z] = transforms[index]
        object.position.set(x, y, z); object.scale.set(sx, sy, sz); object.updateMatrix(); mesh.setMatrixAt(index, object.matrix)
      }
      mesh.userData.noPick = true; mesh.userData.shell = material === shell; mesh.castShadow = mesh.receiveShadow = true; group.add(mesh)
    }
    return group
  }
  const tasks = [{ name: '坝体主体首帧', build: boxes((box, group) => {
    box(32, 1.2, 22, 0, -2.6, 0, stone); box(10, 2.4, 24, -11, -1.8, 0, stone); box(10, 2.4, 24, 11, -1.8, 0, stone)
    for (const sign of [-1, 1]) {
      box(8, 1.1, 25, sign * 14, -2.2, 0, stone)
      for (let step = 0; step < 4; step++) box(3.2, .58, 15 - step * 2.2, sign * (8.5 + step * 1.45), -.35 + step * .38, 0, stone)
    }
    if (gate) { for (let i = -2; i <= 2; i++) box(1.9, 6, 9, i * 2.3, 1.2, 0, shell); box(12, .48, 9.4, 0, 4.25, 0, shell) }
    else {
      // Gravity section is extruded along the dam axis: steep upstream face,
      // narrow crest and a battered downstream face ending at the toe.
      const shape = new THREE.Shape([[-4.2, -1.45], [-4.05, 5.3], [-1.7, 5.3], [-1.5, 4.2], [4.9, -1.45]].map(([z, y]) => new THREE.Vector2(z, y)))
      for (const [z, y] of [[-2.5, -.85], [-2.85, 2.3]]) {
        const hole = new THREE.Path(); hole.moveTo(z - .5, y); hole.lineTo(z + .5, y); hole.lineTo(z + .5, y + .6)
        hole.absarc(z, y + .6, .5, 0, Math.PI, false); hole.lineTo(z - .5, y); shape.holes.push(hole)
      }
      for (let i = 0; i < 6; i++) {
        const geometry = new THREE.ExtrudeGeometry(shape, { depth: 2.96, bevelEnabled: false, curveSegments: 12 })
        geometry.rotateY(-Math.PI / 2); geometry.translate(-6.02 + i * 3, 0, 0)
        const body = new THREE.Mesh(geometry, shell); body.name = '重力坝混凝土分缝坝段 ' + (i + 1)
        body.userData.shell = true; body.userData.noPick = true; body.castShadow = body.receiveShadow = true; group.add(body)
      }
      box(18, .18, 2.35, 0, 5.38, -2.9, concrete)
      // Reservoir and tailwater establish the upstream/downstream faces.
      box(34, .18, 9.2, 0, 1.05, -8.8, mat(0x1684ad, .48, { depthWrite: false }))
      box(34, .18, 6.2, 0, -1.08, 8.3, mat(0x1684ad, .5, { depthWrite: false }))
      // Crest roadway, expansion joints and raised parapets.
      box(17, .22, 2.2, 0, 5.48, -2.85, mat(0x354650))
      for (let x = -7.5; x <= 7.5; x += 1.5) box(.05, .025, 1.9, x, 5.61, -2.85, mat(0xe6d18a))
      for (const z of [-4.2, -1.5]) { box(17, .76, .2, 0, 5.88, z, concrete); box(17, .1, .28, 0, 6.31, z, mat(0xd5dfdf)) }
      // Instrument station cabin, glazing, roof coping and access door.
      box(2.5, 1.75, 2.0, 7.3, 6.45, -2.8, concrete)
      box(1.75, .8, .05, 7.3, 6.55, -1.77, mat(0x2b8da6, .8))
      box(2.8, .18, 2.3, 7.3, 7.42, -2.8, mat(0x405b68))
      box(.68, 1.25, .08, 6.5, 6.32, -1.76, mat(0x816d58))
    }
    return group
  }) }, { name: '纵横向检查廊道与交通桥', build: boxes(box => {
    for (const [z, y] of [[-2.5, -.85], [-2.85, 2.3]]) {
      box(18, .1, .9, 0, y + .02, z, gallery)
      box(18, .06, .08, 0, y + .15, z + .36, cyan)
      for (let x = -8; x <= 8; x += 2) box(.16, .07, .16, x, y + 1.03, z, mat(0xf4dca1, 1, { emissive: 0x9a642c, emissiveIntensity: .6 }))
    }
    for (const x of [-6, 0, 6]) {
      box(.8, .12, 4.6, x, -.82, -.5, gallery)
      for (const side of [-1, 1]) box(.06, .07, 4.6, x + side * .32, -.3, -.5, cyan)
    }
    box(5, .22, 1.4, 11.4, -.82, -2.5, concrete)
    for (const z of [-3.13, -1.87]) {
      box(5, .06, .06, 11.4, -.08, z, concrete)
      for (let x = 9.2; x <= 13.8; x += 1.1) box(.06, .7, .06, x, -.43, z, concrete)
    }
  }) }]
  tasks.push({ name: '坝基双排灌浆帷幕', build: boxes(box => {
    const curtain = mat(0x5cadb5, .26, { emissive: 0x14566a, emissiveIntensity: .25, depthWrite: false })
    for (const z of [-3.9, -3.35]) {
      box(18, 3.4, .05, 0, -1.8, z, curtain)
      for (let x = -8; x <= 8; x += 1.4) box(.06, 3.4, .06, x, -1.8, z, cyan)
    }
  }) })
  const pipeGeo = new THREE.CylinderGeometry(.055, .07, 2.25, 10), casingGeo = new THREE.CylinderGeometry(.11, .11, 2.4, 12, 1, true), gaugeGeo = new THREE.TorusGeometry(.13, .025, 8, 16)
  const pipeMats = [mat(0x36d5c7), mat(0xf0bd61)], casingMat = mat(0x9ce4ef, .22), gaugeMat = mat(0xf0bd61)
  for (let start = -5; start <= 5; start += 3) tasks.push({ name: '坝基渗压仪器', build: () => {
    const group = new THREE.Group()
    for (let i = start; i < Math.min(6, start + 3); i++) {
      const x = i * .86, z = i % 2 ? 1.85 : -1.85, pipe = new THREE.Mesh(pipeGeo, pipeMats[i % 2 ? 0 : 1])
      pipe.position.set(x, -1.02, z); pipe.userData.pressure = true; pipe.userData.noPick = true; pressureObjects.push(pipe); group.add(pipe)
      const casing = new THREE.Mesh(casingGeo, casingMat); casing.position.copy(pipe.position); casing.userData.noPick = true; group.add(casing)
      const gauge = new THREE.Mesh(gaugeGeo, gaugeMat); gauge.position.set(x, .23, z); gauge.userData.noPick = true; group.add(gauge)
    }
    return group
  } })
  tasks.push({ name: '渗流场与测压流线', build: () => {
    const group = new THREE.Group(), geometry = new THREE.PlaneGeometry(19, 7.2, 28, 12); geometry.rotateX(-Math.PI / 2)
    const positions = geometry.attributes.position
    for (let i = 0; i < positions.count; i++) positions.setY(i, -.72 + .33 * Math.sin(positions.getX(i) * .33) + .22 * Math.cos(positions.getZ(i) * .7))
    geometry.computeVertexNormals()
    const seep = new THREE.Mesh(geometry, mat(0x3d83e8, .34, { emissive: 0x143d9d, depthWrite: false })); seep.position.set(0, -.7, .35); seep.userData.pressureSurface = true; seep.userData.pressure = true; seep.userData.noPick = true; pressureObjects.push(seep); group.add(seep)
    const curve = new THREE.CatmullRomCurve3([[-6, -.35, -2], [-3, -.55, -.7], [0, -.7, .2], [3, -.94, 1.1], [6, -1.12, 2.1]].map(value => new THREE.Vector3(...value)))
    const flow = new THREE.Mesh(new THREE.TubeGeometry(curve, 48, .045, 8, false), mat(0x60b6ff, 1, { emissive: 0x1577ff, emissiveIntensity: 1.3 })); flow.userData.noPick = true; group.add(flow)
    return group
  } })
  tasks.push({ name: '位移基准点与测量标靶', build: () => {
    const group = new THREE.Group()
    for (const [x, z] of [[-2.5, -2.4], [2.5, -2.4]]) {
      const shaft = new THREE.Mesh(new THREE.CylinderGeometry(.27, .27, 6.4, 16, 1, true), mat(0x72c9de, .15)); shaft.position.set(x, 1.9, z); shaft.userData.noPick = true; group.add(shaft)
      const cord = new THREE.Mesh(new THREE.CylinderGeometry(.025, .025, 6.25, 8), new THREE.MeshBasicMaterial({ color: 0x5affed })); cord.position.set(x, 1.9, z); cord.userData.noPick = true; group.add(cord)
      for (const y of [-1.1, 2.4, 5.0]) { const target = new THREE.Mesh(new THREE.TorusGeometry(.22, .035, 8, 24), mat(0xffdb73, .9)); target.position.set(x, y, z); target.userData.noPick = true; group.add(target) }
    }
    const laser = new THREE.Mesh(new THREE.CylinderGeometry(.025, .025, 10, 8), new THREE.MeshBasicMaterial({ color: 0x4cff81 })); laser.position.set(0, 5.65, -2.75); laser.rotation.z = Math.PI / 2; laser.userData.noPick = true; group.add(laser)
    return group
  } })
  tasks.push({ name: '纵横廊道拱顶与排水帷幕', build: () => {
    const group = new THREE.Group(), builder = new PartBuilder()
    const concreteDetail = mat(0x667c84), drain = mat(0x40b9ef, .92, { emissive: 0x155c8a, emissiveIntensity: .5 })
    for (const [z, y] of [[-2.5, -.85], [-2.85, 2.3]]) {
      for (let x = -8; x <= 8; x += 2) {
        const arch = new THREE.TorusGeometry(.48, .055, 7, 18, Math.PI)
        builder.add(arch, concreteDetail, x, y + .6, z, 0, Math.PI / 2, 0); arch.dispose()
        builder.boxC(.1, .6, .1, x, y + .3, z - .46, concreteDetail)
        builder.boxC(.1, .6, .1, x, y + .3, z + .46, concreteDetail)
      }
      builder.boxC(17, .07, .08, 0, y + .12, z + .38, drain)
      for (let x = -8; x <= 8; x += 1.2) builder.cyl(.035, 1.5, x, y - .1, z, drain, 6)
    }
    for (const x of [-6, 0, 6]) builder.boxC(.08, .08, 4.8, x, -1.4, -.4, drain)
    builder.build(group)
    concreteDetail.dispose(); drain.dispose()
    group.traverse(object => { object.userData.noPick = true })
    return group
  } })
  tasks.push({ name: '多排扬压力孔与坐标仪井', build: () => {
    const group = new THREE.Group(), builder = new PartBuilder()
    const casing = mat(0x9de5ed, .2, { depthWrite: false }), brass = mat(0xf0c76b)
    for (const z of [-2.2, -.7, 1.0]) for (let x = -7.2; x <= 7.3; x += 1.8) {
      const pipe = new THREE.Mesh(new THREE.CylinderGeometry(.05, .06, 2.2, 8), mat(0x398df0, 1, { emissive: 0x153c95, emissiveIntensity: .5 }))
      pipe.position.set(x, -1.15, z); pipe.userData.pressure = true; pipe.userData.noPick = true; pressureObjects.push(pipe); group.add(pipe)
      builder.cyl(.12, 2.35, x, -1.1, z, casing, 10)
      builder.cyl(.18, .08, x, .08, z, brass, 12)
    }
    for (const x of [-4.5, 4.5]) {
      builder.cyl(.26, 6.1, x, 1.8, -2.7, casing, 14)
      builder.cyl(.018, 5.95, x, 1.8, -2.7, brass, 6)
      for (const y of [-.8, 2.2, 4.9]) builder.cyl(.34, .1, x, y, -2.7, concrete, 14)
    }
    builder.build(group)
    casing.dispose(); brass.dispose()
    group.traverse(object => { object.userData.noPick = true })
    return group
  } })
  return tasks
}
function progressiveAdd(engine, tasks, alive, onProgress, onError, onDone, root = engine.root) {
  return engine.mountProgressive(tasks, {
    root, onePerFrame: true,
    onProgress: progress => { onProgress(progress.pct); engine.markActive(500) },
    onError: cause => { if (alive()) onError?.(cause.message || '三维装配失败') },
    onDone,
  })
}
export default function DamSafety3D({
  project,
  safetyPoints = [],
  selectedPointId,
  onPickPoint
}) {
  const engineRef = useRef(null),
    modelRef = useRef(null),
    [view, setView] = useState('all'),
    [opacity, setOpacity] = useState(.5),
    [section, setSection] = useState(false),
    [clip, setClip] = useState(.25),
    [version, setVersion] = useState(0),
    [loadProgress, setLoadProgress] = useState(0),
    [loadError, setLoadError] = useState(''), [bodyReady, setBodyReady] = useState(false);
  const sceneViews = useMemo(() => ({ ...VIEWS }), []);
  const viewRef = useRef(view), hoveredRef = useRef(null);
  viewRef.current = view;
  const storm = useStormSim(),
    stormActive = storm.state.rainMmH > 0;
  const gate = /闸/.test(project?.kind || ''),
    pointSource = Array.isArray(safetyPoints) && safetyPoints.length ? safetyPoints : EMPTY_POINTS,
    points = useMemo(() => pointSource.filter(Boolean), [pointSource]);
  const pickRef = useRef(onPickPoint),
    selectedRef = useRef(selectedPointId),
    stormRef = useRef(storm),
    opacityRef = useRef(opacity), clipRef = useRef(null);
  pickRef.current = onPickPoint;
  selectedRef.current = selectedPointId;
  stormRef.current = storm;
  opacityRef.current = opacity; clipRef.current = section ? clip : null;
  const ready = engine => {
    if (!(engine instanceof TwinEngine)) return;
    engineRef.current = engine;
    setVersion(v => v + 1);
  };
  useEffect(() => {
    const engine = engineRef.current;
    if (!engine || engine.disposed) return;
    let alive = true, useAtmosphere = false, water = null, tailwater = null, atmosphere = null, rain = null, rainObject = null, labels = null, stopFraming = () => {};
    const objects = [], pressureObjects = [], stage = new THREE.Group(), sensors = new THREE.Group(); stage.name = 'dam-safety-stage'; stage.visible = false; sensors.visible = false; engine.root.add(stage); stage.add(sensors)
    const indexed = points.map((pt, i) => ({ pt, i }));
    const baseline = { background: engine.scene.background?.clone(), lights: [] };
    const applyTwinTheme = event => {
      const night = /night|dark/i.test(String(event?.detail?.theme || event?.detail?.mode || event?.detail || engine.getThemeMode?.() || 'day'));
      engine.scene.background = new THREE.Color(night ? 0x040b16 : 0x0b1f38);
      baseline.lights.forEach(([light, intensity]) => { light.intensity = intensity * (night ? .68 : 1.2) });
      engine.markActive(500);
    };
    engine.sun.color.setHex(0xfff0d6); engine.hemi.color.setHex(0xdaf2ff); engine.hemi.groundColor.setHex(0x728367);
    engine.scene.traverse(node => { if (node.isLight) baseline.lights.push([node, node.intensity]) });
    window.addEventListener('sw:twin3d-theme', applyTwinTheme);
    applyTwinTheme();
    sensors.name = 'dam-sensors';
    setLoadProgress(0); setLoadError(''); setBodyReady(false);
    const modelParts = damParts(gate, pressureObjects);
    const poleGeo = new THREE.CylinderGeometry(.055, .1, .62, 10), headGeo = new THREE.SphereGeometry(.17, 14, 10), arrowRodGeo = new THREE.CylinderGeometry(.035, .035, 1, 8), arrowHeadGeo = new THREE.ConeGeometry(.13, .3, 8), arrowMats = new Map(), beaconGeo = new THREE.TorusGeometry(.6, .04, 6, 18), beaconMat = new THREE.MeshBasicMaterial({ color: 0xff514d, transparent: true, opacity: .72, depthWrite: false });
    const arrowMaterial = color => { const key = Number(color) >>> 0; let material = arrowMats.get(key); if (!material) { material = new THREE.MeshLambertMaterial({ color: key }); arrowMats.set(key, material) } return material };

    const tasks = modelParts.map(part => ({ ...part, build: () => { const group = part.build(); objects.push(group); return group } }));
    tasks.push({ name: '库区水面', build: () => {
      water = WaterEffects.createWaterSurface({ width: 18, depth: 12, color: 0x148eb5, opacity: .65, segX: 36, segZ: 26, waveAmp: .1 });
      water.mesh.position.set(0, 2.6, -10.1); water.mesh.userData.noPick = true; return water.mesh;
    } });
    tasks.push({ name: '下游尾水与消能海漫', build: () => {
      tailwater = WaterEffects.createWaterSurface({ width: 18, depth: 10, color: 0x348eaa, opacity: .7, segX: 24, segZ: 16, waveAmp: .045 });
      tailwater.mesh.position.set(0, -.8, 10); tailwater.mesh.userData.noPick = true; return tailwater.mesh;
    } });
    tasks.push({ name: '暴雨粒子与反射氛围', build: () => {
      try { atmosphere = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [24, 18], height: 22, count: engine.lowGpu ? 100 : 360 }) } catch { atmosphere = null }
      useAtmosphere = Boolean(atmosphere?.update);
      rain = useAtmosphere ? atmosphere : WaterEffects.createRainField({ count: engine.lowGpu ? 180 : 480, area: [24, 18], height: 15, color: 0x88d9ff });
      rainObject = atmosphere?.group || atmosphere?.points || rain.points;
      if (rainObject) { rainObject.traverse(o => { o.userData.noPick = true }); stage.add(rainObject) }
      return null;
    } });
    tasks.push({ name: '监测点阵列', build: () => {
      for (const { pt, i } of indexed) {
      const t = indexed.length > 1 ? i / (indexed.length - 1) : .5, k = String(pt.kind || '');
      let x = -5.8 + 11.6 * t, y = 1.5 + i % 3 * .48, z = i % 2 ? 3.4 : -3.4;
      if (k.includes('渗压') || k.includes('扬压力')) [x, y, z] = [-4.8 + 9.6 * t, -.1 + i % 2 * .28, i % 2 ? 1.85 : -1.85];
      else if (k.includes('变形') || k.includes('位移')) [x, y, z] = [-6.2 + 12.4 * t, 5.5, -2.85];
      else if (k.includes('渗流')) [x, y, z] = [6.6 + i % 2 * .25, -.4 + i % 3 * .25, -2.5 + 5 * t];
      const stormPressure = stormActive && /渗压|扬压力/.test(k), c = colorFor(pt), warning = !!pt.exceeded || stormPressure, group = new THREE.Group();
      const coords = pt.position || pt.coordinates;
      if (Array.isArray(coords) && coords.length >= 3 && coords.slice(0, 3).every(v => Number.isFinite(Number(v)))) [x, y, z] = coords.slice(0, 3).map(Number);
      group.position.set(x, y, z); group.userData.__pickMeta = pt;
      const pole = new THREE.Mesh(poleGeo, mat(c, 1, { emissive: c, emissiveIntensity: warning ? 1.6 : .5 }));
      pole.position.y = .31; pole.userData.__pickMeta = pt; group.add(pole);
      const head = new THREE.Mesh(headGeo, new THREE.MeshBasicMaterial({ color: c }));
      head.position.y = .7; head.userData.__pickMeta = pt; group.add(head);
      const rawVector = pt.vector || pt.displacementVector || [pt.dx, pt.dy, pt.dz];
      const vector = Array.isArray(rawVector) && rawVector.length === 3 && rawVector.every(v => Number.isFinite(Number(v))) && rawVector.some(v => Number(v) !== 0) ? new THREE.Vector3(...rawVector.map(Number)).normalize() : new THREE.Vector3(.5, .75, .25).normalize();
      const arrowLength = Math.min(1.8, Math.max(.6, Math.abs(Number(pt.value) || 0) * .05));
      if (!engine.lowGpu) { const dir = new THREE.ArrowHelper(vector, new THREE.Vector3(0, .68, 0), arrowLength, c, .3, .2); dir.userData.__pickMeta = pt; group.add(dir) }
      else {
        const arrow = new THREE.Group(); arrow.position.y = .68; arrow.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), vector); arrow.userData.__pickMeta = pt;
        const arrowMat = arrowMaterial(c), shaft = new THREE.Mesh(arrowRodGeo, arrowMat), tip = new THREE.Mesh(arrowHeadGeo, arrowMat);
        shaft.scale.y = arrowLength; shaft.position.y = arrowLength / 2; tip.position.y = arrowLength; arrow.add(shaft, tip); group.add(arrow);
      }
      const beacon = new THREE.Mesh(beaconGeo, beaconMat); beacon.position.y = -.4; beacon.visible = warning; beacon.userData.sensorBeacon = true; beacon.userData.noPick = true; group.add(beacon)
      sensors.add(group)
      }
      return sensors
    } });
    tasks.push({ name: '关键测点标牌与构图', build: () => {
      labels = createSceneLabels(engine, indexed.map(({ pt, i }) => ({
        id: 'dam-' + String(pt.id ?? i), dataId: pt.id,
        html: escapeHtml(pt.name || pt.kind || '测点') + ' · ' + escapeHtml(pt.value ?? '--') + ' ' + escapeHtml(pt.unit || ''),
        anchor: () => { const p = new THREE.Vector3(); sensors.children[i]?.children[1]?.getWorldPosition(p); return p },
        onClick: () => pickRef.current?.(pt.id), priority: pt.exceeded ? 9 : 1,
      })), () => [selectedRef.current, hoveredRef.current]);
      return null;
    } });
    let progressDrawn = 0
    const loader = progressiveAdd(engine, tasks, () => alive && engineRef.current === engine && !engine.disposed, pct => { if (pct > 0) setBodyReady(true); if (pct >= 1 || pct - progressDrawn >= .06) { progressDrawn = pct; setLoadProgress(pct) } }, setLoadError, () => {
      if (!alive) return;
      stage.visible = true;
      sensors.visible = true;
      let level = 2.6, shellAlpha = opacity; const faultTint = new THREE.Color(0xff493d), sensorTint = new THREE.Color();
      engine.setTick((t, dt) => {
        labels?.update(); water?.update(t); tailwater?.update(t);
        const intensity = stormRef.current.hydraulics.rainIntensity, inflow = stormRef.current.hydraulics.hydro.reservoirInflowMult;
        const stormStep = stormRef.current.state.rainMmH > 0 ? THREE.MathUtils.clamp(Math.round(intensity * 5), 1, 5) : 0, stress = Math.max(stormStep / 5, THREE.MathUtils.clamp((inflow - 1) / 3.5, 0, 1));
        level += (2.6 + stormStep * .29 - level) * Math.min(1, dt * 3); water?.setLevel(level); tailwater?.setLevel(-.8 + stormStep * .12); water?.setColor(stress > .1 ? 0x259bc4 : 0x148eb5);
        shellAlpha += (opacityRef.current - shellAlpha) * Math.min(1, dt * 8); if (Math.abs(shellAlpha - opacityRef.current) < .001) shellAlpha = opacityRef.current; if (engine.shellAlpha !== shellAlpha) engine.setShellOpacity(shellAlpha);
        useAtmosphere ? rain?.update(t, dt, intensity) : rain?.update(dt, intensity);
        pressureObjects.forEach(object => {
          object.material.color.set(0x3d83e8).lerp(faultTint, stress);
          if (object.userData.pressureSurface) object.position.y = -.7 + stress * 1.15;
        });
        sensors.children.forEach((group, i) => {
          const stormState = stormRef.current, rainLevel = stormState.state.rainMmH > 0 ? THREE.MathUtils.clamp(Math.round(stormState.hydraulics.rainIntensity * 5), 1, 5) / 5 : 0;
          const stress = Math.max(rainLevel, THREE.MathUtils.clamp((stormState.hydraulics.hydro.reservoirInflowMult - 1) / 3.5, 0, 1)), point = points[i], pressure = /渗压|扬压力/.test(String(point.kind || '')), warning = !!point.exceeded || pressure && stress > .35;
          const color = sensorTint.set(colorFor(point)).lerp(faultTint, pressure ? stress : 0);
          group.children[0].material.color.copy(color); group.children[0].material.emissive.copy(color); group.children[1].material.color.copy(color);
          const beacon = group.children.find(object => object.userData.sensorBeacon); if (beacon) beacon.visible = warning;
          group.children.forEach(child => { if (child.userData.sensorBeacon) child.scale.setScalar(.94 + .08 * Math.sin(t * 3)); if (child.geometry?.type === 'SphereGeometry') child.scale.setScalar((String(point.id) === String(selectedRef.current) ? 1.6 : 1) + Math.sin(t * 3) * .1) });
        });
      });
      engine.setShellOpacity(opacityRef.current); engine.setClipX(clipRef.current); engine.refreshShadow(); setLoadProgress(1);
    }, stage);
    modelRef.current = { engine, objects, sensors, get water() { return water }, get rain() { return rain }, cancel: () => loader.cancel() };
    engine.setShellOpacity(opacity); engine.setClipX(section ? .25 : null);
    return () => {
      alive = false; loader.cancel(); engine.setTick(null); labels?.dispose(); stopFraming();
      engine.root.remove(stage);
      stage.remove(sensors, water?.mesh, tailwater?.mesh, rainObject);
      if (atmosphere?.dispose) atmosphere.dispose(); else rain?.dispose?.();
      water?.dispose?.(); tailwater?.dispose?.();
      objects.forEach(object => stage.remove(object)); dispose([...modelParts, ...objects, sensors]); poleGeo.dispose(); headGeo.dispose(); arrowRodGeo.dispose(); arrowHeadGeo.dispose(); arrowMats.forEach(material => material.dispose()); beaconGeo.dispose(); beaconMat.dispose();
      window.removeEventListener('sw:twin3d-theme', applyTwinTheme);
      baseline.lights.forEach(([light, intensity]) => { light.intensity = intensity }); if (baseline.background) engine.scene.background = baseline.background;
      modelRef.current = null;
    };
  }, [version, gate, points, sceneViews]);
  useEffect(() => {
    const e = engineRef.current;
    if (!e || e.disposed) return;
    e.markActive();
    e.setClipX(section ? clip : null);
  }, [opacity, section, clip, view]);
  const selected = points.find(p => String(p.id) === String(selectedPointId)),
    engineOpts = useMemo(() => ({
      fov: 42,
      near: .15,
      far: 180,
      background: 0x0b1f38,
      clipping: true,
      onHover: data => { hoveredRef.current = data?.id ?? null; },
      onSelect: data => pickRef.current?.(data?.id ?? null)
    }), []);
  return <div className="s3d-card dam-safety-3d">
    <div className="s3d-stage">
      <TwinCanvas introScene="damSafety" className="s3d-shared-canvas" engineOpts={engineOpts} views={sceneViews} activeView={view} onView={setView}
        loadProgress={loadProgress} loading={!bodyReady && !loadError} error={loadError}
        extraTools={<div className="s3d-extra"><label>外壳透视<input aria-label="外壳透明度" type="range" min=".05" max="1" step=".01" value={opacity} onChange={e => setOpacity(Number(e.target.value))} /></label><button type="button" aria-pressed={section} className={section ? 'active' : ''} onClick={() => setSection(v => !v)}>{section ? '关闭截面剖切' : '开启截面剖切'}</button></div>}
        clipRange={{ min: -7, max: 7, step: .1 }} clipValue={section ? clip : null}
        onClipChange={value => { setClip(value); setSection(true); }} clipAxis="x" onEngineReady={ready}
        legend={<div className="s3d-shared-legend">{points.length} 个测点 · {points.filter(p => p.exceeded).length} 个超限 · 关键标牌默认显示，悬停或选择查看其余</div>}>
        <header className="s3d-toolbar" data-blockers=""><div><b>{gate ? '大型水闸枢纽' : '大坝工程'} X 光监测场</b><span>{project?.name || '当前工程'} · {project?.safetyClass ? '安全类别 ' + project.safetyClass : '安全监测'}</span></div></header>
        <div className="s3d-hud" data-blockers=""><span>{points.length} 个测点</span><span>{points.filter(p => p.exceeded).length} 个超限</span>{stormActive && <span className="storm-alert">暴雨联动 · 扬压力逐步上升</span>}</div>
        <div className="s3d-storm" data-blockers=""><StormSimBar scope="hydro" compact /></div>
        <div className="s3d-selected" data-blockers="">{selected ? <><b>{selected.name}</b><span>{selected.kind} · {selected.value ?? '--'} {selected.unit || ''} / 限值 {selected.limit ?? '--'} {selected.unit || ''}</span></> : <span>选择三维测点查看实时监测值</span>}</div>
      </TwinCanvas>
    </div>
  </div>;
}
