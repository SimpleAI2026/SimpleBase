<template>
  <div>
    <section
      v-if="project.id"
      class="mb-4 flex w-full flex-col gap-3 rounded-lg border border-success/30 bg-success/10 p-4"
      data-testid="free-model-card"
    >
      <div class="flex flex-wrap items-center gap-2">
        <SparklesIcon class="size-4 shrink-0 text-success" aria-hidden="true" />
        <h3 class="text-sm font-medium">{{ t('components.settingsPanel.freeTitle') }}</h3>
        <Badge variant="outline">{{ t('components.settingsPanel.freeBadge') }}</Badge>
      </div>
      <p class="text-xs text-muted-foreground">{{ t('components.settingsPanel.freeDesc') }}</p>

      <dl class="flex flex-col gap-2 text-xs">
        <div class="flex flex-wrap items-center gap-2">
          <dt class="w-20 shrink-0 text-muted-foreground">{{ t('components.settingsPanel.freeApi') }}</dt>
          <dd class="flex min-w-0 flex-1 items-center gap-2">
            <code class="sb-mono min-w-0 flex-1 truncate rounded bg-background/70 px-2 py-1" data-testid="free-model-base-url">{{ openaiBaseUrl }}</code>
            <Button
              variant="outline"
              size="sm"
              class="shrink-0"
              :aria-label="t('components.settingsPanel.freeCopyApi')"
              @click="copyText(openaiBaseUrl, t('components.settingsPanel.freeApi'))"
            >
              <CopyIcon data-icon="inline-start" aria-hidden="true" />
              {{ t('common.copy') }}
            </Button>
          </dd>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <dt class="w-20 shrink-0 text-muted-foreground">API Key</dt>
          <dd class="flex min-w-0 flex-1 items-center gap-2">
            <code class="sb-mono min-w-0 flex-1 truncate rounded bg-background/70 px-2 py-1" data-testid="free-model-key">{{ maskedKey || t('components.settingsPanel.freeKeyMissing') }}</code>
            <Button
              variant="outline"
              size="sm"
              class="shrink-0"
              :disabled="!auth.apiKey"
              :aria-label="t('components.settingsPanel.freeCopyKey')"
              @click="copyText(auth.apiKey, 'API Key')"
            >
              <CopyIcon data-icon="inline-start" aria-hidden="true" />
              {{ t('common.copy') }}
            </Button>
          </dd>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <dt class="w-20 shrink-0 text-muted-foreground">{{ t('components.settingsPanel.freeModel') }}</dt>
          <dd class="min-w-0 flex-1">
            <code class="sb-mono rounded bg-background/70 px-2 py-1" data-testid="free-model-name">{{ defaults.defaultModel || t('components.settingsPanel.freeModelUnset') }}</code>
          </dd>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <dt class="w-20 shrink-0 text-muted-foreground">{{ t('components.settingsPanel.freeTokens') }}</dt>
          <dd class="flex min-w-0 flex-1 items-center gap-1 font-medium text-success">
            <InfinityIcon class="size-4 shrink-0" aria-hidden="true" />
            {{ t('components.settingsPanel.freeTokensValue') }}
          </dd>
        </div>
      </dl>

      <RouterLink
        :to="OPENAI_DOC_PATH"
        class="inline-flex w-fit items-center gap-1 text-xs font-medium text-success underline-offset-4 hover:underline"
        data-testid="free-model-docs"
      >
        <BookOpenIcon class="size-3.5 shrink-0" aria-hidden="true" />
        {{ t('components.settingsPanel.freeDocs') }}
      </RouterLink>
    </section>
    <SbEmptyState
      v-if="!project.id"
      :description="t('components.settingsPanel.noProject')"
      :action-text="t('components.settingsPanel.createProject')"
      @action="project.openCreateModal()"
    />
    <SbAsyncRegion
      :state="loadState"
      v-else
      block="lines"
      class="min-h-40"
      @retry="loadServerDefaults"
    >
      <FieldGroup class="w-full">
        <SelectField :label="t('components.settingsPanel.defaultProvider')" :placeholder="t('components.settingsPanel.providerPlaceholder')" class="w-full" :model-value="defaults.defaultProvider || undefined" :options="providerOptions" @update:model-value="(v: string) => patchDefaults({ defaultProvider: v })" />
        <Field>
          <FieldLabel for="model-api-key">API Key</FieldLabel>
          <div class="flex flex-wrap gap-2">
            <Input
              id="model-api-key"
              :model-value="apiKey"
              type="password"
              autocomplete="off"
              class="min-w-0 flex-1"
              :placeholder="keyPlaceholder"
              @update:model-value="(v) => (apiKey = String(v))"
            />
            <Button :disabled="saving" class="shrink-0" @click="saveConnection">
              <Spinner v-if="saving" data-icon="inline-start" />
              {{ t('common.save') }}
            </Button>
          </div>
          <FieldDescription>{{ t('components.settingsPanel.apiKeyHint') }}</FieldDescription>
        </Field>
        <TextField id="model-base-url" label="Base URL" :hint="t('components.settingsPanel.baseUrlHint')" :model-value="defaults.baseUrl ?? ''" placeholder="https://api.openai.com/v1" @update:model-value="(v) => patchDefaults({ baseUrl: String(v) })" />
        <Field>
          <FieldLabel>{{ t('components.settingsPanel.defaultModel') }}</FieldLabel>
          <Combobox
            :model-value="defaults.defaultModel"
            @update:model-value="(v: string) => patchDefaults({ defaultModel: v })"
          >
            <ComboboxAnchor>
              <ComboboxInput :placeholder="t('components.settingsPanel.modelPlaceholder')" />
            </ComboboxAnchor>
            <ComboboxList>
              <ComboboxViewport>
                <ComboboxEmpty>{{ t('components.settingsPanel.noMatchModel') }}</ComboboxEmpty>
                <ComboboxGroup>
                  <ComboboxItem v-for="m in modelSuggests" :key="m" :value="m">{{ m }}</ComboboxItem>
                </ComboboxGroup>
              </ComboboxViewport>
            </ComboboxList>
          </Combobox>
        </Field>
        <Field>
          <FieldLabel>{{ t('components.settingsPanel.temperature') }} {{ defaults.temperature ?? 0.7 }}</FieldLabel>
          <div class="flex items-center gap-3">
            <span class="w-3 text-xs text-muted-foreground">0</span>
            <Slider
              class="flex-1"
              :model-value="[defaults.temperature ?? 0.7]"
              :min="0"
              :max="2"
              :step="0.1"
              @update:model-value="(v: number[]) => patchDefaults({ temperature: v[0] })"
            />
            <span class="w-3 text-xs text-muted-foreground">2</span>
          </div>
        </Field>
        <TextField id="max-tokens" type="number" class="w-40" :label="t('components.settingsPanel.maxTokens')" :model-value="maxTokensInput" :min="MAX_TOKENS_MIN" :max="MAX_TOKENS_MAX" @update:model-value="onMaxTokensInput" />
      </FieldGroup>
    </SbAsyncRegion>
  </div>
