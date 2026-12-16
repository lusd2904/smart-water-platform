// T29-FE-PLAN：调度方案列表、版本审批、权限和缺测展示契约。
export default async function checkT29FEPlan({ root, readFile, join }) {
  const pagePath = join(root, 'src', 'pages', 'biz', 'DispatchPlans.jsx')
  const stylePath = join(root, 'src', 'pages', 'biz', 'dispatch-plans-t29.css')
  const page = await readFile(pagePath, 'utf8')
  const style = await readFile(stylePath, 'utf8')
  const require = (condition, message) => {
    if (!condition) throw new Error('T29-FE-PLAN：' + message)
  }

  require(page.includes("import './dispatch-plans-t29.css'"), '页面未加载本页样式')
  require(page.includes("biz.get('/order/dispatch/plans'") && page.includes("'/order/dispatch/plans/' + selectedId"), '列表或详情路由与 /biz 调度方案接口不符')
  require(page.includes("'/order/dispatch/plans/' + selected.id + '/revise'") && page.includes("'/' + action"), '升版或生命周期操作没有调用后端路由')
  for (const action of ['submit', 'countersign', 'approve', 'activate', 'archive']) {
    require(page.includes(action), '缺少 ' + action + ' 操作')
  }
  require(page.includes("'order.plan.edit'") && page.includes("'order.plan.approve'"), '操作权限码与业务约定不符')
  require(page.includes("'无操作权限：缺少 '") && page.includes('actionError') && page.includes('无操作权限：'), '无权限按钮原因或后端 403 提示说明缺失')
  require(page.includes('approvalStatus') && page.includes('createdBy') && page.includes('version') && page.includes('submittedById'), '列表未引用状态、编制人、版本或提交人字段')
  require(page.includes('detail.data?.approvals') && page.includes('detail.data?.versions'), '详情未展示后端审批记录或版本记录')
  require(page.includes("'缺测'") && page.includes("'—'"), '缺测数值或空文本显示文案缺失')
  require(page.includes('SOURCE_LABEL') && page.includes('plan?.isDemo') && page.includes('selected.asOf'), '来源、演示或时间标记缺失')
  require(page.includes("origin === 'operator'") && page.includes('人工编制'), '经办人方案来源未显示为人工编制')
  require(page.includes('me?.user?.id') && page.includes('不能审批本人提交的方案'), '页面未按当前用户和提交人禁用审批操作')
  require(page.includes('maxH=') && page.includes('calc(100vh - 430px)'), '主表没有局部限高滚动')
  require(!/\|\|\s*0/.test(page) && !/Number\([^)]*\)\s*\|\|\s*0/.test(page), '页面使用了可能把缺测数值兜底为 0 的表达式')
  require(/height:\s*100%/.test(style) && /--hud-copilot-safe-h/.test(style), '页面没有铺满父级或没有预留 AI 输入条安全区')
  require(/\.dispatch-plans-t29(?:__|\s|\{)/.test(style), '样式缺少本页选择器前缀')

  return 'T29-FE-PLAN：调度方案字段、审批操作、权限、缺测与布局契约检查通过'
}
