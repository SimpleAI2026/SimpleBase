<template>
  <div class="flex flex-col gap-4 py-1">
    <SidebarGroup v-for="group in menuGroups" :key="group.key" class="gap-1.5 group-data-[collapsible=icon]:px-0">
      <SidebarGroupLabel
        class="h-6 px-2 text-xs font-medium text-muted-foreground group-data-[collapsible=icon]:hidden"
      >
        {{ group.label }}
      </SidebarGroupLabel>
      <SidebarGroupContent>
        <SidebarMenu class="gap-1.5">
          <SidebarMenuItem v-for="item in group.items" :key="item.name">
            <SidebarMenuButton
              as-child
              :is-active="selectedKey === item.name"
              :tooltip="item.title"
              class="h-11 rounded-lg px-2.5 data-[active=true]:bg-accent data-[active=true]:font-medium data-[active=true]:text-accent-foreground group-data-[collapsible=icon]:mx-auto group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:data-[active=true]:size-9! sm:h-9"
            >
              <router-link
                :to="{ name: item.name }"
                :aria-label="item.title"
                class="relative items-center gap-2.5 group-data-[collapsible=icon]:justify-center"
                @click="emit('navigate')"
              >
                <component :is="item.icon" class="size-4 shrink-0 opacity-80" />
                <span class="truncate group-data-[collapsible=icon]:hidden">{{ item.title }}</span>
                <span
                  v-if="item.badge"
                  class="sb-mono ml-auto text-xs text-muted-foreground tabular-nums group-data-[collapsible=icon]:hidden"
                >
                  {{ item.badge }}
                </span>
              </router-link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarGroupContent>
    </SidebarGroup>
  </div>
</template>
<script setup lang="ts">
import { computed, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import {
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem
} from '@/components/ui/sidebar'
import { sidebarIcons } from './nav-icons'
import router, { routeTitle } from '../router'
import { useAuthStore } from '../stores/auth'

const auth = useAuthStore()
const { t } = useI18n()

const iconMap: Record<string, Component> = sidebarIcons

/** 侧栏分组：key 稳定，label 展示用；items 按组内顺序。 */
interface MenuGroup {
  key: string
  label: string
  items: MenuItem[]
}

interface MenuItem {
  name: string
  /** 已翻译的菜单标题（由路由 meta.titleKey 求值） */
  title: string
  icon: Component
  /** 角标（如 super 专属），可选 */
  badge?: string
}

/** 分类定义（planv3.0 侧栏美化）：工作台 / 数据 / 自动化 / 运维。label 是 i18n key。
 *  模型 / MCP / 审批 / Trace 已合并进云助手胶囊页签，侧栏不再保留「模型」。 */
const GROUP_DEFS: { key: string; labelKey: string; names: string[] }[] = [
  // 工作台组（ACP 运行时）：云助手工作台 + 运行监控 + 监控大盘。
  { key: 'workspace', labelKey: 'nav.groupWorkspace', names: ['agents', 'agent-runs', 'dashboard'] },
  { key: 'data', labelKey: 'nav.groupData', names: ['databases', 'data-browser', 'key-value', 's3'] },
  { key: 'automation', labelKey: 'nav.groupAutomation', names: ['gofunctions', 'function-triggers', 'cron-jobs', 'sandboxes'] },
  { key: 'ops', labelKey: 'nav.groupOps', names: ['api-preview', 'logs', 'users'] }
]

function isVisible(name: string): boolean {
  const r = router.getRoutes().find((rr) => rr.name === name)
  if (!r || r.meta?.hidden || !iconMap[name]) return false
  const need = r.meta?.requiresRole as string | undefined
  if (need === 'superadminl1' && !auth.isSuper) return false
  if (r.meta?.requiresProjectAdmin && !auth.canManageProject) return false
  return true
}

function toItem(name: string): MenuItem {
  return {
    name,
    title: routeTitle(name, t) || name,
    icon: iconMap[name]
  }
}

/** 扁平列表：测试观察点（tests/simple-components.test.ts 读取），模板只用 menuGroups。 */
const menuItems = computed<MenuItem[]>(() => {
  const out: MenuItem[] = []
  for (const g of GROUP_DEFS) {
    for (const n of g.names) {
      if (isVisible(n)) out.push(toItem(n))
    }
  }
  return out
})

/** 按分类分组（仅含可见项；空组不渲染）。 */
const menuGroups = computed<MenuGroup[]>(() =>
  GROUP_DEFS.map((g) => ({
    key: g.key,
    label: t(g.labelKey),
    items: g.names.filter(isVisible).map(toItem)
  })).filter((g) => g.items.length > 0)
)

/** 点击任一菜单项（含当前项）即派发，宿主据此关闭窄屏抽屉；路由不变时也要关，不能改成路由 watch。 */
const emit = defineEmits<{ (e: 'navigate'): void }>()
const currentRoute = useRoute()

defineExpose({ menuItems })
/** 子路由归组：详情 / 工作台归到「云助手」，单 run 观测归到「运行监控」。 */
const PARENT_ROUTE: Record<string, string> = {
  'agent-detail': 'agents',
  'agent-thread': 'agents',
  'agent-threads': 'agents',
  'agent-run-view': 'agent-runs'
}

const selectedKey = computed(() => {
  const name = (currentRoute.name as string) || 'agents'
  return PARENT_ROUTE[name] || name
})
</script>
