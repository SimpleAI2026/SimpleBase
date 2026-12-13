<template>
  <ProjectScope>
    <PageContainer :subtitle="t('pages.agentFleet.subtitle')">
      <div class="flex flex-col gap-6">
        <!-- 门户顶栏：继续上次会话 / 进入协作群 / 窗口 / 新建助手 -->
        <div class="flex flex-wrap items-center gap-3">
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
          <Button variant="outline" size="sm" data-fleet-collab @click="openWorkspace">
            <UsersIcon data-icon="inline-start" />
            {{ t('pages.agentFleet.enterCollab') }}
          </Button>
          <div class="ms-auto flex flex-wrap items-center gap-2">
            <Select v-model="fleet.period.value">
              <SelectTrigger class="w-36" size="sm" :aria-label="t('pages.agentFleet.periodLabel')">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="7d">{{ t('pages.agentFleet.period7d') }}</SelectItem>
                <SelectItem value="30d">{{ t('pages.agentFleet.period30d') }}</SelectItem>
                <SelectItem value="90d">{{ t('pages.agentFleet.period90d') }}</SelectItem>
              </SelectContent>
            </Select>
            <Button size="sm" data-fleet-create @click="openBuilder(null)">
              <PlusIcon data-icon="inline-start" />
              {{ t('pages.agentFleet.newAgent') }}
            </Button>
          </div>
        </div>

        <!-- 引擎不可用 / 版本不匹配：明确提示，不显示虚假进度。 -->
        <p
          v-if="versionMismatch"
          class="rounded-xl border border-destructive/40 bg-destructive/5 p-3 text-sm text-destructive"
          data-fleet-version-mismatch
        >
          {{ t('components.agentRun.versionMismatch') }}
        </p>
        <p
          v-else-if="engineUnavailable"
          class="rounded-xl border border-warning/40 bg-warning/5 p-3 text-sm text-warning"
          data-fleet-engine-unavailable
        >
          {{ t('components.agentRun.engineUnavailable') }}
        </p>

        <SbAsyncRegion
          block="cards"
          :columns="4"
          :state="fleet.state.value"
          :empty-title="t('pages.agentFleet.emptyTitle')"
          :empty-description="t('pages.agentFleet.emptyDesc')"
          :empty-action-text="t('pages.agentFleet.newAgent')"
          @retry="reload"
          @empty-action="openBuilder(null)"
        >
          <AgentStatTiles
            :stats="fleet.stats.value"
            :agent-count="fleet.agentCount.value"
            :ready-count="readyCount"
            :disabled-count="disabledCount"
            :delegated-count="delegatedCount"
            :success-rate="fleet.successRate.value"
            :token-total="fleet.tokenTotal.value"
            :cached-tokens="cachedTokens"
            :prompt-tokens="promptTokens"
            :completion-tokens="completionTokens"
            :max-duration-ms="maxDurationMs"
            :avg-runs-per-day="avgRunsPerDay"
            :period="fleet.period.value"
          />
        </SbAsyncRegion>

        <div class="grid grid-cols-1 gap-6 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
          <AgentsSpendCard :rows="spendRows" :price-per-million="pricePerMillion" />
          <RunningNowCard :runs="fleet.queue.value" />
        </div>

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
              variant="ghost"
              size="sm"
              :data-fleet-view="'cards'"
              :class="fleet.viewMode.value === 'cards' ? 'text-foreground' : 'text-muted-foreground'"
              @click="fleet.viewMode.value = 'cards'"
            >
              <LayoutGridIcon data-icon="inline-start" />
              {{ t('pages.agentFleet.viewCards') }}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              :data-fleet-view="'list'"
              :class="fleet.viewMode.value === 'list' ? 'text-foreground' : 'text-muted-foreground'"
              @click="fleet.viewMode.value = 'list'"
            >
              <ListIcon data-icon="inline-start" />
              {{ t('pages.agentFleet.viewList') }}
            </Button>
          </div>
        </div>

        <!-- 助手列表 -->
        <div v-if="fleet.viewMode.value === 'cards'" class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
          <AgentCard
            v-for="row in fleet.filteredRows.value"
            :key="row.agentId"
            :agent="row"
            :busy="launchingId === row.agentId"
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
                  <span class="text-xs tabular-nums text-muted-foreground">{{ toPercent(row.share) }}</span>
                  <Button variant="ghost" size="sm" :disabled="launchingId === row.agentId" @click="openLaunch(row)">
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
      </div>

      <!-- 新建 / 配置助手 -->
      <AgentBuilderModal
        v-model:open="builderOpen"
        :project-id="project.id"
        :modules="modules"
        :models="modelOptions"
        :agent="builderTarget"
        @saved="onAgentSaved"
      />

      <!-- 一键运行：输入任务后直接发起 run -->
      <SbModal
        :open="launchOpen"
        :title="t('pages.agentFleet.launchTitle')"
        :description="t('pages.agentFleet.launchDesc')"
        hide-footer
        @update:open="launchOpen = $event"
      >
        <div class="flex flex-col gap-4">
          <Textarea v-model="launchContent" :rows="4" :placeholder="t('pages.agentFleet.launchPlaceholder')" />
          <p v-if="launchError" class="text-sm text-destructive">{{ launchError }}</p>
          <div class="flex flex-wrap items-center justify-end gap-2">
            <Button variant="outline" size="sm" @click="launchOpen = false">{{ t('common.cancel') }}</Button>
            <Button size="sm" :disabled="launching" data-fleet-launch-confirm @click="launch">
              <Spinner v-if="launching" data-icon="inline-start" />
              {{ t('pages.agentFleet.launchConfirm') }}
            </Button>
          </div>
        </div>
      </SbModal>
    </PageContainer>
  </ProjectScope>
