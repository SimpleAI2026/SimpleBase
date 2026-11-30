<template>
  <div class="flex flex-col gap-6">
    <p class="text-sm text-muted-foreground">{{ t('pages.apiPreview.rateLimit.description') }}</p>

    <p v-if="!inProjectScope" class="text-sm text-muted-foreground">
      {{ t('pages.apiPreview.rateLimit.notProjectScope') }}
    </p>

    <SbAsyncRegion class="flex flex-col gap-6" :pending="loading" :show-error="Boolean(loadError)" :error="loadError" @retry="load">
      <template v-if="settings">
        <p
          v-if="!settings.enabled"
          class="rounded-md border border-warning/40 bg-warning/10 px-4 py-3 text-xs text-warning"
        >
          {{ t('pages.apiPreview.rateLimit.disabledHint') }}
        </p>

        <div class="grid gap-6 sm:grid-cols-2">
          <div class="min-w-0 rounded-lg border bg-card p-4">
            <div class="mb-3 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <span>{{ t('pages.apiPreview.rateLimit.effective') }}</span>
              <Badge :variant="rule ? 'success' : 'secondary'">
                {{ rule ? t('pages.apiPreview.rateLimit.sourceProject') : t('pages.apiPreview.rateLimit.sourceDefault') }}
              </Badge>
            </div>
            <p class="break-words font-mono text-lg leading-8">
              {{ effective.perSecond }}<span class="text-xs text-muted-foreground">/s</span>
              ·
              {{ effective.perMinute }}<span class="text-xs text-muted-foreground">/min</span>
            </p>
          </div>
          <div class="flex min-w-0 flex-col gap-2 rounded-lg border bg-card p-4 text-xs text-muted-foreground">
            <p class="break-words">{{ t('pages.apiPreview.rateLimit.sourceDefault') }}：{{ settings.defaults.perSecond }}/s · {{ settings.defaults.perMinute }}/min</p>
            <p class="break-words">{{ t('pages.apiPreview.rateLimit.maxHint', { max: settings.max.perSecond }) }}</p>
          </div>
        </div>

        <div v-if="editable && inProjectScope" class="flex flex-col gap-5">
          <div class="grid gap-5 sm:grid-cols-2">
            <Field>
              <FieldLabel>{{ t('pages.apiPreview.rateLimit.perSecond') }}</FieldLabel>
              <Input v-model="perSecond" type="number" min="1" :max="settings.max.perSecond" class="font-mono" />
            </Field>
            <Field>
              <FieldLabel>{{ t('pages.apiPreview.rateLimit.perMinute') }}</FieldLabel>
              <Input v-model="perMinute" type="number" min="1" :max="settings.max.perMinute" class="font-mono" />
            </Field>
          </div>
          <div class="flex flex-col items-stretch gap-3 sm:flex-row sm:flex-wrap sm:items-center">
            <Button class="w-full sm:w-auto" size="sm" :disabled="saving || !canSave" @click="save">{{ t('pages.apiPreview.rateLimit.save') }}</Button>
            <Button v-if="rule" class="w-full sm:w-auto" size="sm" variant="outline" :disabled="saving" @click="resetOpen = true">
              {{ t('pages.apiPreview.rateLimit.reset') }}
            </Button>
            <p v-if="validationError" class="break-words text-sm text-destructive sm:basis-full">{{ validationError }}</p>
          </div>
        </div>
        <p v-else-if="!editable" class="text-sm text-muted-foreground">{{ t('pages.apiPreview.rateLimit.readOnly') }}</p>
      </template>
    </SbAsyncRegion>

    <ConfirmAction
      controlled
      :open="resetOpen"
      :title="t('pages.apiPreview.rateLimit.resetTitle')"
      :description="t('pages.apiPreview.rateLimit.resetDescription', { method, path, ps: settings?.defaults.perSecond ?? 0, pm: settings?.defaults.perMinute ?? 0 })"
      @update:open="resetOpen = $event"
      @confirm="reset"
    />
  </div>
</template>

<script setup lang="ts">
/**
 * ApiPreviewSettings：API 预览详情区的「设置」页签，管理单个 API 的项目级限频。
 *
 * - 配置按项目拉取一次并以 props 回传给父组件缓存（切换端点不重复请求）；
 * - 保存 / 恢复默认后更新本地缓存并立即生效；
 * - 非项目管理员或只读实例下只读展示；非项目范围接口只提示不支持项目级设置。
 */
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { api } from '@/services/api'
import type { RateLimitRule, RateLimitSettings } from '@/services/types'
import { errorMessage } from '@/utils/format'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import ConfirmAction from '@/components/ConfirmAction.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'

