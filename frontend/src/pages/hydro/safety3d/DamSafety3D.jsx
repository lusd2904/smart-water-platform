import React, { useEffect, useMemo, useRef, useState } from 'react';
import * as THREE from 'three';
import { TwinEngine, TwinCanvas, WaterEffects } from '../../../components/twin3d';
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader';
import { useStormSim } from '../../../components/twin3d/stormSim';
import StormSimBar from '../../../components/twin3d/StormSimBar';
import { createSceneLabels, watchModelFrame } from '../twin3d/sceneLayout.js';
import './safety3d.css';
const EMPTY_POINTS = Object.freeze([]);
const VIEWS = {
  all: {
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
const dispose = object => object?.traverse?.(node => {
  node.geometry?.dispose();
  for (const m of Array.isArray(node.material) ? node.material : [node.material]) {
    if (!m) continue;
    for (const value of Object.values(m)) if (value?.isTexture) value.dispose();
    m.dispose();
  }
});
const colorFor = p => p?.exceeded ? 0xff554e : 0x42e3d0;
const escapeHtml = value => String(value ?? '').replace(/[&<>"']/g, char => ({
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;'
})[char]);
function damParts(gate) {
  const parts = [],
    shell = mat(0x9fb6c6, .5),
    concrete = mat(0x91a7b4, .88),
    stone = mat(0x455e70),
    gallery = mat(0x142c3a),
    cyan = mat(0x42d8e9, .8, {
      emissive: 0x0b8191,
      emissiveIntensity: .7
    });
  shell.userData.shell = true;
  const box = (sx, sy, sz, x, y, z, material) => {
    const o = new THREE.Mesh(new THREE.BoxGeometry(sx, sy, sz), material);
    o.position.set(x, y, z);
    o.castShadow = o.receiveShadow = true;
    o.userData.shell = material === shell;
    o.userData.noPick = true;
    parts.push(o);
    return o;
  };
  box(31, 1.2, 20, 0, -2.5, 0, stone);
  box(9, 2.4, 22, -11, -1.8, 0, stone);
  box(9, 2.4, 22, 11, -1.8, 0, stone);
  for (const sign of [-1, 1]) for (let step = 0; step < 3; step++) box(3.1, .55, 13 - step * 2, sign * (9 + step * 1.5), -.25 + step * .45, 0, stone);
  if (gate) {
    for (let i = -2; i <= 2; i++) box(1.9, 6, 9, i * 2.3, 1.2, 0, shell);
    box(12, .48, 9.4, 0, 4.25, 0, shell);
  } else {
    const s = new THREE.Shape();
    s.moveTo(-7.7, -1.4);
    s.lineTo(7.7, -1.4);
    s.lineTo(4.35, 5.2);
    s.lineTo(-4.35, 5.2);
    s.closePath();
    const g = new THREE.ExtrudeGeometry(s, {
      depth: 8.2,
      bevelEnabled: true,
      bevelSegments: 2,
      bevelSize: .1,
      bevelThickness: .1
    });
    g.translate(0, 0, -4.1);
    g.computeVertexNormals();
    const body = new THREE.Mesh(g, shell);
    body.userData.shell = true;
    parts.push(body);
    box(16, .48, .85, 0, 3.85, -4.5, concrete);
    box(16, .48, .85, 0, 3.85, 4.5, concrete);
    box(7.5, 2.4, .42, 0, 1.2, -4.25, mat(0x178ab0, .7));
    box(6.3, .35, 8.4, 0, 4.25, 0, concrete);
    for (const x of [-3.1, 3.1]) box(.42, 2.8, 8.2, x, 2.9, 0, mat(0x91a9b7, .75));
    box(7.4, .28, 4.3, 0, -.8, -6.4, mat(0x178ab0, .75));
    for (let i = -2; i <= 2; i++) box(.14, 2.2, .35, i * 2.8, 1.1, 4.24, cyan);
  }
  for (const [y, w, d] of [[2.1, 9, 5.9], [.2, 11, 6.6], [-1.1, 12.8, 7.4]]) {
    box(w, .18, d, 0, y - .36, .35, gallery);
    for (const z of [-d / 2, d / 2]) box(w, .11, .12, 0, y, z, cyan);
    for (let x = -w / 2 + .3; x < w / 2; x += 1.15) box(.075, .75, .075, x, y + .05, .35, cyan);
  }
  for (let i = -5; i <= 5; i++) {
    const x = i * .86,
      z = i % 2 ? 1.85 : -1.85,
      pipe = new THREE.Mesh(new THREE.CylinderGeometry(.055, .07, 2.25, 10), mat(i % 2 ? 0x36d5c7 : 0xf0bd61));
    pipe.position.set(x, -1.02, z);
    pipe.userData.pressure = true;
    parts.push(pipe);
    const casing = new THREE.Mesh(new THREE.CylinderGeometry(.11, .11, 2.4, 12, 1, true), mat(0x9ce4ef, .22));
    casing.position.copy(pipe.position);
    parts.push(casing);
    const gauge = new THREE.Mesh(new THREE.TorusGeometry(.13, .025, 8, 16), mat(0xf0bd61));
    gauge.position.set(x, .23, z);
    parts.push(gauge);
  }
  const seepGeo = new THREE.PlaneGeometry(13, 5.3, 48, 20);
  seepGeo.rotateX(-Math.PI / 2);
  const p = seepGeo.attributes.position;
  for (let i = 0; i < p.count; i++) p.setY(i, -.72 + .33 * Math.sin(p.getX(i) * .33) + .22 * Math.cos(p.getZ(i) * .7));
  seepGeo.computeVertexNormals();
  const seep = new THREE.Mesh(seepGeo, mat(0x3d83e8, .3, {
    emissive: 0x143d9d,
    depthWrite: false
  }));
  seep.position.z = .35;
  seep.userData.pressure = true;
  parts.push(seep);
  const curve = new THREE.CatmullRomCurve3([[-6, -.35, -2], [-3, -.55, -.7], [0, -.7, .2], [3, -.94, 1.1], [6, -1.12, 2.1]].map(v => new THREE.Vector3(...v)));
  parts.push(new THREE.Mesh(new THREE.TubeGeometry(curve, 48, .045, 8, false), mat(0x60b6ff, 1, {
    emissive: 0x1577ff,
    emissiveIntensity: 1.3
  })));
  for (const [x, z] of [[-2.5, 2.4], [2.5, -2.4]]) {
    const shaft = new THREE.Mesh(new THREE.CylinderGeometry(.27, .27, 6.4, 16, 1, true), mat(0x72c9de, .15));
    shaft.position.set(x, 1, z);
    parts.push(shaft);
    const cord = new THREE.Mesh(new THREE.CylinderGeometry(.025, .025, 6.25, 8), new THREE.MeshBasicMaterial({
      color: 0x5affed
    }));
    cord.position.set(x, 1, z);
    parts.push(cord);
    for (const y of [-1.8, 1.1, 3.8]) {
      const target = new THREE.Mesh(new THREE.TorusGeometry(.22, .035, 8, 24), mat(0xffdb73, .9));
      target.position.set(x, y, z);
      parts.push(target);
    }
  }
  const laser = new THREE.Mesh(new THREE.CylinderGeometry(.025, .025, 10, 8), new THREE.MeshBasicMaterial({
    color: 0x4cff81
  }));
  laser.position.set(0, .2, 3.18);
  laser.rotation.z = Math.PI / 2;
  parts.push(laser);
  parts.forEach(o => {
    o.userData.noPick = true;
  });
  return parts;
}
function progressiveAdd(engine, objects, alive, onProgress, onError) {
  const loader = createProgressiveLoader(engine.root, objects.map((object, i) => ({
    name: '分批装配 ' + (i + 1),
    priority: i,
    build: async () => {
      if (i % 12 === 0) await new Promise(resolve => requestAnimationFrame(resolve));
      return alive() ? object : null;
    }
  })), {
    batchMs: 4,
    onProgress: progress => onProgress(progress.pct),
    onError: cause => {
      if (alive()) onError?.(cause.message || '三维装配失败');
    },
    onDone: () => {
      if (alive()) {
        engine.setShellOpacity(engine.shellAlpha);
        engine.setClipX(engine._clipValues?.x ?? null);
        engine.refreshShadow();
        onProgress(1);
      }
    }
  });
  loader.start();
  return () => {
    loader.cancel();
    objects.forEach(object => {
      if (!object.parent) dispose(object);
    });
  };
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
    [loadError, setLoadError] = useState('');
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
    opacityRef = useRef(opacity);
  pickRef.current = onPickPoint;
  selectedRef.current = selectedPointId;
  stormRef.current = storm;
  opacityRef.current = opacity;
  const ready = engine => {
    if (!(engine instanceof TwinEngine)) return;
    engineRef.current = engine;
    setVersion(v => v + 1);
  };
  useEffect(() => {
    const engine = engineRef.current;
    if (!engine || engine.disposed) return;
    let alive = true;
    setLoadProgress(0);
    const objects = damParts(gate),
      cancel = progressiveAdd(engine, objects, () => alive && engineRef.current === engine && !engine.disposed, progress => {
        if (alive) setLoadProgress(progress);
      }, setLoadError);
    setLoadError('');
    const water = WaterEffects.createWaterSurface({
      width: 18,
      depth: 12,
      color: 0x148eb5,
      opacity: .65,
      segX: 36,
      segZ: 26,
      waveAmp: .1
    });
    water.mesh.position.set(0, .95, -10.1);
    water.mesh.userData.noPick = true;
    engine.root.add(water.mesh);
    let atmosphere = null;
    try {
      atmosphere = WaterEffects.createWeatherAtmosphere?.(engine.scene, {
        area: [24, 18],
        height: 22
      });
    } catch {
      atmosphere = null;
    }
    const useAtmosphere = Boolean(atmosphere?.update),
      rain = useAtmosphere ? atmosphere : WaterEffects.createRainField({
        count: 700,
        area: [24, 18],
        height: 15,
        color: 0x88d9ff
      }),
      rainObject = atmosphere?.group || atmosphere?.points || rain.points;
    if (rainObject) {
      rainObject.traverse(o => {
        o.userData.noPick = true;
      });
      engine.root.add(rainObject);
    }
    const sensors = new THREE.Group();
    sensors.name = 'dam-sensors';
    engine.root.add(sensors);
    const beacons = [];
    const indexed = points.map((pt, i) => ({
      pt,
      i
    }));
    indexed.forEach(({
      pt,
      i
    }) => {
      const t = indexed.length > 1 ? i / (indexed.length - 1) : .5,
        k = String(pt.kind || '');
      let x = -5.8 + 11.6 * t,
        y = 1.5 + i % 3 * .48,
        z = i % 2 ? 3.4 : -3.4;
      if (k.includes('渗压') || k.includes('扬压力')) [x, y, z] = [-4.8 + 9.6 * t, -.1 + i % 2 * .28, i % 2 ? 1.85 : -1.85];else if (k.includes('变形') || k.includes('位移')) [x, y, z] = [-6.2 + 12.4 * t, 4.3 - Math.abs(-6.2 + 12.4 * t) * .11, i % 2 ? 4.75 : -4.75];else if (k.includes('渗流')) [x, y, z] = [6.6 + i % 2 * .25, -.4 + i % 3 * .25, -2.5 + 5 * t];
      const stormPressure = stormActive && /渗压|扬压力/.test(k),
        c = colorFor(pt),
        warning = !!pt.exceeded || stormPressure,
        g = new THREE.Group();
      const coords = pt.position || pt.coordinates;
      if (Array.isArray(coords) && coords.length >= 3 && coords.slice(0, 3).every(v => Number.isFinite(Number(v)))) [x, y, z] = coords.slice(0, 3).map(Number);
      g.position.set(x, y, z);
      g.userData.__pickMeta = pt;
      const pole = new THREE.Mesh(new THREE.CylinderGeometry(.055, .1, .62, 10), mat(c, 1, {
        emissive: c,
        emissiveIntensity: warning ? 1.6 : .5
      }));
      pole.position.y = .31;
      pole.userData.__pickMeta = pt;
      g.add(pole);
      const head = new THREE.Mesh(new THREE.SphereGeometry(.17, 14, 10), new THREE.MeshBasicMaterial({
        color: c
      }));
      head.position.y = .7;
      head.userData.__pickMeta = pt;
      g.add(head);
      const rawVector = pt.vector || pt.displacementVector || [pt.dx, pt.dy, pt.dz];
      const vector = Array.isArray(rawVector) && rawVector.length === 3 && rawVector.every(v => Number.isFinite(Number(v))) && rawVector.some(v => Number(v) !== 0) ? new THREE.Vector3(...rawVector.map(Number)).normalize() : new THREE.Vector3(.5, .75, .25).normalize();
      const arrowLength = Math.min(1.8, Math.max(.6, Math.abs(Number(pt.value) || 0) * .05));
      const dir = new THREE.ArrowHelper(vector, new THREE.Vector3(0, .68, 0), arrowLength, c, .3, .2);
      dir.userData.__pickMeta = pt;
      g.add(dir);
      {
        const beacon = WaterEffects.createBeaconRing({
          radius: .6,
          height: 2.5,
          color: 0xff514d
        });
        beacon.group.position.y = -.4;
        beacon.group.userData.beacon = beacon;
        beacon.group.visible = warning;
        beacon.group.traverse(o => {
          o.userData.noPick = true;
        });
        beacons.push(beacon);
        g.add(beacon.group);
      }
      sensors.add(g);
    });
    const labels = createSceneLabels(engine, indexed.map(({
      pt,
      i
    }) => ({
      id: 'dam-' + String(pt.id ?? i),
      dataId: pt.id,
      html: escapeHtml(pt.name || pt.kind || '测点') + ' · ' + escapeHtml(pt.value ?? '--') + ' ' + escapeHtml(pt.unit || ''),
      anchor: () => {
        const p = new THREE.Vector3();
        sensors.children[i]?.children[1]?.getWorldPosition(p);
        return p;
      },
      onClick: () => pickRef.current?.(pt.id),
      priority: pt.exceeded ? 9 : 1
    })), () => [selectedRef.current, hoveredRef.current]);
    const stopFraming = watchModelFrame(engine, objects, {
      views: sceneViews, direction: [1, .65, 1.2],
      insets: { top: 118, bottom: 190, left: 24, right: 24 },
      activeView: () => viewRef.current,
    });
    let level = .95,
      shellAlpha = opacity;
    engine.setTick((t, dt) => {
      labels.update();
      water.update(t);
      const intensity = stormRef.current.hydraulics.rainIntensity;
      const stress = (stormRef.current.hydraulics.hydro.reservoirInflowMult - 1) / 3.5;
      level += (.95 + stress * 1.7 - level) * Math.min(1, dt * 3);
      water.setLevel(level);
      water.setColor(stress > .1 ? 0x259bc4 : 0x148eb5);
      shellAlpha += (opacityRef.current - shellAlpha) * Math.min(1, dt * 8);
      if (Math.abs(shellAlpha - opacityRef.current) > .001) engine.setShellOpacity(shellAlpha);
      useAtmosphere ? rain.update(t, dt, intensity) : rain.update(dt, intensity);
      objects.filter(o => o.userData.pressure).forEach(o => o.material.color.set(0x3d83e8).lerp(new THREE.Color(0xff493d), stress));
      sensors.children.forEach((g, i) => {
        const stress = (stormRef.current.hydraulics.hydro.reservoirInflowMult - 1) / 3.5,
          p = points[i],
          pressure = /渗压|扬压力/.test(String(p.kind || '')),
          warning = !!p.exceeded || pressure && stress > .35;
        const color = new THREE.Color(colorFor(p)).lerp(new THREE.Color(0xff493d), pressure ? stress : 0);
        g.children[0].material.color.copy(color);
        g.children[0].material.emissive.copy(color);
        g.children[1].material.color.copy(color);
        const beacon = g.children.find(o => o.userData.beacon);
        if (beacon) beacon.visible = warning;
        g.children.forEach(c => {
          if (c.userData.beacon) c.userData.beacon.update(t, true);
          if (c.geometry?.type === 'SphereGeometry') c.scale.setScalar((String(points[i]?.id) === String(selectedRef.current) ? 1.6 : 1) + Math.sin(t * 3) * .1);
        });
      });
    });
    engine.setShellOpacity(opacity);
    engine.setClipX(section ? .25 : null);
    modelRef.current = {
      engine,
      objects,
      sensors,
      water,
      rain,
      cancel
    };
    return () => {
      alive = false;
      if (typeof cancel === 'function') cancel();else cancel?.cancel?.();
      engine.setTick(null);
      labels.dispose();
      stopFraming();
      engine.root.remove(sensors, water.mesh, rainObject);
      if (useAtmosphere) atmosphere?.dispose?.();else rain.dispose?.();
      water.dispose();
      beacons.forEach(b => {
        b.group.removeFromParent();
        b.dispose();
      });
      dispose(sensors);
      objects.forEach(o => {
        if (o.parent === engine.root) {
          engine.root.remove(o);
          dispose(o);
        }
      });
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
      background: 0x06111f,
      clipping: true,
      onHover: data => { hoveredRef.current = data?.id ?? null; },
      onSelect: data => {
        if (data?.id != null) pickRef.current?.(data.id);
      }
    }), []);
  return <div className="s3d-card dam-safety-3d">
    <div className="s3d-stage">
      <TwinCanvas introScene="damSafety" className="s3d-shared-canvas" engineOpts={engineOpts} views={sceneViews} activeView={view} onView={setView}
        loadProgress={loadProgress} loading={loadProgress < 1 && !loadError} error={loadError}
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
