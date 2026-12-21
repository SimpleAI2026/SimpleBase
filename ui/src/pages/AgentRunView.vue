<template>
  <ProjectScope>
    <PageContainer :subtitle="t('pages.agentRuns.subtitle')">
      <div class="flex flex-col gap-4">
        <!-- 版本不匹配 / 引擎不可用 / 状态未知（可重试） -->
        <AgentCapabilityNotice
          :version-mismatch="capsState.versionMismatch.value"
          :unavailable="capsState.engineUnavailable.value"
          :unknown="capsState.state.value.kind === 'unknown'"
          :detail="capsState.caps.value?.acpDetail"
          :pending="capsState.pending.value"
          @reload="capsState.reload"
        />

        <!-- 窄屏：左栏收起为摘要条；右栏走 Sheet。 -->
        <button
          v-if="navCollapsed && !isDesktop"
          type="button"
          class="flex min-h-11 items-center gap-2 rounded-xl border bg-card px-3 text-left text-sm"
          data-nav-expand
          :aria-label="t('layout.openNavigation')"
          @click="navCollapsed = false"
        >
          <PanelLeftIcon class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <span class="min-w-0 flex-1 truncate">{{ headerTitle }}</span>
          <ChevronDownIcon class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        </button>

        <div class="grid grid-cols-1 items-stretch gap-4 md:grid-cols-[220px_minmax(0,1fr)] xl:grid-cols-[220px_minmax(0,1fr)_280px]">
          <!-- 左栏：会话与协作群 -->
          <Card
            v-show="!navCollapsed || isDesktop"
            size="sm"
            class="flex min-w-0 flex-col gap-3 p-3"
            data-workspace-nav
          >
            <div class="flex flex-col gap-2">
              <p class="text-xs font-medium text-muted-foreground">{{ t('components.agentRun.railThreads') }}</p>
              <ul class="flex flex-col gap-1">
                <li v-for="item in threads" :key="item.id">
                  <button
                    type="button"
                    class="w-full truncate rounded-md px-2 py-1 text-left text-sm hover:bg-accent"
                    :class="item.id === threadId ? 'bg-accent' : ''"
                    :data-thread-id="item.id"
                    @click="openThread(item.id)"
                  >
                    {{ item.title || item.id }}
                  </button>
                </li>
              </ul>
              <p v-if="!threads.length" class="text-xs text-muted-foreground">{{ t('common.emptyDescription') }}</p>
            </div>
            <Button variant="ghost" size="sm" class="w-full" data-runview-collab @click="openWorkspace">
              <UsersIcon data-icon="inline-start" />
              {{ t('pages.agentFleet.enterCollab') }}
            </Button>
          </Card>

          <!-- 中栏：运行线程 -->
          <Card
            class="flex min-h-[420px] min-w-0 flex-col sm:min-h-[520px]"
            :class="navCollapsed && !isDesktop ? 'max-md:h-[calc(100svh-var(--header-height)-var(--page-pad)-var(--page-pad)-3.75rem)]' : 'h-[calc(100svh-var(--header-height)-var(--page-pad)-var(--page-pad))]'"
          >
            <CardHeader class="border-b">
              <CardTitle class="flex w-full flex-wrap items-center gap-2 text-sm">
                <span class="min-w-0 truncate">{{ headerTitle }}</span>
                <Badge v-if="runView" variant="outline" class="shrink-0 text-xs">{{ runView.model || 'codex-acp' }}</Badge>
                <Badge v-if="runView" variant="secondary" class="shrink-0 text-xs">{{ runView.status }}</Badge>
                <Button
                  v-if="!isDesktop"
                  variant="ghost"
                  size="sm"
                  class="ms-auto"
                  data-runview-open-rail
                  @click="railOpen = true"
                >
                  <PanelRightIcon data-icon="inline-start" />
                  {{ t('components.agentRun.railToggle') }}
                </Button>
              </CardTitle>
            </CardHeader>
            <CardContent class="flex min-h-0 min-w-0 flex-1 flex-col gap-2 p-4">
              <SbAsyncRegion
                class="flex min-h-0 flex-1 flex-col overflow-hidden"
                block="lines"
                :state="state"
                :empty-title="t('common.emptyTitle')"
                @retry="load"
              >
                <ConversationView
                  :messages="messages"
                  :history-loading="state.pending.value"
                  :reset-key="`${runId}:${threadId}`"
                  :agent-names="agentNames"
                />
              </SbAsyncRegion>
            </CardContent>
          </Card>

          <!-- 右栏：运行检查（宽屏内联，窄屏走 Sheet） -->
          <Card v-if="isDesktop" size="sm" class="min-w-0 overflow-y-auto">
            <AgentRunRail
              :run="runView"
              :agent="agentView"
              :capabilities="capabilities"
              :warnings="warnings"
              :history="history"
              :thread-id="threadId"
              :initiator-name="initiatorName"
            />
          </Card>
        </div>
      </div>

      <!-- 窄屏右栏抽屉 -->
      <Sheet :open="railOpen" @update:open="railOpen = $event">
        <SheetContent side="right" class="w-80 p-0" data-runview-rail-sheet>
          <SheetHeader>
            <SheetTitle>{{ t('components.agentRun.railTitle') }}</SheetTitle>
            <SheetDescription class="sr-only">{{ t('components.agentRun.railTitle') }}</SheetDescription>
          </SheetHeader>
          <AgentRunRail
            :run="runView"
            :agent="agentView"
            :capabilities="capabilities"
            :warnings="warnings"
            :history="history"
            :thread-id="threadId"
            :initiator-name="initiatorName"
          />
        </SheetContent>
      </Sheet>
    </PageContainer>
  </ProjectScope>
