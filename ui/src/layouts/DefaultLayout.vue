<template>
  <SidebarProvider>
    <Sidebar collapsible="icon">
      <!-- 折叠后侧栏只有 48px（含 1px 右边框），p-2 会把内容区压到 31px，32px 的 Logo 两侧被 overflow-hidden 裁掉；折叠态去掉水平内边距 -->
      <SidebarHeader class="group-data-[collapsible=icon]:px-0">
        <!-- h-10 + SidebarHeader 的 p-2 = 56px，与右侧顶栏 --header-height 对齐 -->
        <div class="flex h-10 items-center gap-2.5 overflow-hidden px-2 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0">
          <!-- 左上角 Logo 点击回到 Homepage；折叠态下仅剩 32px 图标同样可点 -->
          <router-link to="/" class="no-underline" :aria-label="t('layout.backToHome')">
            <BrandLogo wordmark-class="group-data-[collapsible=icon]:hidden" />
          </router-link>
          <SidebarTrigger class="ml-auto shrink-0 group-data-[collapsible=icon]:hidden" />
        </div>
      </SidebarHeader>
      <SidebarContent class="gap-0 pt-2">
        <div data-tour="sidebar-nav">
          <!-- 窄屏抽屉里点击菜单（含当前已选中项）后立即关闭抽屉；宽屏下是无害空操作 -->
          <SidebarNav />
        </div>
        <div class="mx-3 mt-3 flex flex-col gap-1 border-t border-sidebar-border pt-3 sm:hidden">
          <router-link to="/docs" target="_blank" rel="noopener noreferrer" :class="SIDE_ENTRY">
            <BookOpenIcon aria-hidden="true" class="size-4" />{{ t('layout.docs') }}
          </router-link>
          <button type="button" :class="SIDE_ENTRY" @click="toggleTheme">
            <SunIcon v-if="settingsStore.effectiveTheme === 'light'" aria-hidden="true" class="size-4" />
            <MoonIcon v-else aria-hidden="true" class="size-4" />{{ t('layout.toggleTheme') }}
          </button>
          <button type="button" :class="SIDE_ENTRY" @click="authStore.openSettings()">
            <SettingsIcon aria-hidden="true" class="size-4" />{{ t('layout.settings') }}
            <span v-if="authStore.lastUnauthorizedAt > 0" class="size-1.5 rounded-full bg-destructive" :aria-label="t('layout.apiKeyInvalid')" />
          </button>
          <div class="flex items-center justify-between gap-2 px-2.5 py-1.5">
            <span class="text-sm text-sidebar-foreground">{{ t('layout.language') }}</span>
            <LocaleSelect />
          </div>
        </div>
      </SidebarContent>
      <!-- 折叠后顶部的收起按钮隐藏，这里在底部给一个展开入口；仅折叠态显示 -->
      <div class="hidden justify-center border-t border-sidebar-border p-2 group-data-[collapsible=icon]:flex">
        <SidebarTrigger />
      </div>
      <SidebarRail />
    </Sidebar>

    <SidebarInset>
      <header
        class="sticky top-0 z-20 flex min-h-[var(--header-height)] shrink-0 items-center gap-2 border-b border-border bg-background px-3 py-1 sm:gap-4 sm:px-5 sm:py-0 lg:px-6"
      >
        <div class="flex min-w-0 flex-1 items-center gap-2">
          <SidebarTrigger class="shrink-0 md:hidden" :aria-label="t('layout.openNavigation')" />
          <Breadcrumb class="hidden min-w-0 md:block">
            <BreadcrumbList class="gap-1.5">
              <BreadcrumbItem>
                <BreadcrumbPage class="truncate font-medium text-foreground">
                  {{ currentTitle }}
                </BreadcrumbPage>
              </BreadcrumbItem>
            </BreadcrumbList>
          </Breadcrumb>
        </div>

        <div class="flex min-w-0 items-center gap-1 sm:gap-2">
          <Tooltip>
            <TooltipTrigger as-child>
              <Button variant="ghost" size="sm" class="hidden h-8 gap-1.5 rounded-lg px-2.5 text-muted-foreground hover:text-foreground sm:inline-flex sm:px-3" as-child>
                <router-link to="/docs" target="_blank" rel="noopener noreferrer" data-tour="docs-link" class="inline-flex items-center gap-1.5">
                  <BookOpenIcon data-icon="inline-start" class="size-3.5" />
                  <span class="hidden text-xs md:inline">{{ t('layout.docs') }}</span>
                </router-link>
              </Button>
            </TooltipTrigger>
            <TooltipContent>{{ t('layout.docs') }}</TooltipContent>
          </Tooltip>

          <div class="mx-1 hidden h-4 w-px bg-border sm:block" />

          <GlobalProjectSwitcher v-if="authStore.isAuthenticated" data-tour="project-switcher" />

          <div class="mx-1 hidden h-4 w-px bg-border sm:block" />

          <!-- 工具按钮统一 32px 方块、同一间距；不再套一层带底色的胶囊容器 -->
          <div class="hidden items-center gap-1 sm:flex" data-tour="header-tools">
            <TourTrigger />
            <Tooltip>
              <TooltipTrigger as-child>
                <Button variant="ghost" size="icon" :class="TOOL_BTN" :aria-label="themeToggleLabel" @click="toggleTheme">
                  <SunIcon v-if="settingsStore.effectiveTheme === 'light'" class="size-4" />
                  <MoonIcon v-else class="size-4" />
                </Button>
              </TooltipTrigger>
              <TooltipContent>{{ themeToggleLabel }}</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger as-child>
                <Button variant="ghost" size="icon" :class="TOOL_BTN" :aria-label="settingsLabel" @click="authStore.openSettings()">
                  <span class="relative inline-flex">
                    <SettingsIcon class="size-4" />
                    <span
                      v-if="authStore.lastUnauthorizedAt > 0"
                      class="absolute -top-0.5 -right-0.5 size-1.5 rounded-full bg-destructive"
                    />
                  </span>
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                {{ settingsLabel }}
              </TooltipContent>
            </Tooltip>
            <LocaleSelect class="h-8 rounded-lg border-0 bg-transparent text-muted-foreground shadow-none hover:bg-muted hover:text-foreground dark:bg-transparent dark:hover:bg-muted/50" />
          </div>

          <div v-if="authStore.isAuthenticated" class="flex items-center" data-tour="user-menu">
            <UserMenu />
          </div>
        </div>
      </header>

      <!-- 内边距走 --page-pad：按视口算高度的页面（云助手）也引用它，避免两处漂移 -->
      <div class="w-full flex-1" data-tour="main-view" :style="{ padding: 'var(--page-pad)' }">
        <router-view v-slot="{ Component }">
          <transition name="sb-fade" mode="out-in">
            <component :is="Component" v-if="authStore.isAuthenticated" />
          </transition>
        </router-view>
      </div>
    </SidebarInset>

    <SettingsModal />
    <LoginModal :open="authStore.loginOpen || authStore.mustChangePassword || authStore.passwordDialogOpen" />
  </SidebarProvider>
