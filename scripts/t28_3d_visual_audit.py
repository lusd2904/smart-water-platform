#!/usr/bin/env python3
"""T28-43 全站 3D 晴天 / 55 mm/h 暴雨 / 90 mm/h 特大暴雨 / 场景导览验收。

只连接已启动的平台，不启动服务或 Docker，不修改前端。依赖（仅在线巡检）：
  python3 -m pip install playwright
  python3 -m playwright install chromium
凭据支持 {"账号": "口令", ...} 或 {"username": "账号", "password": "口令"}；
也支持 SW_SMOKE_PASSWORD[_大写账号]，--users 可筛选账号。口令不写入报告。
每次运行使用独立 run-* 目录，原子发布 report.json / index.html，支持并发运行。
--dry-run 只检查本地路由清单并生成报告；--self-test 离线验证 PNG、路由和报告逻辑。
--self-test-browser 使用本地 Chromium 和拦截的内存页面验证浏览器逻辑，不连接平台。
离线通过不代表平台通过：报告明确标记 mode、complete、status。
退出码：0 验收通过 / 离线检查通过；1 验收失败；2 配置错误。
"""

import argparse
import asyncio
import hashlib
import html
import json
import math
import os
import re
import struct
import sys
import tempfile
import zlib
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import parse_qs, quote, urlsplit, urlunsplit


ROOT = Path(__file__).resolve().parent.parent
PNG_SIGNATURE = b'\x89PNG\r\n\x1a\n'
STORAGE_KEY = 'sw-platform:storm-sim:v1'
WEATHERS = (
    {'key': 'clear', 'label': '白昼晴天', 'rainMmH': 0, 'durationH': 0},
    # The current UI preset is 50, so deliberately use the custom 55 mm/h state.
    {'key': 'heavy', 'label': '暴雨 55 mm/h', 'rainMmH': 55, 'durationH': 3},
    {'key': 'extreme', 'label': '特大暴雨 90 mm/h', 'rainMmH': 90, 'durationH': 4.5},
)


def scene(key, route, *clicks, twin=True):
    return {'id': key, 'route': route, 'clicks': list(clicks), 'twin': twin}


# Confirmed against App.jsx, registry.js and each module index.js. Tabs below
# are UI state, NOT invented query parameters. Both /supply/leak views matter.
SCENES = (
    scene('cockpit-overview', '/cockpit/overview', twin=False),
    scene('city', '/cockpit/city-twin', '城市水务 3D 沙盘'),
    scene('crossdomain', '/cockpit/crossdomain', twin=False),
    scene('supply-overview', '/supply/overview', twin=False),
    scene('raw-water', '/supply/source?view=raw', twin=False),
    scene('waterplant', '/supply/source?view=plant', '三维水厂孪生'),
    scene('dma', '/supply/leak', 'DMA 水力 3D'),
    scene('dma-network', '/supply/leak?view=network', 'DMA 水力 3D'),
    scene('secondary', '/supply/secondary', '泵房室内 3D 孪生'),
    scene('quality', '/supply/quality', '水质链 3D|全流程水质 3D'),
    scene('ruralSupply', '/supply/rural-supply', '水站 3D 透视'),
    scene('dispatch', '/drainage/dispatch', '厂站网河 3D 沙盘'),
    scene('pump', '/drainage/pump', '站内 3D 剖面孪生'),
    scene('network', '/drainage/network', '地下管网 3D 透视'),
    scene('drainage-twin', '/drainage/twin', '地下管网 3D 透视'),
    scene('underpass', '/drainage/flood', '下凹立交 3D 实景'),
    scene('outfall', '/drainage/outfall', '排口河道 3D 断面'),
    scene('ruralStation', '/drainage/rural', '一体化农污站 3D 透视'),
    scene('wwtp', '/wwtp/twin'),
    scene('reservoir', '/hydro/reservoir', '水库大坝 3D 枢纽'),
    scene('levee', '/hydro/levee', '堤防渗压剖切 3D'),
    scene('gate', '/hydro/flood', '水闸生态泄流 3D'),
    scene('floodRoute', '/hydro/flood', '^演进剖面$'),
    scene('rain', '/hydro/rain', 'IDW.*(?:三维|3D).*等雨量场'),
    scene('damSafety', '/hydro/project', '大坝安全 3D 监测'),
    scene('cockpit-region', '/cockpit/region', twin=False),
    scene('cockpit-safety', '/cockpit/safety', '^重大危险源$', twin=False),
    scene('supply-dispatch', '/supply/dispatch', '^紧急调度$', twin=False),
    scene('supply-raw', '/supply/raw', twin=False),
)

MONITOR_JS = r"""(() => {
 const a = window.__t28 = {contexts:[], losses:[], stormListeners:new Set(), seq:0};
 const get = HTMLCanvasElement.prototype.getContext;
 HTMLCanvasElement.prototype.getContext = function(kind, ...args) {
  const result = get.call(this, kind, ...args);
  if (result && /^(webgl2?|experimental-webgl)$/.test(kind) && !a.contexts.some(x=>x.canvas===this))
   a.contexts.push({canvas:this, kind, context:result, id:++a.seq});
  return result;
 };
 document.addEventListener('webglcontextlost', e => {
  const c=e.target, r=c.getBoundingClientRect();
  a.losses.push({at:performance.now(), connected:c.isConnected,
   active:c.isConnected && r.width>0 && r.height>0, width:r.width, height:r.height});
 }, true);
 // Count actual app subscriptions, not this monitor's own event listeners.
 const add=window.addEventListener, remove=window.removeEventListener;
 window.addEventListener=function(type, listener, ...args) {
  if(type==='sw-platform:storm-sim-change'||type==='sw:storm-change')a.stormListeners.add(listener);
  return add.call(this,type,listener,...args);
 };
 window.removeEventListener=function(type, listener, ...args) {
  if(type==='sw-platform:storm-sim-change'||type==='sw:storm-change')a.stormListeners.delete(listener);
  return remove.call(this,type,listener,...args);
 };
})()"""

DOM_HELPERS_JS = r"""
 const visible=e=>{if(!e)return false;const r=e.getBoundingClientRect(),s=getComputedStyle(e);
  return r.width>0&&r.height>0&&r.right>0&&r.bottom>0&&r.x<innerWidth&&r.y<innerHeight&&
   s.display!=='none'&&s.visibility!=='hidden'&&s.opacity!=='0'&&
   (!e.checkVisibility||e.checkVisibility({opacityProperty:true,visibilityProperty:true}));};
 const rect=e=>{const r=e.getBoundingClientRect();return {x:r.x,y:r.y,width:r.width,height:r.height,right:r.right,bottom:r.bottom};};
 const describe=e=>({text:(e.innerText||e.getAttribute('aria-label')||'').replace(/\s+/g,' ').trim().slice(0,100),
  className:typeof e.className==='string'?e.className:'svg',rect:rect(e)});
"""

CANVAS_JS = 'twin => {' + DOM_HELPERS_JS + r"""
 const a=window.__t28;if(!a)return null;
 const candidates=a.contexts.filter(x=>visible(x.canvas)&&(!twin||x.canvas.closest('.tw3-host,.t3-host')||
  x.canvas.matches('.tw3-canvas,.t3-canvas')||x.canvas.closest('[data-scene]')));
 candidates.sort((a,b)=>{const ar=rect(a.canvas),br=rect(b.canvas);return br.width*br.height-ar.width*ar.height;});
 const entry=candidates[0];if(!entry)return null;
 const c=entry.canvas;c.setAttribute('data-t28-canvas',String(entry.id));
 return {id:entry.id,kind:entry.kind,rect:rect(c),intrinsic:{width:c.width,height:c.height},
  contextLost:entry.context.isContextLost()};
}"""

READY_JS = 'twin => {' + DOM_HELPERS_JS + r"""
 const a=window.__t28;if(!a)return false;
 const ready=a.contexts.some(x=>visible(x.canvas)&&rect(x.canvas).width>300&&rect(x.canvas).height>200&&
  (!twin||x.canvas.closest('.tw3-host,.t3-host')||x.canvas.matches('.tw3-canvas,.t3-canvas')||x.canvas.closest('[data-scene]')));
 const loading=[...document.querySelectorAll('.tw3-loading,.t3-loading,.m3d-loading,.loading,.dma3d-loading,.quality-chain-loading')]
  .some(visible);
 const assembling=[...document.querySelectorAll('[role="progressbar"][aria-valuenow]')]
  .some(e=>visible(e)&&Number(e.getAttribute('aria-valuenow'))<100);
 return ready&&!loading&&!assembling;
}"""

