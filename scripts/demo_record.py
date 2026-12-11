#!/usr/bin/env python3
"""T13/T14 实机验收截图与全链路自动化演示录屏脚本。

仅访问本地 Docker 部署的平台（默认 http://localhost:8088），不在本机直接起服务。
用法：
  SW_SMOKE_PASSWORD=... python3 scripts/demo_record.py --mode all [--base http://localhost:8088] \
      [--shot-dir /tmp/swd/shots] [--video-out ../../../01-规划/演示录屏_2026-12-08.mp4]
登录口令只读环境变量 SW_SMOKE_PASSWORD，未设置时退出，不打开浏览器。
"""
import argparse
import glob
import json
import os
import shutil
import subprocess
import sys
from playwright.sync_api import sync_playwright

def _require_password():
    pw = os.environ.get('SW_SMOKE_PASSWORD')
    if not pw:
        print('请先设置环境变量 SW_SMOKE_PASSWORD')
        sys.exit(1)
    return pw


PASSWORD = _require_password()
CHROMIUM_ARGS = ['--use-angle=swiftshader', '--enable-unsafe-swiftshader', '--ignore-gpu-blocklist']
NOISE = ('GPU stall', 'ReadPixels', 'Automatic fallback to software WebGL', 'WebGL: too many errors')
VIEWPORT = {'width': 1920, 'height': 1080}


def attach_listeners(page, errs):
    def on_console(msg):
        if any(n in msg.text for n in NOISE):
            return
        if msg.type == 'error':
            errs.append(f'console.error: {msg.text[:300]}')

    page.on('console', on_console)
    page.on('pageerror', lambda e: errs.append(f'pageerror: {str(e)[:300]}'))


def ui_login(page, base, username, slow_pause=400):
    page.goto(f'{base}/login', wait_until='domcontentloaded')
    inputs = page.locator('.lg-ipt input')
    inputs.nth(0).wait_for(state='visible', timeout=15000)
    inputs.nth(0).fill(username)
    inputs.nth(1).fill(PASSWORD)
    page.wait_for_timeout(slow_pause)
    page.locator('button.lg-submit').click()
    page.wait_for_function("() => location.pathname === '/'", timeout=20000)
    page.wait_for_timeout(1200)


def wait_twin3d_plant(page, short_name=None, timeout=60000):
    cond = """(name) => {
        const w = window.__twin3d;
        if (!w || !w.modelStat || !w.items || !w.items.length) return false;
        return !name || (w.plant && w.plant.shortName === name);
    }"""
    page.wait_for_function(cond, arg=short_name, timeout=timeout)
    page.wait_for_timeout(2000)
    stat = page.evaluate("""() => ({
        plant: window.__twin3d.plant?.name,
        shortName: window.__twin3d.plant?.shortName,
        process: window.__twin3d.plant?.process,
        real: window.__twin3d.modelStat.real,
        placeholder: window.__twin3d.modelStat.placeholder,
        items: window.__twin3d.items.length,
        frameMs: +(window.__twin3d.frameMs || 0).toFixed(1),
    })""")
    assert len(stat['placeholder']) == 0, f"{stat['plant']} 存在未完成占位模型: {stat['placeholder']}"
    return stat