</template>

<script setup lang="ts">
/**
 * AgentFleet：云助手集群门户（design §9.1）。
 *
 * 顶部 4 指标 + 消耗分布 + 实时队列，下面是助手卡片 / 列表（身份模式可筛）。
 * 「继续上次会话」读 localStorage.lastThreadId，「进入协作群」跳三栏工作台。
 * 一键运行调 startAgentRun，成功后进入运行工作台。
 */
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import { ArrowRightIcon, LayoutGridIcon, ListIcon, PlusIcon, UsersIcon } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import PageContainer from '@/components/PageContainer.vue'
import ProjectScope from '@/components/ProjectScope.vue'
import SbModal from '@/components/modal/SbModal.vue'
import AgentStatTiles from '@/components/agent/fleet/AgentStatTiles.vue'
import AgentsSpendCard from '@/components/agent/fleet/AgentsSpendCard.vue'
import AgentCard from '@/components/agent/fleet/AgentCard.vue'
import RunningNowCard from '@/components/agent/fleet/RunningNowCard.vue'
import AgentBuilderModal from '@/components/agent/fleet/AgentBuilderModal.vue'
import { iconForAgentModule } from '@/components/nav-icons'
import { useAgentFleet, type FleetAgentRow } from '@/composables/useAgentFleet'
import { api } from '@/services/api'
import { capabilityFlags, toAgentView, toPercent, type AgentView, type CapabilityFlags } from '@/components/agent/agent-view'
import { errorMessage } from '@/utils/format'
import { useProjectStore } from '@/stores/project'

/** 上次会话的本地记忆键。 */
const LAST_THREAD_KEY = 'lastThreadId'

const { t } = useI18n()
const router = useRouter()
const project = useProjectStore()

const fleet = useAgentFleet({ projectId: () => project.id })

const modules = ref<Awaited<ReturnType<typeof api.agents.modules>>>([])
const modelOptions = ref<string[]>([])
const capabilities = ref<CapabilityFlags | null>(null)
const lastThreadId = ref('')
const builderOpen = ref(false)
const builderTarget = ref<AgentView | null>(null)
const launchOpen = ref(false)
const launchContent = ref('')
const launchTarget = ref<FleetAgentRow | null>(null)
const launching = ref(false)
const launchingId = ref('')
const launchError = ref('')

const identityOptions = computed(() => [
  { value: 'all', label: t('pages.agentFleet.filterAll') },
  { value: 'autonomous', label: t('pages.agentFleet.filterAutonomous') },
  { value: 'delegated', label: t('pages.agentFleet.filterDelegated') }
])

const delegatedCount = computed(() => fleet.rows.value.filter((row) => row.identityMode === 'delegated').length)
const disabledCount = computed(() => fleet.rows.value.filter((row) => !row.enabled).length)
const readyCount = computed(() => fleet.rows.value.filter((row) => row.enabled).length)

const spendRows = computed(() => [...fleet.rows.value].sort((a, b) => b.totalTokens - a.totalTokens).slice(0, 6))

const cachedTokens = computed(() => fleet.rows.value.reduce((sum, row) => sum + row.cachedTokens, 0))
const promptTokens = computed(() => fleet.rows.value.reduce((sum, row) => sum + row.promptTokens, 0))
const completionTokens = computed(() => fleet.rows.value.reduce((sum, row) => sum + row.completionTokens, 0))
const maxDurationMs = computed(() => Math.max(0, ...fleet.rows.value.map((row) => row.avgDurationMs)))

/** 日均运行次数：按窗口天数折算。 */
const avgRunsPerDay = computed(() => {
  const days = Number.parseInt(fleet.period.value, 10) || 7
  return Math.round(fleet.stats.value.total / days)
})

/** 实例未配置模型单价：只显示 token，不显示金额。 */
const pricePerMillion = ref<number | null>(null)

const versionMismatch = computed(() => (capabilities.value?.protocolVersion ?? 0) > 0 && capabilities.value?.protocolVersion !== 4)
const engineUnavailable = computed(() => capabilities.value?.acpReady === false)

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
    modules.value = moduleList
    modelOptions.value = modelResult.models.map((item) => item.name)
    if (!modelResult.default_model) return
    if (!modelOptions.value.includes(modelResult.default_model)) {
      modelOptions.value = [modelResult.default_model, ...modelOptions.value]
    }
  } catch {
    modules.value = []
    modelOptions.value = []
  }
  try {
    const caps = await api.agentThreads.capabilities(projectId)
    capabilities.value = capabilityFlags(caps)
  } catch {
    capabilities.value = { protocolVersion: 0, acpReady: false, llmConfigured: false, runtime: '' }
  }
}

function openBuilder(row: FleetAgentRow): void {
  builderTarget.value = row
    ? toAgentView({
        id: row.agentId,
        name: row.name,
        module: row.module,
        description: row.description,
        identity_mode: row.identityMode,
        framework: row.framework,
        enabled: row.enabled
      })
    : null
  builderOpen.value = true
}

function onAgentSaved(): void {
  toast.success(t('pages.agentFleet.agentSaved'))
  void reload()
}

/** 一键运行：先收集任务描述，再发起 run。 */
function openLaunch(row: FleetAgentRow): void {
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
  void router.push(`/console/threads/${lastThreadId.value}`)
}

function openWorkspace(): void {
  void router.push('/console/threads')
}

watch(
  () => project.id,
  () => {
    lastThreadId.value = localStorage.getItem(LAST_THREAD_KEY) || ''
    void reload()
  },
  { immediate: true }
)

onMounted(() => {
  fleet.startPolling()
})
</script>