STORM_JS = 'state => {' + DOM_HELPERS_JS + r"""
 const payload={preset:state.key==='heavy'?'custom':state.key,rainMmH:state.rainMmH,
  durationH:state.durationH,playing:false,label:state.label};
 for(const key of ['sw-platform:storm-sim:v1','sw_storm_sim'])sessionStorage.setItem(key,JSON.stringify(payload));
 window.dispatchEvent(new CustomEvent('sw-platform:storm-sim-change',{detail:payload}));
 window.dispatchEvent(new CustomEvent('sw:storm-change',{detail:payload}));
 return {state:payload,listeners:window.__t28.stormListeners.size};
}"""

STORM_CHECK_JS = 'expected => {' + DOM_HELPERS_JS + r"""
 const state=JSON.parse(sessionStorage.getItem('sw-platform:storm-sim:v1')||'null');
 const controls=[...document.querySelectorAll('.storm-sim-bar input[aria-label="降雨量 mm/h"]')].filter(visible);
 return {state,uiValues:controls.map(e=>Number(e.value)),
  correct:!!state&&state.rainMmH===expected&&!state.playing&&controls.every(e=>Number(e.value)===expected)};
}"""

GEOMETRY_JS = 'id => {' + DOM_HELPERS_JS + r"""
 const c=document.querySelector('[data-t28-canvas="'+id+'"]');if(!c)return {missing:['scene canvas']};
 const twin=c.closest('.tw3-root,.t3-root,.t3-wrap,.t3-stage');
 const stage=c.closest('[role="dialog"],.f3d-shell,.underground-net3d,.dma3d-shell')||twin?.parentElement||document;
 const controls=[...stage.querySelectorAll('.tw3-bar button,.tw3-bar input,.t3-bar button,.f3d-viewbar button,'+
  '[role="toolbar"] button,.scene-intro-button,.storm-sim-bar button,.storm-sim-bar input,.f3d-close,'+
  '.maplibregl-ctrl button,.m3d-ctrl button')].filter(visible);
 const hud=[...stage.querySelectorAll('.hud-col.l,.hud-col.r,.hud-left,.hud-right,.t3-side,.f3d-card,'+
  '.tw3-legend,.t3-legend,.underground-net3d__legend,[data-testid="hud-left"],[data-testid="hud-right"]')].filter(visible);
 const nodes=[...new Set([...controls,...hud])];const overlaps=[],clipped=[],occluded=[];
 for(const e of controls){const r=rect(e),parent=e.closest('[role="toolbar"],.tw3-bar,.t3-bar');
  const scroll=parent&&parent.scrollWidth>parent.clientWidth+2;
  if(!scroll&&(r.x< -2||r.y< -2||r.right>innerWidth+2||r.bottom>innerHeight+2))clipped.push(describe(e));
  if(e.disabled)continue;
  const points=[[.5,.5],[.25,.5],[.75,.5]],hits=points.map(([x,y])=>{
   const px=r.x+r.width*x,py=r.y+r.height*y;
   if(px<0||py<0||px>=innerWidth||py>=innerHeight)return null;
   return document.elementFromPoint(px,py);
  });
  if(!scroll&&!hits.some(x=>x&&(x===e||e.contains(x))))occluded.push(describe(e));
 }
 for(let i=0;i<nodes.length;i++)for(let j=i+1;j<nodes.length;j++){
  const a=nodes[i],b=nodes[j];if(a.contains(b)||b.contains(a)||(!controls.includes(a)&&!controls.includes(b)))continue;
  const ar=rect(a),br=rect(b),w=Math.max(0,Math.min(ar.right,br.right)-Math.max(ar.x,br.x)),
   h=Math.max(0,Math.min(ar.bottom,br.bottom)-Math.max(ar.y,br.y));
  const fraction=w*h/Math.min(ar.width*ar.height,br.width*br.height);
  if(w>3&&h>3&&fraction>.12)overlaps.push({a:describe(a),b:describe(b),area:w*h,fraction});
 }
 return {controls:controls.map(describe),hud:hud.map(describe),overlaps,clipped,occluded,
  missing:twin&&!controls.length?['3D toolbar controls']:[]};
}"""

INTRO_JS = 'id => {' + DOM_HELPERS_JS + r"""
 const c=document.querySelector('[data-t28-canvas="'+id+'"]'),cr=c&&rect(c);
 const selectors='.scene-tour-bar,.scene-intro-tour,.scene-intro-bar,.scene-intro-guide,.scene-guide-bar,'+
  '.scene-intro-controls,.scene-intro-inline,.scene-intro-tourbar,.scene-tour,.scene-guide,'+
  '.scene-intro-guidebar,[data-scene-tour],[data-testid="scene-tour"],[data-testid="scene-tour-bar"],'+
  '[role="region"][aria-label*="导览"],[role="toolbar"][aria-label*="导览"],nav[aria-label*="场景介绍"]';
 const bars=[...document.querySelectorAll(selectors)].filter(visible).filter(e=>{
  const r=rect(e);return cr&&r.y>=cr.y+cr.height*.5&&r.height<=cr.height*.45&&
   r.y<cr.bottom+80&&!!e.querySelector('button')&&(e.innerText||'').trim().length>5;
 });
 const diagrams=[...document.querySelectorAll('.scene-intro-dialog svg,.scene-intro-diagram svg,'+
  '.scene-intro-svg,svg[data-scene-intro],[data-testid="scene-intro-diagram"] svg,'+
  '[role="dialog"][aria-label*="场景介绍"] svg,[aria-label*="场景介绍"] svg')].filter(visible).filter(e=>{
  const r=rect(e);return r.width>200&&r.height>100&&e.querySelectorAll('path,rect,line,circle,polygon').length>=3&&
   e.querySelectorAll('text').length>=2;
 });
 const blackbox=[...document.querySelectorAll('.scene-intro-viewport canvas,.scene-intro-no-webgl,'+
  '.scene-intro-static,.scene-intro-loading')].filter(visible);
 return {originalScene:!!c&&c.isConnected&&visible(c)&&cr.width>300&&cr.height>200,
  bars:bars.map(describe),diagrams:diagrams.map(describe),blackbox:blackbox.map(describe),
  proof:JSON.stringify([...bars,...diagrams].map(describe))};
}"""

VISIBLE_ERRORS_JS = '() => {' + DOM_HELPERS_JS + r"""
 const pattern=/渲染失败|场景异常|初始化失败|加载失败|页面不存在|当前角色无.*权限|建设中|WebGL.*(失败|不支持)|TypeError|ReferenceError/i;
 return [...document.querySelectorAll('.tw3-error,.t3-loading.err,[role="alert"],.hud-empty,.building,.loading')]
  .filter(visible).map(e=>(e.innerText||'').slice(0,200)).filter(t=>pattern.test(t));
}"""


def now():
    return datetime.now(timezone.utc).isoformat()


def sanitize(value, secrets=()):
    """Never persist raw exceptions, URLs, request bodies or console credentials."""
    if isinstance(value, dict):
        return {sanitize(str(k), secrets): sanitize(v, secrets) for k, v in value.items()}
    if isinstance(value, (tuple, list)):
        return [sanitize(v, secrets) for v in value]
    if not isinstance(value, str):
        return value
    for secret in sorted(set(secrets), key=len, reverse=True):
        if secret:
            value = value.replace(secret, '[redacted]')
    value = re.sub(r'(?i)bearer\s+[^\s,;"\']+', 'Bearer [redacted]', value)
    value = re.sub(r'(?i)((?:password|passwd|token|secret|authorization)["\']?\s*[:=]\s*)[^\s,;}]+',
                   r'\1[redacted]', value)
    value = re.sub(r'(https?://)[^\s/@]+:[^\s/@]+@', r'\1[redacted]@', value)
    return value


def safe_url(url):
    parts = urlsplit(url)
    return urlunsplit((parts.scheme, parts.hostname or '', parts.path, '', ''))


