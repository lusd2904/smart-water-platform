#!/usr/bin/env python3
"""三维模型自查截图（只访问 sw-twin-dev 容器里的预览页，不在本机起服务）。
用法：python3 scripts/shot_model.py <type> [status=run] [views=iso,front,top]
输出：每个视角一行 JSON（meshes / size / err / console 报错），截图在 /tmp/swd/shots/<type>-<view>-<status>.png
"""
import json, os, sys
from playwright.sync_api import sync_playwright

BASE = os.environ.get('TWIN_BASE', 'http://127.0.0.1:5199')
OUT = '/tmp/swd/shots'
ARGS = ['--use-angle=swiftshader', '--enable-unsafe-swiftshader', '--ignore-gpu-blocklist']
# 软件渲染自身的性能提示，不算模型报错
NOISE = ('GPU stall', 'ReadPixels', 'Automatic fallback to software WebGL', 'WebGL: too many errors')


def main():
    t = sys.argv[1]
    st = sys.argv[2] if len(sys.argv) > 2 else 'run'
    views = (sys.argv[3] if len(sys.argv) > 3 else 'iso,front,top').split(',')
    os.makedirs(OUT, exist_ok=True)
    bad = 0
    with sync_playwright() as p:
        b = p.chromium.launch(args=ARGS)
        for v in views:
            pg = b.new_page(viewport={'width': 1280, 'height': 800})
            errs, warns = [], []

            def on_console(m, errs=errs, warns=warns):
                if any(n in m.text for n in NOISE):
                    return
                if m.type == 'error':
                    errs.append(m.text[:300])
                elif m.type == 'warning':
                    warns.append(m.text[:300])

            pg.on('console', on_console)
            pg.on('pageerror', lambda e, errs=errs: errs.append('pageerror: ' + str(e)[:300]))
            pg.goto(f'{BASE}/twin-preview.html?type={t}&view={v}&status={st}')
            try:
                pg.wait_for_function('window.__ready || window.__err', timeout=90000)
            except Exception:
                errs.append('timeout: __ready 未出现')
            pg.wait_for_timeout(2500)  # 让动画跑几帧
            r = pg.evaluate('({ready: window.__ready || null, err: window.__err || null})')
            f = f'{OUT}/{t}-{v}-{st}.png'
            pg.screenshot(path=f)
            if r.get('err') or errs:
                bad += 1
            print(json.dumps({'type': t, 'view': v, 'status': st, **r, 'errors': errs, 'warnings': warns, 'shot': f}, ensure_ascii=False))
            pg.close()
        b.close()
    sys.exit(1 if bad else 0)


if __name__ == '__main__':
    main()
