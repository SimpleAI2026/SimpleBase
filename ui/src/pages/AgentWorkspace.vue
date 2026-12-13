<!-- 文件说明：AgentWorkspace.vue — 会话与协作群的三栏工作台（/console/threads）。
     门户（AgentFleet）、详情（AgentDetail）与运行观测（AgentRunView）已独立成页，
     这里只保留会话列表 + 对话流 + 协作轮次的主体。
     ACP 运行时要求前后端协议一致（v4）：版本不匹配或引擎不可用时禁用发送。 -->
<template>
  <ProjectScope>
    <PageContainer>
      <!-- 版本不匹配 / 引擎不可用：明确提示并禁用发送，不显示虚假进度。 -->
      <p
        v-if="versionMismatch"
        class="mb-4 rounded-xl border border-destructive/40 bg-destructive/5 p-3 text-sm text-destructive"
        data-workspace-version-mismatch
      >
        {{ t('components.agentRun.versionMismatch') }}
      </p>
      <p
        v-else-if="engineUnavailable"
        class="mb-4 rounded-xl border border-warning/40 bg-warning/5 p-3 text-sm text-warning"
        data-workspace-engine-unavailable
      >
        {{ t('components.agentRun.engineUnavailable') }}
      </p>
      <div class="grid grid-cols-1 items-stretch gap-4 md:grid-cols-[184px_minmax(0,1fr)] xl:grid-cols-[200px_minmax(0,1fr)]">
        <!-- 窄屏：选中会话/分区后导航收起为摘要条，对话区与输入框直达；宽屏始终展开（isDesktop 兜底）。 -->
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
        <!-- 左列：工作台导航（群列表 + 每群会话 + 群行 +）。 -->
        <AgentWorkspaceSidebar
          v-show="!navCollapsed || isDesktop"
          data-workspace-nav
          :tags="tags"
          :group-pages="ws.pages"
          :section="section"
          :thread-id="threadId"
          :running-thread-ids="runningThreadIds"
          :pending-by-group="pendingByGroup"
          :group-members="groupMembers"
          :pending="agentsPending"
          :error="agentsError"
          @select-section="onSelectSection"
          @select-thread="onSelectThread"
          @create-tag="tagEditor.openTag()"
          @create-thread="createThreadInGroup"
          @load-more="(id: string) => ws.loadMore(id)"
          @rename-thread="startRenameThread"
          @remove-thread="removeThread"
          @edit-tag="tagEditor.openTag"
          @archive-tag="tagEditor.archiveTag"
          @add-members="(id: string) => tagEditor.openMembers(id)"
          @create-member-agent="(id: string) => tagEditor.openMembers(id, 'create')"
          @reload="reloadAgents"
        />

        <!-- 右列：对话区（分区制）。
             高度 = 视口 - 顶栏 - 上下页面内边距（--page-pad 由 DefaultLayout 施加，
             这里必须引用同一个变量，不能写死数值）。
             窄屏导航收起为摘要条时，再扣除摘要条与网格间距（min-h-11 + gap-4 = 3.75rem），
             否则输入框会被推出视口。 -->
        <Card
          class="flex h-[calc(100svh-var(--header-height)-var(--page-pad)-var(--page-pad))] min-h-[420px] min-w-0 flex-col sm:min-h-[520px]"
          :class="navCollapsed && !isDesktop ? 'max-md:h-[calc(100svh-var(--header-height)-var(--page-pad)-var(--page-pad)-3.75rem)]' : ''"
        >
          <CardHeader class="border-b">
            <CardTitle class="flex w-full flex-wrap items-center gap-2 sm:gap-3">
              <span class="max-w-40 min-w-0 shrink truncate sm:max-w-56" data-section-title>{{ headerTitle }}</span>
              <Badge
                v-if="activeThreadAgent && activeThreadAgentName"
                variant="outline"
                class="shrink-0 text-xs"
                data-thread-agent-badge
              >{{ activeThreadAgentName }}</Badge>
              <!-- 群会话：群名 · N 位成员 + 成员头像叠放（最多 3 个）+ 进度摘要。 -->
              <span
                v-if="isCollaborativeThread && sectionAgents.length"
                class="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground"
                data-thread-group-badge
              >
                <span class="flex -space-x-1.5" aria-hidden="true">
                  <span
                    v-for="a in sectionAgents.slice(0, 3)"
                    :key="a.id"
                    class="flex size-5 items-center justify-center rounded-full border border-background bg-card text-foreground"
                    :data-group-avatar="a.id"
                  >
                    <component :is="iconForAgentModule(a.module)" class="size-3" />
                  </span>
                </span>
                <span>{{ t('components.agentWorkspace.groupMembers', { n: sectionAgents.length }) }}</span>
                <span v-if="collab.progress.value.total" data-group-progress>{{ collab.progress.value.done }}/{{ collab.progress.value.total }}</span>
              </span>
            </CardTitle>
          </CardHeader>
          <CardContent class="flex min-h-0 min-w-0 flex-1 flex-col gap-2 p-4">
            <!-- 分区无会话：标签总览（助手条 + 提示词 + 最近会话）。 -->
            <AgentTagOverview
              v-if="!threadId"
              :name="sectionDisplayName"
              :agents="sectionAgents"
              :prompts="activeTag?.prompts || []"
              :recent-threads="recentTagThreads"
              :running-agent-ids="runningAgentIds"
              :loading="agentsPending"
              @new-thread="resetThread"
              @mention-agent="mentionAgentFromTag"
              @pick-prompt="pickPrompt"
              @open-thread="selectThread"
            />
            <SbAsyncRegion
              v-else
              class="flex min-h-0 flex-1 flex-col overflow-hidden"
              block="lines"
              :state="threadRegionState"
              @retry="reloadThread"
            >
              <ConversationView
                :key="`${threadId}:${threadPending}`"
                :messages="chatMessages"
                :sending="sending"
                :confirmation="confirmation"
                :can-retry="canRetry"
                :can-continue="canContinue"
                :history-loading="threadPending && !threadHasData"
                :reset-key="`${threadId}:${threadPending && !threadHasData}`"
                :agent-names="agentNamesById"
                :plan-instructions="planInstructions"
                @retry="retryLast"
                @continue="continueLast"
                @confirm="conv.resolveConfirm(true)"
                @deny="conv.resolveConfirm(false)"
              >
                <template #empty>
                  <AgentWelcome
                    :agent-name="activeThreadAgentName"
                    :module="activeThreadAgentModule"
                    :collaborative="isCollaborativeThread"
                    :builtin-key="activeTag?.builtinKey"
                    :tag-name="sectionDisplayName"
                    :tag-prompts="activeTag?.prompts || []"
                    :thread-kind="activeThread?.thread_kind"
                    mode="thread-empty"
                    @pick="pickPrompt"
                    @open-data-browser="openDataBrowser"
                  />
                </template>
              </ConversationView>
            </SbAsyncRegion>
            <!-- 协作会话的行内工具确认卡：审批帧按 run + call 索引，逐条出现；此前只索引不渲染，
                 破坏性命令在群轮次里永远等不到人确认，超时后被当成「已取消」。 -->
            <AgentConfirmCard
              v-if="collabConfirmation"
              :key="collabConfirmation.callId"
              class="mt-1"
              :message="collabConfirmation.message"
              :argv="collabConfirmation.argv"
              data-collab-confirm
              @confirm="resolveCollabConfirmation(true)"
              @deny="resolveCollabConfirmation(false)"
            />
            <!-- 轮次失败 / 中断：给「继续本轮」——重置未完成任务并重新推进（已完成任务不动）。 -->
            <div
              v-if="turnResumable && !sending"
              class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground"
              data-turn-resumable
            >
              <span>{{ t('components.agentWorkspace.turnResumable') }}</span>
              <Button size="xs" variant="outline" data-resume-turn @click="resumeTurn">
                {{ t('components.agentWorkspace.continueTurn') }}
              </Button>
            </div>
            <!-- v3：Plan 卡（目标 / 步骤 / 分工 / 进度）与人工待办卡。 -->
            <div v-if="activeTurnTasks.length" class="flex flex-col gap-2">
              <AgentPlanCard
                :plan="collab.turn.value?.plan ?? null"
                :tasks="activeTurnTasks"
                :names="agentNamesById"
                @retry-task="collab.retryTask"
              />
              <AgentHumanTaskCard
                v-for="task in humanTasksInTurn"
                :key="task.id"
                :task="task"
                :busy="collab.running.value"
                @reply="replyHumanTask"
              />
            </div>
            <!-- 固定助手会话：plan 帧叠加出的当前计划（没有任务，进度取计划自身百分比）。 -->
            <AgentPlanCard
              v-else-if="!isCollaborativeThread && directPlan"
              :plan="directPlan"
              :names="agentNamesById"
              data-thread-plan-card
            />
            <div class="flex min-h-4 flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
              <p v-if="statusText" role="status" class="truncate">{{ statusText }}</p>
              <p v-else class="min-w-0 truncate">{{ toolsHint }}</p>
              <router-link v-if="activeAgentHasSandboxTools" :to="{ name: 'sandboxes' }" class="shrink-0 text-primary hover:underline">{{ t('pages.agents.viewInSandbox') }}</router-link>
            </div>
            <!-- 标签分区底部助手条。 -->
            <AgentRosterBar
              v-if="sectionAgents.length"
              :agents="sectionAgents"
              :running-agent-ids="runningAgentIds"
              @mention-agent="mentionAgentFromTag"
            />
            <AgentComposer
              ref="composer"
              v-model="draft"
              :sending="sending"
              :disabled="!threadId || !!capabilityBlock"
              :placeholder="composerPlaceholder"
              :mention-agents="mentionAgents"
              :plan-hint="planHint"
              :planning="collab.planning.value"
              @send="onSend"
              @stop="onStop"
            />
          </CardContent>
        </Card>
      </div>

      <!-- v3：整轮 Plan 确认；与 AgentConfirmCard 的单次工具确认分离。 -->
      <PlanConfirmDialog
        :open="!!collab.pendingPlan.value"
        :plan="collab.pendingPlan.value?.decision ?? null"
        :names="agentNamesById"
        :busy="collab.confirmingPlan.value"
        @submit="collab.confirmPlan"
      />

      <!-- 提示词替换已有草稿前的确认（CB-FE-13：统一 ConfirmAction，不用 window.confirm）。 -->
      <ConfirmAction
        controlled
        :open="replaceDraftOpen"
        :title="t('components.agentWorkspace.replaceDraftConfirm')"
        @confirm="applyPickPrompt"
        @cancel="closeReplaceDraft"
        @update:open="setReplaceDraftOpen"
      />

      <!-- 标签编辑弹窗。 -->
      <AgentTagModal
        :open="tagEditor.tagModal.value.open"
        :tag="tagEditor.editingTag.value"
        :agents="agentOptionsForTag"
        :saving="tagEditor.tagModal.value.saving"
        :conflicted="tagEditor.tagModal.value.conflicted"
        @update:open="(v: boolean) => (tagEditor.tagModal.value.open = v)"
        @save="tagEditor.saveTag"
        @reload="tagEditor.reloadTag"
      />

      <!-- 群成员弹窗：加入已有 / 新建助手并加入。 -->
      <AgentGroupMembersModal
        :open="tagEditor.membersModal.value.open"
        :group-name="membersGroupName"
        :agents="mentionAgents"
        :member-ids="tagEditor.membersGroup.value?.agentIds || []"
        :modules="modules"
        :initial-mode="tagEditor.membersMode.value"
        :saving="tagEditor.membersModal.value.saving"
        :conflicted="tagEditor.membersModal.value.conflicted"
        @update:open="(v: boolean) => (tagEditor.membersModal.value.open = v)"
        @save="tagEditor.saveMembers"
        @reload="tagEditor.reloadMembers"
      />

      <ThreadRenameModal
        v-model:open="renameOpen"
        v-model="renameValue"
        :saving="renaming"
        @submit="submitRenameThread"
      />
    </PageContainer>
  </ProjectScope>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { ChevronDownIcon, PanelLeftIcon } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { useRoute, useRouter } from 'vue-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import PageContainer from '@/components/PageContainer.vue'