</template>

<script setup lang="ts">
/**
 * 设置 → 模型：项目级默认供应商 / API Key / Base URL / 采样参数。
 *
 * 连接信息（Key、Base URL）与默认参数同属 sys_llm_settings 一行，见 SettingsModal。
 * api_key 只单向写：服务端只回掩码，输入框留空即沿用既有值。
 */
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { RouterLink } from 'vue-router'
import { BookOpenIcon, CopyIcon, InfinityIcon, SparklesIcon } from '@lucide/vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbEmptyState from '../SbEmptyState.vue'
import { useLoadState } from '@/composables/useLoadState'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Slider } from '@/components/ui/slider'
import SelectField from '@/components/SelectField.vue'
import TextField from '@/components/TextField.vue'
import { Spinner } from '@/components/ui/spinner'
import { api } from '../../services/api'
import { LLM_PROVIDER_PRESETS, getProviderPreset } from '../../constants/llmProviders'
import { useAuthStore } from '../../stores/auth'
import { useProjectStore } from '../../stores/project'
import { useSettingsStore } from '../../stores/settings'
import { copyText as copyTextWithToast } from '@/utils/clipboard'

/** OpenAI 兼容接口的使用文档（docs/getting-started/openai-compatible.md） */
const OPENAI_DOC_PATH = '/docs/getting-started/openai-compatible'

const project = useProjectStore()
const settings = useSettingsStore()
const auth = useAuthStore()
const { t } = useI18n()

const providerOptions = LLM_PROVIDER_PRESETS.map((p) => ({ value: p.id, label: p.name }))

const defaults = computed(() => settings.defaultsFor(project.id))

/** Max Tokens 的合法区间与缺省值；输入框的 min / max 只是提示，浏览器不会替用户钳制手输的值。 */
const MAX_TOKENS_MIN = 1
const MAX_TOKENS_MAX = 128000
const MAX_TOKENS_DEFAULT = 1024

