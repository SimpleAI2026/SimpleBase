import type { Tour } from './consoleTour'

/**
 * 页面级引导：每个复杂页面 3–4 步，只讲「这一页是干什么的、第一下点哪、最容易踩的坑」。
 * - `id` 同时是已读记录的 key 与锚点前缀：页面里用 data-tour="<id>-<region>" 标记。
 * - `route` 必须是 router/index.ts 里的路由 name；锚点必须在该路由下存在。
 * - 列表类首步锚定整张列表卡片（`<id>-card`），气泡贴右侧；只挂卡片头会让气泡贴一条细带，看着像没指对地方。
 * - 行操作类锚点挂在第一条数据行上，空列表时缺失 → 该步自动跳过。
 * 改步骤或文案时递增对应 `version`。tests/page-tours.test.ts 会逐页挂真实组件校验锚点。
 */
export interface PageTour extends Tour {
  route: string
}

const key = (id: string, step: string, field: 'title' | 'body') => `components.tour.pages.${id}.${step}.${field}`

/** 指向首行操作的步骤：各页共用同一写法。 */
function rowActions(id: string, side: Tour['steps'][number]['side'] = 'left', align: Tour['steps'][number]['align'] = 'start'): Tour['steps'][number] {
  return { target: `${id}-row-actions`, side, align, required: false, titleKey: key(id, 'rowActions', 'title'), bodyKey: key(id, 'rowActions', 'body') }
}

/** 列表类首步：整张卡片 + 右侧气泡，锚点由 SbListCard 的 cardAttrs 透传到 Card 根节点。 */
function listStep(id: string, step = 'list', side: Tour['steps'][number]['side'] = 'right', align: Tour['steps'][number]['align'] = 'start'): Tour['steps'][number] {
  return { target: `${id}-card`, side, align, required: true, titleKey: key(id, step, 'title'), bodyKey: key(id, step, 'body') }
}

export const pageTours: PageTour[] = [
  {
    id: 'databases',
    route: 'databases',
    version: 2,
    steps: [
      listStep('databases', 'list', 'top', 'start'),
      { target: 'databases-create', side: 'bottom', align: 'end', required: false, titleKey: key('databases', 'create', 'title'), bodyKey: key('databases', 'create', 'body') },
      rowActions('databases')
    ]
  },
  {
    id: 'data-browser',
    route: 'data-browser',
    version: 2,
    steps: [
      { target: 'data-browser-toolbar', side: 'bottom', align: 'start', required: true, titleKey: key('data-browser', 'toolbar', 'title'), bodyKey: key('data-browser', 'toolbar', 'body') },
      { target: 'data-browser-actions', side: 'bottom', align: 'end', required: false, titleKey: key('data-browser', 'actions', 'title'), bodyKey: key('data-browser', 'actions', 'body') },
      { target: 'data-browser-detail', side: 'top', align: 'start', required: false, titleKey: key('data-browser', 'detail', 'title'), bodyKey: key('data-browser', 'detail', 'body') },
      { target: 'data-browser-board', side: 'top', align: 'end', required: false, titleKey: key('data-browser', 'board', 'title'), bodyKey: key('data-browser', 'board', 'body') }
    ]
  },
  {
    id: 'gofunctions',
    route: 'gofunctions',
    version: 2,
    steps: [
      { target: 'gofunctions-endpoint', side: 'bottom', align: 'start', required: true, titleKey: key('gofunctions', 'endpoint', 'title'), bodyKey: key('gofunctions', 'endpoint', 'body') },
      { target: 'gofunctions-exports', side: 'bottom', align: 'start', required: false, titleKey: key('gofunctions', 'exports', 'title'), bodyKey: key('gofunctions', 'exports', 'body') },
      { target: 'gofunctions-versions', side: 'left', align: 'start', required: false, titleKey: key('gofunctions', 'versions', 'title'), bodyKey: key('gofunctions', 'versions', 'body') },
      rowActions('gofunctions', 'left', 'start')
    ]
  },
  {
    id: 'sandboxes',
    route: 'sandboxes',
    version: 2,
    steps: [
      listStep('sandboxes', 'list', 'top', 'start'),
      { target: 'sandboxes-create', side: 'bottom', align: 'end', required: false, titleKey: key('sandboxes', 'create', 'title'), bodyKey: key('sandboxes', 'create', 'body') },
      { target: 'sandboxes-filters', side: 'bottom', align: 'start', required: false, titleKey: key('sandboxes', 'filters', 'title'), bodyKey: key('sandboxes', 'filters', 'body') },
      rowActions('sandboxes')
    ]
  },
  {
    id: 's3',
    route: 's3',
    version: 2,
    steps: [
      { target: 's3-toolbar', side: 'top', align: 'start', required: true, titleKey: key('s3', 'toolbar', 'title'), bodyKey: key('s3', 'toolbar', 'body') },
      { target: 's3-upload', side: 'bottom', align: 'end', required: false, titleKey: key('s3', 'upload', 'title'), bodyKey: key('s3', 'upload', 'body') },
      { target: 's3-public', side: 'bottom', align: 'center', required: false, titleKey: key('s3', 'public', 'title'), bodyKey: key('s3', 'public', 'body') },
      rowActions('s3')
    ]
  },
  {
    id: 'cron-jobs',
    route: 'cron-jobs',
    version: 2,
    steps: [
      listStep('cron-jobs', 'list', 'top', 'start'),
      { target: 'cron-jobs-create', side: 'bottom', align: 'end', required: false, titleKey: key('cron-jobs', 'create', 'title'), bodyKey: key('cron-jobs', 'create', 'body') },
      { target: 'cron-jobs-enabled', side: 'bottom', align: 'center', required: false, titleKey: key('cron-jobs', 'enabled', 'title'), bodyKey: key('cron-jobs', 'enabled', 'body') },
      rowActions('cron-jobs')
    ]
  },
  {
    id: 'function-triggers',
    route: 'function-triggers',
    version: 2,
    steps: [
      listStep('function-triggers', 'list', 'top', 'start'),
      { target: 'function-triggers-create', side: 'bottom', align: 'end', required: false, titleKey: key('function-triggers', 'create', 'title'), bodyKey: key('function-triggers', 'create', 'body') },
      { target: 'function-triggers-enabled', side: 'bottom', align: 'center', required: false, titleKey: key('function-triggers', 'enabled', 'title'), bodyKey: key('function-triggers', 'enabled', 'body') },
      rowActions('function-triggers')
    ]
  },
  {
    id: 'key-value',
    route: 'key-value',
    version: 2,
    steps: [
      listStep('key-value', 'list', 'top', 'start'),
      { target: 'key-value-create', side: 'bottom', align: 'end', required: false, titleKey: key('key-value', 'create', 'title'), bodyKey: key('key-value', 'create', 'body') },
      { target: 'key-value-tabs', side: 'bottom', align: 'start', required: false, titleKey: key('key-value', 'tabs', 'title'), bodyKey: key('key-value', 'tabs', 'body') },
      { target: 'key-value-search', side: 'bottom', align: 'start', required: false, titleKey: key('key-value', 'search', 'title'), bodyKey: key('key-value', 'search', 'body') }
    ]
  }
]

/** 按路由名找页面引导；没有则 undefined（顶栏入口随之隐藏）。 */
export function pageTourFor(routeName: unknown): PageTour | undefined {
  return typeof routeName === 'string' ? pageTours.find((t) => t.route === routeName) : undefined
}