def credentials(args):
    data = {}
    file = Path(args.creds).expanduser()
    if file.is_file():
        try:
            data = json.loads(file.read_text(encoding='utf-8'))
        except (OSError, ValueError):
            raise ValueError('凭据文件须为有效 JSON 对象（内容不回显）') from None
        if not isinstance(data, dict) or not data:
            raise ValueError('凭据 JSON 须为非空对象')
        if set(data) == {'username', 'password'}:
            if not isinstance(data['username'], str):
                raise ValueError('凭据 username 须为字符串')
            data = {data['username']: data['password']}
    elif str(file) != '/tmp/swd/.e2e-creds.json':
        raise ValueError('指定凭据文件不存在')
    users = args.users.split(',') if args.users else list(data) or ['jituan']
    users = [user.strip() for user in users]
    if not users or len(set(users)) != len(users) or any(not re.fullmatch(r'[\w.@-]+', u) for u in users):
        raise ValueError('账号须为不同的有效用户名')
    result = {}
    for user in users:
        password = data.get(user) or os.environ.get('SW_SMOKE_PASSWORD_' + user.upper()) or os.environ.get('SW_SMOKE_PASSWORD')
        if not isinstance(password, str) or not password.strip():
            raise ValueError('账号缺少有效口令，请检查 --creds 或 SW_SMOKE_PASSWORD')
        result[user] = password
    return result


def registered_routes(root=ROOT):
    """Read only modules actually imported by registry.js, including rural."""
    pages = root / 'frontend/src/pages'
    registry = (pages / 'registry.js').read_text(encoding='utf-8')
    modules = re.findall(r"from\s+['\"]\./([^'\"]+)/index\.js['\"]", registry)
    result = {}
    for module in modules:
        text = (pages / module / 'index.js').read_text(encoding='utf-8')
        imports = dict(re.findall(r"const\s+(\w+)\s*=\s*lazy\(\(\)\s*=>\s*import\(['\"]([^'\"]+)['\"]", text))
        for route, component in re.findall(r"['\"](/[^'\"]+)['\"]\s*:\s*(?:withQuality\()?\s*(\w+)", text):
            relative = imports.get(component)
            if relative:
                target = pages / module / relative
                if not target.suffix:
                    target = target.with_suffix('.jsx')
                result[route] = target
    for route, relative in re.findall(r"\w+\[['\"](/[^'\"]+)['\"]\]\s*=\s*React\.lazy\(\(\)\s*=>\s*import\(['\"]([^'\"]+)['\"]", registry):
        result[route] = pages / relative
    return result


def has_3d(file, seen=None):
    """Trace page-local children so overview -> PlantMap is not missed."""
    seen = set() if seen is None else seen
    file = file.resolve()
    if file in seen or not file.is_file():
        return False
    seen.add(file)
    text = file.read_text(encoding='utf-8')
    if re.search(r'\b(?:useMap3D|useSupMap3D|TwinCanvas)\b|components/(?:map3d|twin3d)/', text):
        return True
    paths = re.findall(r"(?:from\s*|import\(\s*)['\"](\.[^'\"]+)['\"]", text)
    for relative in paths:
        target = file.parent / relative
        # Avoid walking shared component barrels, API clients, and styles.
        if '/pages/' not in str(target.resolve()) or target.suffix in ('.css', '.json'):
            continue
        candidates = [target] if target.suffix else [target.with_suffix('.jsx'), target.with_suffix('.js'), target / 'index.js']
        if any(has_3d(candidate, seen) for candidate in candidates):
            return True
    return False


def manifest(root=ROOT):
    routes = registered_routes(root)
    app = (root / 'frontend/src/App.jsx').read_text(encoding='utf-8')
    if '/:nav1/:nav2' not in app:
        raise ValueError('App.jsx 二级路由结构改变，请更新清单')
    items = [dict(item, registered=urlsplit(item['route']).path in routes) for item in SCENES]
    covered = {urlsplit(item['route']).path for item in items}
    for route, file in sorted(routes.items()):
        if route not in covered and has_3d(file):
            items.append(dict(scene('discovered-' + route.strip('/').replace('/', '-'), route, twin=False), registered=True))
    return items


def route_matches(actual, expected):
    a, b = urlsplit(actual), urlsplit(expected)
    return a.path == b.path and all(parse_qs(a.query).get(k) == v for k, v in parse_qs(b.query).items())


def decode_png(raw, max_samples=16000):
    """Bounded, CRC-checked standard-library decoder for Chromium 8-bit PNGs.

    Supports RGB/RGBA/gray/gray-alpha/palette, filters 0..4, alpha composited
    over white. Rejects unsupported interlacing, malformed and oversized data.
    """
    if not raw.startswith(PNG_SIGNATURE) or max_samples < 1:
        raise ValueError('无效 PNG')
    offset, header, palette, transparency, chunks, ended = 8, None, None, b'', [], False
    while offset + 12 <= len(raw):
        length = struct.unpack_from('>I', raw, offset)[0]
        kind = raw[offset + 4:offset + 8]
        data = raw[offset + 8:offset + 8 + length]
        if offset + length + 12 > len(raw):
            raise ValueError('PNG chunk 截断')
        crc = struct.unpack_from('>I', raw, offset + 8 + length)[0]
        if zlib.crc32(kind + data) & 0xffffffff != crc:
            raise ValueError('PNG CRC 错误')
        if header is None and kind != b'IHDR':
            raise ValueError('缺少 PNG IHDR')
        if kind == b'IHDR':
            if header is not None or len(data) != 13:
                raise ValueError('PNG IHDR 错误')
            header = struct.unpack('>IIBBBBB', data)
        elif kind == b'PLTE':
            palette = [tuple(data[i:i + 3]) for i in range(0, len(data), 3)]
        elif kind == b'tRNS':
            transparency = data
        elif kind == b'IDAT':
            chunks.append(data)
        elif kind == b'IEND':
            ended = True
            break
        offset += length + 12
    if not header or not ended:
        raise ValueError('不完整 PNG')
    width, height, depth, color, compression, filtering, interlace = header
    channels = {0: 1, 2: 3, 3: 1, 4: 2, 6: 4}.get(color)
    if not channels or depth != 8 or compression or filtering or interlace or not 0 < width * height <= 20000000:
        raise ValueError('PNG 格式或尺寸不支持')
    stride = width * channels
    size = (stride + 1) * height
    dec = zlib.decompressobj()
    decoded = dec.decompress(b''.join(chunks), size + 1)
    if len(decoded) != size or not dec.eof or dec.unused_data:
        raise ValueError('PNG 解压长度错误')
    prior = bytearray(stride)
    step = max(1, math.ceil(math.sqrt(width * height / max_samples)))
    pixels = []
    for y in range(height):
        offset = y * (stride + 1)
        method, scan = decoded[offset], bytearray(decoded[offset + 1:offset + stride + 1])
        if method > 4:
            raise ValueError('PNG filter 错误')
        if method:
            for i in range(stride):
                left, above, upper = scan[i - channels] if i >= channels else 0, prior[i], prior[i - channels] if i >= channels else 0
                if method == 1:
                    pred = left
                elif method == 2:
                    pred = above
                elif method == 3:
                    pred = (left + above) // 2
                else:
                    p = left + above - upper
                    distances = (abs(p - left), abs(p - above), abs(p - upper))
                    pred = (left, above, upper)[distances.index(min(distances))]
                scan[i] = (scan[i] + pred) & 255
        if y % step == 0:
            for x in range(0, width, step):
                sample = scan[x * channels:(x + 1) * channels]
                alpha = 255
                if color == 3:
                    index = sample[0]
                    if not palette or index >= len(palette) or len(palette[index]) != 3:
                        raise ValueError('PNG palette 错误')
                    rgb = palette[index]
                    alpha = transparency[index] if index < len(transparency) else 255
                elif color in (0, 4):
                    rgb = (sample[0],) * 3
                    if color == 4:
                        alpha = sample[1]
                    elif transparency and sample[0] == int.from_bytes(transparency, 'big'):
                        alpha = 0
                else:
                    rgb = sample[:3]
                    if color == 6:
                        alpha = sample[3]
                    elif len(transparency) == 6 and tuple(rgb) == struct.unpack('>HHH', transparency):
                        alpha = 0
                pixels.append(tuple(round(c * alpha / 255 + 255 - alpha) for c in rgb))
        prior = scan
    return {'width': width, 'height': height, 'pixels': pixels}


