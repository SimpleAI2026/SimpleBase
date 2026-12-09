<template>
  <Tooltip v-if="pageTour">
    <TooltipTrigger as-child>
      <Button
        variant="ghost"
        size="icon"
        :class="TOOL_BTN"
        :aria-label="t('components.tour.pageTrigger')"
        :disabled="tour.active.value"
        @click="replay"
      >
        <CircleHelpIcon class="size-4" />
      </Button>
    </TooltipTrigger>
    <TooltipContent>{{ t('components.tour.pageTrigger') }}</TooltipContent>
  </Tooltip>
</template>

<script setup lang="ts">
/**
 * 顶栏「本页引导」：当前路由在 pageTours 里有引导才渲染；点击重放该页引导，
 * 不受已读与「显示页面引导」开关影响。引导播放中禁用，避免叠两条。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { CircleHelpIcon } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { pageTourFor } from '@/constants/pageTours'
import { useTour } from '@/composables/useTour'

/** 与 DefaultLayout 顶栏工具按钮同一尺寸（布局文件里的 TOOL_BTN 是模块级常量，这里复刻一份避免循环依赖）。 */
const TOOL_BTN = 'size-8 rounded-lg text-muted-foreground hover:text-foreground'

const { t } = useI18n()
const route = useRoute()
const tour = useTour()
const pageTour = computed(() => pageTourFor(route.name))

function replay() {
  if (pageTour.value) void tour.replayPage(pageTour.value.id)
}
</script>
