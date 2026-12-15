// T29 加载器自检：确认 scripts/t29/ 下的检查文件会被 check.mjs 自动执行
export default async function ({ root, readFile, join }) {
  const text = await readFile(join(root, 'scripts', 'check.mjs'), 'utf8')
  if (!text.includes('runT29Checks')) throw new Error('check.mjs 未接入 runT29Checks')
  return 'T29-00 加载器就绪'
}
