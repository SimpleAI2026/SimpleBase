<template>
  <ProjectScope>
    <AgentConsolePage>
      <template v-if="activeTab === 'approvals'">
        <ApprovalsPanel />
      </template>
      <template v-else-if="activeTab === 'models'">
        <ModelDefaultsPanel />
      </template>
      <template v-else-if="activeTab === 'mcp'">
        <McpServersPanel />
      </template>
      <template v-else-if="activeTab === 'traces'">
        <ModelTraceList @open-detail="openDetail" />
        <TraceDetailModal :trace-id="detailTraceId" @close="detailTraceId = undefined" />
      </template>
      <template v-else>
        <div class="flex flex-col gap-6">
          <!-- 头部单行：说明文字、统计窗口、新建助手与继续上次会话紧邻排布 -->
          <div class="flex flex-wrap items-center gap-3" data-fleet-header>
            <p class="m-0 text-sm text-muted-foreground">{{ t('pages.agentFleet.subtitle') }}</p>
            <SelectField v-model="fleet.period.value" class="w-36" size="sm" :aria-label="t('pages.agentFleet.periodLabel')" :options="periodOptions" />
            <Button size="sm" data-fleet-create @click="openBuilder(null)">
              <PlusIcon data-icon="inline-start" />
              {{ t('pages.agentFleet.newAgent') }}
            </Button>
            <Button
              v-if="lastThreadId"
              variant="outline"
              size="sm"
              data-fleet-continue
              @click="continueLastThread"
            >
              <ArrowRightIcon data-icon="inline-start" />
              {{ t('pages.agentFleet.continueLast') }}
            </Button>
          </div>

          <!-- 引擎不可用 / 版本不匹配 / 状态未知：明确提示，不显示虚假进度。 -->
          <AgentCapabilityNotice
            :version-mismatch="capsState.versionMismatch.value"
            :unavailable="capsState.engineUnavailable.value"
            :unknown="capsState.state.value.kind === 'unknown'"
            :detail="capsState.caps.value?.acpDetail"
            :pending="capsState.pending.value"
            @reload="capsState.reload"
          />

          <SbAsyncRegion
            block="cards"
            :columns="4"
            :state="fleet.state"
            :empty-title="t('pages.agentFleet.emptyTitle')"
            :empty-description="t('pages.agentFleet.emptyDesc')"
            :empty-action-text="t('pages.agentFleet.newAgent')"
            @retry="reload"
            @empty-action="openBuilder(null)"
          >
            <div class="flex flex-col gap-6">
              <AgentStatTiles
                :stats="fleet.stats.value"
                :agent-count="fleet.agentCount.value"
                :ready-count="readyCount"
                :disabled-count="disabledCount"
                :delegated-count="delegatedCount"
                :success-rate="fleet.successRate.value"
                :token-total="fleet.tokenTotal.value"
                :avg-runs-per-day="avgRunsPerDay"
              />

              <!-- 身份模式筛选 + 视图切换 -->
              <div class="flex flex-wrap items-center gap-2">
                <Button
                  v-for="option in identityOptions"
                  :key="option.value"
                  :variant="fleet.identityFilter.value === option.value ? 'default' : 'outline'"
                  size="sm"
                  :data-fleet-filter="option.value"
                  @click="fleet.identityFilter.value = option.value"
                >
                  {{ option.label }}
                </Button>
                <div class="ms-auto flex items-center gap-2">
                  <Button
                    v-for="option in viewOptions"
                    :key="option.value"
                    variant="ghost"
                    size="sm"
                    :data-fleet-view="option.value"
                    :class="fleet.viewMode.value === option.value ? 'text-foreground' : 'text-muted-foreground'"
                    @click="fleet.viewMode.value = option.value"
                  >
                    <component :is="option.icon" data-icon="inline-start" />
                    {{ option.label }}
                  </Button>
                </div>
              </div>

              <!-- 助手列表：有数据但筛选无匹配时给空态，不留空白网格。 -->
              <template v-if="fleet.filteredRows.value.length">
                <div v-if="fleet.viewMode.value === 'cards'" class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
                  <AgentCard
                    v-for="row in fleet.filteredRows.value"
                    :key="row.agentId"
                    :agent="row"
                    :busy="launchingId === row.agentId"
                    :run-disabled="!!runBlockedReason"
                    @run="openLaunch"
                    @settings="openBuilder"
                  />
                </div>
                <Card v-else size="sm">
                  <CardContent class="pt-4">
                    <ul class="flex flex-col gap-2">
                      <li
                        v-for="row in fleet.filteredRows.value"
                        :key="row.agentId"
                        class="flex flex-wrap items-center justify-between gap-3 text-sm"
                        :data-agent-row="row.agentId"
                      >
                        <span class="flex min-w-0 items-center gap-2">
                          <component :is="iconForAgentModule(row.module)" class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                          <span class="min-w-0 truncate">{{ row.name }}</span>
                          <Badge variant="outline" class="text-xs">{{ row.module || '-' }}</Badge>
                        </span>
                        <span class="flex items-center gap-2">
                          <Button
                            variant="ghost"
                            size="sm"
                            data-agent-run
                            :disabled="launchingId === row.agentId || !row.enabled || !!runBlockedReason"
                            @click="openLaunch(row)"
                          >
                            {{ t('pages.agentFleet.runAction') }}
                          </Button>
                          <Button variant="ghost" size="sm" @click="openBuilder(row)">
                            {{ t('pages.agentFleet.settingsAction') }}
                          </Button>
                        </span>
                      </li>
                    </ul>
                  </CardContent>
                </Card>
              </template>
              <SbEmptyState
                v-else
                :title="t('pages.agentFleet.noMatchTitle')"
                :description="t('pages.agentFleet.noMatchDesc')"
                data-fleet-no-match
              />
            </div>
          </SbAsyncRegion>
        </div>

        <!-- 新建 / 配置助手 -->
        <AgentBuilderModal
          v-model:open="builderOpen"
          :project-id="project.id"
          :modules="modules"
          :models="modelOptions"
          :agent="builderTarget"
          :mcp-servers="mcpServers"
          :builtin-servers="builtinServers"
          @saved="onAgentSaved"
        />

        <!-- 一键运行：输入任务后直接发起 run -->
        <AgentLaunchModal
          v-model="launchContent"
          :open="launchOpen"
          :error="launchError"
          :launching="launching"
          :confirm-attrs="{ 'data-fleet-launch-confirm': '' }"
          @update:open="launchOpen = $event"
          @confirm="launch"
        />
      </template>
    </AgentConsolePage>
  </ProjectScope>
