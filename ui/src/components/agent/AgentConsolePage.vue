<template>
  <!-- 云助手两页共用壳：页签行固定在页面最上方，说明与页面内容在同一个 PageContainer 节奏里。 -->
  <div class="flex min-w-0 flex-col gap-6" style="--agent-tabs-offset: 3.5rem">
    <AgentConsoleTabs />
    <PageContainer :subtitle="subtitle">
      <slot />
    </PageContainer>
  </div>
</template>

<script setup lang="ts">
/**
 * AgentConsolePage：云助手集群与协作群共用的页头结构。
 *
 * 页签行始终位于页面内容之前，切换两个路由时不会因某一页缺少 subtitle 而上下跳动；
 * 页签行高度（2rem）与外壳间距（gap-6）合计成 `--agent-tabs-offset`，供按视口计算
 * 高度的整屏工作台引用。改页签高度、外壳 gap 时要同时改这个变量。
 */
import AgentConsoleTabs from '@/components/agent/AgentConsoleTabs.vue'
import PageContainer from '@/components/PageContainer.vue'

defineProps<{ subtitle?: string }>()
</script>
