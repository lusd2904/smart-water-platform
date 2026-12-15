#!/usr/bin/env python3
"""T27 三账号 × 双分辨率：全站渲染、防遮挡及 A/B/C 示范链巡检（免 Docker）。

先在宿主机启动平台，或用 --base 指向已运行的平台；脚本不启动或修改服务。
依赖：python3 -m pip install playwright；python3 -m playwright install chromium。
设置 SW_SMOKE_PASSWORD 后运行 python3 scripts/t27_e2e_verify.py；
也可 --creds /path/to/creds.json，文件格式为 {"用户名": "口令"}。
默认账号 jituan/quyu/jinhu；独立口令可用 SW_SMOKE_PASSWORD_<大写用户名>。
--help 不读取凭据、不导入 Playwright、不连接平台。
退出码：0 全通过，1 巡检失败，2 配置错误。截图及报告默认 /tmp/swd/t27_e2e。
仅在各链起点使用 goto；其余必须真实点击，不注入链接或补写查询参数。
缺失功能、权限不足、上下文丢失均记失败，不计作跳过或成功。
"""
import argparse
import asyncio
import hashlib
import json
import os
import re
import sys
import time
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import parse_qs, urljoin, urlsplit

try:
    from PIL import Image
except ImportError:
    Image = None

# Reuse T26's UI authentication and bounded renderer/screenshot conventions.
from t26_3d_verify import (
    CHROMIUM_ARGS, ERROR_TEXT_JS, ERROR_TEXT_PATTERN, NOISE, close_resource,
    evaluate_with_timeout, png_content_stats, safe_text, screenshot_with_timeout,
    stage_canvas_dark_stats, ui_login,
)

USERS = ('jituan', 'quyu', 'jinhu')
VIEWPORTS = ({'width': 1920, 'height': 1080}, {'width': 1440, 'height': 900})
DOMAINS = ('cockpit', 'supply', 'drainage', 'wwtp', 'hydro', 'ai')
PLACEHOLDER_ROUTES = ('/cockpit/xxx', '/drainage/xxx', '/wwtp/xxx', '/ai/xxx')
# Local module registries add new routes automatically. This fallback also works
# without frontend sources. Explicit aliases below document legacy redirects.
ROUTES = (
    '/portal', '/',
    '/cockpit/overview', '/cockpit/region', '/cockpit/city-twin', '/cockpit/benchmark',
    '/cockpit/business', '/cockpit/project', '/cockpit/safety',
    '/supply/overview', '/supply/source', '/supply/source?view=plant', '/supply/raw',
    '/supply/leak', '/supply/leak?view=network', '/supply/secondary',
    '/supply/quality', '/supply/dispatch', '/supply/rural-supply',
    '/drainage/twin', '/drainage/network', '/drainage/pump', '/drainage/outfall',
    '/drainage/rural', '/drainage/flood', '/drainage/dispatch',
    '/wwtp/twin', '/wwtp/production', '/wwtp/control', '/wwtp/quality',
    '/wwtp/equipment', '/wwtp/sludge', '/wwtp/safety', '/wwtp/staff',
    '/hydro/rain', '/hydro/reservoir', '/hydro/levee', '/hydro/flood', '/hydro/project',
    '/ai/ask', '/ai/agent', '/ai/vision', '/ai/predict', '/ai/assistant',
    '/biz/archive', '/biz/archive/household', '/biz/work/home', '/biz/work/alarms',
    '/biz/order/leak', '/biz/order/dispatch', '/biz/order/workorders',
    '/biz/equip/ledger', '/biz/safety/hazards', '/biz/report/lab',
    '/biz/data/quality', '/biz/iot/overview', '/biz/config/ai-models',
)
ALIASES = {
    '/portal': ('/',), '/wwtp/staff': ('/biz/assess/staff',),
    '/biz/archive': ('/biz/archive/household',),
}
SELECTORS = {
    'EightMapsBar': '.sup-8bar,[data-testid="eight-maps-bar"],[data-component="EightMapsBar"]',
    'WaterChainBar': '.wc-drawer,.wc-portal,.wc-cockpit,.water-chain-bar,.water-chain,.water-chainbar,.wc-bar,[data-testid="water-chain-bar"],[data-component="WaterChainBar"]',
    'mapLegend': '.map-legend,.m3d-legend,.tw3-legend,.t3-legend,.ck-legend,.dma3d-legend,.f3d-legend,.underground-net3d__legend,.water-hud-legend,.rr-bl,[data-testid="map-legend"],[aria-label="地图图例"]',
    'hud': '.hud-col.l,.hud-col.r,.hud-left,.hud-right,.t3-side,[data-testid="hud-left"],[data-testid="hud-right"]',
}
PLACEHOLDER_FALLBACK_PATTERN = r'该模块属于后续期次'
BASE_ERROR_PATTERN = ERROR_TEXT_PATTERN.pattern + r'|页面不存在|当前角色无.*权限|请求失败|查询失败'
ERROR_PATTERN = BASE_ERROR_PATTERN + r'|' + PLACEHOLDER_FALLBACK_PATTERN
CONTEXT_KEYS = ('entityType', 'entityId', 'from')
CONTROLS = 'a[href],button,[role="button"],[role="tab"],.hud-seg span,.sup-seg span,.hud-chip'
ATMOSPHERE_ROUTE = '/cockpit/overview'
DAY_NIGHT_SELECTORS = (
    '[data-testid*="day-night"],[data-testid*="daynight"],[data-testid*="theme"],[data-testid*="sky-mode"],'
    '[aria-label*="日夜"],[aria-label*="日景"],[aria-label*="夜景"],[aria-label*="昼夜"],'
    '[title*="日夜"],[title*="日景"],[title*="夜景"],[title*="昼夜"]'
)
DAY_NIGHT_TEXT = r'日景|夜景|日夜|白天|黑夜|昼夜'
DAY_NIGHT_TARGET = r'夜景|黑夜|night'
WEATHER_SELECTORS = (
    '[data-testid*="weather"],[data-testid*="rain"],[data-testid*="storm"],'
    '[aria-label*="天气"],[aria-label*="降雨"],[aria-label*="暴雨"],[aria-label*="晴天"],'
    '[title*="天气"],[title*="降雨"],[title*="暴雨"],[title*="晴"]'
)
WEATHER_TEXT = r'晴天|晴朗|小雨|中雨|大雨|暴雨|降雨|天气|气象'
WEATHER_TARGET = r'暴雨|大雨|中雨|降雨|rain|heavy|storm'
# Generic 二维流程 is deliberately not accepted as proof of a P&ID diagram.
FEATURES = {
    'hgl': (r'HGL|水力坡线|水头曲线', '.hgl-profile,.hgl-chart,.hgl-section,[data-testid="hgl-profile"],[data-testid="hgl-chart"]'),
    'pid': (r'P\s*&\s*ID|工艺仪表', '.pid-diagram,.pid-stage,[data-testid="pid-diagram"],[aria-label*="P&ID"]'),
    'profile': (r'纵断面|纵剖面', '.network-profile,.pipe-profile,.longitudinal-profile,[data-testid="network-profile"],[aria-label*="纵断面"]'),
    'mixed': (r'混接|旱天出流|晴天出流', '.cross-connect,.mixed-connection,[data-testid="cross-connect"]'),
}
# Exact target routes; labels support real React buttons without href attributes.
CHAINS = {
    'A': (
        ('集团', '/cockpit/overview', r'集团|驾驶舱总览', None),
        ('供水漏损', '/supply/leak', r'管网漏损|漏损与五级分区|漏损', None),
        ('供水总览 HGL', '/supply/overview', r'综合一张图|供水总览|总览.*HGL', 'hgl'),
        ('AI 研判', '/ai/agent', r'智能体研判|AI.*研判', None),
        ('供水调度', '/supply/dispatch', r'供水调度|调度', None),
        ('漏损工单', '/biz/order/leak', r'漏损工单|去业务系统.*工单', None),
    ),
    'B': (
        ('水雨情', '/hydro/rain', r'水雨情|雨情', None),
        ('防汛排涝', '/drainage/flood', r'防汛排涝|防汛', None),
        ('一体化调度', '/drainage/dispatch', r'一体化调度|调度', None),
        ('污水孪生 P&ID', '/wwtp/twin', r'污水.*孪生|孪生总览|污水厂', 'pid'),
        ('排口', '/drainage/outfall', r'排口河道|排口', None),
    ),
    'C': (
        ('排口混接', '/drainage/outfall', r'排口', 'mixed'),
        ('管网纵断面', '/drainage/network', r'管网|纵断面', 'profile'),
        ('AI 问诊', '/ai/assistant', r'AI\s*问诊|AI\s*助手|问诊', None),
        ('排水户档案', '/biz/archive/household', r'排水户档案|档案.*办理', None),
    ),
}

