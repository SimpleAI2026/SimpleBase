import { createRouter, createWebHistory, RouteRecordRaw } from 'vue-router'
import DefaultLayout from '../layouts/DefaultLayout.vue'
import DocsLayout from '../layouts/DocsLayout.vue'

/**
 * 路由元信息单一数据源：页面标题、菜单名、图标全部收敛到 meta。
 * NavMenu 遍历路由渲染（跳过 hidden），DefaultLayout 从 meta 取面包屑标题。
 * hidden：文档站等非控制台入口不进侧栏。
 * `/settings` 重定向到 `/console/agents?settings=1` 由 DefaultLayout 打开全局 SbModal。
 *
 * titleKey 是 i18n 消息键（locales/zh-CN.ts 的 nav.* 命名空间），
 * 由 NavMenu 与 DefaultLayout 的 t() 消费；这里不再存放中文字面量。
 *
 * 主页、控制台与文档站拆布局：App.vue 只挂 <router-view />，
 * 控制台子路由走 DefaultLayout（侧栏 + 项目切换），文档子路由走 DocsLayout。
 */
const legacyConsolePaths = [
  'databases', 'key-value', 's3', 'gofunctions', 'cron-jobs', 'sandboxes', 'agents', 'logs', 'users',
  'models', 'traces', 'approvals'
]

