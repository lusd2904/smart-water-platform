import React, { useEffect, useMemo, useRef, useState } from 'react';
import * as THREE from 'three';
import { TwinEngine, TwinCanvas, WaterEffects } from '../../../components/twin3d';
import { useStormSim } from '../../../components/twin3d/stormSim';
import StormSimBar from '../../../components/twin3d/StormSimBar';
import { createSceneLabels, watchModelFrame } from '../twin3d/sceneLayout.js';
import { applyLowGpuRenderBudget, startLowGpuAnimation } from '../../drainage/pump3d/lowGpuRuntime.js';
import './safety3d.css';
const EMPTY_STATIONS = Object.freeze([]);
const W = 96,
  D = 72,
  NX = 64,
  NZ = 48,
  NAMES = {
    h1: '1 小时',
    h24: '24 小时',
    h72: '72 小时',
    f24: '预报 24 小时'
  };
const RAIN_VIEWS = {
  all: {
    label: '流域全景'
  }
};
const clamp = (v, a, b) => Math.max(a, Math.min(b, v)),
  valueOf = (s, k) => {
    const n = Number(s?.[k]);
    return Number.isFinite(n) ? Math.max(0, n) : 0;
  };
const escapeHtml = value => String(value ?? '').replace(/[&<>"']/g, char => ({
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;'
})[char]);
const terrainY = (x, z) => {
  const ridge = (cx, cz, sx, sz, h) => h * Math.exp(-(((x - cx) / sx) ** 2 + ((z - cz) / sz) ** 2));
  const folds = .42 * Math.sin(x * .075 + z * .038) ** 2 + .28 * Math.sin(z * .12 - x * .03) ** 2 + .14 * Math.sin(x * .19 + z * .1);
  return .22 + folds + ridge(-29, -15, 19, 14, 5.1) + ridge(-7, 20, 23, 16, 4.4) + ridge(25, -17, 20, 15, 5.4) + ridge(36, 17, 17, 13, 3.8);
};