import ProjectScope from '@/components/ProjectScope.vue'
import ThreadRenameModal from '@/components/agent/ThreadRenameModal.vue'
import AgentWelcome from '@/components/agent/AgentWelcome.vue'
import AgentTagModal from '@/components/agent/AgentTagModal.vue'
import AgentGroupMembersModal from '@/components/agent/AgentGroupMembersModal.vue'
import AgentWorkspaceSidebar from '@/components/agent/AgentWorkspaceSidebar.vue'
import AgentTagOverview from '@/components/agent/AgentTagOverview.vue'
import AgentRosterBar from '@/components/agent/AgentRosterBar.vue'
import ConversationView from '@/components/agent/ConversationView.vue'
import AgentPlanCard from '@/components/agent/AgentPlanCard.vue'
import AgentConfirmCard from '@/components/agent/AgentConfirmCard.vue'
import ConfirmAction from '@/components/ConfirmAction.vue'
import { iconForAgentModule } from '@/components/nav-icons'
import PlanConfirmDialog from '@/components/agent/PlanConfirmDialog.vue'
import AgentHumanTaskCard from '@/components/agent/AgentHumanTaskCard.vue'
import AgentComposer from '@/components/agent/AgentComposer.vue'
import { useLoadState } from '@/composables/useLoadState'
import { useAgentRunLayer } from '@/composables/useAgentRunLayer'
import { useAgentWorkspace } from '@/composables/useAgentWorkspace'
import { useHumanTasks } from '@/composables/useHumanTasks'
import { useAgentDirectory } from '@/composables/useAgentDirectory'
import { useAgentSender } from '@/composables/useAgentSender'
import { useWorkspaceView, tagDisplayName } from '@/composables/useWorkspaceView'
import { useThreadCapabilities, useRenameThread } from '@/composables/useThreadCapabilities'
import { useThreadNavigation } from '@/composables/useThreadNavigation'
import { useAgentTagEditor } from '@/composables/useAgentTagEditor'
import { useQueryPatch } from '@/composables/useQueryPatch'
import { useStarterThread } from '@/composables/useStarterThread'
import { api } from '@/services/api'
import type { AgentThread, ChatMsg, MentionAgentLike } from '@/services/types'
import { useAuthStore } from '@/stores/auth'
import { useProjectStore } from '@/stores/project'
import { errorMessage } from '@/utils/format'
import { capabilityFlags, type CapabilityFlags } from '@/components/agent/agent-view'