/** 非数字 / 空 → 缺省 1024；其余取整后夹到 [1, 128000]。保存与回填都用这一个出口。 */
function clampMaxTokens(value: string | number): number {
  const raw = typeof value === 'string' && value.trim() === '' ? NaN : Number(value)
  if (!Number.isFinite(raw)) return MAX_TOKENS_DEFAULT
  return Math.min(MAX_TOKENS_MAX, Math.max(MAX_TOKENS_MIN, Math.round(raw)))
}

// 输入框显示值单独持有：服务端值与钳制值相同时（如已是 128000 又输入 999999），
// 依赖 defaults 的响应式不会触发重绘，输入框会停在用户键入的越界值上，与实际保存的值对不上。
const maxTokensInput = ref<string | number>(defaults.value.maxTokens ?? MAX_TOKENS_DEFAULT)
watch(
  () => defaults.value.maxTokens,
  (value) => { maxTokensInput.value = value ?? MAX_TOKENS_DEFAULT }
)

async function onMaxTokensInput(value: string | number) {
  const clamped = clampMaxTokens(value)
  if (String(value) !== String(clamped)) {
    // 先让输入框拿到键入值、渲染一轮，再写回钳制值：两次取值不同，才会强制把输入框改写成钳制结果。
    maxTokensInput.value = value
    await nextTick()
  }
  maxTokensInput.value = clamped
  await patchDefaults({ maxTokens: clamped })
}

/**
 * 默认调用地址：双 /v1 是刻意的——第一段是 SimpleBase API 版本，第二段是 OpenAI SDK 的资源前缀
 * （openai-compatible-llm-api-plan.md §2.1）。
 */
const openaiBaseUrl = computed(
  () => `${window.location.origin}/v1/projects/${encodeURIComponent(project.id)}/v1`
)

/** 展示用脱敏 Key；复制仍用完整值 */
const maskedKey = computed(() => {
  const k = auth.apiKey
  if (!k) return ''
  return k.length <= 12 ? k : `${k.slice(0, 7)}…${k.slice(-4)}`
})

function copyText(text: string, label: string) {
  return copyTextWithToast(
    text,
    () => t('components.settingsPanel.freeCopied', { label }),
    () => t('components.settingsPanel.freeCopyFailed')
  )
}

const modelSuggests = computed(() => {
  const id = defaults.value.defaultProvider
  const preset = id ? getProviderPreset(id) : undefined
  return preset?.suggestedModels || []
})

/** 待写入的新 Key；留空保存即沿用服务端既有值（前端只有掩码） */
const apiKey = ref('')
const saving = ref(false)

const keyPlaceholder = computed(() =>
  defaults.value.hasApiKey
    ? t('components.settingsPanel.savedPlaceholder', { mask: defaults.value.apiKeyMasked || '' })
    : t('components.settingsPanel.apiKeyPlaceholder')
)

const loadState = useLoadState({ fallback: 'components.settingsPanel.loadModelsFailed' })
const { run: runModels } = loadState

async function loadServerDefaults(replace = false) {
  if (!project.id) return
  return runModels(async () => {
    const remote = await api.llmSettings.get(project.id)
    settings.setProjectDefaults(project.id, remote)
    return true
  }, { replace })
}

async function patchDefaults(patch: Record<string, unknown>) {
  const next = { ...defaults.value, ...patch }
  settings.setProjectDefaults(project.id, next)
  try {
    const saved = await api.llmSettings.put(project.id, next)
    settings.setProjectDefaults(project.id, saved)
  } catch (e) {
    toast.error((e as Error)?.message || t('components.settingsPanel.saveModelFailed'))
  }
}

/** 保存 API Key：留空则沿用既有值；成功后清空输入框并刷新掩码展示 */
async function saveConnection() {
  if (!project.id || saving.value) return
  saving.value = true
  try {
    const saved = await api.llmSettings.put(project.id, defaults.value, apiKey.value.trim())
    settings.setProjectDefaults(project.id, saved)
    apiKey.value = ''
    toast.success(t('components.settingsPanel.savedToServer'))
  } catch (e) {
    toast.error((e as Error)?.message || t('components.settingsPanel.saveFailed'))
  } finally {
    saving.value = false
  }
}

watch(
  () => project.id,
  () => {
    apiKey.value = ''
    void loadServerDefaults(true)
  }
)

void loadServerDefaults()
</script>
