<template>
  <PageContainer :subtitle="t('pages.apiPreview.subtitle')">
    <SbAsyncRegion :pending="loading" :show-error="Boolean(loadError)" :error="loadError" @retry="loadDocument">
      <div class="grid gap-6 lg:min-h-[32rem] lg:grid-cols-[20rem_minmax(0,1fr)]">
        <aside class="min-w-0 rounded-xl border bg-card p-4 sm:p-5">
          <Input v-model="search" class="mb-4" :placeholder="t('pages.apiPreview.search')" />
          <div class="flex max-h-80 flex-col gap-1 overflow-y-auto sm:max-h-96 lg:max-h-[42rem]">
            <template v-for="group in visibleGroups" :key="group.key">
              <button
                type="button"
                class="mt-1 flex w-full items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-xs font-medium text-foreground hover:bg-accent"
                :aria-expanded="isExpanded(group.key)"
                @click="toggleGroup(group.key)"
              >
                <span class="chevron" :class="isExpanded(group.key) ? 'rotate-90' : ''">›</span>
                <span class="flex-1 truncate">{{ moduleLabel(group.key) }}</span>
                <span class="shrink-0 font-mono text-[10px] text-muted-foreground">{{ group.endpoints.length }}</span>
              </button>
              <template v-if="isExpanded(group.key)">
                <button
                  v-for="endpoint in group.endpoints"
                  :key="endpoint.key"
                  type="button"
                  class="flex min-w-0 flex-col rounded-md px-2 py-2.5 pl-5 text-left text-xs hover:bg-accent"
                  :class="selectedKey === endpoint.key ? 'bg-accent' : ''"
                  @click="selectEndpoint(endpoint.key)"
                >
                  <span class="flex min-w-0 items-center gap-2">
                    <span class="w-14 shrink-0 font-mono font-semibold text-primary">{{ endpoint.method }}</span>
                    <span class="truncate font-mono text-muted-foreground">{{ endpoint.path }}</span>
                  </span>
                  <span v-if="localizedDoc(endpoint.operation).summary" class="mt-1 truncate text-xs text-muted-foreground sm:pl-16">
                    {{ localizedDoc(endpoint.operation).summary }}
                  </span>
                </button>
              </template>
            </template>
            <p v-if="!visibleGroups.length" class="px-2 py-6 text-center text-xs text-muted-foreground">{{ t('common.noMatchFilter') }}</p>
          </div>
        </aside>

        <!-- SidebarInset 已是 <main>：这里用 section，避免地标重复（B15） -->
        <section v-if="selected" class="flex min-w-0 flex-col gap-6">
          <div class="rounded-xl border bg-card p-4 sm:p-5">
            <div class="mb-3 flex flex-wrap items-center gap-3">
              <span class="rounded bg-primary/10 px-2 py-1 font-mono text-xs font-semibold text-primary">{{ selected.method }}</span>
              <code class="min-w-0 basis-full break-all text-sm sm:basis-auto sm:flex-1">{{ selected.path }}</code>
            </div>
            <p v-if="localizedDoc(selected.operation).description" class="mb-5 text-sm text-muted-foreground">
              {{ localizedDoc(selected.operation).description }}
            </p>

            <SbTabsPanel v-model="tab" variant="default" :items="tabItems" content-class="mt-6">
              <template #try>
            <Field v-for="parameter in selected.operation.parameters || []" :key="parameter.name" class="mb-4">
              <FieldLabel>{{ parameter.name }}</FieldLabel>
              <template v-if="parameter['x-sb-source']">
                <Combobox
                  :model-value="parameters[parameter.name]"
                  :disabled="!canPickParam(parameter['x-sb-source'])"
                  @update:model-value="onParamCommit(parameter.name, String($event ?? ''))"
                >
                  <ComboboxAnchor>
                    <ComboboxInput
                      :placeholder="parameter.name"
                      @input="onParamInput(parameter.name, $event)"
                      @change="onParamCommit(parameter.name, ($event.target as HTMLInputElement).value)"
                    />
                  </ComboboxAnchor>
                  <ComboboxList>
                    <ComboboxViewport>
                      <ComboboxEmpty>{{ t('common.noMatchFilter') }}</ComboboxEmpty>
                      <ComboboxGroup>
                        <ComboboxItem
                          v-for="opt in paramOptionState[parameter.name]?.options || []"
                          :key="opt.value"
                          :value="opt.value"
                        >
                          <span class="flex-1 truncate">{{ opt.label }}</span>
                          <span v-if="opt.hint" class="ml-2 font-mono text-xs text-muted-foreground">{{ opt.hint }}</span>
                        </ComboboxItem>
                      </ComboboxGroup>
                    </ComboboxViewport>
                  </ComboboxList>
                </Combobox>
                <p v-if="paramOptionState[parameter.name]?.error" class="mt-1 text-xs text-muted-foreground">
                  {{ t('pages.apiPreview.paramOptionsFailed') }}
                </p>
                <p v-else-if="!canPickParam(parameter['x-sb-source'])" class="mt-1 text-xs text-muted-foreground">
                  {{ t('pages.apiPreview.paramDependsOn', { params: (parameter['x-sb-source']?.depends_on || []).join(', ') }) }}
                </p>
              </template>
              <Input v-else v-model="parameters[parameter.name]" :placeholder="parameter.name" />
            </Field>
            <TextField :label="t('pages.apiPreview.query')" field-class="mb-4" v-model="query" placeholder="limit=20&amp;offset=0" />
            <template v-if="selected.operation.requestBody">
              <TextField v-for="field in selected.operation['x-sb-password-fields'] || []" :key="field" class="mb-4" :label="field" v-model="passwordValues[field]" type="password" autocomplete="new-password" :placeholder="`<${field}>`" />
              <Field>
                <FieldLabel>{{ t('pages.apiPreview.body') }}</FieldLabel>
                <Textarea v-model="body" class="min-h-28 font-mono text-sm" spellcheck="false" />
              </Field>
            </template>
            <div class="mt-5 flex items-center gap-3">
              <Button size="sm" :disabled="!selected.operation['x-tryable'] || running" @click="requestRun">
                {{ running ? t('common.loading') : t('pages.apiPreview.run') }}
              </Button>
              <span v-if="!selected.operation['x-tryable']" class="text-xs text-muted-foreground">{{ t('pages.apiPreview.notTryable') }}</span>
            </div>
            <p v-if="validationError" class="mt-3 text-sm text-destructive">{{ validationError }}</p>
              </template>
              <template #settings>
                <ApiPreviewSettings
                  v-model:cached="rateLimitCache"
                  :project-id="projectIdRef"
                  :method="selected.method"
                  :path="selected.path"
                />
              </template>
            </SbTabsPanel>
          </div>

          <section v-if="result" class="rounded-xl border bg-card p-4 sm:p-5">
            <p class="mb-3 text-sm font-medium">{{ t('pages.apiPreview.response') }} · {{ result.status }}</p>
            <SbCodeBlock :value="result.body" max-height="24rem" />
          </section>
          <section v-else-if="selected.operation['x-sb-response-example'] !== undefined" class="rounded-xl border bg-card p-4 sm:p-5">
            <p class="mb-3 text-sm font-medium">{{ t('pages.apiPreview.responseExample') }}</p>
            <SbCodeBlock :value="formatExample(selected.operation['x-sb-response-example'])" max-height="24rem" />
          </section>

          <section class="grid gap-6 xl:grid-cols-3">
            <div v-for="snippet in snippets" :key="snippet.label" class="min-w-0 rounded-xl border bg-card p-4 sm:p-5">
              <div class="mb-3 flex items-center justify-between gap-2">
                <p class="text-sm font-medium">{{ snippet.label }}</p>
                <!-- 可见文字即无障碍名称「复制」，不加 aria-label，以便按名称定位 -->
                <Button variant="ghost" size="sm" :data-copy-snippet="snippet.label" @click="copySnippet(snippet)">
                  {{ t('common.copy') }}
                </Button>
              </div>
              <SbCodeBlock max-height="20rem">{{ snippet.code }}</SbCodeBlock>
            </div>
          </section>
        </section>
      </div>
    </SbAsyncRegion>
    <ConfirmAction
      controlled
      :open="confirmOpen"
      :title="t('pages.apiPreview.confirmTitle')"
      :description="t('pages.apiPreview.confirmDescription', { method: selected?.method || '', path: resolvedPath })"
      @update:open="confirmOpen = $event"
      @confirm="runRequest"
    />
  </PageContainer>
