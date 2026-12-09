<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <Button variant="ghost" size="sm" class="h-8 gap-2" :aria-label="t('components.userMenu.aria')">
        <span class="flex size-6 items-center justify-center rounded-full bg-muted text-xs font-medium text-foreground">
          {{ avatarChar }}
        </span>
        <span class="hidden max-w-24 truncate text-sm sm:inline">{{ auth.displayName }}</span>
        <Badge v-if="roleLabel" variant="secondary" class="hidden md:inline-flex">{{ roleLabel }}</Badge>
      </Button>
    </PopoverTrigger>
    <PopoverContent class="w-56 p-0" align="end">
      <div class="flex flex-col gap-1 p-1">
        <div class="px-2 py-1.5">
          <p class="text-sm font-medium">{{ auth.displayName }}</p>
          <p class="text-xs text-muted-foreground">{{ auth.user?.username }}</p>
        </div>
        <Separator />
        <Button variant="ghost" class="w-full justify-start" @click="openPassword">
          <KeyIcon data-icon="inline-start" />
          {{ t('components.userMenu.changePassword') }}
        </Button>
        <Button variant="ghost" class="w-full justify-start" @click="replayTour">
          <CompassIcon data-icon="inline-start" />
          {{ t('components.userMenu.replayTour') }}
        </Button>
        <!-- 页面引导自动播放开关：点击整行切换；引导播放中禁用，避免关掉后仍在播的那条状态混乱 -->
        <label
          class="flex h-8 cursor-pointer select-none items-center gap-2 rounded-md px-2.5 text-sm hover:bg-muted"
          :class="tour.active.value && 'pointer-events-none opacity-60'"
        >
          <SparklesIcon data-icon="inline-start" class="size-4 shrink-0" />
          <span class="flex-1">{{ t('components.userMenu.pageTours') }}</span>
          <Switch :model-value="tourStore.autoPage" size="sm" :aria-label="t('components.userMenu.pageTours')" @update:model-value="setPageTours" />
        </label>
        <Button variant="ghost" class="w-full justify-start" @click="doLogout">
          <LogOutIcon data-icon="inline-start" />
          {{ t('components.userMenu.logout') }}
        </Button>
      </div>
    </PopoverContent>
  </Popover>
</template>
<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CompassIcon, KeyIcon, LogOutIcon, SparklesIcon } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Separator } from '@/components/ui/separator'
import { Switch } from '@/components/ui/switch'
import { useTour } from '../composables/useTour'
import { useAuthStore } from '../stores/auth'
import { useTourStore } from '../stores/tour'

const auth = useAuthStore()
const { t } = useI18n()
const open = ref(false)
const tour = useTour()
const tourStore = useTourStore()

const avatarChar = computed(() => (auth.displayName || '?').slice(0, 1).toUpperCase())
const roleLabel = computed(() => {
  switch (auth.role) {
    case 'superadminl1':
      return t('components.userMenu.roleSuper')
    case 'admin':
      return t('components.userMenu.roleAdmin')
    default:
      return ''
  }
})

function openPassword() {
  open.value = false
  auth.openPasswordChange()
}

function replayTour() {
  open.value = false
  // 等 Popover 收起后再启动，避免弹层抢焦点或遮住高亮区域；按当前所在页面决定重放页面引导还是全局引导
  setTimeout(() => void tour.replayCurrent(), 150)
}

function setPageTours(on: boolean) {
  const reopening = on && !tourStore.autoPage
  tourStore.setAutoPage(on)
  if (reopening) open.value = false
}

async function doLogout() {
  open.value = false
  await auth.logout()
}
</script>
