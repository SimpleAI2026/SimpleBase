import type { Alignment, Side } from 'driver.js'

/** 一条引导（全局或某个页面）的步骤定义。 */
export interface Tour {
  /** 同时是 localStorage `sb_tour_v1` 里的记录 key；全局引导固定为 `console`。 */
  id: string
  /** 步骤或文案改版时递增：已看过旧版本的用户会再看到一次。 */
  version: number
  steps: TourStep[]
}

/** 单步：只放锚点与 i18n key，文案在 locales 的 components.tour.*。 */
export interface TourStep {
  /** `data-tour` 属性值，布局 / 页面里用 data-tour="<target>" 标记锚点。 */
  target: string
  side: Side
  align: Alignment
  /** 必选锚点：启动时最多等待其渲染；可选锚点缺失（窄屏 / 无权限 / 空列表）直接跳过。 */
  required: boolean
  titleKey: string
  bodyKey: string
}

export const TOUR_ID_CONSOLE = 'console'

export const consoleTour: Tour = {
  id: TOUR_ID_CONSOLE,
  version: 1,
  steps: [
    {
      target: 'sidebar-nav',
      side: 'right',
      align: 'start',
      required: true,
      titleKey: 'components.tour.steps.sidebarNav.title',
      bodyKey: 'components.tour.steps.sidebarNav.body'
    },
    {
      target: 'project-switcher',
      side: 'bottom',
      align: 'end',
      required: false,
      titleKey: 'components.tour.steps.projectSwitcher.title',
      bodyKey: 'components.tour.steps.projectSwitcher.body'
    },
    {
      target: 'header-tools',
      side: 'bottom',
      align: 'end',
      required: false,
      titleKey: 'components.tour.steps.headerTools.title',
      bodyKey: 'components.tour.steps.headerTools.body'
    },
    {
      target: 'main-view',
      side: 'over',
      align: 'center',
      required: true,
      titleKey: 'components.tour.steps.mainView.title',
      bodyKey: 'components.tour.steps.mainView.body'
    },
    {
      target: 'docs-link',
      side: 'bottom',
      align: 'end',
      required: false,
      titleKey: 'components.tour.steps.docsLink.title',
      bodyKey: 'components.tour.steps.docsLink.body'
    },
    {
      target: 'user-menu',
      side: 'bottom',
      align: 'end',
      required: false,
      titleKey: 'components.tour.steps.userMenu.title',
      bodyKey: 'components.tour.steps.userMenu.body'
    }
  ]
}

/** 全局引导版本与步骤数的便捷引用（兼容旧调用方）。 */
export const TOUR_VERSION = consoleTour.version
export const consoleTourSteps = consoleTour.steps