/** 上次会话的本地记忆键（门户的「继续上次会话」读它）。 */
const LAST_THREAD_KEY = 'lastThreadId'

const project = useProjectStore()
const route = useRoute()
const { t } = useI18n()
const router = useRouter()
const authStore = useAuthStore()
const replaceQuery = useQueryPatch(router)

const threadLoad = useLoadState({ fallback: 'pages.agents.loadThreadFailed' })
const { pending: threadPending, hasData: threadHasData, settle: settleThread } = threadLoad
/** 会话区的空态交给 ConversationView 的 empty 插槽，所以这里恒不显示 SbAsyncRegion 的空态。 */
const threadRegionState = { ...threadLoad, showEmpty: false }

/** 助手目录：助手 / 模块 / 模型候选与按当前语言解析的显示名。 */
const directory = useAgentDirectory({ projectId: () => project.id })
const { agents, modules, modelOptions, rawAgentById, displayedAgents, displayedAgentById, agentNamesById, loadAgents, loadModules } = directory
const { pending: agentsPending, error: agentsError } = directory

const chatMessages = ref<ChatMsg[]>([])
const draft = ref('')
/** 当前标签 ID，默认是包含全部助手的 #通用。 */
const section = ref('general')
/** 当前会话（分区制后由选中线程直接持有）。 */
const threadId = ref('')
/** 窄屏导航折叠：宽屏由 isDesktop 兜底始终展开；深链带会话时窄屏默认收起。 */
const isDesktop = useMediaQuery('(min-width: 768px)')
const navCollapsed = ref(false)
watch(threadId, (id) => {
  if (id && !isDesktop.value) navCollapsed.value = true
  if (id) localStorage.setItem(LAST_THREAD_KEY, id)
}, { immediate: true })
const protocolVersion = ref(0)
/** 运行时能力（ACP 探活 / 模型凭据 / 协议版本）。 */
const capabilities = ref<CapabilityFlags | null>(null)

