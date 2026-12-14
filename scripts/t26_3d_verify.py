#!/usr/bin/env python3
"""T26 全板块宏观/微观 3D 多账号双分辨率截图验收。口令只读取 SW_SMOKE_PASSWORD。"""
import argparse
import html
import json
import os
import re
import struct
import sys
import zlib
from pathlib import Path

from playwright.sync_api import TimeoutError as PlaywrightTimeoutError
from playwright.sync_api import sync_playwright

CHROMIUM_ARGS = ['--use-angle=swiftshader', '--enable-unsafe-swiftshader', '--ignore-gpu-blocklist']
NOISE = ('GPU stall', 'ReadPixels', 'Automatic fallback to software WebGL', 'WebGL: too many errors')


def ui_login(page, base, username, password):
    """Same UI login flow as demo_record, with the supplied environment secret."""
    page.goto(f'{base}/login', wait_until='domcontentloaded')
    inputs = page.locator('.lg-ipt input')
    inputs.nth(0).wait_for(state='visible', timeout=15000)
    inputs.nth(0).fill(username)
    inputs.nth(1).fill(password)
    page.wait_for_timeout(100)
    page.locator('button.lg-submit').click()
    page.wait_for_function("() => location.pathname === '/'", timeout=20000)
    page.wait_for_timeout(1200)

ROUTES = [
    ('/cockpit/overview', None), ('/cockpit/region', None),
    ('/cockpit/city-twin', ['城市水务 3D 沙盘']),
    ('/supply/overview', None), ('/supply/source', ['制水生产', '三维水厂孪生']),
    ('/supply/leak', ['DMA 水力 3D']), ('/supply/secondary', ['泵房室内 3D 孪生']),
    ('/supply/quality', ['全流程水质 3D']),
    ('/supply/dispatch', None), ('/supply/rural-supply', ['水站 3D 透视']),
    ('/drainage/network', ['地下管网 3D 透视']), ('/drainage/twin', ['地下管网 3D 透视']),
    ('/drainage/dispatch', ['厂站网河 3D 沙盘']), ('/drainage/pump', ['站内 3D 剖面孪生']),
    ('/drainage/flood', ['下凹立交 3D 实景']),
    ('/drainage/outfall', ['排口河道 3D 断面']),
    ('/hydro/reservoir', ['水库大坝 3D 枢纽']), ('/hydro/levee', ['堤防渗压剖切 3D']),
    ('/hydro/flood', ['水闸生态泄流 3D']),
    ('/hydro/rain', ['IDW 三维等雨量场']),
    ('/hydro/project', ['大坝安全 3D 监测']),
    ('/drainage/rural', ['一体化农污站 3D 透视']),
]
PNG_SIGNATURE = b'\x89PNG\r\n\x1a\n'


def safe_text(value, secret=''):
    text = str(value)
    if secret:
        text = text.replace(secret, '[redacted]')
    text = re.sub(r'(?i)(password|token|authorization)(\s*[:=]\s*|\s+bearer\s+)[^\s,;]+', '[credential redacted]', text)
    text = re.sub(r'(?i)bearer\s+[A-Za-z0-9._~+/=-]+', 'Bearer [redacted]', text)
    text = re.sub(r'(?i)password|token|authorization', '[credential]', text)
    return text[:400]


def attach_listeners(page, errors, password):
    def console_error(message):
        if message.type != 'error' or any(noise.lower() in message.text.lower() for noise in NOISE):
            return
        errors.append(safe_text('console.error: ' + message.text, password))

    page.on('console', console_error)
    page.on('pageerror', lambda error: errors.append(safe_text('pageerror: ' + str(error), password)))