def image_stats(image):
    pixels = image['pixels']
    count = len(pixels)
    mean = [sum(p[i] for p in pixels) / count for i in range(3)]
    variance = [sum((p[i] - mean[i]) ** 2 for p in pixels) / count for i in range(3)]
    luminance = sum(mean[i] * w for i, w in enumerate((.2126, .7152, .0722)))
    black = sum(max(p) <= 12 for p in pixels) / count
    white = sum(min(p) >= 245 for p in pixels) / count
    good = 3 < luminance < 252 and sum(variance) / 3 > 6 and black < .98 and white < .98
    return {'valid_png': True, 'nonblank': good, 'width': image['width'], 'height': image['height'],
            'sample_count': count, 'mean_luminance': round(luminance, 3),
            'mean_rgb': [round(v, 3) for v in mean], 'rgb_variance': [round(v, 3) for v in variance],
            'black_ratio': round(black, 5), 'white_ratio': round(white, 5)}


def png_content_stats(raw):
    try:
        return image_stats(decode_png(raw))
    except (ValueError, zlib.error, struct.error, IndexError):
        return {'valid_png': False, 'nonblank': False}


def image_difference(first, second):
    if (first['width'], first['height'], len(first['pixels'])) != (second['width'], second['height'], len(second['pixels'])):
        return {'comparable': False, 'reason': '画布尺寸改变'}
    differences = [sum(abs(a[i] - b[i]) for i in range(3)) / 3 for a, b in zip(first['pixels'], second['pixels'])]
    mean = sum(differences) / len(differences)
    fraction = sum(value > 3 for value in differences) / len(differences)
    return {'comparable': True, 'mean_absolute_rgb_delta': round(mean, 4),
            'changed_fraction': round(fraction, 5), 'changed': mean > .35 and fraction > .005,
            'note': '帧差包含场景自身动画，不能单独证明降雨因果；另查状态及 UI 回读'}


def fail(record, reason):
    record['status'] = 'fail'
    record.setdefault('failures', []).append(str(reason))


def atomic_write(path, text):
    path = Path(path)
    fd, temporary = tempfile.mkstemp(prefix='.' + path.name + '.', suffix='.tmp', dir=path.parent)
    try:
        with os.fdopen(fd, 'w', encoding='utf-8') as stream:
            stream.write(text)
        os.replace(temporary, path)
    finally:
        Path(temporary).unlink(missing_ok=True)


def render_html(report):
    esc = lambda value: html.escape(str(value), quote=True)
    rows = []
    for item in report['results']:
        cells = []
        for key in ('clear', 'heavy', 'extreme', 'intro'):
            phase = next((p for p in item.get('phases', []) if p['key'] == key), {})
            image = phase.get('screenshot')
            canvas = phase.get('canvas_screenshot')
            if image:
                # Relative paths only. No external assets, scripts, or credentials.
                cells.append('<td><a href="' + esc(image) + '"><img loading="lazy" src="' + esc(image) + '" alt="' + esc(key) + '"></a>' +
                             ('<a href="' + esc(canvas) + '">画布 PNG</a>' if canvas else '') +
                             '<small>' + esc(phase.get('status', 'unknown')) + '</small></td>')
            else:
                cells.append('<td>' + esc(phase.get('status', '未执行')) + '</td>')
        errors = item.get('failures', []) + [f for p in item.get('phases', []) for f in p.get('failures', [])]
        rows.append('<tr><td><b>' + esc(item['scene']) + '</b><br>' + esc(item['route']) + '<br>' + esc(item['account']) +
                    '<br><strong class="' + esc(item['status']) + '">' + esc(item['status']) + '</strong><pre>' +
                    esc('\n'.join(errors)) + '</pre></td>' + ''.join(cells) + '</tr>')
    if not rows:
        rows.append('<tr><td colspan="5">离线检查，无在线截图；不能作为平台验收通过证据。</td></tr>')
    return ('<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width">'
            '<title>T28 3D 验收</title><style>body{font:14px system-ui;margin:24px;background:#f4f7fa;color:#172b40}'
            'table{border-collapse:collapse;width:100%;table-layout:fixed}th,td{border:1px solid #cbd5e1;padding:8px;vertical-align:top;overflow-wrap:anywhere}'
            'img{display:block;width:100%;height:auto}small{display:block}pre{white-space:pre-wrap;font-size:12px}'
            '.fail{color:#b91c1c}.pass{color:#15803d}a{color:#155e9d}</style><h1>T28-43 全站 3D 验收</h1><p>' +
            esc('状态：' + report['status'] + '；模式：' + report['mode'] + '；完整在线验收：' + str(report['complete'])) + '</p><p>' +
            esc('运行：' + report['run_id'] + '；视口：' + str(report['viewport']) + '；场景项：' + str(len(report['scenes']))) +
            '</p><p>晴天使用平台默认白昼光照，暴雨固定为 55 / 90 mm/h。独立积木场景弹窗不算原场景导览。</p>' +
            '<p><a href="report.json">JSON 明细</a></p><pre>' + esc(report.get('error', '')) + '</pre>' +
            '<table><thead><tr><th>场景 / 结果</th><th>白昼晴天</th><th>暴雨 55 mm/h</th><th>特大暴雨 90 mm/h</th><th>场景导览</th></tr></thead><tbody>' +
            ''.join(rows) + '</tbody></table></html>')


def write_report(args, report, secrets):
    clean = sanitize(report, secrets)
    atomic_write(args.run_dir / 'report.json', json.dumps(clean, ensure_ascii=False, indent=2))
    atomic_write(args.run_dir / 'index.html', render_html(clean))
    # The root report links to immutable run-local PNGs. The root HTML redirects
    # to its matching run-local report, so concurrent writers cannot mix rows.
    published = dict(clean)
    for item in published['results']:
        for phase in item.get('phases', []):
            for key in ('screenshot', 'canvas_screenshot'):
                if phase.get(key):
                    phase[key] = args.run_dir.name + '/' + phase[key]
    atomic_write(args.out / 'report.json', json.dumps(published, ensure_ascii=False, indent=2))
    target = quote(args.run_dir.name) + '/index.html'
    atomic_write(args.out / 'index.html', '<!doctype html><meta charset="utf-8"><meta http-equiv="refresh" content="0;url=' +
                 target + '"><a href="' + target + '">打开本次 T28 报告</a>')


async def bounded(awaitable, timeout_ms):
    return await asyncio.wait_for(awaitable, timeout_ms / 1000)


async def evaluate(page, expression, arg, args):
    return await bounded(page.evaluate(expression, arg), args.timeout)


async def close(resource):
    if resource is None:
        return True
    try:
        await asyncio.wait_for(resource.close(), 5)
        return True
    except Exception:
        return False


def attach_errors(page, errors, phase, secrets):
    def append(kind, message):
        errors.append({'kind': kind, 'phase': phase['key'], 'message': sanitize(str(message), secrets)[:1200]})

    page.on('console', lambda message: append('console.error', message.text) if message.type == 'error' else None)
    page.on('pageerror', lambda error: append('pageerror', error))
    page.on('response', lambda response: append('http5xx', str(response.status) + ' ' + safe_url(response.url))
            if response.status >= 500 else None)
    page.on('crash', lambda *_: append('page.crash', 'renderer crashed'))


async def ready(page, item, args):
    await bounded(page.wait_for_function(READY_JS, arg=item['twin'], timeout=args.timeout), args.timeout + 1000)
    await evaluate(page, '() => document.fonts.ready.then(()=>true)', None, args)
    await asyncio.sleep(args.settle_ms / 1000)


async def click_label(page, pattern, args):
    # HudSeg/SupSeg are sometimes spans, so accessible button roles alone miss them.
    locator = page.locator('button,[role="button"],[role="tab"],.hud-seg span,.sup-seg span').filter(has_text=re.compile(pattern)).filter(visible=True)
    await bounded(locator.first.click(timeout=args.timeout), args.timeout + 1000)