# CSS DOMRects account for ScreenFit scaling. Legacy swatches resolve to their
# map legend container; ECharts' own chart legends are not map overlays.
GEOMETRY_JS = r"""selectors => {
 const visible=e=>{const r=e.getBoundingClientRect(),s=getComputedStyle(e);
  return r.width>0&&r.height>0&&s.display!=='none'&&s.visibility!=='hidden'&&s.opacity!=='0'&&
   (!e.checkVisibility||e.checkVisibility({opacityProperty:true,visibilityProperty:true,contentVisibilityAuto:true}));};
 const query=s=>[...document.querySelectorAll(s)].filter(visible);
 const outermost=xs=>[...new Set(xs)].filter(e=>!xs.some(p=>p!==e&&p.contains(e)));
 const nodes={};for(const [kind,sel] of Object.entries(selectors))nodes[kind]=outermost(query(sel));
 const legacy=query('.sup-lg,.drh-lg,.rr-lg').map(e=>e.closest('.sup-a-float,.sup-ovl,.drh-float,.rr-float,.rr-bl')||e.parentElement);
 nodes.mapLegend=outermost([...nodes.mapLegend,...legacy].filter(visible));
 const rect=e=>{const r=e.getBoundingClientRect();return {x:r.x,y:r.y,right:r.right,bottom:r.bottom,width:r.width,height:r.height};};
 const describe=e=>({tag:e.tagName,className:e.getAttribute('class')||'',
  text:(e.innerText||e.getAttribute('aria-label')||'').replace(/\s+/g,' ').trim().slice(0,120),rect:rect(e)});
 const result={groups:{},overlaps:[],clipped:[],missing:[]};
 for(const [kind,els] of Object.entries(nodes)){
  result.groups[kind]=els.map(describe);
  for(const e of els){const r=rect(e);if(r.x<-0.5||r.y<-0.5||r.right>innerWidth+0.5||r.bottom>innerHeight+0.5)
   result.clipped.push({kind,...describe(e)});}
 }
 let pairCount=0,maxOverlapArea=0;
 const groups=Object.keys(nodes);
 // Compare all different groups actually present in the DOM; nested content is containment.
 for(let i=0;i<groups.length;i++)for(let j=i+1;j<groups.length;j++){
  for(const a of nodes[groups[i]])for(const b of nodes[groups[j]]){
   if(a===b||a.contains(b)||b.contains(a))continue;
   pairCount++;
   const ar=rect(a),br=rect(b),width=Math.max(0,Math.min(ar.right,br.right)-Math.max(ar.x,br.x)),
    height=Math.max(0,Math.min(ar.bottom,br.bottom)-Math.max(ar.y,br.y));
   const area=width*height;
   if(area>maxOverlapArea)maxOverlapArea=area;
   if(area>0)result.overlaps.push({a:{kind:groups[i],...describe(a)},b:{kind:groups[j],...describe(b)},area});
  }
 }
 const path=location.pathname;
 const isPortal=path==='/'||path==='/portal';
 const isOverview=path==='/cockpit/overview';
 const isSupply=path.startsWith('/supply/');
 const hasStage=!!document.querySelector('.hud-stage,.sup-stage,.hud-stage-bg');
 const isBuilding=(document.body?.innerText||'').includes('该模块属于后续期次');
 result.pageType=isBuilding?'placeholder':isPortal?'portal':isOverview?'overview':isSupply?(hasStage?'supply_stage':'supply'):hasStage?'stage':'standard';
 result.hasStage=hasStage;
 if(!isBuilding){
  if(isSupply&&!nodes.EightMapsBar.length)result.missing.push('EightMapsBar');
  if(hasStage&&!nodes.hud.length)result.missing.push('left/right HUD');
  const hasTreeLegend=path==='/cockpit/city-twin'&&query('.ck-tree').length>0;
  if(hasStage&&!nodes.mapLegend.length&&!hasTreeLegend)result.missing.push('mapLegend');
  // WaterChainBar is only expected on portal and cockpit overview; elsewhere it is validated only if rendered.
  if((isPortal||isOverview)&&!nodes.WaterChainBar.length)result.missing.push('WaterChainBar');
 }
 result.pairCount=pairCount;
 result.maxOverlapArea=maxOverlapArea;
 const canvases=[...document.querySelectorAll('canvas')].filter(c=>{
  if(!visible(c))return false;
  if(nodes.hud.some(h=>h.contains(c)))return false;
  if(c.closest('[_echarts_instance_]'))return false;
  const r=c.getBoundingClientRect();
  if(r.width<240||r.height<160)return false;
  return hasStage||c.matches('.maplibregl-canvas,.mapboxgl-canvas')||
   !!c.closest('.m3d-wrap,.hud-stage-bg,.sup-stage,.rr-3d-stage,.tw3-stage,.t3-stage,.lv3-stage,.f3d-stage')||
   (r.width>=480&&r.height>=320&&!c.closest('.hud-panel,.card,.biz-card'));
 }).sort((a,b)=>{const ar=a.getBoundingClientRect(),br=b.getBoundingClientRect();return br.width*br.height-ar.width*ar.height;});
 const c3d=canvases[0];
 if(!c3d){
  result.stageCanvas={available:false,required:hasStage,is3d:false};
 }else{
  const cr=rect(c3d);
  let leftEdge=cr.x,rightEdge=cr.right;
  for(const h of nodes.hud){
   const hr=rect(h);
   if(hr.x<cr.x+cr.width*0.45&&hr.right>leftEdge&&hr.right<cr.right-120)leftEdge=Math.max(leftEdge,hr.right+4);
   if(hr.x>cr.x+cr.width*0.45&&hr.x<rightEdge&&hr.x>cr.x+120)rightEdge=Math.min(rightEdge,hr.x-4);
  }
  const topEdge=cr.y+cr.height*0.18,bottomEdge=cr.bottom-cr.height*0.14;
  const useTrim=rightEdge-leftEdge>=120&&bottomEdge-topEdge>=120;
  const box=useTrim
   ?{x:leftEdge,y:topEdge,width:rightEdge-leftEdge,height:bottomEdge-topEdge}
   :{x:cr.x,y:cr.y,width:cr.width,height:cr.height};
  result.stageCanvas={
   available:true,required:hasStage,is3d:true,
   intrinsic:{width:c3d.width,height:c3d.height},
   rect:cr,sampleBox:box
  };
 }
 return result;
}"""
READY_JS = r"""() => {
 const visible=e=>{const r=e.getBoundingClientRect(),s=getComputedStyle(e);return r.width>0&&r.height>0&&s.display!=='none'&&s.visibility!=='hidden'&&s.opacity!=='0';};
 const root=document.querySelector('.pt,.portal,.biz-main,.page');
 const loading=[...document.querySelectorAll('.loading,.biz-loading,.tw-loading,.tw3-loading,.t3-loading,.m3d-loading')].some(visible);
 return !!root&&visible(root)&&!loading&&((root.innerText||'').trim().length>0||!!root.querySelector('canvas,svg'));
}"""