</template>

<script setup lang="ts">
import TextField from '@/components/TextField.vue'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/services/api'
import type {
  OpenAPIDocument,
  OpenAPIOperation,
  OpenAPIOperationI18n,
  OpenAPIParamSource,
  APIPreviewResult,
  RateLimitSettings
} from '@/services/types'
import { useApiParamOptions, type ParamOption } from '@/composables/useApiParamOptions'
import { useProjectStore } from '@/stores/project'
import { copyText } from '@/utils/clipboard'
import PageContainer from '@/components/PageContainer.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbCodeBlock from '@/components/SbCodeBlock.vue'
import SbTabsPanel from '@/components/SbTabsPanel.vue'
import ConfirmAction from '@/components/ConfirmAction.vue'
import ApiPreviewSettings from '@/components/apipreview/ApiPreviewSettings.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Field, FieldLabel } from '@/components/ui/field'
import {
  Combobox,
  ComboboxAnchor,
  ComboboxEmpty,
  ComboboxGroup,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
  ComboboxViewport,
} from '@/components/ui/combobox'

interface PreviewEndpoint {
  key: string
  method: string
  path: string
  operation: OpenAPIOperation
}

interface EndpointGroup {
  key: string
  endpoints: PreviewEndpoint[]
}

interface ParamOptionState {
  options: ParamOption[]
  error: boolean
}