async def capture(page, item, phase, args):
    stem = item['artifact_prefix'] + '-' + phase['key']
    phase['screenshot'] = stem + '.png'
    await bounded(page.screenshot(path=str(args.run_dir / phase['screenshot']), timeout=args.timeout), args.timeout + 1000)
    canvas = await evaluate(page, CANVAS_JS, item['twin'], args)
    phase['canvas'] = canvas
    if not canvas:
        fail(phase, '未找到活动的 WebGL 场景画布（不接受 ECharts 画布）')
        return None
    if canvas['rect']['width'] <= 300 or canvas['rect']['height'] <= 200 or canvas['intrinsic']['width'] <= 300 or canvas['intrinsic']['height'] <= 200:
        fail(phase, 'canvas CSS / 渲染尺寸须大于 300×200')
    if canvas['contextLost']:
        fail(phase, 'WebGL context 已丢失')
    phase['canvas_screenshot'] = stem + '-canvas.png'
    raw = await canvas_png(page, canvas['id'], phase['canvas_screenshot'], args)
    phase['png'] = await asyncio.to_thread(png_content_stats, raw)
    if not phase['png']['nonblank']:
        fail(phase, '画布全黑、近全白、纯色或无效 PNG（详见均值亮度及 RGB 方差）')
    for sample in range(2):
        geometry = await evaluate(page, GEOMETRY_JS, canvas['id'], args)
        phase.setdefault('geometry', []).append(geometry)
        for key in ('overlaps', 'clipped', 'occluded', 'missing'):
            if geometry.get(key):
                fail(phase, 'HUD / 3D 工具栏几何异常：' + key + ' ' + str(len(geometry[key])))
        if sample == 0:
            await asyncio.sleep(.15)
    visible_errors = await evaluate(page, VISIBLE_ERRORS_JS, None, args)
    if visible_errors:
        phase['visible_errors'] = visible_errors
        fail(phase, '场景显示加载、权限或渲染错误')
    return await asyncio.to_thread(decode_png, raw) if phase['png']['valid_png'] else None


async def canvas_png(page, canvas_id, filename, args):
    canvas_selector = 'canvas[data-t28-canvas="' + str(canvas_id) + '"]'
    # Locator screenshots normally include DOM overlays. Hide siblings only for
    # this capture, so a bright HUD cannot disguise an empty WebGL framebuffer.
    canvas_only = 'body *:not(' + canvas_selector + '):not(:has(' + canvas_selector + ')) { visibility:hidden !important; }'
    return await bounded(page.locator(canvas_selector).screenshot(
        path=str(args.run_dir / filename), timeout=args.timeout, style=canvas_only), args.timeout + 1000)


async def tour(page, item, canvas_id, args):
    phase = {'key': 'intro', 'label': '场景导览', 'status': 'pass'}
    buttons = page.locator('button').filter(has_text=re.compile('场景介绍')).filter(visible=True)
    if not await bounded(buttons.count(), args.timeout):
        phase.update(status='not_available', reason='该页面没有场景介绍按钮；未声称导览通过')
        return phase
    before = await evaluate(page, INTRO_JS, canvas_id, args)
    try:
        await bounded(buttons.first.click(timeout=args.timeout), args.timeout + 1000)
        try:
            await bounded(page.wait_for_function('id => { const t=(' + INTRO_JS + ')(id); return t.blackbox.length||t.bars.length||t.diagrams.length; }',
                                                 arg=canvas_id, timeout=args.timeout), args.timeout + 1000)
        except Exception:
            fail(phase, '点击介绍后未出现导览条或 SVG 工艺图解')
        await asyncio.sleep(args.settle_ms / 1000)
        proof = await evaluate(page, INTRO_JS, canvas_id, args)
        phase['activation'] = proof
        if proof['blackbox']:
            fail(phase, '出现旧版独立积木 3D 弹窗或黑框降级，不能作为真场景导览')
        if not proof['originalScene'] or not (proof['bars'] or proof['diagrams']) or proof['proof'] == before['proof']:
            fail(phase, '未证明原场景底部导览或新激活的 SVG 工艺图解')
        phase['screenshot'] = item['artifact_prefix'] + '-intro.png'
        await bounded(page.screenshot(path=str(args.run_dir / phase['screenshot']), timeout=args.timeout), args.timeout + 1000)
    except Exception as error:
        fail(phase, type(error).__name__ + ': 导览激活或截图失败')
    finally:
        try:
            semantic = page.get_by_role('button', name=re.compile('关闭.*(?:场景|介绍|导览|讲解)|(?:结束|退出).*导览')).filter(visible=True)
            closer = page.locator('button.scene-intro-close,button.scene-tour-close,'
                                  '.scene-tour-bar button,.scene-intro-tour button,.scene-intro-bar button,'
                                  '[data-scene-tour] button').filter(visible=True)
            exact = closer.filter(has_text=re.compile('关闭|结束|退出|×'))
            target = semantic if await bounded(semantic.count(), args.timeout) else exact
            await bounded(target.first.click(timeout=args.timeout), args.timeout + 1000)
            await asyncio.sleep(.3)
            restored = await evaluate(page, INTRO_JS, canvas_id, args)
            phase['restored'] = restored
            if restored['blackbox'] or restored['bars'] or restored['diagrams'] or not restored['originalScene']:
                fail(phase, '关闭后导览仍在或原场景未恢复')
            # Same scene/context and a fresh nonblank canvas must survive close.
            current = await evaluate(page, CANVAS_JS, item['twin'], args)
            if not current or current['id'] != canvas_id or current['contextLost']:
                fail(phase, '关闭导览后原场景 context 被替换或丢失')
            else:
                phase['restored_canvas_screenshot'] = item['artifact_prefix'] + '-intro-restored-canvas.png'
                restored_png = await canvas_png(page, canvas_id, phase['restored_canvas_screenshot'], args)
                phase['restored_png'] = await asyncio.to_thread(png_content_stats, restored_png)
                if not phase['restored_png']['nonblank']:
                    fail(phase, '关闭导览后原场景空白或黑屏')
        except Exception:
            fail(phase, '未能通过关闭按钮恢复原场景')
    return phase


async def audit_scene(context, spec, account, args, secrets):
    item = {'scene': spec['id'], 'route': spec['route'], 'account': account, 'twin': spec['twin'],
            'status': 'pass', 'phases': [], 'errors': [], 'started_at': now()}
    item['artifact_prefix'] = account + '-' + re.sub(r'[^\w-]', '_', spec['id']) + '-' + hashlib.sha256(spec['route'].encode()).hexdigest()[:8]
    page = None
    active = {'key': 'navigation'}
    try:
        if not spec['registered']:
            raise ValueError('路由不在当前注册表中，禁止将门户重定向当作验收通过')
        page = await bounded(context.new_page(), args.timeout)
        attach_errors(page, item['errors'], active, secrets)
        await bounded(page.goto(args.base + spec['route'], wait_until='domcontentloaded', timeout=args.timeout), args.timeout + 1000)
        if not route_matches(page.url, spec['route']):
            raise ValueError('路由或 view 查询参数不匹配，可能未登录或权限不足')
        # Initialize clear BEFORE mounting the detailed scene; use the same public
        # storage/event contract as StormSimBar, never import app-private objects.
        await evaluate(page, STORM_JS, WEATHERS[0], args)
        for label in spec['clicks']:
            await click_label(page, label, args)
        await ready(page, spec, args)
        images = {}
        for weather in WEATHERS:
            active['key'] = weather['key']
            phase = {'key': weather['key'], 'label': weather['label'], 'status': 'pass'}
            item['phases'].append(phase)
            try:
                phase['injection'] = await evaluate(page, STORM_JS, weather, args)
                await asyncio.sleep(args.settle_ms / 1000)
                phase['weather_readback'] = await evaluate(page, STORM_CHECK_JS, weather['rainMmH'], args)
                if not phase['weather_readback']['correct']:
                    fail(phase, '天气状态或 StormSimBar UI 回读不匹配')
                if weather['rainMmH'] and not phase['injection']['listeners']:
                    fail(phase, '页面没有暴雨订阅者，写入 sessionStorage 不能证明场景已切换')
                images[weather['key']] = await capture(page, item, phase, args)
                if weather['key'] != 'clear' and images.get('clear') and images[weather['key']]:
                    phase['vs_clear'] = image_difference(images['clear'], images[weather['key']])
                    if not phase['vs_clear'].get('comparable') or not phase['vs_clear'].get('changed'):
                        fail(phase, '暴雨与晴天画布没有可辨识帧差，或画布尺寸不稳定')
            except Exception as error:
                fail(phase, sanitize(str(error), secrets)[:800])
        active['key'] = 'intro'
        # Tour acceptance is evaluated against clear, not an extreme-rain frame.
        await evaluate(page, STORM_JS, WEATHERS[0], args)
        await asyncio.sleep(args.settle_ms / 1000)
        canvas = await evaluate(page, CANVAS_JS, spec['twin'], args)
        if canvas:
            item['phases'].append(await tour(page, item, canvas['id'], args))
        else:
            item['phases'].append({'key': 'intro', 'status': 'fail', 'failures': ['原场景画布丢失，无法验证导览']})
        item['context_losses'] = await evaluate(page, '() => window.__t28.losses', None, args)
        if any(loss['active'] for loss in item['context_losses']):
            fail(item, '检测到活动 canvas 的 webglcontextlost')
        if not route_matches(page.url, spec['route']):
            fail(item, '巡检期间离开目标路由')
    except asyncio.CancelledError:
        fail(item, '总超时或用户中断，场景验收未完成')
        raise
    except Exception as error:
        fail(item, sanitize(str(error), secrets)[:800])
        if page:
            try:
                name = item['artifact_prefix'] + '-failure.png'
                await bounded(page.screenshot(path=str(args.run_dir / name), timeout=args.timeout), args.timeout + 1000)
                item['failure_screenshot'] = name
            except Exception:
                pass
    finally:
        if not await close(page):
            fail(item, '页面清理超时')
        if item['errors']:
            fail(item, 'console.error / pageerror / HTTP 5xx / renderer crash 必须为零')
        if any(phase['status'] == 'fail' for phase in item['phases']):
            item['status'] = 'fail'
        if len(item['phases']) != 4:
            fail(item, '四个验收阶段未全部完成')
        item['finished_at'] = now()
    return item


