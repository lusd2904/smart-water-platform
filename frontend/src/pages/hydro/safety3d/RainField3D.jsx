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
const terrainY = (x, z) => .28 + .9 * Math.sin(x * .075 + z * .038) ** 2 + .55 * Math.sin(z * .12 - x * .03) ** 2 + .22 * Math.sin(x * .19 + z * .1);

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
    water = new THREE.MeshBasicMaterial({
      color: 0x39d9e8,
      transparent: true,
      opacity: .82
    }),
    lake = new THREE.MeshBasicMaterial({
      color: 0x168fb5,
      transparent: true,
      opacity: .58,
      side: THREE.DoubleSide
    });
  for (const [x, z, rx, rz] of [[-25, -5, 8, 5], [21, 11, 11, 6]]) {
    const geo = new THREE.CircleGeometry(1, 48);
    geo.rotateX(-Math.PI / 2);
    const m = new THREE.Mesh(geo, lake);
    m.position.set(x, terrainY(x, z) + .05, z);
    m.scale.set(rx, 1, rz);
    group.add(m);
  }
  for (let j = 0; j < (lowGpu ? 4 : 7); j++) {
    const pts = [];
    const segments = lowGpu ? 24 : 40;
    for (let i = 0; i <= segments; i++) {
      const t = i / segments,
        x = -46 + t * 92,
        z = -25 + j * 8 + Math.sin((lowGpu ? t * 40 : i) * .22 + j) * 3;
      pts.push(new THREE.Vector3(x, terrainY(x, z) + .08, z));
    }
    const line = new THREE.Mesh(new THREE.TubeGeometry(new THREE.CatmullRomCurve3(pts), lowGpu ? 32 : 100, .11, lowGpu ? 4 : 6, false), water);
    group.add(line);
  }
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
    const poleGeometry = new THREE.CylinderGeometry(.09, .15, 1.1, lowGpu ? 8 : 12);
    const cupGeometry = new THREE.CylinderGeometry(.24, .18, .28, lowGpu ? 10 : 16);
    const dotGeometry = new THREE.SphereGeometry(.17, lowGpu ? 10 : 16, lowGpu ? 8 : 12);
    const haloGeometry = new THREE.TorusGeometry(.32, .035, lowGpu ? 6 : 8, lowGpu ? 16 : 28);
    const poleMaterial = lowGpu ? new THREE.MeshLambertMaterial({ color: 0x63e3d3, emissive: 0x1b827e, emissiveIntensity: .65 }) : new THREE.MeshStandardMaterial({ color: 0x63e3d3, emissive: 0x1b827e, emissiveIntensity: .65, metalness: .65, roughness: .3 });
    const cupMaterial = lowGpu ? new THREE.MeshLambertMaterial({ color: 0xd7eef5 }) : new THREE.MeshStandardMaterial({ color: 0xd7eef5, metalness: .8, roughness: .18 });
    const labels = [],
      beacons = [];
    samples.forEach((s, i) => {
      const g = new THREE.Group();
      g.position.set(s.x, terrainY(s.x, s.z), s.z);
      g.userData.__pickMeta = s.station;
      g.userData.station = s.station;
      const c = stormActive && max > 0 && s.value >= max * .72 ? 0xff493d : rainColor(s.value, max),
        m = poleMaterial;
      const pole = new THREE.Mesh(poleGeometry, m);
      pole.position.y = .55;
      pole.userData.__pickMeta = s.station;
      g.add(pole);
      const cup = new THREE.Mesh(cupGeometry, cupMaterial);
      cup.position.y = 1.22;
      g.add(cup);
      const dot = new THREE.Mesh(dotGeometry, new THREE.MeshBasicMaterial({
        color: c
      }));
      dot.position.y = 1.48;
      dot.userData.__pickMeta = s.station;
      g.add(dot);
      const halo = new THREE.Mesh(haloGeometry, new THREE.MeshBasicMaterial({
        color: c,
        transparent: true,
        opacity: .64
      }));
      halo.position.y = 1.5;
      halo.rotation.x = Math.PI / 2;
      g.add(halo);
      if (stormActive && max > 0 && s.value >= max * .72) {
        const beacon = WaterEffects.createBeaconRing({
          radius: .75,
          height: 3,
          color: 0xff493d
        });
        beacon.group.position.y = 1.5;
        beacon.group.userData.beacon = beacon;
        beacon.group.traverse(o => {
          o.userData.noPick = true;
        });
        beacons.push(beacon);
        g.add(beacon.group);
      }
      stationsRoot.add(g);
      labels.push({
        id: 'rain-' + String(s.station.id ?? i),
        dataId: s.station.id,
        html: escapeHtml(s.station.name || '测站') + ' · ' + s.value.toFixed(1) + ' mm',
        anchor: () => {
          const p = new THREE.Vector3();
          dot.getWorldPosition(p);
          return p;
        },
        onClick: () => pickRef.current?.(s.station.id),
        priority: max > 0 ? 1 + 7 * s.value / max : 1
      });
    });
    const clouds = new THREE.Group();
    clouds.userData.radarClouds = true;
    samples.filter(s => s.value > 0).slice(0, lowGpu ? 8 : 22).forEach((s, i) => {
      const intensity = max ? s.value / max : 0;
      for (let layer = 0; layer < 3; layer++) {
        const blob = new THREE.Mesh(new THREE.SphereGeometry(2.4 + intensity * 3.8 - layer * .25, 16, 10), new THREE.MeshBasicMaterial({
          color: layer === 2 ? 0x9be7ff : 0x5aaef5,
          transparent: true,
          opacity: .1 + intensity * .14,
          depthWrite: false
        }));
        blob.position.set(s.x, 5 + intensity * 2.5 + layer * .8, s.z);
        blob.scale.set(1.7, .48, 1.1);
        blob.userData.phase = i * .74 + layer;
        clouds.add(blob);
      }
    });
    const sweep = new THREE.Mesh(new THREE.CircleGeometry(29, 64, 0, Math.PI / 3), new THREE.MeshBasicMaterial({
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
      clouds.children.forEach(c => {
        c.position.x += Math.sin(t * .3 + c.userData.phase) * .002;
        c.material.opacity = .1 + (Math.sin(t * .6 + c.userData.phase) + 1) * .025;
      });
      sweep.rotation.z = t * .12;
      stationsRoot.children.forEach(g => g.children.forEach(o => {
        if (o.userData.beacon) o.userData.beacon.update(t, true);
        if (o.geometry?.type === 'TorusGeometry') o.scale.setScalar((String(g.userData.station?.id) === String(selectedRef.current) ? 1.6 : 1) + Math.sin(t * 4) * .1);
      }));
      const currentStorm = stormRef.current,
        intensity = currentStorm.hydraulics.rainIntensity;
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
      beacons.forEach(b => {
        b.group.removeFromParent();
        b.dispose();
      });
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
    background: 0x071421,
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