const props = defineProps<{
  projectId: string
  method: string
  path: string
  /** 父组件缓存的配置；有值时不再请求。 */
  cached?: RateLimitSettings | null
}>()
const emit = defineEmits<{
  (e: 'update:cached', value: RateLimitSettings | null): void
}>()

const { t } = useI18n()

const loading = ref(false)
const loadError = ref('')
const saving = ref(false)
const validationError = ref('')
const resetOpen = ref(false)
const perSecond = ref('')
const perMinute = ref('')

const settings = computed(() => props.cached ?? null)
const rule = computed(() => settings.value?.rules.find((r) => r.method === props.method && r.path === props.path) ?? null)
const effective = computed(() => rule.value ?? settings.value?.defaults ?? { perSecond: 0, perMinute: 0 })
/** 项目级规则只对 /v1/projects/:projectID/... 与 /go/:projectID/... 下的接口有意义。 */
const inProjectScope = computed(() => /^\/(v1\/projects\/\{projectID\}|go\/\{projectID\})(\/|$)/.test(props.path))
const editable = computed(() => settings.value?.canManage ?? false)

const parsed = computed(() => ({
  perSecond: Number(perSecond.value),
  perMinute: Number(perMinute.value)
}))
const canSave = computed(() => Number.isInteger(parsed.value.perSecond) && Number.isInteger(parsed.value.perMinute))

function fillFromSettings() {
  perSecond.value = String(effective.value.perSecond)
  perMinute.value = String(effective.value.perMinute)
  validationError.value = ''
}

watch(
  () => [props.method, props.path, props.cached],
  () => fillFromSettings(),
  { immediate: true }
)

let loadGeneration = 0
watch(
  () => [props.projectId, inProjectScope.value, props.cached] as const,
  ([projectId, scoped, cached], previous) => {
    const contextChanged = !previous || projectId !== previous[0] || scoped !== previous[1]
    if (contextChanged) {
      loadGeneration++
      loading.value = false
      loadError.value = ''
    }
    if (projectId && scoped && !cached) void load()
  },
  { immediate: true }
)

async function load() {
  const projectId = props.projectId
  if (!projectId || !inProjectScope.value) return
  const generation = ++loadGeneration
  loading.value = true
  loadError.value = ''
  try {
    const value = await api.rateLimits.get(projectId)
    if (generation !== loadGeneration || projectId !== props.projectId) return
    emit('update:cached', value)
    fillFromSettings()
  } catch (e) {
    if (generation !== loadGeneration || projectId !== props.projectId) return
    loadError.value = errorMessage(e, t('pages.apiPreview.rateLimit.loadFailed'))
  } finally {
    if (generation === loadGeneration) loading.value = false
  }
}

function validate(): string {
  const max = settings.value?.max
  if (!canSave.value || parsed.value.perSecond <= 0 || parsed.value.perMinute <= 0) {
    return t('pages.apiPreview.rateLimit.invalidPositive')
  }
  if (max && (parsed.value.perSecond > max.perSecond || parsed.value.perMinute > max.perMinute)) {
    return t('pages.apiPreview.rateLimit.invalidRange', { max: max.perSecond })
  }
  if (parsed.value.perMinute < parsed.value.perSecond) {
    return t('pages.apiPreview.rateLimit.invalidOrder')
  }
  return ''
}

function patchCache(rules: RateLimitRule[]) {
  if (!settings.value) return
  emit('update:cached', { ...settings.value, rules })
}

async function save() {
  validationError.value = validate()
  if (validationError.value) return
  saving.value = true
  try {
    const saved = await api.rateLimits.put(props.projectId, {
      method: props.method,
      path: props.path,
      perSecond: parsed.value.perSecond,
      perMinute: parsed.value.perMinute
    })
    patchCache([...(settings.value?.rules ?? []).filter((r) => !(r.method === saved.method && r.path === saved.path)), saved])
    toast.success(t('pages.apiPreview.rateLimit.saved'))
  } catch (e) {
    validationError.value = errorMessage(e, t('pages.apiPreview.rateLimit.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function reset() {
  resetOpen.value = false
  saving.value = true
  try {
    await api.rateLimits.remove(props.projectId, props.method, props.path)
    patchCache((settings.value?.rules ?? []).filter((r) => !(r.method === props.method && r.path === props.path)))
    fillFromSettings()
    toast.success(t('pages.apiPreview.rateLimit.resetDone'))
  } catch (e) {
    toast.error(errorMessage(e, t('pages.apiPreview.rateLimit.resetFailed')))
  } finally {
    saving.value = false
  }
}
</script>