def run_verify(p, base, shot_dir):
    os.makedirs(shot_dir, exist_ok=True)
    errs = []
    results = []
    browser = p.chromium.launch(args=CHROMIUM_ARGS)

    # 1. jituan 验收：4 种工艺厂站 3D 全景（0 占位） + 污泥脱水机房近景 + 设备详情 + 光伏污泥能源页
    ctx = browser.new_context(viewport=VIEWPORT)
    page = ctx.new_page()
    attach_listeners(page, errs)
    ui_login(page, base, 'jituan', slow_pause=150)

    page.goto(f'{base}/wwtp/twin', wait_until='domcontentloaded')
    for short, tag in [('金湖厂', 'aao'), ('阳澄厂', 'mbr'), ('东湖厂', 'ifas'), ('太湖湾厂', 'ags')]:
        btn = page.locator('.ww-seg button', has_text=short)
        btn.wait_for(state='visible', timeout=15000)
        btn.click()
        stat = wait_twin3d_plant(page, short)
        shot = os.path.join(shot_dir, f'verify-twin3d-{tag}.png')
        page.screenshot(path=shot)
        results.append({'account': 'jituan', 'page': f'/wwtp/twin ({short})', **stat, 'shot': shot})

        if short == '金湖厂':
            # 飞入污泥脱水机房近景并选中离心脱水机查看详情/PHM
            ok = page.evaluate("""() => {
                const w = window.__twin3d;
                const it = w.items.find(x => x.type === 'sludge_dewater');
                if (!it || it.unitId == null) return false;
                w.selectUnit(it.unitId, { fly: true });
                return true;
            }""")
            assert ok, '金湖厂未找到 sludge_dewater 单元'
            page.wait_for_timeout(2400)
            shot_unit = os.path.join(shot_dir, 'verify-twin3d-sludge-dewater-unit.png')
            page.screenshot(path=shot_unit)
            results.append({'account': 'jituan', 'page': '金湖厂·污泥脱水机房近景', 'shot': shot_unit})

            eq_ok = page.evaluate("""() => {
                const w = window.__twin3d;
                const it = w.items.find(x => x.type === 'sludge_dewater');
                const eq = it?.equip?.find(e => e.category === '离心机') || it?.equip?.[0];
                if (!eq) return false;
                w.selectEquip(eq);
                return true;
            }""")
            assert eq_ok, '污泥脱水机房未绑定可交互设备'
            page.locator('.t3-dev .t3-ai').wait_for(state='visible', timeout=15000)
            page.wait_for_timeout(1800)
            shot_eq = os.path.join(shot_dir, 'verify-twin3d-sludge-dewater-equip.png')
            page.screenshot(path=shot_eq)
            results.append({'account': 'jituan', 'page': '金湖厂·离心脱水机PHM详情', 'shot': shot_eq})
            page.evaluate('() => window.__twin3d?.selectUnit(null)')
            page.wait_for_timeout(500)

    # jituan 污泥能源（含光伏）
    page.goto(f'{base}/wwtp/sludge', wait_until='domcontentloaded')
    page.locator('table tbody tr').first.wait_for(state='visible', timeout=15000)
    page.wait_for_timeout(1500)
    pv_btn = page.locator('.ww-seg button', has_text='自发自用率')
    if pv_btn.count() > 0:
        pv_btn.click()
        page.wait_for_timeout(800)
    shot_pv = os.path.join(shot_dir, 'verify-sludge-jituan.png')
    page.screenshot(path=shot_pv)
    row_cnt = page.locator('table tbody tr').count()
    assert row_cnt == 8, f'jituan 污泥页应有 8 行厂站，实际 {row_cnt}'
    results.append({'account': 'jituan', 'page': '/wwtp/sludge', 'rows': row_cnt, 'shot': shot_pv})
    ctx.close()

    # 2. quyu & jinhu 三级权限账号实机截图
    for acc, exp_rows in (('quyu', 3), ('jinhu', 1)):
        ctx = browser.new_context(viewport=VIEWPORT)
        page = ctx.new_page()
        attach_listeners(page, errs)
        ui_login(page, base, acc, slow_pause=150)

        page.goto(f'{base}/wwtp/twin', wait_until='domcontentloaded')
        stat = wait_twin3d_plant(page)
        shot_t = os.path.join(shot_dir, f'verify-twin3d-{acc}.png')
        page.screenshot(path=shot_t)
        results.append({'account': acc, 'page': '/wwtp/twin', **stat, 'shot': shot_t})

        page.goto(f'{base}/wwtp/sludge', wait_until='domcontentloaded')
        page.locator('table tbody tr').first.wait_for(state='visible', timeout=15000)
        page.wait_for_timeout(1200)
        rc = page.locator('table tbody tr').count()
        assert rc == exp_rows, f'{acc} 污泥页应有 {exp_rows} 行，实际 {rc}'
        shot_s = os.path.join(shot_dir, f'verify-sludge-{acc}.png')
        page.screenshot(path=shot_s)
        results.append({'account': acc, 'page': '/wwtp/sludge', 'rows': rc, 'shot': shot_s})
        ctx.close()

    browser.close()
    assert not errs, f'验收阶段发现控制台/页面异常: {errs}'
    return results