def png_content_stats(path):
    """Decode common Chromium PNG formats to reject black or flat screenshots."""
    raw = Path(path).read_bytes()
    if not raw.startswith(PNG_SIGNATURE):
        return {'valid_png': False, 'nonuniform': False, 'nonblack': False}
    pos, width, height, depth, color = 8, 0, 0, 0, 0
    packed = bytearray()
    while pos + 12 <= len(raw):
        length = struct.unpack('>I', raw[pos:pos + 4])[0]
        kind, data = raw[pos + 4:pos + 8], raw[pos + 8:pos + 8 + length]
        pos += length + 12
        if kind == b'IHDR':
            width, height, depth, color, compression, filtering, interlace = struct.unpack('>IIBBBBB', data)
            if depth != 8 or color not in (2, 6) or interlace != 0 or compression or filtering:
                return {'valid_png': True, 'nonuniform': True, 'nonblack': True, 'width': width, 'height': height}
        elif kind == b'IDAT':
            packed.extend(data)
        elif kind == b'IEND':
            break
    channels = {2: 3, 6: 4}.get(color)
    if not width or not height or not channels:
        return {'valid_png': False, 'nonuniform': False, 'nonblack': False}
    decoded = zlib.decompress(packed)
    stride, bpp = width * channels, channels
    prior = bytearray(stride)
    samples, nonblack, offset = set(), False, 0
    for _y in range(height):
        method = decoded[offset]
        scan = bytearray(decoded[offset + 1:offset + 1 + stride])
        offset += stride + 1
        for i in range(stride):
            left = scan[i - bpp] if i >= bpp else 0
            above = prior[i]
            upper_left = prior[i - bpp] if i >= bpp else 0
            if method == 1:
                scan[i] = (scan[i] + left) & 255
            elif method == 2:
                scan[i] = (scan[i] + above) & 255
            elif method == 3:
                scan[i] = (scan[i] + (left + above) // 2) & 255
            elif method == 4:
                p = left + above - upper_left
                pa, pb, pc = abs(p - left), abs(p - above), abs(p - upper_left)
                pred = left if pa <= pb and pa <= pc else above if pb <= pc else upper_left
                scan[i] = (scan[i] + pred) & 255
            elif method != 0:
                return {'valid_png': False, 'nonuniform': False, 'nonblack': False}
        step = max(1, (width * height) // 40000)
        for x in range(0, width, step):
            pixel = tuple(scan[x * channels:x * channels + 3])
            if len(samples) < 2:
                samples.add(pixel)
            if max(pixel) > 8:
                nonblack = True
        prior = scan
    return {'valid_png': True, 'nonuniform': len(samples) > 1, 'nonblack': nonblack, 'width': width, 'height': height}


METRICS_JS = """() => {
 const canvases = [...document.querySelectorAll('canvas')].filter(c => {
   const r = c.getBoundingClientRect(), s = getComputedStyle(c);
   return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none';
 });
 const large = canvases.map(c => ({width:c.width,height:c.height})).filter(c=>c.width>100&&c.height>100);
 const visible = e => { const r=e.getBoundingClientRect(), s=getComputedStyle(e);
  return r.width>0&&r.height>0&&s.visibility!=='hidden'&&s.display!=='none'&&s.opacity!=='0'; };
 const loading = [...document.querySelectorAll('.tw3-loading,.t3-loading,.m3d-loading'),
  ...document.querySelectorAll('body *')].filter((e,i,a) => a.indexOf(e)===i && visible(e) &&
   (e.matches('.tw3-loading,.t3-loading,.m3d-loading') ||
    (e.textContent||'').includes('加载中')));
 return {scrollHeight:document.documentElement.scrollHeight,innerHeight:window.innerHeight,
  noPageScroll:document.documentElement.scrollHeight <= window.innerHeight + 4,
  noLoadingStuck:loading.length===0,visibleLoadingCount:loading.length,
  canvasCount:canvases.length,largeCanvasCount:large.length,
  maxCanvas:large.reduce((a,c)=>c.width*c.height>a.width*a.height?c:a,{width:0,height:0})};
}"""

WAIT_FOR_3D_LOADING_TO_CLEAR_JS = """() => {
 const visible = e => { const r=e.getBoundingClientRect(), s=getComputedStyle(e);
  return r.width>0&&r.height>0&&s.visibility!=='hidden'&&s.display!=='none'&&s.opacity!=='0'; };
 return ![...document.querySelectorAll('.tw3-loading,.t3-loading,.m3d-loading'),
  ...document.querySelectorAll('body *')].some((e,i,a) => a.indexOf(e)===i && visible(e) &&
   (e.matches('.tw3-loading,.t3-loading,.m3d-loading') ||
    (e.textContent||'').includes('加载中')));
}"""


def click_matching_control(page, label, timeout):
    regex = re.compile(re.escape(label), re.I)
    controls = page.locator('button, [role=button], [role=tab], .sup-seg button, .sup-seg span, .hud-seg button, .hud-seg span')
    for index in range(min(controls.count(), 300)):
        control = controls.nth(index)
        try:
            if regex.search((control.inner_text(timeout=300) or '').strip()):
                control.wait_for(state='visible', timeout=min(timeout, 3000))
                control.click(timeout=min(timeout, 3000))
                return True
        except Exception:
            continue
    return False


def micro_switch(page, route, patterns, timeout):
    if not patterns:
        return {'status': 'not_applicable'}
    clicked = []
    for label in patterns:
        if not click_matching_control(page, label, timeout):
            return {'status': 'no_matching_control', 'matched': clicked}
        clicked.append(label)
    try:
        page.locator('canvas:visible').first.wait_for(state='visible', timeout=min(timeout, 5000))
    except PlaywrightTimeoutError:
        return {'status': 'no_visible_canvas', 'matched': clicked, 'noLoadingStuck': False}
    no_loading_stuck = True
    try:
        page.wait_for_function(WAIT_FOR_3D_LOADING_TO_CLEAR_JS, timeout=min(timeout, 12000))
    except PlaywrightTimeoutError:
        no_loading_stuck = False
    if no_loading_stuck:
        page.wait_for_timeout(1200)
    return {'status': 'clicked', 'matched': clicked, 'noLoadingStuck': no_loading_stuck}


def make_gallery(report, out_dir):
    cards = []
    for result in report['results']:
        for shot in result.get('screenshots', []):
            rel = os.path.relpath(shot['path'], out_dir)
            cards.append(
                f'<article class="{html.escape(shot["status"])}"><img src="{html.escape(rel)}">'
                f'<h3>{html.escape(result["user"])} · {html.escape(result["route"])} · {html.escape(shot["state"])}</h3>'
                f'<p>{html.escape(shot["status"])} · canvas {shot.get("metrics", {}).get("canvasCount", 0)} · '
                f'PNG varied={shot.get("png", {}).get("nonuniform", False)}</p></article>'
            )
    doc = ('<!doctype html><meta charset="utf-8"><title>T26 3D Verify Gallery</title>'
           '<style>body{font:14px sans-serif;background:#10151e;color:#e5edf8;margin:24px}'
           'main{display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:16px}'
           'article{background:#1b2431;padding:12px;border:2px solid #64748b}article.fail{border-color:#ef4444}'
           'article.skipped_role{border-color:#eab308}img{width:100%;aspect-ratio:16/9;object-fit:contain;background:#000}'
           'h3{margin:8px 0}p{color:#b7c4d5}</style><h1>T26 全板块 3D 验收</h1><main>' + ''.join(cards) + '</main>')
    Path(out_dir, 'gallery.html').write_text(doc, encoding='utf-8')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--base', default='http://localhost:8088')
    parser.add_argument('--users', default='jituan,quyu,jinhu,banzu')
    parser.add_argument('--vps', default='1920x1080,1440x900')
    parser.add_argument('--out', default='/tmp/swd/t26_shots')
    parser.add_argument('--routes', help='逗号分隔的路由子集')
    parser.add_argument('--skip-micro', action='store_true', help='只验收宏观页面')
    parser.add_argument('--timeout', type=int, default=15000, help='页面等待毫秒')
    args = parser.parse_args()
    password = os.environ.get('SW_SMOKE_PASSWORD')
    if not password:
        print('请先设置环境变量 SW_SMOKE_PASSWORD')
        return 2
    try:
        viewports = []
        for item in args.vps.split(','):
            width, height = (int(v) for v in item.lower().split('x', 1))
            if width <= 0 or height <= 0:
                raise ValueError
            viewports.append({'width': width, 'height': height})
    except ValueError:
        print('--vps 格式应为宽x高,宽x高')
        return 2
    route_filter = {x.strip() for x in args.routes.split(',')} if args.routes else None
    selected = [route for route in ROUTES if route_filter is None or route[0] in route_filter]
    if args.routes and not selected:
        print('--routes 未匹配内置路由')
        return 2
    os.makedirs(args.out, exist_ok=True)
    report = {'base': args.base, 'users': [x.strip() for x in args.users.split(',') if x.strip()],
              'viewports': viewports, 'routes_total': len(selected), 'results': []}
    failures = 0
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(args=CHROMIUM_ARGS)
        for user in report['users']:
            context = browser.new_context()
            page = context.new_page()
            errors = []
            attach_listeners(page, errors, password)
            try:
                ui_login(page, args.base, user, password)
                nav_routes = set(page.locator('a[href]').evaluate_all(
                    "els => els.map(e => new URL(e.href, location.href).pathname)"))
            except Exception as error:
                report['results'].append({'user': user, 'route': 'login', 'status': 'fail',
                                          'error': safe_text(type(error).__name__, password), 'screenshots': []})
                failures += 1
                context.close()
                continue
            for viewport in viewports:
                page.set_viewport_size(viewport)
                for route, patterns in selected:
                    item = {'user': user, 'route': route, 'viewport': viewport, 'status': 'pass', 'screenshots': [], 'errors': []}
                    errors_before = len(errors)
                    if user in ('jinhu', 'banzu') and route not in nav_routes:
                        item['status'] = 'skipped_role'
                        item['reason'] = '导航未开放此路由'
                        report['results'].append(item)
                        continue
                    try:
                        page.goto(args.base.rstrip('/') + route, wait_until='domcontentloaded', timeout=args.timeout)
                        page.wait_for_timeout(min(700, args.timeout))
                        if '/login' in page.url:
                            raise RuntimeError('route redirected to login')
                        states = ('macro',) if args.skip_micro or not patterns else ('macro', 'micro')
                        for state in states:
                            micro = {'status': 'not_requested'}
                            if state == 'micro':
                                micro = micro_switch(page, route, patterns, args.timeout)
                                if micro['status'] in ('no_matching_control', 'no_visible_canvas'):
                                    raise RuntimeError('3D 切换控件未找到或可见 canvas 未出现')
                            metrics = page.evaluate(METRICS_JS)
                            safe_route = route.strip('/').replace('/', '_')
                            shot_path = os.path.join(args.out, f'{user}_{viewport["width"]}x{viewport["height"]}_{safe_route}_{state}.png')
                            page.screenshot(path=shot_path, full_page=False, timeout=args.timeout)
                            png = png_content_stats(shot_path)
                            no_loading_stuck = state != 'micro' or (micro.get('noLoadingStuck') and metrics['noLoadingStuck'])
                            shot_status = 'pass' if png.get('valid_png') and png.get('nonuniform') and png.get('nonblack') and metrics['noPageScroll'] and no_loading_stuck else 'fail'
                            item['screenshots'].append({'state': state, 'path': shot_path, 'status': shot_status,
                                                        'metrics': metrics, 'png': png, 'micro': micro})
                            if shot_status == 'fail':
                                item['status'] = 'fail'
                        item['errors'] = errors[errors_before:]
                        if item['errors']:
                            item['status'] = 'fail'
                    except Exception as error:
                        item['status'] = 'fail'
                        item['error'] = safe_text(type(error).__name__ + ': ' + str(error), password)
                        item['errors'] = errors[errors_before:]
                    if item['status'] == 'fail':
                        failures += 1
                    report['results'].append(item)
            context.close()
        browser.close()
    Path(args.out, 'report.json').write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding='utf-8')
    make_gallery(report, args.out)
    print(f"验收完成：{len(report['results'])} 项，失败 {failures}；报告 {os.path.join(args.out, 'report.json')}")
    return 1 if failures else 0


if __name__ == '__main__':
    sys.exit(main())
