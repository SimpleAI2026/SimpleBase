<template>
  <div class="relative flex min-h-0 flex-1 flex-col">
    <div
      ref="viewport"
      class="flex min-h-0 flex-1 flex-col overflow-y-auto py-1"
      @scroll="onScroll"
    >
      <div ref="content" class="flex flex-col gap-4">
        <slot />
      </div>
    </div>
    <Button
      v-if="!stick"
      class="absolute bottom-3 left-1/2 -translate-x-1/2"
      size="sm"
      variant="outline"
      @click="scrollToEnd"
    >
      {{ t('components.messageScroller.jumpToLatest') }}
    </Button>
  </div>
</template>
<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Button } from '@/components/ui/button'

const props = defineProps<{
  followKey?: string | number
  resetKey?: string | number
}>()

const { t } = useI18n()

const viewport = ref<HTMLElement | null>(null)
const content = ref<HTMLElement | null>(null)
const stick = ref(true)
let lastTop = 0
let programmatic = false
let scrollFrame: number | null = null
let programmaticFrame: number | null = null
let observer: ResizeObserver | null = null

function onScroll() {
  /* v8 ignore next -- mount 后 viewport 必有；测试可先 unmount */
  const el = viewport.value
  if (!el || programmatic) return
  const top = el.scrollTop
  const distance = el.scrollHeight - top - el.clientHeight
  if (distance < 80) stick.value = true
  else if (top < lastTop - 1) stick.value = false
  lastTop = top
}

function scrollToEnd() {
  /* v8 ignore next */
  const el = viewport.value
  if (!el) return
  stick.value = true
  programmatic = true
  el.scrollTop = el.scrollHeight
  lastTop = el.scrollTop
  if (programmaticFrame !== null) cancelAnimationFrame(programmaticFrame)
  programmaticFrame = requestAnimationFrame(() => {
    programmatic = false
    programmaticFrame = null
    /* v8 ignore next -- 卸载会取消该帧 */
    if (viewport.value) lastTop = viewport.value.scrollTop
  })
}

function scheduleScroll() {
  if (scrollFrame !== null) return
  scrollFrame = requestAnimationFrame(() => {
    scrollFrame = null
    scrollToEnd()
  })
}

onMounted(() => {
  scrollToEnd()
  if (content.value && typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(() => {
      if (stick.value) scheduleScroll()
    })
    observer.observe(content.value)
  }
})

onBeforeUnmount(() => {
  observer?.disconnect()
  if (scrollFrame !== null) cancelAnimationFrame(scrollFrame)
  if (programmaticFrame !== null) cancelAnimationFrame(programmaticFrame)
})

watch(
  () => props.followKey,
  async () => {
    if (!stick.value) return
    await nextTick()
    if (stick.value) scheduleScroll()
  }
)

watch(
  () => props.resetKey,
  async () => {
    stick.value = true
    await nextTick()
    scheduleScroll()
  }
)

defineExpose({ scrollToEnd })
</script>