/** 每个群（含当前群）的会话分页：会话列表的唯一数据源；`tags` 是全部标签（预置 + 自定义）。 */
const ws = useAgentWorkspace({ projectId: () => project.id })
const { tags } = ws
const sectionThreads = computed<AgentThread[]>({
  get: () => ws.pageOf(section.value).threads,
  set: (v) => { ws.pageOf(section.value).threads = v }
})
const sectionCursor = computed<string>({
  get: () => ws.pageOf(section.value).cursor,
  set: (v) => {
    const page = ws.pageOf(section.value)
    page.cursor = v
    page.hasMore = Boolean(v)
  }
})

const composer = ref<{ focus?: () => void; insertMention?: (a: MentionAgentLike) => void } | null>(null)

/** 我的待办：群行角标与人工任务卡。 */
const { pendingByGroup, loadHumanTasks } = useHumanTasks({ projectId: () => project.id, ws })

/** 运行层：单助手 run + 协作轮次 + 「正在回复」指示（conv 与 collab 按会话类型二选一）。 */
const { conv, collab, sending, activeRuns, refreshActiveRuns, runningAgentIds, runningThreadIds } = useAgentRunLayer({
  projectId: () => project.id,
  threadId,
  chatMessages,
  onTurnEnd: () => {
    refreshThreadsForAgent()
    void loadHumanTasks()
  },
  // 轮次结束后以落库消息刷新当前会话：正文与工具卡的最终形态以服务端为准。
  reloadThread: () => reloadThreadMessages(),
  onTick: () => loadHumanTasks()
})
const { confirmation, statusText, failedRunId } = conv