</template>
<script setup lang="ts">
import { computed, defineComponent, h, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { BookOpenIcon, MoonIcon, SettingsIcon, SunIcon } from '@lucide/vue'
import { Breadcrumb, BreadcrumbItem, BreadcrumbList, BreadcrumbPage } from '@/components/ui/breadcrumb'
import { Button } from '@/components/ui/button'
import {
  Sidebar,
  SidebarContent,
  SidebarHeader,
  SidebarInset,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
} from '@/components/ui/sidebar'
import { useSidebar } from '@/components/ui/sidebar/utils'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useAuthStore, type SettingsTab } from '../stores/auth'
import { useSettingsStore } from '../stores/settings'
import BrandLogo from '../components/BrandLogo.vue'
import NavMenu from '../components/NavMenu.vue'
import LocaleSelect from '../components/LocaleSelect.vue'
import SettingsModal from '../components/SettingsModal.vue'
import LoginModal from '../components/platform/LoginModal.vue'
import UserMenu from '../components/UserMenu.vue'
import GlobalProjectSwitcher from '../components/GlobalProjectSwitcher.vue'
import TourTrigger from '../components/TourTrigger.vue'
import { routeMeta, routeTitle } from '../router'
import { useTourAutoStart, usePageTourAutoStart } from '../composables/useTour'