</template>

<script setup lang="ts">
/**
 * AgentFleet：云助手工作台聚合页（助手 / 审批队列 / 模型 / MCP / Trace 日志）。
 *
 * 与协作群（AgentWorkspace）共享顶部六页签胶囊导航；?tab=approvals|models|mcp|traces
 * 深链直达对应管理面板，缺省呈现助手集群。
 */
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import { ArrowRightIcon, LayoutGridIcon, ListIcon, PlusIcon } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import SelectField from '@/components/SelectField.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbEmptyState from '@/components/SbEmptyState.vue'
import AgentConsolePage from '@/components/agent/AgentConsolePage.vue'
import AgentCapabilityNotice from '@/components/agent/AgentCapabilityNotice.vue'
import AgentLaunchModal from '@/components/agent/AgentLaunchModal.vue'
import { useAgentCapabilities } from '@/composables/useAgentCapabilities'
import ProjectScope from '@/components/ProjectScope.vue'
import AgentStatTiles from '@/components/agent/fleet/AgentStatTiles.vue'
import AgentCard from '@/components/agent/fleet/AgentCard.vue'
import AgentBuilderModal from '@/components/agent/fleet/AgentBuilderModal.vue'
import ModelDefaultsPanel from '@/components/settings/ModelDefaultsPanel.vue'
import McpServersPanel from '@/components/settings/McpServersPanel.vue'
import ApprovalsPanel from '@/components/settings/ApprovalsPanel.vue'
import ModelTraceList from '@/components/models/ModelTraceList.vue'
import TraceDetailModal from '@/components/models/TraceDetailModal.vue'
import { iconForAgentModule } from '@/components/nav-icons'
import { useAgentFleet, type FleetAgentRow } from '@/composables/useAgentFleet'
import { api } from '@/services/api'
import { toAgentView, type AgentView } from '@/components/agent/agent-view'
import { errorMessage } from '@/utils/format'
import { readLastThread, clearLastThread } from '@/utils/recent-thread'
import { useProjectStore } from '@/stores/project'
import type { McpBuiltinServer, McpServer } from '@/services/types/agent'

