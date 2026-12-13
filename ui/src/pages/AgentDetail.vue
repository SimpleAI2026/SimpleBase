<template>
  <ProjectScope>
    <PageContainer :subtitle="t('pages.agentDetail.subtitle')">
      <div class="flex flex-col gap-6">
        <!-- 头部：返回 + 助手身份 + 动作 -->
        <div class="flex flex-col gap-3">
          <Button variant="ghost" size="sm" class="self-start" data-detail-back @click="backToFleet">
            <ArrowLeftIcon data-icon="inline-start" />
            {{ t('pages.agentDetail.backToFleet') }}
          </Button>
          <div class="flex flex-wrap items-center gap-3">
            <h2 class="flex min-w-0 items-center gap-2 text-lg font-semibold">
              <component :is="iconForAgentModule(agentView.module)" class="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
              <span class="min-w-0 truncate">{{ agentView.name || agentId }}</span>
            </h2>
            <Badge variant="outline" class="text-xs">{{ agentView.framework || 'codex-acp' }}</Badge>
            <Badge variant="secondary" class="text-xs">
              {{ agentView.identityMode === 'autonomous' ? t('pages.agentFleet.identityAutonomous') : t('pages.agentFleet.identityDelegated') }}
            </Badge>
            <div class="ms-auto flex flex-wrap items-center gap-2">
              <Button variant="outline" size="sm" data-detail-configure @click="builderOpen = true">
                <SettingsIcon data-icon="inline-start" />
                {{ t('pages.agentDetail.configure') }}
              </Button>
              <Button size="sm" data-detail-run @click="openLaunch">
                <PlayIcon data-icon="inline-start" />
                {{ t('pages.agentDetail.run') }}
              </Button>
            </div>
          </div>
          <p class="text-sm text-muted-foreground">
            {{ agentView.description || t('pages.agentDetail.noDescription') }}
            <span v-if="modelName"> · {{ t('pages.agentDetail.modelLabel') }}: {{ modelName }}</span>
          </p>
        </div>

        <!-- 引擎不可用 / 版本不匹配 -->
        <p
          v-if="detail.versionMismatch.value"
          class="rounded-xl border border-destructive/40 bg-destructive/5 p-3 text-sm text-destructive"
          data-detail-version-mismatch
        >
          {{ t('components.agentRun.versionMismatch') }}
        </p>
        <p
          v-else-if="detail.engineUnavailable.value"
          class="rounded-xl border border-warning/40 bg-warning/5 p-3 text-sm text-warning"
          data-detail-engine-unavailable
        >
          {{ t('components.agentRun.engineUnavailable') }}
        </p>

        <SbTabsPanel v-model="tab" :items="tabs">
          <template #overview>
            <AgentOverviewTab :overview="detail.overview.value" :recent="detail.runViews.value" />
          </template>
          <template #runs>
            <AgentRunsTab
              :runs="detail.runViews.value"
              :total="detail.runsTotal.value"
              :page="detail.runsPage.value"
              :page-size="detail.runsPageSize"
              :status="detail.runsStatus.value"
              :state="detail.runsState.value"
              @update:page="detail.runsPage.value = $event"
              @update:status="onRunsStatus"
              @reload="detail.loadRuns()"
            />
          </template>
          <template #triggers>
            <AgentTriggersTab :project-id="project.id" :agent-id="agentId" />
          </template>
          <template #guardrails>
            <div class="flex flex-col gap-6">
              <AgentGuardrailsForm
                :identity-mode="agentView.identityMode"
                :guardrails="agentView.guardrails"
                :saving="detail.saving.value"
                :disabled="detail.engineUnavailable.value"
                :error="saveError"
                @save="saveGuardrails"
              />
              <Card size="sm">
                <CardHeader class="border-b">
                  <CardTitle class="text-sm">{{ t('pages.agentDetail.mcpTitle') }}</CardTitle>
                  <CardDescription class="text-xs">{{ t('pages.agentDetail.mcpDesc') }}</CardDescription>
                </CardHeader>
                <CardContent class="pt-4">
                  <AgentMcpToolTree :servers="mcpServers" :builtin="mcpBuiltin" />
                </CardContent>
              </Card>
            </div>
          </template>
        </SbTabsPanel>

        <AgentBuilderModal
          v-model:open="builderOpen"
          :project-id="project.id"
          :modules="modules"
          :models="modelOptions"
          :agent="agentView"
          @saved="onAgentSaved"
        />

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
              <Button size="sm" :disabled="launching" data-detail-launch-confirm @click="launch">
                <Spinner v-if="launching" data-icon="inline-start" />
                {{ t('pages.agentFleet.launchConfirm') }}
              </Button>
            </div>
          </div>
        </SbModal>
      </div>
    </PageContainer>
  </ProjectScope>
</template>