/** 协作会话当前待确认的工具调用（一次渲染一张，按到达顺序）。 */
const collabConfirmation = computed(() => (isCollaborativeThread.value ? collab.confirmationList.value[0] ?? null : null))

async function resolveCollabConfirmation(approve: boolean): Promise<void> {
  const pending = collabConfirmation.value
  if (!pending) return
  try {
    await collab.resolveConfirmation(pending, approve)
  } catch (e) {
    toast.error(errorMessage(e, t('pages.agents.confirmFailed')))
  }
}

/** 轮次失败或中断：可以「继续本轮」（重置未完成任务并重新推进）。 */
const turnResumable = computed(() => {
  const status = collab.turn.value?.status
  return isCollaborativeThread.value && (status === 'failed' || status === 'interrupted')
})

/** 继续本轮：重置失败 / 中断的未完成任务，已完成任务保留结果。 */
async function resumeTurn(): Promise<void> {
  const turn = collab.turn.value
  if (!turn) return
  await collab.resume(turn.id)
}

/** 固定助手会话的 Plan 快照：决策来自 plan 帧叠加或历史重放，没有整轮确认状态。 */
const directPlan = computed(() => (conv.plan.value
  ? { version: 0, decision: conv.plan.value, confirmState: '', replans: 0 }
  : null))

/** 只读衍生视图：当前群 / 会话 / 页头 / 助手条 / @ 候选。 */
const view = useWorkspaceView({
  tags,
  section,
  threadId,
  sectionThreads,
  displayedAgents,
  displayedAgentById,
  rawAgentById,
  hasUser: () => !!authStore.user
})
const { activeTag, activeThread, sectionDisplayName, headerTitle, sectionAgents, recentTagThreads, mentionAgents } = view

/** 当前会话固定助手（分区制：线程绑定，不再由左栏选择）。 */
const activeThreadAgent = computed(() => rawAgentById.value.get(activeThread.value?.agent_id || ''))
const activeAgent = computed(() => displayedAgentById.value.get(activeThread.value?.agent_id || ''))
const activeThreadAgentName = computed(() => activeAgent.value?.name ?? '')
const activeThreadAgentModule = computed(() => activeThreadAgent.value?.module)

/** 会话能力：协作判定、轮次任务、助手能力提示。 */
const {
  isCollaborativeThread,
  activeTurnTasks,
  humanTasksInTurn,
  activeAgentHasSandboxTools,
  activeCapabilityError,
  toolsHint
} = useThreadCapabilities({ activeThread, activeThreadAgent, activeThreadAgentName, modules, protocolVersion, collabTasks: collab.tasks })

/** 前后端协议版本必须一致（当前 SSE v4）：不一致时明确报错，不做降级。 */
const versionMismatch = computed(() => {
  const caps = capabilities.value
  return !!caps && caps.protocolVersion > 0 && caps.protocolVersion !== 4
})

/** ACP 引擎不可用（探活失败）。 */
const engineUnavailable = computed(() => capabilities.value?.acpReady === false)