/** 未归类接口的分组键（与后端 route_docs.json 的兜底一致）。 */
const OTHER_MODULE = 'other'

const { t, locale } = useI18n()
const projectStore = useProjectStore()
const projectIdRef = computed(() => projectStore.id)
const { options: loadOptions } = useApiParamOptions(projectIdRef)
const paramOptionState = reactive<Record<string, ParamOptionState>>({})
const loading = ref(false)
const loadError = ref('')
const openapiDoc = ref<OpenAPIDocument | null>(null)
const selectedKey = ref('')
const search = ref('')
const query = ref('')
const body = ref('{}')
const passwordValues = ref<Record<string, string>>({})
const parameters = ref<Record<string, string>>({})
const running = ref(false)
const result = ref<APIPreviewResult | null>(null)
const validationError = ref('')
const confirmOpen = ref(false)
const tab = ref<'try' | 'settings'>('try')
const expanded = reactive(new Set<string>())
/** 限频配置按项目缓存，切换端点不重复请求。 */
const rateLimitCache = ref<RateLimitSettings | null>(null)

const tabItems = computed(() => [
  { value: 'try', label: t('pages.apiPreview.tabs.try') },
  { value: 'settings', label: t('pages.apiPreview.tabs.settings') }
])

/** 按当前语言取摘要 / 描述：优先 x-sb-i18n[locale]，缺失回退默认（中文）。 */
function localizedDoc(operation: OpenAPIOperation): OpenAPIOperationI18n {
  const localized = operation['x-sb-i18n']?.[locale.value]
  return {
    summary: localized?.summary || operation.summary || '',
    description: localized?.description || operation.description || ''
  }
}

const endpoints = computed<PreviewEndpoint[]>(() => {
  const output: PreviewEndpoint[] = []
  for (const [path, operations] of Object.entries(openapiDoc.value?.paths || {})) {
    for (const [method, operation] of Object.entries(operations)) {
      output.push({ key: `${method.toUpperCase()} ${path}`, method: method.toUpperCase(), path, operation })
    }
  }
  return output.sort((a, b) => a.key.localeCompare(b.key))
})