</template>

<script setup lang="ts">
/**
 * AgentRunView：单 run 三栏观测（design §9.4）。
 *
 * 左栏是该助手的会话列表（点进去是三栏工作台），中栏是本次运行的会话内容，
 * 右栏是运行内省（耗时 / 用量 / 来源 / 模型 / 护栏 / 关联历史）。
 * /console/threads/:threadID 复用同一壳（不带 runID 时取会话最近一次运行）。
 */
import { computed, onMounted, ref, watch } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { ChevronDownIcon, PanelLeftIcon, PanelRightIcon, UsersIcon } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import PageContainer from '@/components/PageContainer.vue'
import ProjectScope from '@/components/ProjectScope.vue'
import ConversationView from '@/components/agent/ConversationView.vue'
import AgentRunRail from '@/components/agent/run/AgentRunRail.vue'
import AgentCapabilityNotice from '@/components/agent/AgentCapabilityNotice.vue'
import { useAgentCapabilities } from '@/composables/useAgentCapabilities'
import { useLoadState } from '@/composables/useLoadState'
import { api } from '@/services/api'
import type { AgentMessage, AgentThread, ChatMsg, CloudAgent } from '@/services/types'
import { i18n, type LocaleCode } from '@/locales'
import { agentDisplayName } from '@/utils/agent-names'
import { toAgentView, toGuardrailWarning, toRunView, type AgentView, type GuardrailWarning, type RunView } from '@/components/agent/agent-view'
import { useProjectStore } from '@/stores/project'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const project = useProjectStore()

const agentId = computed(() => String(route.params.agentID ?? route.params.agentId ?? ''))
const runId = computed(() => String(route.params.runID ?? route.params.runId ?? ''))
const routeThreadId = computed(() => String(route.params.threadID ?? route.params.threadId ?? ''))

const isDesktop = useMediaQuery('(min-width: 768px)')
const navCollapsed = ref(false)
const railOpen = ref(false)

const state = useLoadState({ fallback: 'components.agentRun.loadFailed' })
const threads = ref<AgentThread[]>([])
const messages = ref<ChatMsg[]>([])
const runDetail = ref<{ run: RunView; threadId: string; threadTitle: string } | null>(null)
const capsState = useAgentCapabilities({ projectId: () => project.id })
const capabilities = capsState.caps
const history = ref<RunView[]>([])

const runView = computed<RunView | null>(() => runDetail.value?.run ?? null)
const threadId = computed(() => runDetail.value?.threadId || routeThreadId.value)
const headerTitle = computed(() => runDetail.value?.threadTitle || runView.value?.title || runId.value || '-')
const agentView = computed<AgentView | null>(() => (agentId.value ? toAgentView({ id: agentId.value }) : null))
const initiatorName = computed(() => runView.value?.initiatorId || '')

const rawMessages = ref<unknown[]>([])
const rawAgents = ref<CloudAgent[]>([])

/** 护栏告警：从消息上读（guardrail_kind / guardrail_count / guardrail_tool）。 */
const warnings = computed<GuardrailWarning[]>(() => {
  const list: GuardrailWarning[] = []
  for (const message of rawMessages.value) {
    const warning = toGuardrailWarning(message)
    if (warning) list.push(warning)
  }
  return list
})

const agentNames = computed<Record<string, string>>(() => {
  const locale = i18n.global.locale.value as LocaleCode
  return Object.fromEntries(rawAgents.value.map((agent) => [agent.id, agentDisplayName(agent, locale)]))
})

/** 服务端消息 → 对话气泡。 */
function toChatMsg(message: AgentMessage): ChatMsg {
  const role: ChatMsg['role'] = message.role === 'user' ? 'user' : message.role === 'tool' ? 'tool' : 'assistant'
  return {
    id: message.id,
    role,
    content: message.content,
    toolCalls: message.tool_calls,
    agentId: message.agent_id,
    error: message.error_message,
    errorCode: message.error_code
  }
}

async function load(): Promise<void> {
  const projectId = project.id
  const id = runId.value
  if (!projectId) return
  await state.run(async () => {
    let detail = null
    if (id) {
      const data = await api.agents.run(projectId, id)
      const run = toRunView(data.run)
      detail = {
        run,
        threadId: data.thread?.id ?? run.threadId,
        threadTitle: data.thread?.title ?? run.title
      }
    }
    runDetail.value = detail
    rawMessages.value = []
    messages.value = []
    if (detail?.threadId) {
      const list = await api.agentThreads.messages(projectId, detail.threadId)
      rawMessages.value = list
      messages.value = list.map(toChatMsg)
    }
    return true
  })
}

async function loadAuxiliary(): Promise<void> {
  const projectId = project.id
  if (!projectId) return
  await capsState.reload()
  if (!agentId.value) return
  try {
    threads.value = await api.agentThreads.list(projectId, agentId.value)
  } catch {
    threads.value = []
  }
  try {
    rawAgents.value = await api.agents.list(projectId)
  } catch {
    rawAgents.value = []
  }
}

function openThread(id: string): void {
  if (!id) return
  void router.push({ name: 'agent-threads', query: { thread: id } })
}

function openWorkspace(): void {
  void router.push('/console/threads')
}

watch(
  () => [project.id, agentId.value, runId.value],
  () => {
    if (!project.id) return
    capsState.reset()
    void load()
    void loadAuxiliary()
  },
  { immediate: true }
)

onMounted(() => {
  if (!isDesktop.value) navCollapsed.value = true
})
</script>