def clean(value, secrets):
    """Redact before truncating/serialization, including nested diagnostics."""
    if isinstance(value, dict):
        return {key: clean(val, secrets) for key, val in value.items()}
    if isinstance(value, (list, tuple)):
        return [clean(val, secrets) for val in value]
    if isinstance(value, str):
        for secret in sorted(set(secrets), key=len, reverse=True):
            if secret:
                value = value.replace(secret, '[redacted]')
        return safe_text(value, limit=None)
    return value


def credentials(args):
    data = {}
    if args.creds:
        try:
            data = json.loads(Path(args.creds).read_text(encoding='utf-8'))
        except (OSError, ValueError):
            raise ValueError('--creds 无法读取为 JSON 对象') from None
        if not isinstance(data, dict):
            raise ValueError('--creds 须为 {用户名: 口令} JSON 对象')
    result = {}
    for user in args.users:
        password = data.get(user) or os.environ.get('SW_SMOKE_PASSWORD_' + user.upper()) or os.environ.get('SW_SMOKE_PASSWORD')
        if not isinstance(password, str) or not password.strip():
            raise ValueError(f'账号 {user} 缺少口令，请使用环境变量或 --creds')
        result[user] = password
    return result


def all_routes():
    routes = list(ROUTES)
    root = Path(__file__).resolve().parent.parent / 'frontend/src/pages'
    for domain in DOMAINS:
        file = root / domain / 'index.js'
        if file.is_file():
            routes.extend(re.findall(r"['\"](/" + domain + r"/[^'\"]+)['\"]\s*:", file.read_text(encoding='utf-8')))
    routes.extend(PLACEHOLDER_ROUTES)
    return list(dict.fromkeys(routes))


def is_placeholder_route(route):
    path = urlsplit(route).path.rstrip('/')
    return bool(re.fullmatch(r'/(?:' + '|'.join(DOMAINS) + r')/xxx', path, re.I))


def route_matches(actual, expected):
    current, target = urlsplit(actual), urlsplit(expected)
    if current.path not in (target.path,) + ALIASES.get(target.path, ()):
        return False
    actual_q = parse_qs(current.query, keep_blank_values=True)
    return all(actual_q.get(k) == v for k, v in parse_qs(target.query, keep_blank_values=True).items())


def context_check(before, after, href=None):
    previous = parse_qs(urlsplit(before).query, keep_blank_values=True)
    current = parse_qs(urlsplit(after).query, keep_blank_values=True)
    context = {k: current.get(k, [''])[0] for k in CONTEXT_KEYS}
    failures = [f'{key} 缺失、空值或重复' for key in CONTEXT_KEYS
                if len(current.get(key, [])) != 1 or not context[key].strip()]
    for key in ('entityType', 'entityId'):
        if previous.get(key) and current.get(key) != previous[key]:
            failures.append(f'{key} 在链路中丢失或改变')
    if context['from']:
        source = urlsplit(before)
        allowed = {source.path, source.path + ('?' + source.query if source.query else '')}
        allowed.update(previous.get('from', []))
        if context['from'] not in allowed:
            failures.append('from 既非来源路由也非继承的链路来源')
    if href:
        for key, values in parse_qs(urlsplit(href).query, keep_blank_values=True).items():
            if current.get(key) != values:
                failures.append(f'点击链接中的 {key} 未透传')
    return {'status': 'fail' if failures else 'pass', 'values': context, 'failures': failures}


def fail(item, reason):
    item.setdefault('failures', []).append(str(reason))
    item['status'] = 'fail'