/** 模块顺序以文档顶层 tags 为准，未在 tags 中的模块追加在 other 之前。 */
const moduleOrder = computed<string[]>(() => {
  const order = (openapiDoc.value?.tags || []).map((tag) => tag.name)
  if (!order.includes(OTHER_MODULE)) order.push(OTHER_MODULE)
  for (const endpoint of endpoints.value) {
    const key = endpoint.operation.tags?.[0] || OTHER_MODULE
    if (!order.includes(key)) order.splice(order.indexOf(OTHER_MODULE), 0, key)
  }
  return order
})

function moduleKey(endpoint: PreviewEndpoint): string {
  return endpoint.operation.tags?.[0] || OTHER_MODULE
}

function endpointMatches(endpoint: PreviewEndpoint, needle: string): boolean {
  const doc = localizedDoc(endpoint.operation)
  return (
    endpoint.key.toLowerCase().includes(needle) ||
    doc.summary.toLowerCase().includes(needle) ||
    doc.description.toLowerCase().includes(needle)
  )
}

/** 搜索时只保留命中分组并展开；无搜索词时按折叠状态展示。 */
const visibleGroups = computed<EndpointGroup[]>(() => {
  const needle = search.value.trim().toLowerCase()
  const byModule = new Map<string, PreviewEndpoint[]>()
  for (const endpoint of endpoints.value) {
    if (needle && !endpointMatches(endpoint, needle)) continue
    const key = moduleKey(endpoint)
    const list = byModule.get(key)
    if (list) list.push(endpoint)
    else byModule.set(key, [endpoint])
  }
  return moduleOrder.value
    .filter((key) => byModule.has(key))
    .map((key) => ({ key, endpoints: byModule.get(key) as PreviewEndpoint[] }))
})

const selected = computed(() => endpoints.value.find((endpoint) => endpoint.key === selectedKey.value))

function moduleLabel(key: string): string {
  return t(`pages.apiPreview.modules.${key}`)
}

function isExpanded(key: string): boolean {
  return Boolean(search.value.trim()) || expanded.has(key)
}

function toggleGroup(key: string) {
  if (expanded.has(key)) expanded.delete(key)
  else expanded.add(key)
}

/** 保证选中端点所在的分组展开。 */
watch(selected, (value) => {
  if (value) expanded.add(moduleKey(value))
})
const resolvedPath = computed(() => {
  let path = selected.value?.path || ''
  for (const [name, value] of Object.entries(parameters.value)) {
    path = path.replaceAll(`{${name}}`, encodeURIComponent(value))
  }
  return path + (query.value.trim() ? `?${query.value.trim()}` : '')
})
function formatExample(value: unknown): string {
  return typeof value === 'string' ? value : JSON.stringify(value, null, 2)
}

function requestObject(operation: OpenAPIOperation, includePasswords: boolean): Record<string, unknown> {
  const example = operation['x-sb-request-example']
  const output = example && typeof example === 'object' && !Array.isArray(example)
    ? { ...(example as Record<string, unknown>) }
    : {}
  for (const field of operation['x-sb-password-fields'] || []) {
    delete output[field]
    if (includePasswords && passwordValues.value[field]) output[field] = passwordValues.value[field]
  }
  return output
}

function editorBody(operation?: OpenAPIOperation): string {
  if (!operation || operation['x-sb-request-example'] === undefined) return '{}'
  return formatExample(requestObject(operation, false))
}