type FleetTab = 'fleet' | 'approvals' | 'models' | 'mcp' | 'traces'
const SUB_TABS = new Set<FleetTab>(['approvals', 'models', 'mcp', 'traces'])

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const project = useProjectStore()

const activeTab = computed<FleetTab>(() => {
  const raw = String(route.query.tab ?? '') as FleetTab
  return SUB_TABS.has(raw) ? raw : 'fleet'
})
const detailTraceId = ref<string | undefined>()

const fleet = useAgentFleet({ projectId: () => project.id })

const modules = ref<Awaited<ReturnType<typeof api.agents.modules>>>([])
const modelOptions = ref<string[]>([])
const mcpServers = ref<McpServer[]>([])
const builtinServers = ref<McpBuiltinServer[]>([])
const capsState = useAgentCapabilities({ projectId: () => project.id })
const lastThreadId = ref('')
const builderOpen = ref(false)
const builderTarget = ref<AgentView | null>(null)
const launchOpen = ref(false)
const launchContent = ref('')
const launchTarget = ref<FleetAgentRow | null>(null)
const launching = ref(false)
const launchingId = ref('')
const launchError = ref('')

const periodOptions = computed(() => [
  { value: '7d', label: t('pages.agentFleet.period7d') },
  { value: '30d', label: t('pages.agentFleet.period30d') },
  { value: 'all', label: t('pages.agentFleet.periodAll') }
])
const identityOptions = computed(() => [
  { value: 'all', label: t('pages.agentFleet.filterAll') },
  { value: 'autonomous', label: t('pages.agentFleet.filterAutonomous') },
  { value: 'delegated', label: t('pages.agentFleet.filterDelegated') }
])
const viewOptions = computed(() => [
  { value: 'cards', icon: LayoutGridIcon, label: t('pages.agentFleet.viewCards') },
  { value: 'list', icon: ListIcon, label: t('pages.agentFleet.viewList') }
])

const delegatedCount = computed(() => fleet.rows.value.filter((row) => row.identityMode === 'delegated').length)
const disabledCount = computed(() => fleet.rows.value.filter((row) => !row.enabled).length)
const readyCount = computed(() => fleet.rows.value.filter((row) => row.enabled).length)

const runBlockedReason = capsState.blockReason

/** 日均运行次数：只有固定天数窗口才折算；「全部」不显示会误导的日均。 */
const avgRunsPerDay = computed<number | null>(() => {
  const days = Number.parseInt(fleet.period.value, 10)
  if (!Number.isFinite(days) || days <= 0) return null
  return Math.round(fleet.stats.value.total / days)
})

function openDetail(traceId: string): void {
  detailTraceId.value = traceId
}

async function reload(): Promise<void> {
  await Promise.all([fleet.load(), loadAuxiliary()])
}

