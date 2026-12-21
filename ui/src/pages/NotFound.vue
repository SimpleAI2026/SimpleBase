<template>
  <div class="flex min-h-[60vh] items-center justify-center p-6" data-not-found>
    <SbEmptyState
      :icon="CompassIcon"
      :title="t('pages.notFound.title')"
      :description="t('pages.notFound.desc')"
      :action-text="t('pages.notFound.back')"
      :action-icon="ArrowLeftIcon"
      @action="goBack"
    />
  </div>
</template>

<script setup lang="ts">
/**
 * 未知路由兜底页：未匹配任何路由的路径落到这里，而不是空白布局。
 *
 * 注册两处（router/index.ts）：`/console` 的 children 末尾（留在控制台布局内，保留侧栏与顶栏）
 * 和根级末尾（无布局）。两处都是 `meta.hidden`，NavMenu 只渲染 GROUP_DEFS 列出的路由，故不会进菜单。
 */
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ArrowLeftIcon, CompassIcon } from '@lucide/vue'
import SbEmptyState from '@/components/SbEmptyState.vue'

const { t } = useI18n()
const router = useRouter()

function goBack() {
  void router.push('/console')
}
</script>