// Exact sample coordinates return that value; empty arrays and invalid values safely return zero.
export function interpolateRainIDW(x, z, samples) {
  if (!Array.isArray(samples) || samples.length === 0) return 0;
  let total = 0,
    weightTotal = 0;
  for (const s of samples) {
    if (!s || !Number.isFinite(s.x) || !Number.isFinite(s.z)) continue;
    const dx = x - s.x,
      dz = z - s.z,
      d2 = dx * dx + dz * dz;
    if (d2 < 1e-10) return Number.isFinite(s.value) ? s.value : 0;
    const w = 1 / d2;
    total += w * (Number.isFinite(s.value) ? s.value : 0);
    weightTotal += w;
  }
  return weightTotal > 0 ? total / weightTotal : 0;
}
function rainColor(v, max) {
  const t = max > 0 ? clamp(v / max, 0, 1) : 0,
    stops = [[0, 0xa6e7ff], [.22, 0x4cc9f0], [.45, 0x34d399], [.66, 0xfacc15], [.82, 0xfb923c], [1, 0xe879f9]];
  let i = 0;
  while (i < stops.length - 2 && t > stops[i + 1][0]) i++;
  const [a, ca] = stops[i],
    [b, cb] = stops[i + 1];
  return new THREE.Color(ca).lerp(new THREE.Color(cb), clamp((t - a) / (b - a || 1), 0, 1));
}
function mapStations(stations, metric, scale = 1) {
  if (!Array.isArray(stations) || !stations.length) return [];
  const valid = stations.filter(s => s?.lng != null && s?.lat != null && Number.isFinite(Number(s.lng)) && Number.isFinite(Number(s.lat)));
  if (!valid.length) return [];
  const lng = valid.map(s => Number(s.lng)),
    lat = valid.map(s => Number(s.lat)),
    lo = Math.min(...lng),
    hi = Math.max(...lng),
    la = Math.min(...lat),
    ha = Math.max(...lat);
  return valid.map(s => ({
    station: s,
    x: (hi === lo ? .5 : (Number(s.lng) - lo) / (hi - lo)) * W - W / 2,
    z: (.5 - (ha === la ? .5 : (Number(s.lat) - la) / (ha - la))) * D,
    value: valueOf(s, metric) * scale
  }));
}
function surfaceGeometry(samples, max, lowGpu = false) {
  const geo = new THREE.PlaneGeometry(W, D, lowGpu ? 31 : NX - 1, lowGpu ? 23 : NZ - 1);
  geo.rotateX(-Math.PI / 2);
  const p = geo.attributes.position,
    colors = new Float32Array(p.count * 3),
    bands = new Float32Array(p.count);
  for (let i = 0; i < p.count; i++) {
    const x = p.getX(i),
      z = p.getZ(i),
      v = interpolateRainIDW(x, z, samples);
    const verticalScale = Math.min(10, 2 + max * .045);
    p.setY(i, terrainY(x, z) + .23 + (max > 0 ? clamp(v / Math.max(30, max), 0, 1) * verticalScale : 0));
    const c = rainColor(v, max);
    bands[i] = max > 0 ? v / max * 9 : 0;
    colors.set([c.r, c.g, c.b], i * 3);
  }
  geo.setAttribute('color', new THREE.BufferAttribute(colors, 3));
  geo.setAttribute('rainBand', new THREE.BufferAttribute(bands, 1));
  geo.computeVertexNormals();
  return geo;
}
function makeTerrain(lowGpu = false) {
  const geo = new THREE.PlaneGeometry(W, D, lowGpu ? 48 : 96, lowGpu ? 36 : 72);
  geo.rotateX(-Math.PI / 2);
  const p = geo.attributes.position,
    colors = new Float32Array(p.count * 3);
  for (let i = 0; i < p.count; i++) {
    const x = p.getX(i),
      z = p.getZ(i),
      y = terrainY(x, z) - .24;
    p.setY(i, y);
    const c = new THREE.Color().setHSL(.4 - clamp(y, 0, 1) * .08, .52, .22 + clamp(y, 0, 1) * .1);
    colors.set([c.r, c.g, c.b], i * 3);
  }
  geo.setAttribute('color', new THREE.BufferAttribute(colors, 3));
  geo.computeVertexNormals();
  const terrainMaterial = lowGpu ? new THREE.MeshLambertMaterial({ vertexColors: true, side: THREE.DoubleSide }) : new THREE.MeshStandardMaterial({
    vertexColors: true,
    roughness: .94,
    side: THREE.DoubleSide
  });
  const terrain = new THREE.Mesh(geo, terrainMaterial);
  terrain.receiveShadow = true;
  terrain.userData.staticTerrain = true;
  return terrain;
}
function makeHydrography(lowGpu = false) {
  const group = new THREE.Group(),
    water = new THREE.MeshBasicMaterial({ color: 0x39d9e8, transparent: true, opacity: .88 }),
    lake = new THREE.MeshStandardMaterial({ color: 0x168fb5, transparent: true, opacity: .7, roughness: .22, metalness: .08, side: THREE.DoubleSide }),
    bankMaterial = new THREE.LineBasicMaterial({ color: 0x9dbb8e, transparent: true, opacity: .78 }),
    terraceMaterial = new THREE.LineBasicMaterial({ color: 0xc5b78e, transparent: true, opacity: .52 });
  const bankSegments = [], terraceSegments = [], shorelineSegments = [], lakeTerraceSegments = [];
  const addLineSegments = (target, points) => {
    for (let i = 1; i < points.length; i++) target.push(...points[i - 1], ...points[i]);
  };
  const addPolyline = (target, points) => {
    const geo = new THREE.BufferGeometry();
    geo.setAttribute('position', new THREE.Float32BufferAttribute(target, 3));
    const lines = new THREE.LineSegments(geo, points); lines.frustumCulled = false; lines.userData.noPick = true; group.add(lines);
  };
  for (const [x, z, rx, rz] of [[-25, -5, 8, 5], [21, 11, 11, 6]]) {
    const geo = new THREE.CircleGeometry(1, lowGpu ? 20 : 36); geo.rotateX(-Math.PI / 2);
    const m = new THREE.Mesh(geo, lake); m.position.set(x, terrainY(x, z) + .05, z); m.scale.set(rx, 1, rz); m.receiveShadow = true; m.userData.noPick = true; group.add(m);
    for (const [scale, target] of [[1.08, shorelineSegments], [1.23, lakeTerraceSegments]]) {
      const count = lowGpu ? 36 : 64, points = [];
      for (let i = 0; i <= count; i++) {
        const angle = i / count * Math.PI * 2, px = x + Math.cos(angle) * rx * scale, pz = z + Math.sin(angle) * rz * scale;
        points.push([px, terrainY(px, pz) + .13, pz]);
      }
      addLineSegments(target, points);
    }
  }
  const streams = [
    [[-45, -28], [-34, -19], [-29, -8], [-22, 1], [-12, 8], [-3, 14], [8, 19], [22, 22], [39, 29], [47, 32], .22],
    [[-42, 27], [-33, 21], [-25, 11], [-22, 1], .14],
    [[0, -31], [3, -20], [2, -9], [-3, 1], [-12, 8], .13],
    [[39, -28], [31, -18], [26, -6], [25, 8], [22, 22], .15],
  ];
  streams.forEach(stream => {
    const radius = stream[stream.length - 1], coords = stream.slice(0, -1),
      curve = new THREE.CatmullRomCurve3(coords.map(([x, z]) => new THREE.Vector3(x, terrainY(x, z) + .08, z))),
      line = new THREE.Mesh(new THREE.TubeGeometry(curve, lowGpu ? 24 : 48, radius, lowGpu ? 4 : 6, false), water);
    line.receiveShadow = true; line.userData.noPick = true; group.add(line);
    const samples = curve.getPoints(lowGpu ? 18 : 36);
    for (const [side, offset, target] of [[-1, radius + .32, bankSegments], [1, radius + .32, bankSegments], [-1, radius + .95, terraceSegments], [1, radius + .95, terraceSegments]]) {
      const edge = samples.map((point, i) => {
        const before = samples[Math.max(0, i - 1)], after = samples[Math.min(samples.length - 1, i + 1)], dx = after.x - before.x, dz = after.z - before.z, len = Math.hypot(dx, dz) || 1;
        const px = point.x - dz / len * offset * side, pz = point.z + dx / len * offset * side;
        return [px, terrainY(px, pz) + .13, pz];
      });
      addLineSegments(target, edge);
    }
  });
  addPolyline(bankSegments, bankMaterial); addPolyline(terraceSegments, terraceMaterial);
  addPolyline(shorelineSegments, bankMaterial); addPolyline(lakeTerraceSegments, terraceMaterial);
  const confluences = [[-22, 1], [-12, 8], [22, 22]], nodeGeo = new THREE.CylinderGeometry(.32, .48, .12, lowGpu ? 6 : 10),
    nodeMat = lowGpu ? new THREE.MeshLambertMaterial({ color: 0x4de7f4, emissive: 0x087a91, emissiveIntensity: .6 }) : new THREE.MeshStandardMaterial({ color: 0x4de7f4, emissive: 0x087a91, emissiveIntensity: .6, metalness: .22, roughness: .4 }),
    nodeRings = new THREE.TorusGeometry(.58, .035, lowGpu ? 4 : 6, lowGpu ? 12 : 20);
  const nodePads = new THREE.InstancedMesh(nodeGeo, nodeMat, confluences.length), nodeHalos = new THREE.InstancedMesh(nodeRings, new THREE.MeshBasicMaterial({ color: 0x8af7ff, transparent: true, opacity: .8 }), confluences.length), nodeDummy = new THREE.Object3D();
  confluences.forEach(([x, z], i) => {
    const y = terrainY(x, z) + .2; nodeDummy.position.set(x, y, z); nodeDummy.rotation.set(0, 0, 0); nodeDummy.updateMatrix(); nodePads.setMatrixAt(i, nodeDummy.matrix);
    nodeDummy.position.y = y + .1; nodeDummy.rotation.set(Math.PI / 2, 0, 0); nodeDummy.updateMatrix(); nodeHalos.setMatrixAt(i, nodeDummy.matrix);
  });
  nodePads.instanceMatrix.needsUpdate = true; nodeHalos.instanceMatrix.needsUpdate = true; nodePads.userData.noPick = true; nodeHalos.userData.noPick = true; group.add(nodePads, nodeHalos);
  const dam = new THREE.Group(), concrete = lowGpu ? new THREE.MeshLambertMaterial({ color: 0xb7c2c3 }) : new THREE.MeshStandardMaterial({ color: 0xb7c2c3, roughness: .78 }),
    damDark = lowGpu ? new THREE.MeshLambertMaterial({ color: 0x263946 }) : new THREE.MeshStandardMaterial({ color: 0x263946, metalness: .62, roughness: .38 }), bridgeMat = lowGpu ? concrete : new THREE.MeshStandardMaterial({ color: 0xd2d8d4, roughness: .74 }),
    damBase = terrainY(-25, -5) - .25, damProfile = new THREE.Shape();
  damProfile.moveTo(-1.45, 0); damProfile.lineTo(1.45, 0); damProfile.lineTo(.45, 3.25); damProfile.lineTo(-1.45, 3.25); damProfile.closePath();
  const bodyGeometry = new THREE.ExtrudeGeometry(damProfile, { depth: 9.4, bevelEnabled: false, curveSegments: 1 });
  bodyGeometry.rotateY(-Math.PI / 2); bodyGeometry.translate(4.7, 0, 0);
  const body = new THREE.Mesh(bodyGeometry, concrete); body.position.set(-25, damBase, -5); body.receiveShadow = true; body.castShadow = true; dam.add(body);
  const crest = new THREE.Mesh(new THREE.BoxGeometry(10.2, .24, 1.24), bridgeMat); crest.position.set(-25, damBase + 3.28, -5); dam.add(crest);
  // Three gated overflow bays are separated by narrow concrete piers.
  const pierGeo = new THREE.BoxGeometry(.42, 1.42, .72), gateGeo = new THREE.BoxGeometry(1.88, .62, .1), chuteGeo = new THREE.BoxGeometry(1.82, .16, 2.05);
  for (const x of [-3.55, -1.2, 1.2, 3.55]) {
    const pier = new THREE.Mesh(pierGeo, concrete); pier.position.set(-25 + x, damBase + 3.98, -4.38); dam.add(pier);
    const cap = new THREE.Mesh(new THREE.BoxGeometry(.54, .12, .88), bridgeMat); cap.position.set(-25 + x, damBase + 4.75, -4.38); dam.add(cap);
  }
  for (const x of [-2.38, 0, 2.38]) {
    const gate = new THREE.Mesh(gateGeo, damDark); gate.position.set(-25 + x, damBase + 3.45, -4.22); dam.add(gate);
    const chute = new THREE.Mesh(chuteGeo, concrete); chute.position.set(-25 + x, damBase + 1.95, -3.12); chute.rotation.x = .58; dam.add(chute);
    const hoist = new THREE.Mesh(new THREE.BoxGeometry(.14, .58, .18), damDark); hoist.position.set(-25 + x, damBase + 4.58, -4.2); dam.add(hoist);
  }
  const bridgeDeck = new THREE.Mesh(new THREE.BoxGeometry(10.15, .2, .82), bridgeMat); bridgeDeck.position.set(-25, damBase + 4.78, -5.02); dam.add(bridgeDeck);
  const railPostGeo = new THREE.BoxGeometry(.055, .42, .055), railGeo = new THREE.BoxGeometry(10.1, .055, .055);
  for (const z of [-5.36, -4.68]) {
    for (let i = 0; i <= 10; i++) { const post = new THREE.Mesh(railPostGeo, damDark); post.position.set(-30 + i, damBase + 5.08, z); dam.add(post); }
    const rail = new THREE.Mesh(railGeo, damDark); rail.position.set(-25, damBase + 5.29, z); dam.add(rail);
  }
  const basin = new THREE.Mesh(new THREE.BoxGeometry(10.6, .24, 2.45), bridgeMat); basin.position.set(-25, damBase + .08, -1.9); dam.add(basin);
  for (const x of [-3.9, -1.3, 1.3, 3.9]) { const baffle = new THREE.Mesh(new THREE.BoxGeometry(.3, .5, .32), concrete); baffle.position.set(-25 + x, damBase + .44, -1.92); dam.add(baffle); }
  dam.userData.microDam = true; dam.traverse(object => { object.userData.noPick = true; }); group.add(dam);
  const radarLayers = new THREE.Group(); radarLayers.name = '分层雷达扫描圈';
  [
    [15, 11.7, 0x6ceaff, .38],
    [24, 14.5, 0x4ec9f1, .28],
    [33, 17.3, 0x358ebd, .2],
  ].forEach(([radius, y, color, opacity]) => {
    const ring = new THREE.Mesh(new THREE.TorusGeometry(radius, lowGpu ? .035 : .05, lowGpu ? 3 : 5, lowGpu ? 36 : 64), new THREE.MeshBasicMaterial({ color, transparent: true, opacity, depthWrite: false }));
    ring.rotation.x = Math.PI / 2; ring.position.set(0, y, 0); ring.userData.noPick = true; radarLayers.add(ring);
  });
  group.add(radarLayers);
  group.userData.hydrography = true;
  return group;
}
function dispose(object, resources = { geometries: new Set(), materials: new Set(), textures: new Set() }) {
  object?.traverse?.(n => {
    if (n.geometry && !resources.geometries.has(n.geometry)) { resources.geometries.add(n.geometry); n.geometry.dispose(); }
    for (const m of Array.isArray(n.material) ? n.material : [n.material]) {
      if (!m || resources.materials.has(m)) continue;
      resources.materials.add(m);
      for (const v of Object.values(m)) if (v?.isTexture && !resources.textures.has(v)) { resources.textures.add(v); v.dispose(); }
      m.dispose();
    }
  });
  return resources;
}
function progressiveAdd(engine, objects, alive, onProgress, onError, resources, lowGpu) {
  const stage = new THREE.Group(); stage.name = 'rain-field-stage'; stage.visible = false; engine.root.add(stage)
  const primary = new THREE.Group(), decorations = new THREE.Group()
  if (lowGpu) { primary.add(...objects.slice(0, 3)); decorations.add(...objects.slice(3)) }
  const tasks = lowGpu ? [
    { name: '雨量场主体', build: () => alive() ? primary : null },
    { name: '测站与次要装饰', build: () => alive() ? decorations : null },
  ] : objects.map((object, i) => ({ name: '分批装配 ' + (i + 1), priority: i, build: () => alive() ? object : null }))
  const options = {
    root: stage, onePerFrame: true,
    onProgress: progress => {
      if (lowGpu && progress.pct >= .5) stage.visible = true
      onProgress(progress.pct)
    },
    onError: cause => { if (alive()) onError(cause?.message || '雨量场装配失败'); },
    onDone: () => {
      if (alive()) {
        stage.visible = true;
        engine.setShellOpacity(engine.shellAlpha);
        onProgress(1);
      }
    }
  };
  const loader = engine.mountProgressive(tasks, { ...options, root: stage });
  return () => {
    loader.cancel();
    stage.removeFromParent();
    objects.forEach(object => dispose(object, resources));
  };
}
export default function RainField3D({
  stations = [],
  metric = 'h24',
  selectedStationId,
  onPickStation
}) {
  const engineRef = useRef(null),
    layerRef = useRef(null),
    stopLowGpuAnimationRef = useRef(null),
    [version, setVersion] = useState(0),
    [view, setView] = useState('all'),
    [loadProgress, setLoadProgress] = useState(0),
    [loadError, setLoadError] = useState('');
  const sceneViews = useMemo(() => ({ ...RAIN_VIEWS }), []);
  const viewRef = useRef(view), hoveredRef = useRef(null);
  viewRef.current = view;
  const storm = useStormSim(),
    stormActive = storm.state.rainMmH > 0,
    stormIntensity = storm.hydraulics.rainIntensity;
  const scale = stormActive ? 1 + Math.min(3, stormIntensity * 2.2) : 1,
    stationSource = Array.isArray(stations) && stations.length ? stations : EMPTY_STATIONS,
    sampleScale = engineRef.current?.lowGpu ? 1 : scale,
    samples = useMemo(() => mapStations(stationSource, metric, sampleScale), [stationSource, metric, sampleScale]),
    max = Math.max(0, ...samples.map(s => s.value)),
    top = useMemo(() => [...samples].sort((a, b) => b.value - a.value).slice(0, 4), [samples]);
  const sceneStormKey = engineRef.current?.lowGpu ? 'low-gpu' : `${stormActive}:${stormIntensity}`;
  const pickRef = useRef(onPickStation),
    selectedRef = useRef(selectedStationId),
    stormRef = useRef(storm);
  const dataRef = useRef(null);
  pickRef.current = onPickStation;
  selectedRef.current = selectedStationId;
  stormRef.current = storm;
  dataRef.current = {
    stations,
    metric
  };
  const ready = engine => {
    if (!(engine instanceof TwinEngine)) return;
    applyLowGpuRenderBudget(engine);
    stopLowGpuAnimationRef.current?.();
    stopLowGpuAnimationRef.current = startLowGpuAnimation(engine, () => !engine.disposed);
    engineRef.current = engine;
    setVersion(v => v + 1);
  };
  useEffect(() => () => {
    stopLowGpuAnimationRef.current?.();
    stopLowGpuAnimationRef.current = null;
  }, []);
  useEffect(() => {
    const engine = engineRef.current;
    if (!engine || engine.disposed) return;
    const applyTheme = event => {
      const theme = event?.detail?.mode ?? event?.detail?.theme ?? event?.detail ?? engine.getThemeMode?.();
      const night = /night|dark/i.test(String(theme));
      engine.scene.background = new THREE.Color(night ? 0x040b16 : 0x0b1f38);
      engine.sun.color.setHex(night ? 0x8da9d5 : 0xfff0d6); engine.sun.intensity = night ? .5 : 2.1;
      engine.hemi.color.setHex(night ? 0x809cc8 : 0xdaf2ff); engine.hemi.groundColor.setHex(night ? 0x172c42 : 0x728367); engine.hemi.intensity = night ? .6 : 1.35;
      engine.markActive(100);
    };
    applyTheme(); window.addEventListener('sw:twin3d-theme', applyTheme);
    return () => window.removeEventListener('sw:twin3d-theme', applyTheme);
  }, [version]);
  useEffect(() => {
    const engine = engineRef.current;
    if (!engine || engine.disposed) return;
    let alive = true;
    setLoadProgress(0);
    setLoadError('');
    const lowGpu = !!engine.lowGpu, resources = { geometries: new Set(), materials: new Set(), textures: new Set() };
    const terrain = makeTerrain(lowGpu),
      hydro = makeHydrography(lowGpu);
    const fieldMaterial = lowGpu ? new THREE.MeshLambertMaterial({
      vertexColors: true, transparent: true, opacity: .7, side: THREE.DoubleSide, depthWrite: false
    }) : new THREE.MeshStandardMaterial({
      vertexColors: true,
      transparent: true,
      opacity: .7,
      roughness: .4,
      metalness: .04,
      side: THREE.DoubleSide,
      depthWrite: false
    });
    const field = new THREE.Mesh(surfaceGeometry(samples, max, lowGpu), fieldMaterial);
    field.userData.rainField = true;
    field.material.color.set(0xffffff);
    const bandTime = {
      value: 0
    };
    field.material.onBeforeCompile = shader => {
      const nl = String.fromCharCode(10);
      shader.uniforms.bandTime = bandTime;
      shader.vertexShader = 'attribute float rainBand; varying float vRainBand;' + nl + shader.vertexShader.replace('#include <begin_vertex>', '#include <begin_vertex>' + nl + 'vRainBand = rainBand;');
      shader.fragmentShader = 'uniform float bandTime; varying float vRainBand;' + nl + shader.fragmentShader.replace('#include <color_fragment>', '#include <color_fragment>' + nl + 'float band = 1.0 - smoothstep(0.025, 0.1, abs(fract(vRainBand - bandTime * 0.08) - 0.5)); diffuseColor.rgb = mix(diffuseColor.rgb, vec3(0.8, 0.98, 1.0), band * 0.65);');
    };
    field.material.customProgramCacheKey = () => 'hydro-idw-bands-v1';
    const contourGroup = new THREE.Group();
    contourGroup.userData.contours = true;
    const contourStep = lowGpu ? 3.4 : 1.7;
    for (let level = 0; level < 5; level++) {
      const target = max * (level + 1) / 5,
        segments = [];
      for (let z = -D / 2; z <= D / 2; z += contourStep) for (let x = -W / 2; x <= W / 2; x += contourStep) {
        const v = interpolateRainIDW(x, z, samples);
        if (Math.abs(v - target) < Math.max(.8, max * .035)) segments.push(x, terrainY(x, z) + .45 + (max ? target / Math.max(30, max) * Math.min(10, 2 + max * .045) : 0), z);
      }
      if (segments.length) {
        const g = new THREE.BufferGeometry();
        g.setAttribute('position', new THREE.Float32BufferAttribute(segments, 3));
        const lines = new THREE.Points(g, new THREE.PointsMaterial({
          color: rainColor(target, max),
          size: .19,
          transparent: true,
          opacity: .72,
          depthWrite: false
        }));
        contourGroup.add(lines);
      }
    }
    const stationsRoot = new THREE.Group();
    stationsRoot.userData.stations = true;
    const poleGeometry = new THREE.CylinderGeometry(.035, .06, 2.25, lowGpu ? 6 : 10);
    const poleMaterial = lowGpu ? new THREE.MeshLambertMaterial({ color: 0x63e3d3, emissive: 0x1b827e, emissiveIntensity: .65 }) : new THREE.MeshStandardMaterial({ color: 0x63e3d3, emissive: 0x1b827e, emissiveIntensity: .65, metalness: .62, roughness: .34 });
    const segments = lowGpu ? 6 : 10,
      stationMaterials = {
        concrete: lowGpu ? new THREE.MeshLambertMaterial({ color: 0xaaa99f }) : new THREE.MeshStandardMaterial({ color: 0xaaa99f, roughness: .9 }),
        metal: poleMaterial,
        steel: lowGpu ? new THREE.MeshLambertMaterial({ color: 0xdfe7e8 }) : new THREE.MeshStandardMaterial({ color: 0xdfe7e8, metalness: .56, roughness: .3 }),
        dark: lowGpu ? new THREE.MeshLambertMaterial({ color: 0x52636a }) : new THREE.MeshStandardMaterial({ color: 0x52636a, metalness: .24, roughness: .58 }),
        shelter: lowGpu ? new THREE.MeshLambertMaterial({ color: 0xf1f2e8 }) : new THREE.MeshStandardMaterial({ color: 0xf1f2e8, roughness: .78 }),
        cabinet: lowGpu ? new THREE.MeshLambertMaterial({ color: 0xc5d1d4 }) : new THREE.MeshStandardMaterial({ color: 0xc5d1d4, roughness: .62 }),
        solar: lowGpu ? new THREE.MeshLambertMaterial({ color: 0x285f83 }) : new THREE.MeshStandardMaterial({ color: 0x285f83, metalness: .42, roughness: .34 }),
        light: new THREE.MeshBasicMaterial({ color: 0xffffff }),
      },
      stationGeometry = {
        pad: new THREE.BoxGeometry(.62, .22, .62), foot: new THREE.CylinderGeometry(.13, .16, .1, segments),
        mast: poleGeometry, arm: new THREE.BoxGeometry(.86, .045, .045),
        gauge: new THREE.CylinderGeometry(.18, .22, .4, segments), funnel: new THREE.CylinderGeometry(.29, .12, .2, segments, 1, true),
        lip: new THREE.TorusGeometry(.29, .018, lowGpu ? 3 : 4, lowGpu ? 8 : 10), bucket: new THREE.BoxGeometry(.25, .045, .08),
        screenPost: new THREE.BoxGeometry(.045, .62, .045), slatX: new THREE.BoxGeometry(.6, .035, .04), slatZ: new THREE.BoxGeometry(.04, .035, .52),
        roof: new THREE.BoxGeometry(.39, .07, .66), panel: new THREE.BoxGeometry(.82, .045, .54), panelSupport: new THREE.BoxGeometry(.04, .4, .04),
        panelStripe: new THREE.BoxGeometry(.012, .012, .48), rtu: new THREE.BoxGeometry(.38, .42, .32), rtuDoor: new THREE.BoxGeometry(.29, .32, .025),
        conduit: new THREE.CylinderGeometry(.018, .018, .76, lowGpu ? 4 : 6), hub: new THREE.IcosahedronGeometry(.075, 0),
        windArm: new THREE.BoxGeometry(.36, .024, .024), windCup: new THREE.IcosahedronGeometry(.065, 0),
        windVane: new THREE.BoxGeometry(.64, .03, .06), vaneFin: new THREE.BoxGeometry(.15, .18, .035),
        lightning: new THREE.CylinderGeometry(.018, .035, .3, lowGpu ? 4 : 6), lightningTip: new THREE.ConeGeometry(.055, .26, lowGpu ? 4 : 6),
        marker: new THREE.OctahedronGeometry(.1, 0), halo: new THREE.TorusGeometry(.32, .026, lowGpu ? 3 : 3, lowGpu ? 10 : 12),
        picker: new THREE.BoxGeometry(1.55, 3.9, 1.55),
      },
      stationParts = [],
      labels = [],
      stationHaloData = [],
      pickerMaterial = new THREE.MeshBasicMaterial({ transparent: true, opacity: 0, colorWrite: false, depthWrite: false, side: THREE.DoubleSide }),
      partEntries = Object.fromEntries(['pad', 'foot', 'mast', 'arm', 'gauge', 'funnel', 'lip', 'bucket', 'screenPost', 'slatX', 'slatZ', 'roof', 'panel', 'panelSupport', 'panelStripe', 'rtu', 'rtuDoor', 'conduit', 'hub', 'windArm', 'windCup', 'windVane', 'vaneFin', 'lightning', 'lightningTip', 'marker', 'halo'].map(key => [key, []])),
      partGeometry = { pad: 'pad', foot: 'foot', mast: 'mast', arm: 'arm', gauge: 'gauge', funnel: 'funnel', lip: 'lip', bucket: 'bucket', screenPost: 'screenPost', slatX: 'slatX', slatZ: 'slatZ', roof: 'roof', panel: 'panel', panelSupport: 'panelSupport', panelStripe: 'panelStripe', rtu: 'rtu', rtuDoor: 'rtuDoor', conduit: 'conduit', hub: 'hub', windArm: 'windArm', windCup: 'windCup', windVane: 'windVane', vaneFin: 'vaneFin', lightning: 'lightning', lightningTip: 'lightningTip', marker: 'marker', halo: 'halo' },
      partMaterial = { pad: 'concrete', foot: 'dark', mast: 'metal', arm: 'metal', gauge: 'steel', funnel: 'steel', lip: 'steel', bucket: 'dark', screenPost: 'shelter', slatX: 'shelter', slatZ: 'shelter', roof: 'shelter', panel: 'solar', panelSupport: 'metal', panelStripe: 'steel', rtu: 'cabinet', rtuDoor: 'dark', conduit: 'dark', hub: 'steel', windArm: 'metal', windCup: 'shelter', windVane: 'metal', vaneFin: 'shelter', lightning: 'steel', lightningTip: 'steel', marker: 'light', halo: 'light' },
      addPart = (kind, x, ground, z, position, scale = [1, 1, 1], rotation = [0, 0, 0], color = null) => partEntries[kind].push({
        x: x + position[0], y: ground + position[1], z: z + position[2], scale, rotation, color
      });
    samples.forEach((s, i) => {
      const ground = terrainY(s.x, s.z), hot = stormActive && max > 0 && s.value >= max * .72,
        indicator = hot ? 0xff493d : rainColor(s.value, max), g = new THREE.Group();
      g.position.set(s.x, ground, s.z); g.userData.__pickMeta = s.station; g.userData.station = s.station;
      const picker = new THREE.Mesh(stationGeometry.picker, pickerMaterial); picker.position.y = 1.92; picker.userData.__pickMeta = s.station; picker.userData.noClip = true; g.add(picker); stationsRoot.add(g);
      addPart('pad', s.x, ground, s.z, [0, .11, 0]); addPart('foot', s.x, ground, s.z, [-.34, .29, 0]);
      addPart('mast', s.x, ground, s.z, [-.34, 1.42, 0]); addPart('arm', s.x, ground, s.z, [.02, 2.14, 0]);
      addPart('gauge', s.x, ground, s.z, [-.34, 2.35, 0]); addPart('funnel', s.x, ground, s.z, [-.34, 2.66, 0]);
      addPart('lip', s.x, ground, s.z, [-.34, 2.77, 0], [1, 1, 1], [0, 0, .1]);
      addPart('bucket', s.x, ground, s.z, [-.34, 2.49, 0], [1, 1, 1], [0, 0, -.08]);
      for (const [dx, dz] of [[.27, -.25], [.83, -.25], [.27, .25], [.83, .25]]) addPart('screenPost', s.x, ground, s.z, [dx, 1.02, dz]);
      for (let louver = 0; louver < 4; louver++) {
        const y = .79 + louver * .14;
        addPart('slatX', s.x, ground, s.z, [.55, y, -.26]); addPart('slatX', s.x, ground, s.z, [.55, y, .26]);
        addPart('slatZ', s.x, ground, s.z, [.26, y, 0]); addPart('slatZ', s.x, ground, s.z, [.84, y, 0]);
      }
      addPart('roof', s.x, ground, s.z, [.38, 1.39, 0], [1, 1, 1], [0, 0, -.16]);
      addPart('roof', s.x, ground, s.z, [.72, 1.39, 0], [1, 1, 1], [0, 0, .16]);
      addPart('panelSupport', s.x, ground, s.z, [-.69, 1.56, -.22]); addPart('panelSupport', s.x, ground, s.z, [-.22, 1.56, -.22]);
      addPart('panel', s.x, ground, s.z, [-.46, 1.79, -.22], [1, 1, 1], [0, 0, -.28]);
      for (let stripe = 0; stripe < 5; stripe++) addPart('panelStripe', s.x, ground, s.z, [-.77 + stripe * .155, 1.816 + (stripe - 2) * .045, -.22], [1, 1, 1], [0, 0, -.28]);
      addPart('rtu', s.x, ground, s.z, [.55, .39, -.03]); addPart('rtuDoor', s.x, ground, s.z, [.55, .39, .135]);
      addPart('conduit', s.x, ground, s.z, [.1, .55, 0]);
      addPart('hub', s.x, ground, s.z, [-.34, 2.98, 0]);
      for (let arm = 0; arm < 3; arm++) {
        const angle = arm * Math.PI * 2 / 3;
        addPart('windArm', s.x, ground, s.z, [-.34 + Math.cos(angle) * .16, 2.98, Math.sin(angle) * .16], [1, 1, 1], [0, -angle, 0]);
        addPart('windCup', s.x, ground, s.z, [-.34 + Math.cos(angle) * .34, 2.98 + Math.sin(angle) * .045, Math.sin(angle) * .34]);
      }
      addPart('windVane', s.x, ground, s.z, [-.34, 2.82, 0]); addPart('vaneFin', s.x, ground, s.z, [-.05, 2.82, 0]);
      addPart('lightning', s.x, ground, s.z, [.04, 3.04, -.08]); addPart('lightningTip', s.x, ground, s.z, [.04, 3.3, -.08]);
      addPart('marker', s.x, ground, s.z, [-.34, 3.42, .08], [1, 1, 1], [0, 0, 0], indicator);
      addPart('halo', s.x, ground, s.z, [-.34, 3.2, .08], [1, 1, 1], [Math.PI / 2, 0, 0], indicator);
      stationHaloData.push({ x: s.x - .34, y: ground + 3.2, z: s.z + .08, id: s.station.id });
      labels.push({
        id: 'rain-' + String(s.station.id ?? i), dataId: s.station.id,
        html: escapeHtml(s.station.name || '测站') + ' · ' + s.value.toFixed(1) + ' mm',
        anchor: () => { const p = new THREE.Vector3(); g.localToWorld(p.set(-.34, 3.55, .08)); return p; },
        onClick: () => pickRef.current?.(s.station.id), priority: max > 0 ? 1 + 7 * s.value / max : 1
      });
    });
    const partDummy = new THREE.Object3D();
    for (const [kind, entries] of Object.entries(partEntries)) {
      if (!entries.length) continue;
      const mesh = new THREE.InstancedMesh(stationGeometry[partGeometry[kind]], stationMaterials[partMaterial[kind]], entries.length);
      mesh.name = 'rain-station-' + kind; mesh.castShadow = kind === 'mast' || kind === 'panel'; mesh.receiveShadow = true; mesh.userData.noPick = true;
      entries.forEach((entry, index) => {
        partDummy.position.set(entry.x, entry.y, entry.z); partDummy.rotation.set(...entry.rotation); partDummy.scale.set(...entry.scale); partDummy.updateMatrix(); mesh.setMatrixAt(index, partDummy.matrix);
        if (entry.color) mesh.setColorAt(index, new THREE.Color(entry.color));
      });
      mesh.instanceMatrix.needsUpdate = true; if (mesh.instanceColor) mesh.instanceColor.needsUpdate = true; mesh.computeBoundingSphere();
      stationParts.push(mesh); stationsRoot.add(mesh);
    }
    const stationHaloBatch = stationParts.find(mesh => mesh.name === 'rain-station-halo');
    const clouds = new THREE.Group(); clouds.userData.radarClouds = true;
    const cloudGeometry = new THREE.SphereGeometry(1, lowGpu ? 8 : 12, lowGpu ? 5 : 8);
    const cloudMats = [0x829aa8, 0xb5c6cf, 0xe7f0f3].map((color, layer) => lowGpu
      ? new THREE.MeshLambertMaterial({ color, transparent: true, opacity: .2, depthWrite: false })
      : new THREE.MeshStandardMaterial({ color, roughness: .96, transparent: true, opacity: .2, depthWrite: false }));
    const cloudCenters = [[-24, -13], [-8, 4], [13, -15], [26, 14], [-30, 18], [4, 25]],
      activeCloudCenters = cloudCenters.slice(0, lowGpu ? 8 : 22),
      cloudCounts = lowGpu ? [1, 2, 1] : [2, 4, 2], cloudInstances = [], cloudMeshes = [];
    for (let layer = 0; layer < 3; layer++) {
      const count = cloudCounts[layer], mesh = new THREE.InstancedMesh(cloudGeometry, cloudMats[layer], activeCloudCenters.length * count);
      mesh.name = 'radar-cloud-layer-' + layer; mesh.userData.noPick = true; cloudMeshes.push(mesh); clouds.add(mesh);
      activeCloudCenters.forEach(([x, z], bankIndex) => {
        for (let blob = 0; blob < count; blob++) {
          const index = bankIndex * count + blob, baseScale = new THREE.Vector3(2.05 + layer * .38, .68 + layer * .11, 1.48 + layer * .25);
          cloudInstances.push({ mesh, index, x: x + (blob - (count - 1) / 2) * (layer === 1 ? 1.75 : 2.1), y: 10.3 + (bankIndex % 3) * .38 + layer * .62 + (blob % 2) * .12, z: z + (blob % 2 ? .55 : -.35), baseScale, layer, phase: bankIndex * .8 });
        }
      });
    }
    const cloudDummy = new THREE.Object3D();
    cloudInstances.forEach(instance => {
      cloudDummy.position.set(instance.x, instance.y, instance.z); cloudDummy.scale.copy(instance.baseScale); cloudDummy.updateMatrix(); instance.mesh.setMatrixAt(instance.index, cloudDummy.matrix);
    });
    cloudMeshes.forEach(mesh => { mesh.instanceMatrix.needsUpdate = true; mesh.computeBoundingSphere(); });
    const sweep = new THREE.Mesh(new THREE.CircleGeometry(29, lowGpu ? 32 : 64, 0, Math.PI / 3), new THREE.MeshBasicMaterial({
      color: 0x5ddfff,
      transparent: true,
      opacity: .12,
      side: THREE.DoubleSide,
      depthWrite: false
    }));
    sweep.rotation.x = -Math.PI / 2;
    sweep.position.y = 12;
    sweep.userData.radarSweep = true;
    let atmosphere = null;
    try {
      atmosphere = WaterEffects.createWeatherAtmosphere?.(engine.scene, {
        area: [W, D],
        height: 32,
        count: lowGpu ? 48 : 700
      });
    } catch {
      atmosphere = null;
    }
    atmosphere?.group?.removeFromParent();
    const useAtmosphere = Boolean(atmosphere?.update),
      rain = useAtmosphere ? atmosphere : WaterEffects.createRainField({
        count: lowGpu ? 120 : stormActive ? 1200 : 420,
        area: [W, D],
        height: 32,
        color: 0xa5d8f3
      });
    const sceneLabels = createSceneLabels(engine, labels, () => [selectedRef.current, hoveredRef.current]);
    const stopFraming = watchModelFrame(engine, [terrain, hydro, field], {
      views: sceneViews, direction: [1, 1.1, 1.15],
      insets: { top: 118, bottom: 190, left: 24, right: 24 },
      activeView: () => viewRef.current,
    });
    [terrain, hydro, field, contourGroup, clouds, sweep].forEach(o => o.traverse(n => {
      n.userData.noPick = true;
    }));
    if (atmosphere?.group) atmosphere.group.traverse(n => {
      n.userData.noPick = true;
    });
    const layerObjects = [terrain, hydro, field, contourGroup, stationsRoot, clouds, sweep, atmosphere?.group || rain.points],
      cancel = progressiveAdd(engine, layerObjects, () => alive && engineRef.current === engine && !engine.disposed, progress => {
        if (alive) setLoadProgress(progress);
      }, setLoadError, resources, lowGpu);
    engine.setTick((t, dt) => {
      sceneLabels.update();
      bandTime.value = t;
      contourGroup.children.forEach((o, i) => {
        o.material.opacity = .32 + .5 * (.5 + .5 * Math.sin(t * 1.7 + i));
      });
      const currentStorm = stormRef.current, intensity = currentStorm.hydraulics.rainIntensity;
      const stormStep = currentStorm.state.rainMmH > 0 ? THREE.MathUtils.clamp(Math.round(intensity * 5), 1, 5) : 0, cloudFactor = stormStep / 5;
      cloudInstances.forEach(instance => {
        const swell = 1 + cloudFactor * (.1 + instance.layer * .1);
        cloudDummy.position.set(instance.x + Math.sin(t * .12 + instance.phase) * .12, instance.y, instance.z);
        cloudDummy.scale.copy(instance.baseScale).multiplyScalar(swell); cloudDummy.updateMatrix(); instance.mesh.setMatrixAt(instance.index, cloudDummy.matrix);
      });
      cloudMeshes.forEach((mesh, layer) => { mesh.instanceMatrix.needsUpdate = true; mesh.material.opacity = .12 + cloudFactor * (.09 + layer * .045); });
      sweep.rotation.z = t * .12;
      if (stationHaloBatch) {
        stationHaloData.forEach((station, index) => {
          const selectedHalo = String(station.id) === String(selectedRef.current), pulse = (selectedHalo ? 1.55 : 1) + Math.sin(t * 4 + index * .17) * .09;
          partDummy.position.set(station.x, station.y, station.z); partDummy.rotation.set(Math.PI / 2, 0, 0); partDummy.scale.setScalar(pulse); partDummy.updateMatrix(); stationHaloBatch.setMatrixAt(index, partDummy.matrix);
        });
        stationHaloBatch.instanceMatrix.needsUpdate = true;
      }
      useAtmosphere ? rain.update(t, dt, intensity) : rain.update(dt, Math.min(1, intensity));
    }, { continuous: !lowGpu });
    layerRef.current = {
      engine,
      terrain,
      hydro,
      field,
      contourGroup,
      stationsRoot,
      clouds,
      sweep,
      atmosphere,
      cancel
    };
    return () => {
      alive = false;
      if (typeof cancel === 'function') cancel();else cancel?.cancel?.();
      engine.setTick(null);
      sceneLabels.dispose();
      stopFraming();
      rain.points?.removeFromParent();
      atmosphere?.group?.removeFromParent();
      if (useAtmosphere) atmosphere?.dispose?.();else rain.dispose?.();
      [terrain, hydro, field, contourGroup, stationsRoot, clouds, sweep].forEach(o => {
        engine.root.remove(o);
        dispose(o, resources);
      });
      layerRef.current = null;
    };
  }, [version, samples, max, sceneStormKey, sceneViews]);
  const engineOpts = useMemo(() => ({
    fov: 45,
    near: .1,
    far: 300,
    background: 0x0b1f38,
    clipping: true,
    onHover: data => { hoveredRef.current = data?.id ?? null; },
    onSelect: data => pickRef.current?.(data?.id ?? null)
  }), []);
  const selected = samples.find(s => String(s.station.id) === String(selectedStationId));
  const extraTools = <div className="s3d-extra"><span className="s3d-rain-label">{stormActive ? '情景增强 ×' + scale.toFixed(1) : '实时插值'}</span></div>;
  return <div className="s3d-card rain-field-3d">
    <div className="s3d-stage">
      <TwinCanvas introScene="rain" className="s3d-shared-canvas" engineOpts={engineOpts} onEngineReady={ready}
        loadProgress={loadProgress} loading={loadProgress < 1 && !loadError} error={loadError}
        extraTools={extraTools} views={sceneViews} activeView={view} onView={setView}
        legend={<div className="s3d-shared-legend">地形 96 × 72 km · IDW {NX} × {NZ} · 最大 {max.toFixed(1)} mm · 悬停或选择查看测站</div>}>
        <header className="s3d-toolbar" data-blockers=""><div><b>流域 IDW 三维等雨量场</b><span>{NAMES[metric] || metric}降雨 · {stationSource.length} 个测站 · 苏州太湖 / 阳澄湖 DEM 河网</span></div><div className="rain-metric">{NAMES[metric] || metric}</div></header>
        <div className="rain-top" data-blockers=""><b>强降雨测站 TOP</b>{top.length ? top.map((s, i) => <button type="button" key={s.station.id ?? i} className={String(s.station.id) === String(selectedStationId) ? 'active' : ''} onClick={() => onPickStation?.(s.station.id)}><i>{i + 1}</i><span>{s.station.name}</span><strong>{s.value.toFixed(1)} mm</strong></button>) : <span>暂无测站数据</span>}</div>
        <div className="rain-scale" data-blockers=""><span>小雨</span><i /><span>中雨</span><i /><span>大雨</span><i /><span>暴雨</span></div>
        {stormActive && <div className="storm-alert" data-blockers="">暴雨情景 · 高雨量区预警</div>}
        <div className="s3d-storm" data-blockers=""><StormSimBar scope="hydro" compact /></div>
        <div className="s3d-selected" data-blockers="">{selected ? <><b>{selected.station.name}</b><span>{NAMES[metric] || metric}实测 {valueOf(selected.station, metric).toFixed(1)} {selected.station.unit || 'mm'} · {selected.station.class || '测站'}</span></> : <span>点击测站立杆或排名查看实测值</span>}</div>
      </TwinCanvas>
    </div>
  </div>;
}