def _pixel_dark_stats(pixels, width, height):
    if not pixels:
        return {'available': False, 'dark': False, 'black_ratio': 0.0, 'flat_ratio': 0.0}
    black_count = sum(1 for pixel in pixels if max(pixel) <= 12)
    buckets = {}
    for pixel in pixels:
        bucket = (pixel[0] // 16, pixel[1] // 16, pixel[2] // 16)
        buckets.setdefault(bucket, []).append(pixel)
    dominant = max(buckets.values(), key=len)
    center = tuple(sum(pixel[i] for pixel in dominant) / len(dominant) for i in range(3))
    flat_count = sum(1 for pixel in pixels if max(abs(pixel[i] - center[i]) for i in range(3)) <= 12)
    black_ratio, flat_ratio = black_count / len(pixels), flat_count / len(pixels)
    return {
        'available': True,
        'dark': black_ratio >= 0.95 or flat_ratio >= 0.95,
        'black_ratio': round(black_ratio, 4),
        'flat_ratio': round(flat_ratio, 4),
        'sample_count': len(pixels),
        'width': width,
        'height': height,
    }


def fast_png_content_stats(path):
    """Fast PNG validation using Pillow when available, falling back to pure-Python decoder."""
    if Image is None:
        return png_content_stats(path)
    try:
        with Image.open(path) as im:
            rgb = im.convert('RGB')
            width, height = rgb.size
            extrema = rgb.getextrema()
            nonuniform = any(lo != hi for lo, hi in extrema)
            nonblack = any(hi > 8 for _, hi in extrema)
            return {
                'valid_png': True,
                'nonuniform': nonuniform,
                'nonblack': nonblack,
                'width': width,
                'height': height,
            }
    except Exception:
        return {'valid_png': False, 'nonuniform': False, 'nonblack': False}


def canvas_dark_stats_from_image(path, sample_box):
    """Crop the unobstructed 3D stage box from a saved full-page PNG using Pillow."""
    if Image is None or not sample_box:
        return None
    try:
        with Image.open(path) as im:
            rgb = im.convert('RGB')
            iw, ih = rgb.size
            x1 = max(0, min(iw - 1, int(round(sample_box['x']))))
            y1 = max(0, min(ih - 1, int(round(sample_box['y']))))
            x2 = max(x1 + 1, min(iw, int(round(sample_box['x'] + sample_box['width']))))
            y2 = max(y1 + 1, min(ih, int(round(sample_box['y'] + sample_box['height']))))
            crop = rgb.crop((x1, y1, x2, y2))
            cw, ch = crop.size
            buf = crop.tobytes()
            total = cw * ch
            step = max(1, total // 10000)
            pixels = [(buf[i], buf[i + 1], buf[i + 2]) for i in range(0, len(buf) - 2, step * 3)]
            return _pixel_dark_stats(pixels, cw, ch)
    except Exception:
        return None


async def check_3d_nonblack(page, image_path, stage_canvas, timeout):
    """Verify that any rendered 3D stage canvas is present and not black/flat."""
    if not stage_canvas:
        return None
    if stage_canvas.get('required') and not stage_canvas.get('available'):
        return {'available': False, 'dark': True, 'reason': '3D 舞台未渲染可见画布'}
    if not (stage_canvas.get('available') and stage_canvas.get('is3d')):
        return None
    intrinsic = stage_canvas.get('intrinsic') or {}
    if intrinsic.get('width', 0) <= 0 or intrinsic.get('height', 0) <= 0:
        return {'available': False, 'dark': True, 'reason': '3D canvas 尺寸为 0'}
    box = stage_canvas.get('sampleBox') or stage_canvas.get('rect')
    stats = await asyncio.to_thread(canvas_dark_stats_from_image, image_path, box) if image_path else None
    if stats is None and box and box.get('width', 0) > 0 and box.get('height', 0) > 0:
        clip = {'x': max(0.0, float(box['x'])), 'y': max(0.0, float(box['y'])),
                'width': max(1.0, float(box['width'])), 'height': max(1.0, float(box['height']))}
        raw = await screenshot_with_timeout(page, timeout, clip=clip)
        stats = await asyncio.to_thread(stage_canvas_dark_stats, raw)
    return stats


async def ready(page, args):
    await page.wait_for_function(READY_JS, timeout=args.timeout)
    await evaluate_with_timeout(
        page,
        '() => document.fonts.ready.then(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))',
        args.timeout,
    )
    if hasattr(page, 'wait_for_load_state'):
        try:
            await page.wait_for_load_state('networkidle', timeout=min(args.timeout, 1200))
        except Exception:
            pass
    if args.settle_ms > 0:
        await asyncio.sleep(args.settle_ms / 1000)


async def snapshot(page, args, item, label, *, expected_placeholder=False):
    """Full-page screenshot, two-frame geometry check, error scan, and 3D non-black check."""
    item['url'] = page.url
    item['geometry'] = []
    for frame in range(2):
        geometry = await evaluate_with_timeout(page, GEOMETRY_JS, args.timeout, args.selectors)
        item['geometry'].append(geometry)
        if geometry['overlaps'] or geometry['clipped'] or geometry['missing']:
            fail(item, f"DOM 防遮挡：重叠 {len(geometry['overlaps'])}，越界 {len(geometry['clipped'])}，缺失 {geometry['missing']}")
        if frame == 0:
            await evaluate_with_timeout(page, '() => new Promise(resolve => requestAnimationFrame(resolve))', args.timeout)
    error_pattern = BASE_ERROR_PATTERN if expected_placeholder else ERROR_PATTERN
    matches = await evaluate_with_timeout(page, ERROR_TEXT_JS, args.timeout, error_pattern)
    item['visibleErrors'] = matches
    if matches:
        fail(item, '可见页面错误')
    if expected_placeholder:
        fallback_matches = await evaluate_with_timeout(page, ERROR_TEXT_JS, args.timeout, PLACEHOLDER_FALLBACK_PATTERN)
        item['placeholderFallback'] = bool(fallback_matches)
        if not fallback_matches:
            fail(item, '占位路由未展示预期建设中兜底页')
    suffix = hashlib.sha256(label.encode('utf-8')).hexdigest()[:10]
    image_path = args.out / (re.sub(r'[^\w.-]+', '_', label)[:160] + '_' + suffix + '.png')
    await screenshot_with_timeout(page, args.timeout, path=str(image_path), full_page=True)
    item['screenshot'] = str(image_path)
    item['png'] = await asyncio.to_thread(fast_png_content_stats, image_path)
    if not all(item['png'].get(k) for k in ('valid_png', 'nonuniform', 'nonblack')):
        fail(item, '截图无效、全黑或纯色')
    stage_canvas = item['geometry'][-1].get('stageCanvas') if item['geometry'] else None
    canvas_stats = await check_3d_nonblack(page, image_path, stage_canvas, args.timeout)
    if canvas_stats is not None:
        item['stageCanvasDark'] = canvas_stats
        if not canvas_stats.get('available') or canvas_stats.get('dark'):
            reason = canvas_stats.get('reason') or (
                f"3D 场景黑屏或纯色异常（近黑 {canvas_stats.get('black_ratio', 0):.1%}，纯色 {canvas_stats.get('flat_ratio', 0):.1%}）"
            )
            fail(item, reason)


def attach_errors(page, errors_or_sink, secrets, phase):
    def _append(entry):
        target = errors_or_sink['errors'] if isinstance(errors_or_sink, dict) else errors_or_sink
        target.append(clean(entry, secrets))

    def console(message):
        if message.type == 'error':
            _append({'kind': 'console.error', 'phase': phase['name'], 'message': message.text,
                     'swiftshaderNoise': any(n.lower() in message.text.lower() for n in NOISE)})

    def pageerror(error):
        _append({'kind': 'pageerror', 'phase': phase['name'], 'message': str(error)})

    # Every console.error counts. Even known GPU noise is retained for the zero-error check.
    page.on('console', console)
    page.on('pageerror', pageerror)


async def visible_first(locator):
    for index in range(min(await locator.count(), 300)):
        candidate = locator.nth(index)
        if await candidate.is_visible():
            return candidate
    return None


async def feature(page, key, args):
    pattern, proof = FEATURES[key]
    marker = await visible_first(page.locator(proof))
    result = {'feature': key, 'proofSelector': proof, 'status': 'pass'}
    if marker is None:
        control = await visible_first(page.locator(CONTROLS).filter(has_text=re.compile(pattern, re.I)))
        if control is None:
            raise RuntimeError(f'找不到 {key} 功能控件或可见渲染结果')
        result['clicked'] = await control.inner_text()
        await control.click(timeout=args.timeout)
        await page.wait_for_function(
            "s => [...document.querySelectorAll(s)].some(e => {const r=e.getBoundingClientRect();return r.width>0&&r.height>0&&getComputedStyle(e).visibility!=='hidden';})",
            arg=proof, timeout=args.timeout)
        await ready(page, args)
    else:
        result['alreadyVisible'] = True
    return result


async def click_transition(page, target, label_pattern, args):
    """Prefer entity-bearing links; otherwise click a bounded real button label.

    force=True is never used: an obstructed control must fail the inspection.
    """
    href = None
    node = None
    anchors = page.locator('a[href],[data-to],[data-href]')
    anchor_hits = await evaluate_with_timeout(
        page,
        """() => {
            const visible = e => {
                const r = e.getBoundingClientRect(), s = getComputedStyle(e);
                return r.width > 0 && r.height > 0 && s.display !== 'none' && s.visibility !== 'hidden' && s.opacity !== '0';
            };
            const hits = [];
            const list = [...document.querySelectorAll('a[href],[data-to],[data-href]')].slice(0, 500);
            list.forEach((e, idx) => {
                if (!visible(e)) return;
                const raw = e.getAttribute('href') || e.getAttribute('data-to') || e.getAttribute('data-href');
                if (!raw) return;
                try {
                    const url = new URL(raw, location.href);
                    if (url.origin === location.origin) hits.push({ idx, url: url.href });
                } catch {}
            });
            return hits;
        }""",
        args.timeout,
    )
    candidates = []
    for entry in anchor_hits or ():
        absolute = entry['url']
        if route_matches(absolute, target):
            q = parse_qs(urlsplit(absolute).query)
            candidates.append((sum(bool(q.get(k)) for k in CONTEXT_KEYS), entry['idx'], absolute))
    if candidates:
        _, idx, href = max(candidates, key=lambda item: item[0])
        node = anchors.nth(idx)
    else:
        controls = page.locator(CONTROLS)
        control_hits = await evaluate_with_timeout(
            page,
            """pattern => {
                const re = new RegExp(pattern, 'i');
                const visible = e => {
                    const r = e.getBoundingClientRect(), s = getComputedStyle(e);
                    return r.width > 0 && r.height > 0 && s.display !== 'none' && s.visibility !== 'hidden' && s.opacity !== '0';
                };
                const list = [...document.querySelectorAll(
                    'a[href],button,[role="button"],[role="tab"],.hud-seg span,.sup-seg span,.hud-chip'
                )].slice(0, 300);
                for (let i = 0; i < list.length; i++) {
                    const e = list[i];
                    if (!visible(e)) continue;
                    const text = (e.innerText || '').trim();
                    if (text.length <= 90 && re.test(text)) return i;
                }
                return -1;
            }""",
            args.timeout,
            label_pattern,
        )
        if isinstance(control_hits, int) and control_hits >= 0:
            node = controls.nth(control_hits)
        else:
            raise RuntimeError(f'未找到指向 {target} 的可见业务链接/按钮')
    before = page.url
    text = await node.inner_text()
    await node.click(timeout=args.timeout)
    deadline = time.monotonic() + args.timeout / 1000
    changed_deadline = None
    while not route_matches(page.url, target) and time.monotonic() < deadline:
        if page.url != before:
            if changed_deadline is None:
                changed_deadline = min(deadline, time.monotonic() + 2.0)
            elif time.monotonic() >= changed_deadline:
                break
        await asyncio.sleep(0.05)
    if not route_matches(page.url, target) or page.url == before:
        raise RuntimeError(f'点击后路由未切换到 {target}；实际 {urlsplit(page.url).path}')
    await ready(page, args)
    return {'method': 'click', 'text': text, 'href': href, 'before': before, 'after': page.url}


async def verify_route(context, args, route, prefix, secrets, shared_page=None, sink=None):
    item = {'kind': 'page', 'route': route, 'status': 'pass', 'errors': []}
    expected_placeholder = is_placeholder_route(route)
    own_page = shared_page is None
    page = await context.new_page() if own_page else shared_page
    if own_page:
        attach_errors(page, item['errors'], secrets, {'name': route})
    else:
        sink['errors'].clear()
        sink['phase']['name'] = route
    unhealthy = False
    try:
        response = await page.goto(args.base + route, wait_until='domcontentloaded', timeout=args.timeout)
        if response and response.status >= 400:
            fail(item, f'HTTP {response.status}')
        await ready(page, args)
        if not route_matches(page.url, route):
            fail(item, f'路由错误：{urlsplit(page.url).path}')
        item['aliasUsed'] = urlsplit(page.url).path != urlsplit(route).path
        await snapshot(page, args, item, prefix + '_' + route, expected_placeholder=expected_placeholder)
        await asyncio.sleep(0)
    except asyncio.CancelledError:
        unhealthy = True
        fail(item, '路由或整次运行超时')
        raise
    except Exception as error:
        unhealthy = True
        fail(item, error)
    finally:
        if not own_page and sink['errors']:
            item['errors'].extend(sink['errors'])
            sink['errors'].clear()
            unhealthy = True
        if own_page or unhealthy:
            if not await close_resource(page, run_before_unload=False):
                fail(item, '页面关闭失败')
        item['consoleErrorCount'] = sum(e['kind'] == 'console.error' for e in item['errors'])
        item['pageErrorCount'] = sum(e['kind'] == 'pageerror' for e in item['errors'])
        if item['errors']:
            fail(item, 'console.error / pageerror 必须为 0')
    return clean(item, secrets)


async def toggle_topbar_control(page, kind, selectors, text_pattern, prefer_pattern, args):
    header = page.locator('.topbar,.pt-hd')
    candidates = []
    for locator in (
        header.locator(selectors),
        header.locator('button,[role="button"],[role="switch"],[role="tab"],select').filter(
            has_text=re.compile(text_pattern, re.I)
        ),
    ):
        count = min(await locator.count(), 40)
        for index in range(count):
            node = locator.nth(index)
            if not await node.is_visible():
                continue
            tag = (await node.evaluate('e => e.tagName')).upper()
            cls = (await node.get_attribute('class')) or ''
            pressed = await node.get_attribute('aria-pressed')
            selected = await node.get_attribute('aria-selected')
            label = ' '.join(
                part.strip() for part in (
                    await node.inner_text(),
                    await node.get_attribute('aria-label') or '',
                    await node.get_attribute('title') or '',
                ) if part and part.strip()
            )
            active = ('on' in cls.split() or 'active' in cls.split()
                      or pressed == 'true' or selected == 'true')
            candidates.append((node, tag, label, active))
        if candidates:
            break
    if not candidates:
        return {'kind': kind, 'status': 'missing'}
    prefer_re = re.compile(prefer_pattern, re.I)
    target_node, tag, label, _ = max(
        candidates,
        key=lambda entry: (not entry[3], bool(prefer_re.search(entry[2]))),
    )
    action = {'kind': kind, 'status': 'pass', 'controlLabel': label[:80]}
    if tag == 'SELECT':
        options = await target_node.evaluate(
            's => [...s.options].map((o, i) => ({index: i, value: o.value, text: o.textContent || "", selected: o.selected}))'
        )
        choices = [o for o in options if not o.get('selected')]
        picked = next((o for o in choices if prefer_re.search(o['text'] + ' ' + o['value'])), choices[0] if choices else None)
        if picked is None:
            return {'kind': kind, 'status': 'fail', 'reason': f'{kind} 下拉框无可用切换项'}
        await target_node.select_option(picked['value'], timeout=args.timeout)
        action['selected'] = picked['text'].strip() or picked['value']
    else:
        await target_node.click(timeout=args.timeout)
        menu_items = page.locator('.hud-dd-menu,[role="menu"],[role="listbox"]').locator(
            'button,[role="menuitem"],[role="option"],.hud-dd-item'
        )
        menu_choices = []
        for index in range(min(await menu_items.count(), 30)):
            item_node = menu_items.nth(index)
            if not await item_node.is_visible():
                continue
            item_text = (await item_node.inner_text()).strip()
            item_cls = (await item_node.get_attribute('class')) or ''
            item_active = 'on' in item_cls.split() or 'active' in item_cls.split()
            menu_choices.append((item_node, item_text, item_active))
        if menu_choices:
            picked_item, picked_text, _ = max(
                menu_choices,
                key=lambda entry: (not entry[2], bool(prefer_re.search(entry[1]))),
            )
            await picked_item.click(timeout=args.timeout)
            action['selected'] = picked_text[:80]
    await evaluate_with_timeout(
        page,
        '() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))',
        args.timeout,
    )
    settle = min(args.settle_ms, 150)
    if settle > 0:
        await asyncio.sleep(settle / 1000)
    return action


async def verify_topbar_atmosphere(context, args, prefix, secrets):
    """Quick smoke check for topbar day/night & global weather toggles + 3D non-black."""
    item = {'kind': 'atmosphere', 'name': 'topbar_atmosphere', 'route': ATMOSPHERE_ROUTE,
            'status': 'pass', 'actions': [], 'errors': []}
    page = await context.new_page()
    phase = {'name': 'topbar_atmosphere'}
    attach_errors(page, item['errors'], secrets, phase)
    try:
        response = await page.goto(args.base + ATMOSPHERE_ROUTE, wait_until='domcontentloaded', timeout=args.timeout)
        if response and response.status >= 400:
            fail(item, f'HTTP {response.status}')
        await ready(page, args)
        specs = (
            ('dayNight', '未找到顶栏日夜模式切换控件', DAY_NIGHT_SELECTORS, DAY_NIGHT_TEXT, DAY_NIGHT_TARGET),
            ('weather', '未找到顶栏全局天气/降雨切换控件', WEATHER_SELECTORS, WEATHER_TEXT, WEATHER_TARGET),
        )
        for kind, missing_msg, selectors, text_pattern, prefer_pattern in specs:
            phase['name'] = f'topbar_{kind}'
            action = await toggle_topbar_control(page, kind, selectors, text_pattern, prefer_pattern, args)
            item['actions'].append(action)
            if action['status'] == 'missing':
                fail(item, missing_msg)
                continue
            if action['status'] == 'fail':
                fail(item, action.get('reason') or f'{kind} 切换失败')
                continue
            visible_errs = await evaluate_with_timeout(page, ERROR_TEXT_JS, args.timeout, BASE_ERROR_PATTERN)
            if visible_errs:
                action['visibleErrors'] = visible_errs
                fail(item, f'{kind} 切换后出现可见页面错误')
            geometry = await evaluate_with_timeout(page, GEOMETRY_JS, args.timeout, args.selectors)
            canvas_stats = await check_3d_nonblack(page, None, geometry.get('stageCanvas'), args.timeout)
            if canvas_stats is not None:
                action['stageCanvasDark'] = canvas_stats
                if not canvas_stats.get('available') or canvas_stats.get('dark'):
                    fail(item, f'{kind} 切换后 3D 场景黑屏或纯色异常')
        await snapshot(page, args, item, f'{prefix}_topbar_atmosphere')
    except asyncio.CancelledError:
        fail(item, '顶栏天气/日夜冒烟或整次运行超时')
        raise
    except Exception as error:
        fail(item, error)
    finally:
        if not await close_resource(page, run_before_unload=False):
            fail(item, '页面关闭失败')
        item['consoleErrorCount'] = sum(e['kind'] == 'console.error' for e in item['errors'])
        item['pageErrorCount'] = sum(e['kind'] == 'pageerror' for e in item['errors'])
        if item['errors']:
            fail(item, 'console.error / pageerror 必须为 0')
    return clean(item, secrets)


async def verify_chain(context, args, key, prefix, secrets):
    chain = {'kind': 'chain', 'name': key, 'status': 'pass', 'steps': [], 'errors': []}
    page = await context.new_page()
    phase = {'name': 'start'}
    attach_errors(page, chain['errors'], secrets, phase)
    blocked = False
    try:
        for index, (name, route, pattern, required_feature) in enumerate(CHAINS[key]):
            step = {'name': name, 'expectedRoute': route, 'status': 'pass'}
            chain['steps'].append(step)
            phase['name'] = name
            if blocked:
                fail(step, '前一步路由未走通，后续步骤阻塞')
                continue
            try:
                if index == 0:
                    await page.goto(args.base + route, wait_until='domcontentloaded', timeout=args.timeout)
                    await ready(page, args)
                    step['transition'] = {'method': 'start', 'after': page.url}
                else:
                    step['transition'] = await click_transition(page, route, pattern, args)
                if not route_matches(page.url, route):
                    raise RuntimeError(f'路由异常：期望 {route}，实际 {urlsplit(page.url).path}')
            except Exception as error:
                fail(step, error)
                step['actualUrl'] = page.url
                step['context'] = context_check(page.url, page.url)
                try:
                    await snapshot(page, args, step, f'{prefix}_chain_{key}_{index}_blocked')
                except Exception as capture_error:
                    fail(step, capture_error)
                blocked = True
                continue
            if index:
                movement = step['transition']
                step['context'] = context_check(movement['before'], movement['after'], movement['href'])
                if step['context']['status'] == 'fail':
                    fail(step, '；'.join(step['context']['failures']))
            # Continue gathering downstream evidence after feature/context failures.
            if required_feature:
                before_feature = page.url
                try:
                    step['feature'] = await feature(page, required_feature, args)
                    if not route_matches(page.url, route):
                        fail(step, '功能控件改变了预期业务路由')
                    if index or parse_qs(urlsplit(before_feature).query).get('entityId'):
                        step['featureContext'] = context_check(before_feature, page.url)
                        if step['featureContext']['status'] == 'fail':
                            fail(step, '功能切换丢失上下文：' + '；'.join(step['featureContext']['failures']))
                except Exception as error:
                    fail(step, error)
            try:
                await snapshot(page, args, step, f'{prefix}_chain_{key}_{index}_{name}')
            except Exception as error:
                fail(step, error)
        if any(step['status'] == 'fail' for step in chain['steps']):
            fail(chain, '至少一个业务步骤未通过')
    except asyncio.CancelledError:
        fail(chain, '链路或整次运行超时')
        raise
    finally:
        if not await close_resource(page, run_before_unload=False):
            fail(chain, '页面关闭失败')
        if chain['errors']:
            fail(chain, 'console.error / pageerror 必须为 0')
        chain['consoleErrorCount'] = sum(e['kind'] == 'console.error' for e in chain['errors'])
        chain['pageErrorCount'] = sum(e['kind'] == 'pageerror' for e in chain['errors'])
    return clean(chain, secrets)


def write_report(args, report, secrets):
    # Save after each result: a renderer timeout must not discard prior evidence.
    if report.get('error'):
        report['error'] = clean(report['error'], secrets)
    temporary = args.out / 'report.json.tmp'
    temporary.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding='utf-8')
    temporary.replace(args.out / 'report.json')


async def run(args, creds, report):
    from playwright.async_api import async_playwright
    secrets = list(creds.values())
    async with async_playwright() as playwright:
        browser = await playwright.chromium.launch(args=CHROMIUM_ARGS, headless=not args.headed)
        try:
            for user, password in creds.items():
                for viewport in VIEWPORTS:
                    record = {'user': user, 'viewport': viewport, 'status': 'pass', 'results': []}
                    report['results'].append(record)
                    context = await browser.new_context(viewport=viewport, device_scale_factor=1)
                    context.set_default_timeout(args.timeout)
                    prefix = f'{user}_{viewport["width"]}x{viewport["height"]}'
                    shared_page = None
                    sink = {'errors': [], 'phase': {'name': ''}}
                    try:
                        login_page = await context.new_page()
                        errors = []
                        attach_errors(login_page, errors, secrets, {'name': 'login'})
                        try:
                            await asyncio.wait_for(ui_login(login_page, args.base, user, password), args.timeout / 1000 + 30)
                            await ready(login_page, args)
                            if errors:
                                record['loginErrors'] = clean(errors, secrets)
                                raise RuntimeError('登录阶段 console.error / pageerror 必须为 0')
                        finally:
                            await close_resource(login_page, run_before_unload=False)
                        for idx, route in enumerate(args.routes):
                            if shared_page is None or shared_page.is_closed() or (idx > 0 and idx % 20 == 0):
                                if shared_page is not None and not shared_page.is_closed():
                                    await close_resource(shared_page, run_before_unload=False)
                                shared_page = await context.new_page()
                                sink = {'errors': [], 'phase': {'name': route}}
                                attach_errors(shared_page, sink, secrets, sink['phase'])
                            item = await verify_route(context, args, route, prefix, secrets, shared_page=shared_page, sink=sink)
                            record['results'].append(item)
                            if item['status'] == 'fail':
                                record['status'] = 'fail'
                            if shared_page.is_closed():
                                shared_page = None
                            write_report(args, report, secrets)
                        if shared_page is not None and not shared_page.is_closed():
                            await close_resource(shared_page, run_before_unload=False)
                            shared_page = None
                        for key in CHAINS:
                            item = await verify_chain(context, args, key, prefix, secrets)
                            record['results'].append(item)
                            if item['status'] == 'fail':
                                record['status'] = 'fail'
                            write_report(args, report, secrets)
                        item = await verify_topbar_atmosphere(context, args, prefix, secrets)
                        record['results'].append(item)
                        if item['status'] == 'fail':
                            record['status'] = 'fail'
                        write_report(args, report, secrets)
                    except asyncio.CancelledError:
                        fail(record, '整次巡检超时，当前组合未完成')
                        raise
                    except Exception as error:
                        fail(record, clean(error, secrets))
                    finally:
                        if shared_page is not None and not shared_page.is_closed():
                            await close_resource(shared_page, run_before_unload=False)
                        if not await close_resource(context):
                            fail(record, '认证 context 关闭失败')
                        write_report(args, report, secrets)
        finally:
            await close_resource(browser)


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument('--base', default='http://localhost:8088', help='已运行的宿主机/远端平台地址')
    parser.add_argument('--users', default=','.join(USERS), help='三个用户名，逗号分隔')
    parser.add_argument('--creds', help='外部 JSON 凭据文件路径（不将口令放在命令行）')
    parser.add_argument('--out', type=Path, default=Path('/tmp/swd/t27_e2e'), help='截图与 report.json 目录')
    parser.add_argument('--routes', help='逗号分隔的路由子集；三条示范链仍全部执行；报告标记部分巡检')
    parser.add_argument('--timeout', type=int, default=15000, help='每项浏览器操作超时毫秒')
    parser.add_argument('--total-timeout', type=int, default=3600, help='整次运行超时秒')
    parser.add_argument('--settle-ms', type=int, default=150, help='就绪后等待布局/异步渲染的毫秒数')
    parser.add_argument('--headed', action='store_true', help='显示 Chromium 窗口')
    parser.add_argument('--selectors', type=Path, help='可选 JSON：覆盖 EightMapsBar/WaterChainBar/mapLegend/hud CSS 选择器')
    parser.add_argument('--self-test', action='store_true', help='运行离线逻辑自测（不连接平台或读取凭据）')
    args = parser.parse_args()
    if args.self_test:
        return self_test()
    args.users = [part.strip() for part in args.users.split(',') if part.strip()]
    if len(args.users) != 3 or len(set(args.users)) != 3 or any(not re.fullmatch(r'[A-Za-z0-9_-]+', u) for u in args.users):
        parser.error('--users 必须是三个不同的合法用户名')
    if args.timeout <= 0 or args.total_timeout <= 0 or args.settle_ms < 0:
        parser.error('--timeout/--total-timeout 必须大于 0，--settle-ms 不得小于 0')
    base = urlsplit(args.base)
    if base.scheme not in ('http', 'https') or not base.netloc or base.username or base.password or base.query or base.fragment:
        parser.error('--base 必须是无凭据、查询参数及 fragment 的 HTTP(S) 地址')
    args.base = args.base.rstrip('/')
    args.out = args.out.expanduser().resolve()
    subset = args.routes is not None
    args.routes = [r.strip() for r in args.routes.split(',')] if subset else all_routes()
    if any(not r.startswith('/') or r.startswith('//') or urlsplit(r).scheme or urlsplit(r).fragment for r in args.routes):
        parser.error('--routes 必须是站内绝对路径')
    selector_path = args.selectors
    args.selectors = dict(SELECTORS)
    try:
        if selector_path:
            overrides = json.loads(selector_path.read_text(encoding='utf-8'))
            if not isinstance(overrides, dict) or any(k not in SELECTORS or not isinstance(v, str) or not v.strip() for k, v in overrides.items()):
                raise ValueError('--selectors 只能包含非空的四组 CSS 选择器')
            args.selectors.update(overrides)
        creds = credentials(args)
    except (OSError, ValueError):
        print('配置错误：请检查环境变量、凭据 JSON 及选择器 JSON（内容不回显）', file=sys.stderr)
        return 2
    report = {'schema': 'T27-40', 'startedAt': datetime.now(timezone.utc).isoformat(),
              'base': args.base, 'users': args.users, 'viewports': VIEWPORTS, 'routes': args.routes,
              'partial': subset, 'selectors': args.selectors,
              'consolePolicy': 'all console.error and pageerror must be zero, including GPU noise',
              'status': 'running', 'results': []}
    secrets = list(creds.values())
    try:
        args.out.mkdir(parents=True, exist_ok=True)
        # wait_for must be constructed inside the running event loop (Python 3.11+).
        async def bounded_run():
            await asyncio.wait_for(run(args, creds, report), timeout=args.total_timeout)
        asyncio.run(bounded_run())
    except KeyboardInterrupt:
        report['error'] = '用户中断，巡检未完成'
    except Exception as error:
        report['error'] = clean(f'{type(error).__name__}: {error}', secrets)
    expected = len(args.users) * len(VIEWPORTS)
    expected_items = len(args.routes) + len(CHAINS) + 1
    complete = len(report['results']) == expected and all(len(r['results']) == expected_items for r in report['results'])
    failed = sum(r['status'] == 'fail' for r in report['results'])
    report['status'] = 'fail' if report.get('error') or failed or not complete else 'pass'
    report['complete'] = complete
    report['finishedAt'] = datetime.now(timezone.utc).isoformat()
    try:
        write_report(args, report, secrets)
    except OSError:
        print('报告目录不可写，无法保存验收结果', file=sys.stderr)
        return 2
    print(f"T27 {report['status']}：完成 {len(report['results'])}/{expected} 个账号视口组合，失败 {failed}；报告 {args.out / 'report.json'}")
    return 0 if report['status'] == 'pass' else 1


async def self_test_cases():
    """Offline regression checks; never import Playwright or read service credentials."""
    import struct
    import zlib
    from tempfile import TemporaryDirectory
    from types import SimpleNamespace
    from unittest.mock import patch

    def make_png(pixels, width):
        def chunk(kind, data):
            return struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data))
        height = len(pixels) // width
        rows = b''.join(b'\0' + bytes(c for px in pixels[y * width:(y + 1) * width] for c in px) for y in range(height))
        return (b'\x89PNG\r\n\x1a\n'
                + chunk(b'IHDR', struct.pack('>IIBBBBB', width, height, 8, 2, 0, 0, 0))
                + chunk(b'IDAT', zlib.compress(rows))
                + chunk(b'IEND', b''))

    # 1. Selectors & routes & placeholder classification
    for cls in ('.wc-drawer', '.wc-portal', '.wc-cockpit'):
        assert cls in SELECTORS['WaterChainBar']
    routes = all_routes()
    for p_route in PLACEHOLDER_ROUTES:
        assert p_route in routes
        assert is_placeholder_route(p_route)
    for normal_route in ('/', '/portal', '/cockpit/overview', '/ai/ask', '/drainage/network', '/wwtp/twin'):
        assert not is_placeholder_route(normal_route)
    assert route_matches('http://localhost:8088/', '/portal')
    assert route_matches('http://localhost:8088/supply/source?view=plant', '/supply/source?view=plant')
    assert not route_matches('http://localhost:8088/hydro/flood', '/drainage/flood')

    # 2. Context propagation & redaction
    ok_ctx = context_check('http://x/cockpit/overview', 'http://x/supply/leak?entityType=dma&entityId=7&from=%2Fcockpit%2Foverview')
    assert ok_ctx['status'] == 'pass'
    bad_ctx = context_check('http://x/drainage/outfall?entityType=outfall&entityId=1', 'http://x/drainage/network')
    assert bad_ctx['status'] == 'fail'
    assert '[redacted]' in clean({'nested': ['pw=secret123']}, ['secret123'])['nested'][0]

    # 3. PNG & 3D center-region non-black checks
    with TemporaryDirectory(prefix='t27_self_test_') as directory:
        tmp = Path(directory)
        # 100x40 image: bright side HUDs (x<25 or x>=75), pitch-black 3D center (25<=x<75)
        black_center_pixels = []
        good_center_pixels = []
        for y in range(40):
            for x in range(100):
                if x < 25 or x >= 75:
                    black_center_pixels.append((40, 140, 220))
                    good_center_pixels.append((40, 140, 220))
                else:
                    black_center_pixels.append((0, 0, 0))
                    good_center_pixels.append(((x * 7 + y * 13) % 200 + 30, (x * 5) % 180 + 40, (y * 11) % 180 + 50))
        black_center_png = make_png(black_center_pixels, 100)
        good_center_png = make_png(good_center_pixels, 100)
        black_path = tmp / 'black_center.png'
        good_path = tmp / 'good_center.png'
        black_path.write_bytes(black_center_png)
        good_path.write_bytes(good_center_png)

        assert fast_png_content_stats(black_path)['nonblack']  # full image is non-black due to HUDs
        stage_info = {
            'available': True, 'required': True, 'is3d': True,
            'intrinsic': {'width': 100, 'height': 40},
            'rect': {'x': 0, 'y': 0, 'width': 100, 'height': 40},
            'sampleBox': {'x': 25, 'y': 4, 'width': 50, 'height': 32},
        }
        dark_stats = await check_3d_nonblack(None, black_path, stage_info, 1000)
        assert dark_stats['available'] and dark_stats['dark'] and dark_stats['black_ratio'] >= 0.95
        ok_stats = await check_3d_nonblack(None, good_path, stage_info, 1000)
        assert ok_stats['available'] and not ok_stats['dark']
        missing_canvas = await check_3d_nonblack(None, good_path, {'available': False, 'required': True, 'is3d': False}, 1000)
        assert not missing_canvas['available'] and missing_canvas['dark']

        # 4. Placeholder route vs real route error detection & WaterChainBar page-type logic
        class FakePage:
            def __init__(self, url, visible_texts, geometry, png_bytes, console_errors=(), page_errors=()):
                self.url = url
                self._texts = visible_texts
                self._geometry = geometry
                self._png = png_bytes
                self._events = {}
                self._console = list(console_errors)
                self._page_errors = list(page_errors)
                self._closed = False

            def on(self, name, fn):
                self._events[name] = fn

            def is_closed(self):
                return self._closed

            async def goto(self, target_url, **kwargs):
                self.url = target_url
                for msg in self._console:
                    self._events['console'](SimpleNamespace(type='error', text=msg))
                for err in self._page_errors:
                    self._events['pageerror'](err)
                return SimpleNamespace(status=200)

            async def wait_for_function(self, *a, **kw):
                return True

            async def wait_for_load_state(self, *a, **kw):
                return True

            async def evaluate(self, script, *args):
                if script == GEOMETRY_JS:
                    return self._geometry
                if script == ERROR_TEXT_JS:
                    pat = re.compile(args[0], re.I)
                    return [t for t in self._texts if pat.search(t)]
                return True

            async def screenshot(self, path=None, **kwargs):
                if path:
                    Path(path).write_bytes(self._png)
                return self._png

            async def close(self, **kwargs):
                self._closed = True

        class FakeContext:
            def __init__(self, page):
                self._page = page

            async def new_page(self):
                return self._page

        fake_args = SimpleNamespace(base='http://fixture', out=tmp, timeout=1000, settle_ms=0, selectors=dict(SELECTORS))
        clean_geom = {'groups': {}, 'overlaps': [], 'clipped': [], 'missing': [], 'maxOverlapArea': 0,
                      'pageType': 'placeholder', 'stageCanvas': {'available': False, 'required': False, 'is3d': False}}

        # 4a. Placeholder route /ai/xxx showing expected fallback -> PASS
        p_ok = FakePage('http://fixture/ai/xxx', ['该模块属于后续期次，正在建设中'], clean_geom, good_center_png)
        res_ok = await verify_route(FakeContext(p_ok), fake_args, '/ai/xxx', 'u_1', [])
        assert res_ok['status'] == 'pass' and res_ok['placeholderFallback'] is True

        # 4b. Placeholder route with real TypeError or console.error -> FAIL
        p_crash = FakePage('http://fixture/ai/xxx', ['该模块属于后续期次，正在建设中', 'TypeError: boom'], clean_geom, good_center_png)
        assert (await verify_route(FakeContext(p_crash), fake_args, '/ai/xxx', 'u_2', []))['status'] == 'fail'
        p_cerr = FakePage('http://fixture/cockpit/xxx', ['该模块属于后续期次，正在建设中'], clean_geom, good_center_png,
                          console_errors=['Uncaught ReferenceError'])
        assert (await verify_route(FakeContext(p_cerr), fake_args, '/cockpit/xxx', 'u_3', []))['status'] == 'fail'

        # 4c. Placeholder route without fallback text -> FAIL
        p_nofb = FakePage('http://fixture/wwtp/xxx', ['空白页'], clean_geom, good_center_png)
        assert (await verify_route(FakeContext(p_nofb), fake_args, '/wwtp/xxx', 'u_4', []))['status'] == 'fail'

        # 4d. Non-placeholder route accidentally showing "建设中" -> FAIL
        p_real_fb = FakePage('http://fixture/cockpit/overview', ['该模块属于后续期次，正在建设中'], clean_geom, good_center_png)
        assert (await verify_route(FakeContext(p_real_fb), fake_args, '/cockpit/overview', 'u_5', []))['status'] == 'fail'

        # 4e. Stage route with 3D black center -> FAIL; with valid 3D center -> PASS
        stage_geom = {'groups': {}, 'overlaps': [], 'clipped': [], 'missing': [], 'maxOverlapArea': 0,
                      'pageType': 'stage', 'stageCanvas': stage_info}
        p_3d_black = FakePage('http://fixture/drainage/network', ['地下管网'], stage_geom, black_center_png)
        res_3d_black = await verify_route(FakeContext(p_3d_black), fake_args, '/drainage/network', 'u_6', [])
        assert res_3d_black['status'] == 'fail' and any('3D 场景黑屏' in f for f in res_3d_black['failures'])
        p_3d_good = FakePage('http://fixture/drainage/network', ['地下管网'], stage_geom, good_center_png)
        res_3d_good = await verify_route(FakeContext(p_3d_good), fake_args, '/drainage/network', 'u_7', [])
        assert res_3d_good['status'] == 'pass' and not res_3d_good['stageCanvasDark']['dark']

        # 5. Topbar atmosphere smoke test (day/night + weather toggle)
        class FakeElement:
            def __init__(self, tag='BUTTON', text='', cls='', attrs=None, on_click=None):
                self._tag = tag
                self._text = text
                self._cls = cls
                self._attrs = attrs or {}
                self._on_click = on_click

            async def is_visible(self):
                return True

            async def evaluate(self, expr):
                return self._tag

            async def get_attribute(self, name):
                if name == 'class':
                    return self._cls
                return self._attrs.get(name)

            async def inner_text(self):
                return self._text

            async def click(self, **kwargs):
                if self._on_click:
                    self._on_click()

        class FakeLocator:
            def __init__(self, items):
                self._items = items

            def locator(self, sel):
                if 'day-night' in sel:
                    return FakeLocator([i for i in self._items if 'day-night' in i._attrs.get('data-testid', '')])
                if 'weather' in sel:
                    return FakeLocator([i for i in self._items if 'weather' in i._attrs.get('data-testid', '')])
                return FakeLocator([])

            def filter(self, **kwargs):
                return self

            async def count(self):
                return len(self._items)

            def nth(self, idx):
                return self._items[idx]

        class AtmospherePage(FakePage):
            def __init__(self, items, menu_items=(), **kwargs):
                super().__init__('http://fixture/cockpit/overview', ['驾驶舱总览'], stage_geom, good_center_png, **kwargs)
                self._items = items
                self._menu_items = list(menu_items)

            def locator(self, sel):
                if '.topbar' in sel:
                    return FakeLocator(self._items)
                if '.hud-dd-menu' in sel:
                    return FakeLocator(self._menu_items)
                return FakeLocator([])

        toggled = []
        atmo_items = [
            FakeElement(text='日景', attrs={'data-testid': 'day-night-toggle', 'aria-pressed': 'false'},
                        on_click=lambda: toggled.append('dayNight')),
            FakeElement(text='晴天', attrs={'data-testid': 'weather-toggle', 'aria-pressed': 'false'},
                        on_click=lambda: toggled.append('weather')),
        ]
        res_atmo_ok = await verify_topbar_atmosphere(FakeContext(AtmospherePage(atmo_items)), fake_args, 'u_8', [])
        assert res_atmo_ok['status'] == 'pass' and toggled == ['dayNight', 'weather']
        res_atmo_missing = await verify_topbar_atmosphere(FakeContext(AtmospherePage([])), fake_args, 'u_9', [])
        assert res_atmo_missing['status'] == 'fail'
        res_atmo_err = await verify_topbar_atmosphere(
            FakeContext(AtmospherePage(atmo_items, console_errors=['WebGL shader error'])), fake_args, 'u_10', []
        )
        assert res_atmo_err['status'] == 'fail'

        # 6. Shared-page route reuse and Pillow-free fallback path
        sink = {'errors': [], 'phase': {'name': ''}}
        shared = FakePage('http://fixture/ai/xxx', ['该模块属于后续期次，正在建设中'], clean_geom, good_center_png)
        attach_errors(shared, sink, [], sink['phase'])
        r_shared_1 = await verify_route(FakeContext(shared), fake_args, '/ai/xxx', 'u_11', [], shared_page=shared, sink=sink)
        assert r_shared_1['status'] == 'pass' and not shared.is_closed()
        shared._texts = ['地下管网']
        shared._geometry = stage_geom
        with patch.dict(globals(), Image=None):
            r_shared_2 = await verify_route(FakeContext(shared), fake_args, '/drainage/network', 'u_11', [], shared_page=shared, sink=sink)
            assert r_shared_2['status'] == 'pass' and not r_shared_2['stageCanvasDark']['dark']
            assert fast_png_content_stats(good_path)['nonblack']

    print('self-test: 占位路由兜底、WaterChainBar 门户/总览规则、3D 不黑屏校验、顶栏天气/日夜冒烟及脱敏自测通过')
    return 0


def self_test():
    import builtins
    from unittest.mock import patch

    original_import = builtins.__import__

    def offline_import(name, *args, **kwargs):
        if name == 'playwright' or name.startswith('playwright.'):
            raise AssertionError('self-test must not import Playwright')
        return original_import(name, *args, **kwargs)

    def no_environment(environ, key, default=None):
        if key.startswith('SW_SMOKE_PASSWORD'):
            raise AssertionError('self-test must not read credentials from the environment')
        return default

    with (patch.object(builtins, '__import__', offline_import),
          patch.object(os, 'getenv', lambda key, default=None: no_environment(None, key, default)),
          patch.object(os._Environ, 'get', no_environment)):
        return asyncio.run(self_test_cases(), debug=False)


if __name__ == '__main__':
    raise SystemExit(main())