const routes: RouteRecordRaw[] = [
  {
    path: '/',
    name: 'home',
    component: () => import('../pages/Home.vue'),
    meta: { titleKey: 'nav.home', hidden: true },
    beforeEnter: (to) => {
      // 「模型」页签已迁出弹窗（planv6.5）：settings=models 落到 /console/models。
      if (to.query.settings == null) {
        return true
      }
      if (to.query.settings === 'models') {
        return { name: 'models' }
      }
      return { name: 'agents', query: to.query, hash: to.hash }
    }
  },
  {
    path: '/console',
    component: DefaultLayout,
    children: [
      {
        path: '',
        redirect: (to) => ({ name: 'agents', query: to.query, hash: to.hash })
      },
      {
        path: 'dashboard',
        name: 'dashboard',
        component: () => import('../pages/Dashboard.vue'),
        meta: { titleKey: 'nav.dashboard' }
      },
      {
        path: 'databases',
        name: 'databases',
        component: () => import('../pages/Databases.vue'),
        meta: { titleKey: 'nav.databases' }
      },
      { path: 'sql', redirect: (to) => ({ name: 'databases', query: to.query, hash: to.hash }) },
      {
        path: 'data',
        name: 'data-browser',
        component: () => import('../pages/DataBrowser.vue'),
        meta: { titleKey: 'nav.dataBrowser' }
      },
      {
        path: 'api-preview',
        name: 'api-preview',
        component: () => import('../pages/ApiPreview.vue'),
        meta: { titleKey: 'nav.apiPreview' }
      },
      {
        path: 'key-value',
        name: 'key-value',
        component: () => import('../pages/KeyValue.vue'),
        meta: { titleKey: 'nav.keyValue' }
      },
      {
        path: 's3',
        name: 's3',
        component: () => import('../pages/S3Manager.vue'),
        meta: { titleKey: 'nav.s3' }
      },
      {
        path: 'gofunctions',
        name: 'gofunctions',
        component: () => import('../pages/GoFunctions.vue'),
        meta: { titleKey: 'nav.gofunctions' }
      },
      {
        path: 'function-triggers',
        name: 'function-triggers',
        component: () => import('../pages/FunctionTriggers.vue'),
        meta: { titleKey: 'nav.functionTriggers' }
      },
      {
        path: 'cron-jobs',
        name: 'cron-jobs',
        component: () => import('../pages/CronJobs.vue'),
        meta: { titleKey: 'nav.cronJobs' }
      },
      {
        path: 'sandboxes',
        name: 'sandboxes',
        component: () => import('../pages/Sandboxes.vue'),
        meta: { titleKey: 'nav.sandboxes' }
      },
      {
        // ACP 运行时：单 run 三栏观测（更具体的路径排在参数路由之前）。
        path: 'agents/:agentID/runs/:runID',
        name: 'agent-run-view',
        component: () => import('../pages/AgentRunView.vue'),
        meta: { titleKey: 'nav.agentRuns' }
      },
      {
        path: 'agents/:agentID',
        name: 'agent-detail',
        component: () => import('../pages/AgentDetail.vue'),
        meta: { titleKey: 'nav.agents' }
      },
      {
        // 云助手集群门户（默认落地页）。
        path: 'agents',
        name: 'agents',
        component: () => import('../pages/AgentFleet.vue'),
        meta: { titleKey: 'nav.agents' }
      },
      {
        // 全局运行监控（跨助手）。
        path: 'agent-runs',
        name: 'agent-runs',
        component: () => import('../pages/AgentRuns.vue'),
        meta: { titleKey: 'nav.agentRuns' }
      },
      {
        path: 'threads/:threadID',
        name: 'agent-thread',
        component: () => import('../pages/AgentWorkspace.vue'),
        meta: { titleKey: 'nav.agents' }
      },
      {
        path: 'threads',
        name: 'agent-threads',
        component: () => import('../pages/AgentWorkspace.vue'),
        meta: { titleKey: 'nav.agents' }
      },
      {
        // 设计稿里的 /console/runs 是运行监控的别名，落到同一页面。
        path: 'runs',
        redirect: (to) => ({ name: 'agent-runs', query: to.query, hash: to.hash })
      },
      {
        path: 'models',
        name: 'models',
        component: () => import('../pages/ModelSettings.vue'),
        meta: { titleKey: 'nav.models' }
      },
      {
        // 审批队列已并入「模型」页签（planv6.6）：保留路径做深链重定向。
        path: 'approvals',
        redirect: (to) => ({ name: 'models', query: { ...to.query, tab: 'approvals' }, hash: to.hash })
      },
      {
        // 二期（§11.1）：模型与 Trace 合并为单一入口，/console/traces 重定向到 models 页的 trace 页签。
        path: 'traces',
        redirect: (to) => ({ name: 'models', query: { ...to.query, tab: 'traces' }, hash: to.hash })
      },
      { path: 'llm', redirect: (to) => ({ name: 'agents', query: to.query, hash: to.hash }) },
      {
        path: 'settings',
        name: 'settings',
        redirect: (to) => {
          // 「模型」页已迁出弹窗（planv6.5）：settings=models 落到 /console/models。
          const raw = typeof to.query.settings === 'string' ? to.query.settings : ''
          if (raw === 'models') {
            return { name: 'models' }
          }
          return {
            name: 'agents',
            query: { ...to.query, settings: raw || '1' },
            hash: to.hash
          }
        }
      },
      {
        path: 'logs',
        name: 'logs',
        component: () => import('../pages/Logs.vue'),
        meta: { titleKey: 'nav.logs' }
      },
      {
        path: 'users',
        name: 'users',
        component: () => import('../pages/Users.vue'),
        meta: { titleKey: 'nav.users', requiresProjectAdmin: true }
      }
    ]
  },
  ...legacyConsolePaths.map((path): RouteRecordRaw => ({
    path: `/${path}`,
    redirect: (to) => ({ path: `/console/${path}`, query: to.query, hash: to.hash })
  })),
  ...['sql', 'data', 'llm', 'settings'].map((path): RouteRecordRaw => ({
    path: `/${path}`,
    redirect: (to) => ({ path: `/console/${path}`, query: to.query, hash: to.hash })
  })),
  {
    path: '/docs',
    component: DocsLayout,
    meta: { titleKey: 'nav.docs', hidden: true },
    children: [
      {
        path: '',
        name: 'docs',
        component: () => import('../pages/DocsWiki.vue'),
        meta: { titleKey: 'nav.docs', hidden: true }
      },
      {
        path: ':module',
        name: 'docs-module',
        component: () => import('../pages/DocsWiki.vue'),
        meta: { titleKey: 'nav.docs', hidden: true }
      },
      {
        path: ':module/:slug',
        name: 'docs-page',
        component: () => import('../pages/DocsWiki.vue'),
        meta: { titleKey: 'nav.docs', hidden: true }
      }
    ]
  }
]

export const router = createRouter({
  history: createWebHistory(),
  routes
})

/** 按路由名取 meta（NavMenu 与 DefaultLayout 共用，避免各自 getRoutes().find）。 */
export function routeMeta(name: unknown): RouteRecordRaw['meta'] | undefined {
  if (!name) return undefined
  return router.getRoutes().find((r) => r.name === name)?.meta
}

/** 路由标题：优先 i18n key，回退字面量 title。 */
export function routeTitle(name: unknown, t: (key: string) => string): string | undefined {
  const meta = routeMeta(name)
  const key = meta?.titleKey as string | undefined
  if (key) return t(key)
  return (meta?.title as string | undefined) || undefined
}

export default router
