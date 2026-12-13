<template>
  <!-- MCP 工具树：按 Server 分组，逐工具标注只读 / 破坏性。 -->
  <div class="flex flex-col gap-4">
    <div v-for="group in groups" :key="group.id" class="flex flex-col gap-2">
      <div class="flex flex-wrap items-center gap-2">
        <span class="text-sm font-medium">{{ group.name }}</span>
        <Badge :variant="group.enabled ? 'secondary' : 'outline'" class="text-xs">
          {{ group.enabled ? t('common.enabled') : t('common.disabled') }}
        </Badge>
      </div>
      <ul v-if="group.tools.length" class="flex flex-col gap-1 border-l border-border pl-3">
        <li v-for="tool in group.tools" :key="tool.name" class="flex flex-wrap items-center gap-2 text-xs">
          <label v-if="!readonly" class="flex items-center gap-2">
            <input
              type="checkbox"
              class="size-3.5 accent-primary"
              :checked="selected.includes(tool.name)"
              @change="emit('update:selected', toggle(tool.name))"
            />
            <span class="sb-mono">{{ tool.name }}</span>
          </label>
          <span v-else class="sb-mono">{{ tool.name }}</span>
          <Badge v-if="tool.readOnly" variant="secondary" class="text-xs" data-tool-readonly>{{ t('pages.agentDetail.toolReadOnly') }}</Badge>
          <Badge v-if="tool.destructive" variant="destructive" class="text-xs" data-tool-destructive>{{ t('pages.agentDetail.toolDestructive') }}</Badge>
        </li>
      </ul>
      <p v-else class="pl-3 text-xs text-muted-foreground">{{ t('common.emptyDescription') }}</p>
    </div>
    <p v-if="!groups.length" class="text-sm text-muted-foreground">{{ t('common.emptyTitle') }}</p>
  </div>
</template>

<script setup lang="ts">
/**
 * AgentMcpToolTree：MCP Server → 工具的两级树。
 *
 * 默认只读（详情页的「权限与护栏」是快照）；新建 / 配置向导里可勾选工具。
 * 只读与破坏性标注来自后端的工具策略（tools_policy / 内置工具表），不在前端推断。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Badge } from '@/components/ui/badge'
import type { McpBuiltinServer, McpServer } from '@/services/types/agent'

interface ToolRow {
  name: string
  readOnly: boolean
  destructive: boolean
}

interface ServerGroup {
  id: string
  name: string
  enabled: boolean
  tools: ToolRow[]
}

const props = withDefaults(
  defineProps<{
    servers: McpServer[]
    builtin: McpBuiltinServer[]
    /** 已勾选的工具名（可编辑模式）。 */
    selected?: string[]
    readonly?: boolean
  }>(),
  {
    selected: () => [],
    readonly: true
  }
)

const emit = defineEmits<{ 'update:selected': [value: string[]] }>()

const { t } = useI18n()

const groups = computed<ServerGroup[]>(() => {
  const builtinGroups: ServerGroup[] = props.builtin.map((server) => ({
    id: `builtin-${server.name}`,
    name: server.name,
    enabled: server.enabled,
    tools: server.tools.map((tool) => ({
      name: tool.name,
      readOnly: tool.read_only,
      destructive: tool.destructive
    }))
  }))
  const customGroups: ServerGroup[] = props.servers.map((server) => ({
    id: server.id,
    name: server.name,
    enabled: server.enabled,
    tools: Object.entries(server.tools_policy ?? {}).map(([name, policy]) => ({
      name,
      readOnly: policy?.read_only === true,
      destructive: policy?.destructive === true
    }))
  }))
  return [...builtinGroups, ...customGroups]
})

function toggle(name: string): string[] {
  const list = [...props.selected]
  const index = list.indexOf(name)
  if (index >= 0) list.splice(index, 1)
  else list.push(name)
  return list
}
</script>