def run_record(p, base, video_out, tmp_video_dir='/tmp/swd/demo_video'):
    if os.path.exists(tmp_video_dir):
        shutil.rmtree(tmp_video_dir)
    os.makedirs(tmp_video_dir, exist_ok=True)
    os.makedirs(os.path.dirname(os.path.abspath(video_out)), exist_ok=True)

    errs = []
    browser = p.chromium.launch(args=CHROMIUM_ARGS)
    ctx = browser.new_context(
        viewport=VIEWPORT,
        record_video_dir=tmp_video_dir,
        record_video_size=VIEWPORT,
    )
    page = ctx.new_page()
    attach_listeners(page, errs)

    # 1. 登录与门户
    ui_login(page, base, 'jituan', slow_pause=500)
    page.wait_for_timeout(1800)

    # 2. 综合驾驶舱 -> 城市数字孪生
    page.goto(f'{base}/cockpit/overview', wait_until='domcontentloaded')
    page.wait_for_timeout(2800)
    page.goto(f'{base}/cockpit/city-twin', wait_until='domcontentloaded')
    page.wait_for_timeout(3200)

    # 3. 污水厂：孪生总览（3D 全景 -> 分区 -> 污泥脱水机房近景 -> 离心机详情 -> 太湖湾 AGS）
    page.goto(f'{base}/wwtp/twin', wait_until='domcontentloaded')
    page.locator('.ww-seg button', has_text='金湖厂').click()
    wait_twin3d_plant(page, '金湖厂')
    page.wait_for_timeout(1500)

    # 切换视角：污泥区
    zone_btn = page.locator('.t3-bar button', has_text='污泥区')
    if zone_btn.count() > 0:
        zone_btn.click()
        page.wait_for_timeout(2200)

    # 飞入污泥脱水机房近景并选中离心脱水机
    page.evaluate("""() => {
        const w = window.__twin3d;
        const it = w.items.find(x => x.type === 'sludge_dewater');
        if (it && it.unitId != null) w.selectUnit(it.unitId, { fly: true });
    }""")
    page.wait_for_timeout(2800)
    page.evaluate("""() => {
        const w = window.__twin3d;
        const it = w.items.find(x => x.type === 'sludge_dewater');
        const eq = it?.equip?.find(e => e.category === '离心机') || it?.equip?.[0];
        if (eq) w.selectEquip(eq);
    }""")
    page.wait_for_timeout(2600)

    # 切换太湖湾厂（AGS 3D）
    page.locator('.ww-seg button', has_text='太湖湾厂').click()
    wait_twin3d_plant(page, '太湖湾厂')
    page.wait_for_timeout(1800)

    # 4. 污泥能源页（展示光伏指标与按厂对比）
    page.goto(f'{base}/wwtp/sludge', wait_until='domcontentloaded')
    page.locator('table tbody tr').first.wait_for(state='visible', timeout=15000)
    page.wait_for_timeout(1800)
    pv_btn = page.locator('.ww-seg button', has_text='自发自用率')
    if pv_btn.count() > 0:
        pv_btn.click()
        page.wait_for_timeout(1800)

    # 5. 排水板块（排水孪生 -> 防汛排涝 -> 一体化调度）
    for route, wait_ms in (('/drainage/twin', 2800), ('/drainage/flood', 2500), ('/drainage/dispatch', 2500)):
        page.goto(f'{base}{route}', wait_until='domcontentloaded')
        page.wait_for_timeout(wait_ms)

    # 6. AI 中枢（智能问数问光伏 -> 智能体研判）
    page.goto(f'{base}/ai/ask', wait_until='domcontentloaded')
    page.wait_for_timeout(1200)
    ask_ipt = page.locator('.ai-input input.ipt')
    ask_ipt.fill('近30天各厂光伏发电量排名')
    page.wait_for_timeout(500)
    page.locator('.ai-input button.btn').click()
    page.locator('.ai-msgs .bub.ai').nth(1).wait_for(state='visible', timeout=15000)
    page.wait_for_timeout(2600)

    page.goto(f'{base}/ai/agent', wait_until='domcontentloaded')
    page.wait_for_timeout(2500)

    # 7. 三级账号权限切换演示（区域 -> 厂长）
    for acc in ('quyu', 'jinhu'):
        page.evaluate('() => localStorage.clear()')
        ui_login(page, base, acc, slow_pause=300)
        page.goto(f'{base}/wwtp/sludge', wait_until='domcontentloaded')
        page.locator('table tbody tr').first.wait_for(state='visible', timeout=15000)
        page.wait_for_timeout(2200)

    video_path = page.video.path()
    ctx.close()
    browser.close()
    assert not errs, f'录屏阶段发现控制台/页面异常: {errs}'

    webms = glob.glob(os.path.join(tmp_video_dir, '*.webm'))
    raw_webm = video_path if os.path.exists(video_path) else webms[0]
    subprocess.run(
        [
            'ffmpeg', '-y', '-i', raw_webm,
            '-c:v', 'libx264', '-preset', 'fast', '-crf', '24',
            '-pix_fmt', 'yuv420p', '-movflags', '+faststart',
            video_out,
        ],
        check=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    size_mb = os.path.getsize(video_out) / (1024 * 1024)
    return {'webm': str(raw_webm), 'mp4': str(video_out), 'sizeMb': round(size_mb, 2)}


def main():
    default_mp4 = os.path.abspath(
        os.path.join(os.path.dirname(__file__), '..', '..', '..', '01-规划', '演示录屏_2026-12-08.mp4')
    )
    ap = argparse.ArgumentParser()
    ap.add_argument('--mode', choices=('verify', 'record', 'all'), default='all')
    ap.add_argument('--base', default='http://localhost:8088')
    ap.add_argument('--shot-dir', default='/tmp/swd/shots')
    ap.add_argument('--video-out', default=default_mp4)
    args = ap.parse_args()

    summary = {'mode': args.mode, 'base': args.base}
    with sync_playwright() as p:
        if args.mode in ('verify', 'all'):
            summary['verify'] = run_verify(p, args.base, args.shot_dir)
        if args.mode in ('record', 'all'):
            summary['record'] = run_record(p, args.base, args.video_out)

    print(json.dumps(summary, ensure_ascii=False, indent=2))


if __name__ == '__main__':
    main()