async function loadAuxiliary(): Promise<void> {
  const projectId = project.id
  if (!projectId) return
  try {
    const [moduleList, modelResult] = await Promise.all([
      api.agents.modules(projectId),
      api.agents.models(projectId)
    ])
    if (project.id !== projectId) return
    modules.value = moduleList
    modelOptions.value = modelResult.models.map((item) => item.name)
    if (modelResult.default_model && !modelOptions.value.includes(modelResult.default_model)) {
      modelOptions.value = [modelResult.default_model, ...modelOptions.value]
    }
  } catch {
    if (project.id !== projectId) return
    modules.value = []
    modelOptions.value = []
  }
  try {
    const mcp = await api.mcpServers.list(projectId)
    if (project.id !== projectId) return
    mcpServers.value = mcp.servers
    builtinServers.value = mcp.builtin
  } catch {
    if (project.id !== projectId) return
    mcpServers.value = []
    builtinServers.value = []
  }
  await capsState.reload()
}

async function openBuilder(row: FleetAgentRow | null): Promise<void> {
  if (!row) {
    builderTarget.value = null
    builderOpen.value = true
    return
  }
  const full = fleet.agents.value.find((agent) => agent.id === row.agentId)
  if (full) {
    builderTarget.value = full
    builderOpen.value = true
    return
  }
  const projectId = project.id
  try {
    const fetched = await api.agents.get(projectId, row.agentId)
    if (project.id !== projectId) return
    if (!fetched?.id) throw new Error(t('pages.agentFleet.loadAgentFailed'))
    builderTarget.value = toAgentView(fetched)
    builderOpen.value = true
  } catch (e) {
    toast.error(errorMessage(e, t('pages.agentFleet.loadAgentFailed')))
  }
}

function onAgentSaved(): void {
  toast.success(t('pages.agentFleet.agentSaved'))
  void reload()
}

/** 一键运行：先收集任务描述，再发起 run。 */
function openLaunch(row: FleetAgentRow): void {
  if (runBlockedReason.value) {
    toast.warning(runBlockedReason.value)
    return
  }
  launchTarget.value = row
  launchContent.value = ''
  launchError.value = ''
  launchOpen.value = true
}

async function launch(): Promise<void> {
  const target = launchTarget.value
  const content = launchContent.value.trim()
  if (!target || !content) {
    launchError.value = t('pages.agentFleet.launchRequired')
    return
  }
  if (runBlockedReason.value) {
    launchError.value = runBlockedReason.value
    return
  }
  launching.value = true
  launchingId.value = target.agentId
  launchError.value = ''
  try {
    const result = await api.agents.startRun(project.id, target.agentId, { content, stream: false })
    launchOpen.value = false
    await router.push(`/console/agents/${target.agentId}/runs/${result.run.id}`)
  } catch (e) {
    launchError.value = errorMessage(e, t('pages.agentFleet.launchFailed'))
  } finally {
    launching.value = false
    launchingId.value = ''
  }
}

function continueLastThread(): void {
  if (!lastThreadId.value) return
  void router.push({ name: 'agent-threads', query: { thread: lastThreadId.value } })
}

async function validateLastThread(projectId: string, id: string): Promise<void> {
  if (!id) {
    lastThreadId.value = ''
    return
  }
  try {
    const thread = await Promise.resolve(api.agentThreads.get(projectId, id))
    if (project.id !== projectId) return
    if (!thread?.id) throw new Error('missing')
    lastThreadId.value = id
  } catch {
    if (project.id !== projectId) return
    clearLastThread(projectId)
    lastThreadId.value = ''
  }
}

watch(
  () => [project.id, activeTab.value] as const,
  ([projectId, tab], prev) => {
    const prevProjectId = prev?.[0]
    if (projectId !== prevProjectId) {
      lastThreadId.value = readLastThread(projectId)
      capsState.reset()
      if (projectId) void validateLastThread(projectId, lastThreadId.value)
    }
    if (tab === 'fleet') void reload()
  },
  { immediate: true }
)
</script>