async def run(args, creds, report):
    from playwright.async_api import async_playwright
    # T27 uses the same UI login, software-GPU flags and isolated contexts.
    from t26_3d_verify import CHROMIUM_ARGS, ui_login
    secrets = list(creds.values())
    async with async_playwright() as playwright:
        browser = await playwright.chromium.launch(args=CHROMIUM_ARGS, headless=not args.headed)
        try:
            for number, (username, password) in enumerate(creds.items(), 1):
                account = 'account_' + str(number)
                context, login = None, None
                login_errors = []
                try:
                    context = await bounded(browser.new_context(viewport=args.viewport, device_scale_factor=1,
                                            color_scheme='light', reduced_motion='no-preference'), args.timeout)
                    context.set_default_timeout(args.timeout)
                    await context.add_init_script(MONITOR_JS)
                    login = await bounded(context.new_page(), args.timeout)
                    attach_errors(login, login_errors, {'key': 'login'}, secrets)
                    await bounded(ui_login(login, args.base, username, password), args.timeout + 30000)
                    if login_errors:
                        raise RuntimeError('登录阶段浏览器异常')
                    if not await close(login):
                        raise RuntimeError('登录页面清理失败')
                    login = None
                    for spec in args.scenes:
                        record = await audit_scene(context, spec, account, args, secrets)
                        report['results'].append(record)
                        write_report(args, report, secrets)
                except asyncio.CancelledError:
                    report.setdefault('account_errors', []).append({'account': account, 'error': '总超时，账号巡检未完成'})
                    raise
                except Exception as error:
                    report.setdefault('account_errors', []).append({'account': account,
                        'error': sanitize(str(error), secrets)[:800], 'events': login_errors})
                finally:
                    await close(login)
                    if not await close(context):
                        report.setdefault('account_errors', []).append({'account': account, 'error': 'context 清理失败'})
                    write_report(args, report, secrets)
        finally:
            if not await close(browser):
                report['error'] = '浏览器清理失败'