const snippets = computed(() => {
  if (!selected.value) return []
  const path = resolvedPath.value
  const method = selected.value.method
  const payload = selected.value.operation.requestBody
    ? selected.value.operation['x-sb-request-example'] !== undefined
      ? formatExample(selected.value.operation['x-sb-request-example'])
      : body.value
    : ''
  const curlBody = payload ? ` -d '${payload.replaceAll("'", "'\\''")}'` : ''
  const jsBody = payload ? `,\n  body: ${JSON.stringify(payload)}` : ''
  const goBody = payload ? `strings.NewReader(${JSON.stringify(payload)})` : 'nil'
  return [
    { label: 'cURL', code: `curl -X ${method} "$SIMPLEBASE_URL${path}" -H "Authorization: Bearer $SIMPLEBASE_TOKEN" -H "Content-Type: application/json"${curlBody}` },
    { label: 'JavaScript', code: `await fetch(\`${'${process.env.SIMPLEBASE_URL}'}${path}\`, {\n  method: '${method}',\n  headers: { Authorization: \`Bearer ${'${process.env.SIMPLEBASE_TOKEN}'}\`, 'Content-Type': 'application/json' }${jsBody}\n})` },
    { label: 'Go', code: `req, _ := http.NewRequest("${method}", os.Getenv("SIMPLEBASE_URL")+"${path}", ${goBody})\nreq.Header.Set("Authorization", "Bearer "+os.Getenv("SIMPLEBASE_TOKEN"))\nreq.Header.Set("Content-Type", "application/json")\nresp, err := http.DefaultClient.Do(req)` }
  ]
})

/** 复制某段调用示例原文（已代入路径参数与请求体），成功 / 失败均给出提示。 */
function copySnippet(snippet: { label: string; code: string }) {
  return copyText(snippet.code, t('pages.apiPreview.snippetCopied', { label: snippet.label }), t('common.copyFailed'))
}

const REMEMBER_PREFIX = 'sb.apiPreview.params.'

function rememberKey(): string {
  return REMEMBER_PREFIX + projectIdRef.value
}

/** 同一会话内按 kind 记住上次选择的值。 */
function readRemembered(): Record<string, string> {
  try {
    const raw = sessionStorage.getItem(rememberKey())
    return raw ? (JSON.parse(raw) as Record<string, string>) : {}
  } catch {
    return {}
  }
}

function remember(kind: string, value: string) {
  if (!value) return
  try {
    sessionStorage.setItem(rememberKey(), JSON.stringify({ ...readRemembered(), [kind]: value }))
  } catch {
    // sessionStorage 不可用时只是不记忆，不影响请求
  }
}

/** 依赖参数当前值，键为参数名。 */
function depValues(source: OpenAPIParamSource): Record<string, string> {
  return Object.fromEntries((source.depends_on || []).map((name) => [name, parameters.value[name] || '']))
}

function canPickParam(source?: OpenAPIParamSource): boolean {
  if (!source) return true
  return (source.depends_on || []).every((name) => Boolean(parameters.value[name]?.trim()))
}

/** 拉取某个参数的候选项；失败只标记该参数，下拉退化为自由输入。 */
async function refreshParamOptions(name: string, source: OpenAPIParamSource): Promise<ParamOption[]> {
  if (!canPickParam(source)) {
    paramOptionState[name] = { options: [], error: false }
    return []
  }
  try {
    const list = await loadOptions(source.kind, depValues(source))
    paramOptionState[name] = { options: list, error: false }
    return list
  } catch {
    paramOptionState[name] = { options: [], error: true }
    return []
  }
}

/** 为当前端点的所有带来源参数注入默认值并加载候选项；按依赖顺序串行，保证依赖值先就位。 */
async function injectDefaults() {
  const params = selected.value?.operation.parameters || []
  const remembered = readRemembered()
  const token = selectedKey.value + '|' + projectIdRef.value
  const ordered = [...params].sort(
    (a, b) => (a['x-sb-source']?.depends_on?.length || 0) - (b['x-sb-source']?.depends_on?.length || 0)
  )
  for (const parameter of ordered) {
    const source = parameter['x-sb-source']
    if (!source) continue
    const list = await refreshParamOptions(parameter.name, source)
    if (token !== selectedKey.value + '|' + projectIdRef.value) return
    if (parameters.value[parameter.name]) continue
    if (source.kind === 'project') {
      parameters.value[parameter.name] = projectIdRef.value
      continue
    }
    const last = remembered[source.kind]
    if (last && list.some((opt) => opt.value === last)) {
      parameters.value[parameter.name] = last
    } else if (list.length === 1) {
      parameters.value[parameter.name] = list[0].value
    }
    if (parameters.value[parameter.name]) await refreshDependents(parameter.name)
  }
}

