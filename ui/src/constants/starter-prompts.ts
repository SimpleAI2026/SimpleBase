/**
 * 首页「一句话建应用」模板（planv6.6 home-starter-prompts §2.1 / §4）。
 *
 * 只登记模板元数据与 i18n key，文案在 `locales/zh-CN.ts` + `en-US.ts` 的
 * `pages.home.starters.<id>.{title,desc,prompt}`。
 *
 * 三个模板对应 `examples/` 下的三个站点（`jd` / `wechat` / `x-feeds`），
 * 种子提示词只承诺平台已有能力。需要匿名写入的模板依赖 B3（云函数
 * access=public|enduser，需安全评审），评审前不展示。服务端白名单同口径
 * （`cloudagent.IsStarterTemplate`），这里不是安全边界。
 */
export type StarterOutput = 'table' | 'function' | 'cron' | 'site' | 'collection'

export interface StarterTemplate {
  /** 与后端 `starter_template` 白名单一致。 */
  id: string
  /** lucide 图标名（组件内映射为具体图标，避免常量层依赖 UI 库）。 */
  icon: 'dashboard' | 'portfolio' | 'notice' | 'store' | 'chat' | 'feed'
  titleKey: string
  descKey: string
  /** 发送给助手的完整种子提示词。 */
  promptKey: string
  /** 卡片徽标：预计产出。 */
  outputs: StarterOutput[]
}

function tpl(id: string, icon: StarterTemplate['icon'], outputs: StarterOutput[]): StarterTemplate {
  const base = `pages.home.starters.${id}`
  return { id, icon, titleKey: `${base}.title`, descKey: `${base}.desc`, promptKey: `${base}.prompt`, outputs }
}

export const STARTER_TEMPLATES: StarterTemplate[] = [
  tpl('jd', 'store', ['table', 'function', 'cron', 'site']),
  tpl('wechat', 'chat', ['table', 'collection', 'function', 'site']),
  tpl('x-feeds', 'feed', ['table', 'collection', 'function', 'site'])
]

export function findStarterTemplate(id: string | null | undefined): StarterTemplate | undefined {
  const key = (id || '').trim()
  return STARTER_TEMPLATES.find((t) => t.id === key)
}
