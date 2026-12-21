<template>
  <!-- 云助手工作台六页签：协作群 / 助手 / 审批队列 / 模型 / MCP / Trace 日志（导航型胶囊页签）。
       只渲染页签行、不渲染 TabsContent：协作群为独立整屏路由，其余五个页签共用 /console/agents + ?tab=。 -->
  <Tabs :model-value="active" data-agent-console-tabs @update:model-value="onChange">
    <TabsList class="h-auto max-w-full flex-wrap justify-start group-data-[orientation=horizontal]/tabs:h-auto">
      <TabsTrigger
        v-for="item in items"
        :key="item.value"
        :value="item.value"
        class="min-h-7 flex-none px-4"
        :data-agent-tab="item.value"
      >
        {{ item.label }}
      </TabsTrigger>
    </TabsList>
  </Tabs>
</template>

<script setup lang="ts">
/**
 * AgentConsoleTabs：云助手工作台六页签导航。
 *
 * 顺序固定：协作群、助手、审批队列、模型、MCP、Trace 日志。
 * 选中态由当前路由名与 `query.tab` 推导（agent-threads / agent-thread 属于「协作群」，
 * agents 下按 `?tab=approvals|models|mcp|traces` 选中对应项，缺省选中「助手」）。
 * 高度约定：页签由 AgentConsolePage 与页面内容共处；其外壳把页签行高度与间距合并为
 * CSS 变量 `--agent-tabs-offset`，整屏工作台引用该变量，改页签高度时同步 AgentConsolePage。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'

export type AgentConsoleTab = 'workspace' | 'fleet' | 'approvals' | 'models' | 'mcp' | 'traces'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const COLLAB_ROUTES = new Set(['agent-threads', 'agent-thread'])
const FLEET_SUB_TABS = new Set<AgentConsoleTab>(['approvals', 'models', 'mcp', 'traces'])

const items = computed<{ value: AgentConsoleTab; label: string }[]>(() => [
  { value: 'workspace', label: t('pages.agents.tabWorkspace') },
  { value: 'fleet', label: t('pages.agents.tabFleet') },
  { value: 'approvals', label: t('pages.agents.tabApprovals') },
  { value: 'models', label: t('pages.agents.tabModels') },
  { value: 'mcp', label: t('pages.agents.tabMcp') },
  { value: 'traces', label: t('pages.agents.tabTraces') }
])

const active = computed<AgentConsoleTab>(() => {
  const routeName = String(route.name ?? '')
  if (COLLAB_ROUTES.has(routeName)) return 'workspace'
  const tab = String(route.query.tab ?? '') as AgentConsoleTab
  if (FLEET_SUB_TABS.has(tab)) return tab
  return 'fleet'
})

function onChange(value: string | number): void {
  const next = String(value) as AgentConsoleTab
  if (next === active.value) return
  if (next === 'workspace') {
    void router.push('/console/threads')
    return
  }
  if (next === 'fleet') {
    void router.push({ name: 'agents' })
    return
  }
  void router.push({ name: 'agents', query: { tab: next } })
}
</script>