/** 发送阻断原因：能力缺失 / 版本不匹配 / 引擎不可用。 */
const capabilityBlock = computed(() => {
  if (activeCapabilityError.value) return activeCapabilityError.value
  if (versionMismatch.value) return t('components.agentRun.versionMismatch')
  if (engineUnavailable.value) return t('components.agentRun.engineUnavailable')
  return ''
})

/** 会话导航：切分区 / 选会话 / 新建 / 删除 / 加载消息并续接后台 run。 */
const nav = useThreadNavigation({
  projectId: () => project.id,
  tags,
  section,
  threadId,
  chatMessages,
  sectionThreads,
  sectionCursor,
  sending,
  ws,
  conv,
  collab,
  isCollaborative: () => isCollaborativeThread.value,
  load: threadLoad,
  queryThread: () => route.query.thread,
  replaceQuery,
  moduleOf: (agentId) => rawAgentById.value.get(agentId)?.module,
  stop: () => onStop()
})
const {
  detachRun,
  loadThreadMessages,
  reloadThreadMessages,
  selectThread,
  selectSection,
  loadSectionThreads,
  loadMoreSectionThreads,
  reloadThread,
  resetThread,
  renameThread,
  removeThread,
  createThreadInGroup,
  selectThreadInGroup
} = nav
function refreshThreadsForAgent() {
  nav.refreshThreads()
}

/** 窄屏选择分区后同样收起导航，分区总览直达；宽屏保持展开。 */
function onSelectSection(id: string) {
  selectSection(id)
  if (!isDesktop.value) navCollapsed.value = true
}

/** 点当前已选中会话时 threadId 不变、watch 不触发，所以收起必须挂在事件上。 */
function onSelectThread(id: string, groupId: string) {
  void selectThreadInGroup(id, groupId)
  if (!isDesktop.value) navCollapsed.value = true
}

/** 发送 / 重试 / 停止 / 人工待办回复。 */
const { canRetry, canContinue, onSend, retryLast, continueLast, onStop, replyHumanTask } = useAgentSender({
  threadId,
  draft,
  chatMessages,
  conv,
  collab,
  sending,
  activeThread,
  activeThreadAgent,
  isCollaborativeThread,
  activeCapabilityError,
  rawAgentById,
  agentNamesById,
  sectionAgentIds: () => sectionAgents.value.map((a) => a.id),
  hasUser: () => !!authStore.user,
  resetThread,
  refreshThreads: refreshThreadsForAgent,
  loadHumanTasks
})

/** 会话重命名弹窗。 */
const rename = useRenameThread({ threadsOf: () => sectionThreads.value, rename: renameThread })
const { open: renameOpen, value: renameValue, saving: renaming, start: startRenameThread, submit: submitRenameThread } = rename

const tagEditor = useAgentTagEditor({
  projectId: () => project.id,
  tags,
  section,
  loadTags,
  loadAgents,
  selectSection
})
const agentOptionsForTag = computed(() => view.agentOptionsFor(tagEditor.editingTag.value))
const membersGroupName = computed(() => (tagEditor.membersGroup.value ? tagDisplayName(tagEditor.membersGroup.value) : ''))

const composerPlaceholder = computed(() =>
  activeAgent.value ? t('pages.agents.composerWithAgent', { name: activeAgent.value.name }) : t('pages.agents.composerIdle')
)
/**
 * composer 的 Plan 状态条（CB-FE-10）：群会话里分工由 Plan 栅栏决定。
 * 草稿里点了 @助手 时提示「本轮 @A、@B」——@ 是硬约束，Plan 会为每人生成独立指令。
 */
const planHint = computed(() => {
  if (!isCollaborativeThread.value) return ''
  const text = draft.value
  const mentioned = mentionAgents.value
    .filter((a) => {
      const token = `@${a.name}`
      const at = text.indexOf(token)
      if (at < 0) return false
      const after = text[at + token.length]
      return !after || /\s/.test(after)
    })
    .map((a) => `@${a.name}`)
  return mentioned.length
    ? t('components.agentWorkspace.planMentioned', { names: mentioned.join('、') })
    : t('components.agentWorkspace.planDecides')
})