<script setup lang="ts">
/**
 * AgentDetail：单助手详情（design §9.3）。
 *
 * 四个页签：概览 / 运行记录 / 触发与定时 / 权限与护栏。
 * 护栏与身份模式保存走 PATCH（updateAgentIdentityAndGuardrails）。
 */
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import { ArrowLeftIcon, PlayIcon, SettingsIcon } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import SbTabsPanel from '@/components/SbTabsPanel.vue'
import PageContainer from '@/components/PageContainer.vue'
import ProjectScope from '@/components/ProjectScope.vue'
import SbModal from '@/components/modal/SbModal.vue'
import AgentOverviewTab from '@/components/agent/detail/AgentOverviewTab.vue'
import AgentRunsTab from '@/components/agent/detail/AgentRunsTab.vue'
import AgentTriggersTab from '@/components/agent/detail/AgentTriggersTab.vue'
import AgentGuardrailsForm from '@/components/agent/detail/AgentGuardrailsForm.vue'
import AgentMcpToolTree from '@/components/agent/detail/AgentMcpToolTree.vue'
import AgentBuilderModal from '@/components/agent/fleet/AgentBuilderModal.vue'
import { iconForAgentModule } from '@/components/nav-icons'
import { useAgentDetail } from '@/composables/useAgentDetail'
import { toAgentView } from '@/components/agent/agent-view'
import { api } from '@/services/api'
import type { AgentGuardrails, AgentIdentityMode, McpBuiltinServer, McpServer } from '@/services/types/agent'
import { errorMessage } from '@/utils/format'
import { useProjectStore } from '@/stores/project'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const project = useProjectStore()

/** 路由参数：设计稿用 :agentID，兼容 :agentId。 */
const agentId = computed(() => String(route.params.agentID ?? route.params.agentId ?? ''))

const detail = useAgentDetail({ projectId: () => project.id, agentId: () => agentId.value })

const tab = ref('overview')
const modules = ref<Awaited<ReturnType<typeof api.agents.modules>>>([])
const modelOptions = ref<string[]>([])
const mcpServers = ref<McpServer[]>([])
const mcpBuiltin = ref<McpBuiltinServer[]>([])
const builderOpen = ref(false)
const launchOpen = ref(false)
const launchContent = ref('')
const launching = ref(false)
const launchError = ref('')
const saveError = ref('')

const tabs = computed(() => [
  { value: 'overview', label: t('pages.agentDetail.tabOverview') },
  { value: 'runs', label: t('pages.agentDetail.tabRuns') },
  { value: 'triggers', label: t('pages.agentDetail.tabTriggers') },
  { value: 'guardrails', label: t('pages.agentDetail.tabGuardrails') }
])

const agentView = computed(() => toAgentView(detail.agent.value))
const modelName = computed(() => detail.overview.value?.models?.[0]?.model ?? '')

async function loadAuxiliary(): Promise<void> {
  const projectId = project.id
  if (!projectId) return
  try {
    const [moduleList, modelResult, mcp] = await Promise.all([
      api.agents.modules(projectId),
      api.agents.models(projectId),
      api.mcpServers.list(projectId)
    ])
    modules.value = moduleList
    modelOptions.value = modelResult.models.map((item) => item.name)
    if (modelResult.default_model && !modelOptions.value.includes(modelResult.default_model)) {
      modelOptions.value = [modelResult.default_model, ...modelOptions.value]
    }
    mcpServers.value = mcp.servers
    mcpBuiltin.value = mcp.builtin
  } catch {
    modules.value = []
    modelOptions.value = []
    mcpServers.value = []
    mcpBuiltin.value = []
  }
}

function backToFleet(): void {
  void router.push('/console/agents')
}

function onRunsStatus(value: string): void {
  detail.runsStatus.value = value
  detail.runsPage.value = 1
  void detail.loadRuns()
}

async function saveGuardrails(payload: {
  identityMode: AgentIdentityMode
  guardrails: AgentGuardrails
}): Promise<void> {
  saveError.value = ''
  try {
    await detail.saveIdentityAndGuardrails({
      identityMode: payload.identityMode,
      guardrails: payload.guardrails
    })
    toast.success(t('pages.agentDetail.guardrailsSaved'))
  } catch (e) {
    saveError.value = errorMessage(e, t('pages.agentDetail.guardrailsSaveFailed'))
  }
}

function onAgentSaved(): void {
  toast.success(t('pages.agentFleet.agentSaved'))
  void detail.loadOverview()
}

function openLaunch(): void {
  launchContent.value = ''
  launchError.value = ''
  launchOpen.value = true
}

async function launch(): Promise<void> {
  const content = launchContent.value.trim()
  if (!content) {
    launchError.value = t('pages.agentFleet.launchRequired')
    return
  }
  launching.value = true
  launchError.value = ''
  try {
    const result = await api.agents.startRun(project.id, agentId.value, { content, stream: false })
    launchOpen.value = false
    await router.push(`/console/agents/${agentId.value}/runs/${result.run.id}`)
  } catch (e) {
    launchError.value = errorMessage(e, t('pages.agentFleet.launchFailed'))
  } finally {
    launching.value = false
  }
}

watch(
  () => [project.id, agentId.value],
  () => {
    if (!project.id || !agentId.value) return
    void detail.loadAll()
    void loadAuxiliary()
  },
  { immediate: true }
)
</script>