/** 某参数变化后，清空依赖它的参数并重新拉取选项。 */
async function refreshDependents(changed: string) {
  for (const parameter of selected.value?.operation.parameters || []) {
    const source = parameter['x-sb-source']
    if (!source?.depends_on?.includes(changed)) continue
    parameters.value[parameter.name] = ''
    await refreshParamOptions(parameter.name, source)
  }
}

function onParamInput(name: string, event: Event) {
  parameters.value[name] = (event.target as HTMLInputElement).value
}

/** 选中或失焦确认后：记忆取值、清空并刷新依赖项。 */
function onParamCommit(name: string, value: string) {
  const changed = parameters.value[name] !== value
  parameters.value[name] = value
  const source = selected.value?.operation.parameters?.find((p) => p.name === name)?.['x-sb-source']
  if (source) remember(source.kind, value)
  if (changed) void refreshDependents(name)
}

watch(selectedKey, () => {
  parameters.value = Object.fromEntries((selected.value?.operation.parameters || []).map((parameter) => [parameter.name, '']))
  for (const key of Object.keys(paramOptionState)) delete paramOptionState[key]
  query.value = ''
  body.value = editorBody(selected.value?.operation)
  passwordValues.value = {}
  result.value = null
  validationError.value = ''
  void injectDefaults()
})

watch(projectIdRef, () => {
  parameters.value = Object.fromEntries(Object.keys(parameters.value).map((name) => [name, '']))
  for (const key of Object.keys(paramOptionState)) delete paramOptionState[key]
  rateLimitCache.value = null
  void injectDefaults()
})

function selectEndpoint(key: string) {
  selectedKey.value = key
}

async function loadDocument() {
  loading.value = true
  loadError.value = ''
  try {
    openapiDoc.value = await api.preview.document()
    if (!selectedKey.value && endpoints.value.length) selectedKey.value = endpoints.value[0].key
  } catch (error) {
    loadError.value = error instanceof Error ? error.message : t('common.loadFailed')
  } finally {
    loading.value = false
  }
}

function requestRun() {
  validationError.value = ''
  if (!selected.value?.operation['x-tryable']) return
  for (const parameter of selected.value.operation.parameters || []) {
    if (parameter.required && !parameters.value[parameter.name]?.trim()) {
      validationError.value = t('pages.apiPreview.parameterRequired', { name: parameter.name })
      return
    }
  }
  if (selected.value.operation.requestBody) {
    try {
      JSON.parse(body.value)
    } catch {
      validationError.value = t('pages.apiPreview.invalidJSON')
      return
    }
  }
  if (selected.value.method === 'GET') {
    void runRequest()
  } else {
    confirmOpen.value = true
  }
}

async function runRequest() {
  if (!selected.value) return
  running.value = true
  validationError.value = ''
  try {
    let payload: unknown
    if (selected.value.operation.requestBody) {
      const parsed = JSON.parse(body.value) as unknown
      if ((selected.value.operation['x-sb-password-fields'] || []).length) {
        const merged = requestObject(selected.value.operation, true)
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) Object.assign(merged, parsed)
        for (const field of selected.value.operation['x-sb-password-fields'] || []) {
          delete merged[field]
          if (passwordValues.value[field]) merged[field] = passwordValues.value[field]
        }
        payload = merged
      } else {
        payload = parsed
      }
    }
    result.value = await api.preview.request(selected.value.method, resolvedPath.value, payload)
  } catch (error) {
    validationError.value = error instanceof Error ? error.message : t('common.loadFailed')
  } finally {
    running.value = false
  }
}

onMounted(loadDocument)
</script>