/** 左栏群头像：每个群最多 3 位成员的 id 与模块（叠放渲染）。 */
const groupMembers = computed<Record<string, { id: string; module?: string }[]>>(() =>
  Object.fromEntries(
    tags.value.map((tag) => [
      tag.id,
      tag.agentIds
        .map((id) => rawAgentById.value.get(id))
        .filter((a): a is NonNullable<typeof a> => !!a)
        .slice(0, 3)
        .map((a) => ({ id: a.id, module: a.module }))
    ])
  )
)

/** 当前轮次里 taskId → Plan 给该助手的指令（气泡上方「来自 Plan」引用）。 */
const planInstructions = computed<Record<string, string>>(() => {
  const out: Record<string, string> = {}
  for (const task of collab.tasks.value) if (task.instruction) out[task.id] = task.instruction
  return out
})

/** 提示词替换草稿的确认（受控 ConfirmAction）。 */
const replaceDraftOpen = ref(false)
let pendingPrompt = ''

/** 点提示词：写入输入框并聚焦，**不自动发送**——一次点击把话术准备好，回车才执行。 */
function pickPrompt(text: string) {
  if (!draft.value.trim()) {
    applyPickPromptTo(text)
    return
  }
  if (draft.value === text) return
  pendingPrompt = text
  replaceDraftOpen.value = true
}

function applyPickPrompt() {
  applyPickPromptTo(pendingPrompt)
  replaceDraftOpen.value = false
}

function closeReplaceDraft() {
  replaceDraftOpen.value = false
}

function setReplaceDraftOpen(open: boolean) {
  replaceDraftOpen.value = open
}

function applyPickPromptTo(text: string) {
  draft.value = text
  composer.value?.focus()
}

function openDataBrowser() {
  void router.push({ name: 'data-browser' })
}

watch(
  () => project.id,
  () => {
    detachRun()
    section.value = 'general'
    threadId.value = ''
    ws.reset()
    chatMessages.value = []
    activeRuns.value = []
    void bootstrap()
  }
)

async function bootstrap() {
  // 首次进入且尚未选定项目时 project.id 为空：此时请求会打到 /v1/projects//… 并弹出多条 404 提示；
  // 等 loadProjects 选中项目后由上面的 watch 再触发。
  if (!project.id) return
  // loadThreads 依赖 tags（决定分区），所以两者必须串行；
  // 模型候选与运行态与它们无关，可以并行。
  await Promise.all([
    api.agentThreads.capabilities(project.id).then((caps) => {
      protocolVersion.value = caps.protocolVersion
      capabilities.value = capabilityFlags(caps)
    }).catch(() => {
      protocolVersion.value = 0
      capabilities.value = { protocolVersion: 0, acpReady: false, llmConfigured: false, runtime: '' }
    }),
    directory.loadModelOptions(),
    refreshActiveRuns(),
    (async () => {
    await loadAgents()
    await loadTags()
    await loadSectionThreads()
  })()])
  await maybeStartStarter()
}

/** 首页「一句话建应用」搭建会话。 */
const { maybeStartStarter } = useStarterThread({
  projectId: () => project.id,
  starterQuery: () => route.query.starter,
  section,
  threadId,
  chatMessages,
  addThread: (th) => ws.unshiftThread(section.value, th),
  replaceQuery,
  settleThread,
  startTurn: (id, seed) => collab.start(id, seed, [], 'chat')
})

/** 拉工作台标签并预取其他群首屏；失败 toast。 */
async function loadTags() {
  await ws.refreshTagsAndPrefetch(section.value, (e) => toast.error(errorMessage(e, t('pages.agents.loadThreadsFailed'))))
}

async function reloadAgents() {
  await Promise.all([loadAgents(), loadTags()])
}

/** 点提示词：写入输入框并聚焦，**不自动发送**——一次点击把话术准备好，回车才执行。 */
/** 助手条点名：草稿插入 @名称（不发送不切换）。 */
function mentionAgentFromTag(a: MentionAgentLike) {
  composer.value?.insertMention?.({ id: a.id, name: a.name, module: a.module })
}

// 离开页面（路由切换）：只关闭 SSE，不取消后端 run（轮询由 useActiveRunsPoll 自行回收）。
onBeforeUnmount(detachRun)

defineExpose({ agents, modelOptions, loadModules, failedRunId, loadThreadMessages, loadMoreSectionThreads })

void bootstrap()
</script>
