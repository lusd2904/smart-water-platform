// T56-COOKIE-AUTH：HttpOnly Cookie 会话认证静态安全检查
// 断言 src/ 下 0 处 sw_token、0 处 /api/tiles/.*token=，且 api.js / useMap3D.js / 业务 fetch 正确携带同源凭据。
import { readdir } from 'node:fs/promises'

async function collectSources(dir, out = []) {
  const entries = await readdir(dir, { withFileTypes: true })
  for (const ent of entries) {
    const full = dir + '/' + ent.name
    if (ent.isDirectory()) {
      await collectSources(full, out)
    } else if (/\.(js|jsx|mjs)$/.test(ent.name)) {
      out.push(full)
    }
  }
  return out
}

export default async function ({ root, readFile, join }) {
  const srcDir = join(root, 'src')
  const files = await collectSources(srcDir)
  const tokenHits = []
  const tileTokenHits = []

  for (const file of files) {
    const text = await readFile(file, 'utf8')
    const rel = file.slice(root.length + 1)
    if (text.includes('sw_token')) tokenHits.push(rel)
    if (/\/api\/tiles\/[^\n'"`]*token=/.test(text)) tileTokenHits.push(rel)
  }

  if (tokenHits.length) {
    throw new Error(`T56-COOKIE-AUTH：检测到残留 sw_token：${tokenHits.join(', ')}`)
  }
  if (tileTokenHits.length) {
    throw new Error(`T56-COOKIE-AUTH：检测到残留瓦片 URL 查询令牌：${tileTokenHits.join(', ')}`)
  }

  const apiText = await readFile(join(root, 'src', 'api.js'), 'utf8')
  if (!apiText.includes('withCredentials: true')) {
    throw new Error('T56-COOKIE-AUTH：src/api.js 未配置 withCredentials: true')
  }

  const mapText = await readFile(join(root, 'src', 'components', 'map3d', 'useMap3D.js'), 'utf8')
  if (!mapText.includes("credentials: 'same-origin'")) {
    throw new Error("T56-COOKIE-AUTH：src/components/map3d/useMap3D.js 未配置 credentials: 'same-origin'")
  }

  for (const rel of [
    'src/pages/biz/BizApp.jsx',
    'src/pages/biz/kit.jsx',
    'src/pages/biz/EquipAssetsModal.jsx',
    'src/pages/mobile/MobileApp.jsx',
  ]) {
    const text = await readFile(join(root, rel), 'utf8')
    if (!text.includes("credentials: 'same-origin'")) {
      throw new Error(`T56-COOKIE-AUTH：${rel} 未为 fetch 配置 credentials: 'same-origin'`)
    }
  }

  return `T56-COOKIE-AUTH 通过：扫描 ${files.length} 个源码文件，0 处 sw_token / 瓦片 query token，凭据配置齐全`
}