def make_test_png(width, height, pixel, color=2, method=0):
    """Offline fixtures, including each PNG predictor, without Pillow."""
    channels = {0: 1, 2: 3, 4: 2, 6: 4}[color]
    rows, prior = [], bytes(width * channels)
    for y in range(height):
        raw = bytes(value for x in range(width) for value in pixel(x, y))
        encoded = bytearray()
        for i, value in enumerate(raw):
            left, above, upper = raw[i - channels] if i >= channels else 0, prior[i], prior[i - channels] if i >= channels else 0
            p = left + above - upper
            distances = (abs(p - left), abs(p - above), abs(p - upper))
            predictor = (0, left, above, (left + above) // 2, (left, above, upper)[distances.index(min(distances))])[method]
            encoded.append((value - predictor) & 255)
        rows.append(bytes([method]) + encoded)
        prior = raw
    def chunk(kind, data):
        return struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data) & 0xffffffff)
    return PNG_SIGNATURE + chunk(b'IHDR', struct.pack('>IIBBBBB', width, height, 8, color, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(b''.join(rows))) + chunk(b'IEND', b'')


def self_test():
    import unittest
    from types import SimpleNamespace
    from unittest.mock import patch

    class OfflineTests(unittest.TestCase):
        def test_blank_frames(self):
            for rgb in ((0, 0, 0), (255, 255, 255), (110, 110, 110), (255, 0, 0)):
                with self.subTest(rgb=rgb):
                    self.assertFalse(png_content_stats(make_test_png(32, 24, lambda x, y: rgb))['nonblank'])
            # A bright label in an otherwise black frame is still blank.
            self.assertFalse(png_content_stats(make_test_png(100, 100, lambda x, y: (255,)*3 if x == y == 0 else (0,)*3))['nonblank'])

        def test_filters_and_alpha(self):
            reference = None
            for method in range(5):
                raw = make_test_png(40, 30, lambda x, y: ((x * 11) % 256, (y * 17) % 256, (x * y) % 256), method=method)
                decoded = decode_png(raw)
                self.assertTrue(image_stats(decoded)['nonblank'])
                if reference is not None:
                    self.assertEqual(reference, decoded['pixels'])
                reference = decoded['pixels']
            transparent = make_test_png(20, 20, lambda x, y: (x*10, y*10, 100, 0), color=6)
            self.assertFalse(png_content_stats(transparent)['nonblank'])
            self.assertEqual(png_content_stats(transparent)['mean_rgb'], [255., 255., 255.])
            for color in (0, 4, 6):
                channels = {0: 1, 4: 2, 6: 4}[color]
                def pixel(x, y):
                    return {1: (x*9,), 2: (x*9, 255), 4: (x*9, y*9, 80, 255)}[channels]
                self.assertTrue(png_content_stats(make_test_png(25, 25, pixel, color=color, method=4))['nonblank'])

        def test_invalid_png(self):
            raw = make_test_png(8, 8, lambda x, y: (x, y, 0))
            for invalid in (b'', b'not png', raw[:-5], raw[:50], raw[:40] + b'bad' + raw[43:]):
                self.assertFalse(png_content_stats(invalid)['valid_png'])

        def test_difference(self):
            first = decode_png(make_test_png(32, 24, lambda x, y: (x*7, y*9, 80)))
            second = decode_png(make_test_png(32, 24, lambda x, y: (x*7, y*9, 20)))
            self.assertFalse(image_difference(first, first)['changed'])
            self.assertTrue(image_difference(first, second)['changed'])
            self.assertFalse(image_difference(first, decode_png(make_test_png(2, 2, lambda x,y: (1,2,3))))['comparable'])

        def test_known_statistics(self):
            raw = make_test_png(40, 30, lambda x, y: (200, 100, 50) if (x + y) % 2 else (0, 0, 0))
            stats = png_content_stats(raw)
            self.assertEqual(stats['mean_rgb'], [100., 50., 25.])
            self.assertEqual(stats['rgb_variance'], [10000., 2500., 625.])
            self.assertAlmostEqual(stats['mean_luminance'], 58.825)

        def test_routes(self):
            specs = manifest()
            self.assertTrue(all(s['registered'] for s in specs))
            self.assertGreaterEqual(len({s['id'] for s in specs if s['twin']}), 17)
            self.assertIn('/drainage/rural', registered_routes())
            self.assertNotIn('/crossdomain', registered_routes())
            self.assertTrue(route_matches('http://localhost/supply/source?view=plant&from=x', '/supply/source?view=plant'))
            self.assertFalse(route_matches('http://localhost/', '/cockpit/crossdomain'))
            self.assertFalse(route_matches('http://localhost/supply/source?view=raw', '/supply/source?view=plant'))
            self.assertEqual([p['rainMmH'] for p in WEATHERS], [0, 55, 90])

        def test_creds_and_redaction(self):
            with tempfile.TemporaryDirectory() as directory, patch.dict(os.environ, {}, clear=True):
                path = Path(directory) / 'creds.json'
                args = SimpleNamespace(creds=str(path), users=None)
                for data in ({'u1': 'p-test-one', 'u2': 'p-test-two'}, {'username': 'u1', 'password': 'p-test-one'}):
                    path.write_text(json.dumps(data))
                    self.assertEqual(credentials(args)['u1'], 'p-test-one')
                path.write_text('[]')
                with self.assertRaises(ValueError):
                    credentials(args)
            self.assertNotIn('p-test-one', json.dumps(sanitize({'p-test-one': ['oops p-test-one']}, ['p-test-one'])))
            self.assertNotIn('sensitive', sanitize('Bearer sensitive'))
            self.assertNotIn('sensitive', sanitize('{"password":"sensitive"}'))

        def test_atomic_report(self):
            with tempfile.TemporaryDirectory() as directory:
                out = Path(directory)
                run_dir = out / 'run-test'
                run_dir.mkdir()
                args = SimpleNamespace(out=out, run_dir=run_dir)
                report = {'run_id': 'run-test', 'mode': 'dry-run', 'status': 'dry-run', 'complete': False,
                          'viewport': {'width': 1440, 'height': 900}, 'scenes': [], 'results': []}
                write_report(args, report, [])
                self.assertEqual(json.loads((out/'report.json').read_text())['status'], 'dry-run')
                self.assertIn('run-test/index.html', (out/'index.html').read_text())
                self.assertIn('不能作为平台验收', (run_dir/'index.html').read_text())
                report['results'] = [{'scene': '<script>alert(1)</script>', 'route': '/test', 'account': 'account_1',
                                      'status': 'fail', 'phases': [{'key': 'clear', 'screenshot': 'frame.png'}]}]
                write_report(args, report, [])
                self.assertNotIn('<script>alert', (run_dir/'index.html').read_text())
                self.assertEqual(report['results'][0]['phases'][0]['screenshot'], 'frame.png')
                self.assertFalse(list(out.glob('.*.tmp')))

    result = unittest.TextTestRunner(verbosity=2).run(unittest.defaultTestLoader.loadTestsFromTestCase(OfflineTests))
    return 0 if result.wasSuccessful() else 1


async def self_test_browser():
    """Offline browser contracts: real WebGL, storm, geometry, tour and failures.

    All HTTP requests are fulfilled in memory: a real origin is necessary for
    sessionStorage. No service, credentials, Docker or external assets are used.
    """
    from types import SimpleNamespace
    from playwright.async_api import async_playwright
    from t26_3d_verify import CHROMIUM_ARGS
    fixture = r'''<!doctype html><meta charset="utf-8"><style>
body{margin:0}.tw3-root{position:relative;width:900px;height:500px}
canvas{width:900px;height:500px}.tw3-bar{position:absolute;top:0;left:0}
.scene-tour-bar{position:absolute;top:400px;left:100px;width:600px;height:60px;background:white}
.scene-intro-viewport{position:absolute;inset:0}.storm-sim-bar{position:absolute;top:40px;left:0}
.scene-intro-dialog{position:fixed;top:50px;left:50px;width:1000px;height:600px;z-index:99;background:white}
.scene-intro-dialog button{position:relative;z-index:2}
</style><div class="tw3-root"><div class="tw3-host"><canvas width="900" height="500"></canvas></div>
<div class="tw3-bar"><button class="scene-intro-button">🎬 场景介绍</button></div>
<section class="storm-sim-bar"><input aria-label="降雨量 mm/h" type="range" min="0" max="100" value="0"></section></div>
<script>const c=document.querySelector('canvas'),gl=c.getContext('webgl');let rain=0;
function paint(){gl.enable(gl.SCISSOR_TEST);for(let y=0;y<500;y+=20){gl.scissor(0,y,900,20);
if(window.testBlank)gl.clearColor(0,0,0,1);else gl.clearColor(.12+y/900,.4,.8-rain/180,1);
gl.clear(gl.COLOR_BUFFER_BIT)}requestAnimationFrame(paint)}paint();
window.addEventListener('sw-platform:storm-sim-change',e=>{document.querySelector('input').value=e.detail.rainMmH;rain=e.detail.rainMmH});
document.querySelector('button').onclick=()=>{const div=document.createElement('div');div.className='scene-tour-bar';
div.innerHTML='真实场景底部导览：水务工艺第一步 <button aria-label="关闭场景导览" onclick="this.parentNode.remove()">关闭导览</button>';
document.querySelector('.tw3-root').append(div)};</script>'''
    async with async_playwright() as playwright:
        browser = await playwright.chromium.launch(args=CHROMIUM_ARGS)
        try:
            context = await browser.new_context(viewport={'width': 1440, 'height': 900})
            await context.add_init_script(MONITOR_JS)
            async def fulfill(route):
                await route.fulfill(status=200, content_type='text/html', body=fixture)
            await context.route('**/*', fulfill)
            page = await context.new_page()
            await page.goto('http://t28-offline.test/fixture')
            args = SimpleNamespace(timeout=10000, settle_ms=100)
            await ready(page, {'twin': True}, args)
            canvas = await evaluate(page, CANVAS_JS, True, args)
            assert canvas and canvas['rect']['width'] == 900, 'WebGL 画布选择失败'
            with tempfile.TemporaryDirectory(prefix='t28-browser-selftest-') as directory:
                args.run_dir = Path(directory)
                item = {'twin': True, 'artifact_prefix': 'fixture'}
                images = []
                for weather in WEATHERS:
                    injected = await evaluate(page, STORM_JS, weather, args)
                    readback = await evaluate(page, STORM_CHECK_JS, weather['rainMmH'], args)
                    assert injected['listeners'] > 0 and readback['correct'], '精确雨量回读失败'
                    phase = {'key': weather['key'], 'status': 'pass'}
                    images.append(await capture(page, item, phase, args))
                    assert phase['status'] == 'pass', '正常画布或工具栏误报：' + str(phase.get('failures'))
                assert image_difference(images[0], images[1])['changed'], '晴雨帧差检测失败'
                assert image_difference(images[1], images[2])['changed'], '55 / 90 帧差检测失败'
                # Explicit overlap/occlusion must be reported, not merely counted.
                await page.evaluate("document.querySelector('input').style.transform='translateY(-40px)'")
                geometry = await evaluate(page, GEOMETRY_JS, canvas['id'], args)
                assert geometry['overlaps'] and geometry['occluded'], '工具条遮挡未检出'
                await page.evaluate("document.querySelector('input').style.transform=''")
                result = await tour(page, item, canvas['id'], args)
                assert result['status'] == 'pass', '真实导览未通过：' + str(result.get('failures'))
                await page.evaluate(r'''() => {document.querySelector('.scene-intro-button').onclick=()=>{
const d=document.createElement('div');d.className='scene-intro-dialog';
d.innerHTML='<div class="scene-intro-viewport"><canvas width="600" height="300"></canvas></div><button class="scene-intro-close" aria-label="关闭场景介绍" onclick="this.parentNode.remove()">×</button>';
document.body.append(d)}}''')
                result = await tour(page, item, canvas['id'], args)
                assert result['status'] == 'fail' and result['activation']['blackbox'], '旧积木弹窗被误判通过'
                assert result.get('restored', {}).get('originalScene'), '旧弹窗测试未恢复原场景'
                await page.evaluate(r'''() => {document.querySelector('.scene-intro-button').onclick=()=>{
const d=document.createElement('div');d.className='scene-intro-dialog';d.setAttribute('role','dialog');d.setAttribute('aria-label','场景介绍');
d.innerHTML='<svg width="500" height="200"><rect width="80" height="60" fill="blue"/><rect x="200" width="80" height="60" fill="green"/><path d="M80 30H200" stroke="blue"/><text y="100">原水</text><text x="200" y="100">出水</text></svg><button aria-label="关闭场景介绍" onclick="this.parentNode.remove()">关闭</button>';
document.body.append(d)}}''')
                result = await tour(page, item, canvas['id'], args)
                assert result['status'] == 'pass' and result['activation']['diagrams'], 'SVG 工艺图解未通过：' + str(result)
                # A white DOM overlay must not disguise a black framebuffer.
                await page.evaluate(r'''() => {window.testBlank=true;const d=document.createElement('div');
d.id='test-overlay';d.style='position:absolute;inset:0;background:white';document.querySelector('.tw3-root').append(d)}''')
                await asyncio.sleep(.1)
                raw = await canvas_png(page, canvas['id'], 'blank-with-white-hud.png', args)
                assert not png_content_stats(raw)['nonblank'], '明亮 DOM 浮层掩盖了黑色画布'
                await page.evaluate("window.testBlank=false;document.querySelector('#test-overlay').remove()")
                # Run the complete scene pipeline, with all requests still in memory.
                args.base = 'http://t28-offline.test'
                pipeline = await audit_scene(context, dict(scene('fixture', '/fixture'), registered=True), 'account_1', args, [])
                assert pipeline['status'] == 'pass', '完整场景流程失败：' + str(pipeline)
                events = []
                attach_errors(page, events, {'key': 'fixture'}, ['fixture-only-secret'])
                await page.evaluate("console.error('fixture-only-secret'); setTimeout(()=>{throw new Error('synthetic-pageerror')},0)")
                async def failed_request(route):
                    await route.fulfill(status=503, body='offline failure fixture')
                await page.route('**/api/failure', failed_request)
                await page.evaluate("fetch('/api/failure')")
                await asyncio.sleep(.2)
                assert {'console.error', 'pageerror', 'http5xx'} <= {event['kind'] for event in events}, '异常监听不完整'
                assert 'fixture-only-secret' not in json.dumps(events), '异常凭据脱敏失败'
                await page.evaluate("document.querySelector('canvas').dispatchEvent(new Event('webglcontextlost',{bubbles:true}))")
                losses = await evaluate(page, '() => window.__t28.losses', None, args)
                assert losses and losses[-1]['active'], 'contextlost 未检出'
            print('T28 离线 Chromium 自测通过：三种天气、纯画布 PNG、几何遮挡、真导览、SVG、旧弹窗拒绝、异常监听、contextlost')
        finally:
            await browser.close()
    return 0


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument('--base', default='http://127.0.0.1:8088')
    parser.add_argument('--creds', default='/tmp/swd/.e2e-creds.json', help='单账号或多账号外部 JSON；内容不回显')
    parser.add_argument('--out', type=Path, default=Path('/tmp/swd/t28_3d_audit'))
    parser.add_argument('--viewport', default='1440x900', help='WIDTHxHEIGHT，如 1920x1080')
    parser.add_argument('--users', help='凭据中的账号子集，逗号分隔；默认运行全部账号')
    parser.add_argument('--routes', help='站内路由子集，逗号分隔；报告标记 partial，不算全站验收')
    parser.add_argument('--timeout', type=int, default=45000, help='单项操作超时，毫秒')
    parser.add_argument('--total-timeout', type=int, default=7200, help='整次巡检超时，秒')
    parser.add_argument('--settle-ms', type=int, default=1800, help='就绪及天气切换后的稳态等待，毫秒')
    parser.add_argument('--headed', action='store_true')
    parser.add_argument('--dry-run', action='store_true', help='离线核对路由并生成清单报告，不读取凭据、不启动浏览器')
    parser.add_argument('--self-test', action='store_true', help='离线 PNG / 纯逻辑单元自测，不读取凭据、不访问网络')
    parser.add_argument('--self-test-browser', action='store_true', help='离线 Chromium 合成页面自测，需要已安装 Playwright / Chromium')
    args = parser.parse_args(argv)
    if args.self_test:
        return self_test()
    if args.self_test_browser:
        try:
            return asyncio.run(self_test_browser())
        except Exception as error:
            print('离线浏览器自测失败：' + type(error).__name__ + ': ' + str(error), file=sys.stderr)
            return 1
    match = re.fullmatch(r'(\d{3,5})[xX](\d{3,5})', args.viewport)
    if not match or not all(320 <= int(v) <= 7680 for v in match.groups()):
        parser.error('--viewport 须为有效的 WIDTHxHEIGHT（每边 320..7680）')
    args.viewport = dict(zip(('width', 'height'), map(int, match.groups())))
    try:
        base = urlsplit(args.base)
        port = base.port
    except ValueError:
        parser.error('--base 须为有效的 HTTP(S) 站点地址')
    if port == 0:
        parser.error('--base 端口必须大于零')
    if base.scheme not in ('http', 'https') or not base.netloc or base.username or base.password or base.query or base.fragment or base.path not in ('', '/'):
        parser.error('--base 须为无凭据、路径、查询及 fragment 的 HTTP(S) 站点地址')
    args.base = args.base.rstrip('/')
    if args.timeout <= 0 or args.total_timeout <= 0 or args.settle_ms < 0:
        parser.error('超时须为正数，稳态等待不得为负数')
    try:
        all_scenes = manifest()
        args.scenes = all_scenes
        if args.routes is not None:
            subset = [part.strip() for part in args.routes.split(',')]
            if not subset or any(r not in {s['route'] for s in all_scenes} for r in subset):
                raise ValueError('--routes 必须精确匹配 --dry-run 报告中的路由及查询参数')
            args.scenes = [s for s in all_scenes if s['route'] in subset]
        creds = {} if args.dry_run else credentials(args)
    except (OSError, ValueError):
        print('配置错误：请检查路由源文件、--routes、凭据 JSON 或口令环境变量（内容不回显）', file=sys.stderr)
        return 2
    secrets = list(creds.values())
    report = {'schema': 'T28-43/v1', 'started_at': now(), 'mode': 'dry-run' if args.dry_run else 'online',
              'base': args.base, 'viewport': args.viewport, 'account_count': len(creds), 'partial': args.routes is not None,
              'scenes': args.scenes, 'weather_scenarios': WEATHERS, 'status': 'running', 'complete': False, 'results': [],
              'policy': {'console_errors': 'all fail, including GPU noise', 'context_loss': 'active canvas fails; detached disposal recorded',
                         'daylight': 'fresh browser context, platform default daylight, clear storm state',
                         'canvas': 'actual WebGL canvas screenshot; CSS and intrinsic >300x200; mean luminance/RGB variance',
                         'tour': 'original scene bottom tour bar or newly visible SVG process diagram; legacy 3D modal fails'}}
    try:
        args.out = args.out.expanduser().resolve()
        args.out.mkdir(parents=True, exist_ok=True)
        args.run_dir = Path(tempfile.mkdtemp(prefix='run-' + datetime.now(timezone.utc).strftime('%Y%m%dT%H%M%S') + '-', dir=args.out))
        report['run_id'] = args.run_dir.name
        write_report(args, report, secrets)
        if args.dry_run:
            report['status'] = 'dry-run' if all(s['registered'] for s in args.scenes) else 'fail'
        else:
            async def bounded_run():
                await asyncio.wait_for(run(args, creds, report), timeout=args.total_timeout)
            try:
                asyncio.run(bounded_run())
            except KeyboardInterrupt:
                report['error'] = '用户中断，验收未完成'
            except Exception as error:
                report['error'] = sanitize(str(error), secrets)[:1000]
            expected = len(creds) * len(args.scenes)
            report['complete'] = (not report['partial'] and len(report['results']) == expected and
                                  all(len(r['phases']) == 4 for r in report['results']))
            failed = report.get('error') or report.get('account_errors') or any(r['status'] == 'fail' for r in report['results'])
            report['status'] = 'fail' if failed or len(report['results']) != expected else 'partial' if report['partial'] else 'pass'
        report['finished_at'] = now()
        report['duration_seconds'] = round((datetime.fromisoformat(report['finished_at']) - datetime.fromisoformat(report['started_at'])).total_seconds(), 2)
        write_report(args, report, secrets)
    except OSError:
        print('报告目录不可写，无法保存验收结果', file=sys.stderr)
        return 2
    failed = sum(r['status'] == 'fail' for r in report['results'])
    print('T28 ' + report['status'] + '；场景项 ' + str(len(args.scenes)) + '；完成 ' + str(len(report['results'])) +
          '；失败 ' + str(failed) + '；报告 ' + str(args.run_dir / 'index.html'))
    return 1 if report['status'] == 'fail' else 0


if __name__ == '__main__':
    raise SystemExit(main())