/** 顶栏工具按钮（主题 / 设置）统一 32px 方块，与项目切换器、语言选择同高 h-8（planv6.7 ui-simplify-ux-plan S3）。 */
const TOOL_BTN = 'size-8 rounded-lg text-muted-foreground hover:text-foreground'
/** 窄屏侧栏底部入口（文档 / 主题 / 设置）共用样式。 */
const SIDE_ENTRY =
  'inline-flex min-h-11 items-center gap-2 rounded-lg px-2.5 text-sm text-sidebar-foreground hover:bg-sidebar-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring'

/** 设置弹窗页签白名单（「模型」已迁至 /console/models，planv6.5）。 */
const SETTINGS_TABS: SettingsTab[] = ['connection', 'storage', 'backups']

const route = useRoute()
const vueRouter = useRouter()
const authStore = useAuthStore()
const settingsStore = useSettingsStore()
const { t } = useI18n()

// useSidebar 的上下文由 SidebarProvider 提供，只有它的后代组件才能注入，
// 因此「导航点击 → 关闭移动抽屉」收敛在这个内部包装组件里，NavMenu 保持无环境耦合。
const SidebarNav = defineComponent({
  setup() {
    const { setOpenMobile } = useSidebar()
    return () => h(NavMenu, { onNavigate: () => setOpenMobile(false) })
  }
})

// 首次进入控制台时自动启动使用引导（弹窗打开 / 会话失效时自动停止）
useTourAutoStart()
// 页面级引导：全局看过后，首次进入有引导的页面时自动播放
usePageTourAutoStart()

// 主题二态切换：图标展示当前状态（浅色=太阳，深色=月亮），历史 system 值经 effectiveTheme 解析后首次点击即转为显式明暗
const themeToggleLabel = computed(() =>
  settingsStore.effectiveTheme === 'dark' ? t('layout.themeToLight') : t('layout.themeToDark')
)

/** 设置按钮的提示/无障碍标签：API Key 失效时改为引导配置。 */
const settingsLabel = computed(() =>
  authStore.lastUnauthorizedAt > 0 ? t('layout.apiKeyInvalidClick') : t('layout.settings')
)

function toggleTheme() {
  settingsStore.setTheme(settingsStore.effectiveTheme === 'dark' ? 'light' : 'dark')
}

onMounted(() => {
  void authStore.bootstrap()
})

watch(
  () => route.query.settings,
  (raw) => {
    if (raw === undefined || raw === null || raw === '') return
    const value = Array.isArray(raw) ? raw[0] : raw
    if (typeof value !== 'string') return
    const tab = SETTINGS_TABS.includes(value as SettingsTab) ? (value as SettingsTab) : undefined
    authStore.openSettings(tab ? { tab } : undefined)
    const query = { ...route.query }
    delete query.settings
    void vueRouter.replace({ path: route.path, query })
  },
  { immediate: true }
)

// 路由守卫：平台账号仍仅超管；用户页同时支持当前项目管理员。
watch(
  [
    () => route.name,
    () => authStore.isAuthenticated,
    () => authStore.isSuper,
    () => authStore.canManageProject
  ],
  () => {
    const meta = routeMeta(route.name)
    const need = meta?.requiresRole as string | undefined
    const roleDenied = need === 'superadminl1' && authStore.isAuthenticated && !authStore.isSuper
    const projectDenied = meta?.requiresProjectAdmin === true && authStore.isAuthenticated && !authStore.canManageProject
    if (roleDenied || projectDenied) {
      void vueRouter.replace({ name: 'agents' })
    }
  },
  { immediate: true }
)

const currentTitle = computed(() => routeTitle(route.name, t) || 'SimpleBase')

</script>
