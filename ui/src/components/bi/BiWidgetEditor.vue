<template>
  <SbModal
    :open="open"
    :title="isNew ? t('components.bi.editor.titleNew') : t('components.bi.editor.titleEdit')"
    :max-width="760"
    :ok-text="t('components.bi.editor.save')"
    :ok-button-props="{ disabled: !valid }"
    @update:open="emit('update:open', $event)"
    @ok="save"
  >
    <div class="flex flex-col gap-4" data-testid="bi-editor">
      <TextField v-model="draft.title" :label="t('components.bi.editor.name')" maxlength="40" data-field="title" :error="titleMissing ? t('components.bi.editor.titleRequired') : ''" />

      <Field>
        <FieldLabel>{{ t('components.bi.editor.type') }}</FieldLabel>
        <BiChartTypePicker v-model="draft.type" :widget="draft" :fields="fields" :inferred="inferred" :builtin-time="builtinTime" allow-scatter-setup />
      </Field>

      <!-- 散点：X / Y / 大小 / 系列，不聚合 -->
      <template v-if="scatterMode">
        <div class="flex flex-wrap gap-3">
          <SelectField field-class="min-w-40 flex-1" class="w-full" :label="t('components.bi.editor.x')" :model-value="draft.x || undefined" :options="numberOptions" data-field="x" @update:model-value="setField('x', $event)" />
          <SelectField field-class="min-w-40 flex-1" class="w-full" :label="t('components.bi.editor.y')" :model-value="draft.y || undefined" :options="numberOptions" data-field="y" @update:model-value="setField('y', $event)" />
        </div>
        <div class="flex flex-wrap gap-3">
          <SelectField field-class="min-w-40 flex-1" class="w-full" :label="t('components.bi.editor.size')" :model-value="draft.size || NONE" :options="withNone(numberOptions)" data-field="size" @update:model-value="setField('size', $event)" />
          <SelectField field-class="min-w-40 flex-1" class="w-full" :label="t('components.bi.editor.series')" :model-value="draft.series || NONE" :options="withNone(categoryOptions)" data-field="series" @update:model-value="setField('series', $event)" />
        </div>
      </template>

      <!-- 聚合：度量 + 维度 + 系列 -->
      <template v-else>
        <Field>
          <FieldLabel>{{ t('components.bi.editor.metrics') }}</FieldLabel>
          <div class="flex flex-col gap-2">
            <div v-for="(row, i) in metricRows" :key="i" class="flex flex-wrap items-center gap-2" data-testid="metric-row">
              <SelectField bare class="w-36 shrink-0" :model-value="row.kind" :options="metricKindOptions" :data-metric-kind="i" @update:model-value="setMetricKind(i, $event)" />
              <SelectField v-if="row.kind !== 'count'" bare class="min-w-32 flex-1" :model-value="row.field || undefined" :options="metricFieldOptions(row.kind)" :placeholder="t('components.bi.editor.metricField')" :data-metric-field="i" @update:model-value="setMetricField(i, $event)" />
              <Button type="button" size="icon-sm" variant="ghost" :aria-label="t('components.bi.editor.removeMetric')" :disabled="metricRows.length <= 1" :data-remove-metric="i" @click="removeMetric(i)">
                <XIcon />
              </Button>
            </div>
            <div>
              <Button type="button" size="sm" variant="outline" :disabled="draft.metrics.length >= MAX_METRICS" data-action="add-metric" @click="addMetric">
                <PlusIcon data-icon="inline-start" />{{ t('components.bi.editor.addMetric') }}
              </Button>
            </div>
          </div>
        </Field>

        <div class="flex flex-wrap gap-3">
          <SelectField field-class="min-w-40 flex-1" class="w-full" :label="t('components.bi.editor.groupBy')" :model-value="groupField || NONE" :options="withNone(groupableOptions)" data-field="group" @update:model-value="setGroupField($event)" />
          <SelectField v-if="groupIsDate" field-class="min-w-32 sm:w-40 sm:flex-none" class="w-full" :label="t('components.bi.editor.timeBucket')" :model-value="parsedGroup?.unit || 'day'" :options="timeUnitOptions" data-field="unit" @update:model-value="setUnit($event)" />
          <TextField v-if="groupIsNumber" field-class="min-w-32 sm:w-40 sm:flex-none" :label="t('components.bi.editor.binStep')" type="number" min="0" step="any" :model-value="binText" data-field="bin" @update:model-value="setBin(String($event))" />
          <SelectField field-class="min-w-40 flex-1" class="w-full" :label="t('components.bi.editor.series')" :model-value="draft.series || NONE" :disabled="!groupField" :options="withNone(seriesOptions)" data-field="series" @update:model-value="setField('series', $event)" />
        </div>
      </template>

      <TextField v-model="draft.filter" :label="t('components.bi.editor.filter')" :placeholder="t('pages.dataBrowser.filter')" data-field="filter" />

      <div v-if="!scatterMode" class="flex flex-wrap gap-3">
        <SelectField field-class="min-w-40 flex-1" class="w-full" :label="t('components.bi.editor.sort')" :model-value="draft.sort ? sortKey : NONE" :options="sortSelectOptions" data-field="sort" @update:model-value="setSortKey" />
        <SelectField v-if="draft.sort" field-class="min-w-32 sm:w-40 sm:flex-none" class="w-full" :label="t('components.bi.editor.sortDirection')" :model-value="sortDesc ? 'desc' : 'asc'" :options="sortDirOptions" data-field="sort-dir" @update:model-value="setSortDir" />
      </div>

      <div class="flex flex-col gap-3 border-t border-border pt-3">
        <p class="text-xs text-muted-foreground">{{ t('components.bi.editor.displayGroup') }}</p>
      <div class="flex flex-wrap gap-3">
        <TextField field-class="min-w-32 flex-1" :label="t('components.bi.editor.limit')" type="number" min="1" :max="limitMax" :model-value="draft.limit ?? ''" data-field="limit" @update:model-value="patch({ limit: toLimit(String($event)) })" />
        <SelectField field-class="min-w-32 flex-1" class="w-full" :label="t('components.bi.editor.span')" :model-value="String(draft.span)" :options="spanOptions" data-field="span" @update:model-value="patch({ span: Number($event) as BiSpan })" />
      </div>

      <div v-if="showStyleSwitches" class="flex flex-wrap items-center gap-5">
        <label v-if="effectiveType === 'line'" class="flex items-center gap-2 text-sm">
          <Switch :model-value="Boolean(draft.area)" data-switch="area" @update:model-value="draft.area = $event" />
          {{ t('components.bi.editor.area') }}
        </label>
        <label v-if="effectiveType === 'pie'" class="flex items-center gap-2 text-sm">
          <Switch :model-value="Boolean(draft.donut)" data-switch="donut" @update:model-value="draft.donut = $event" />
          {{ t('components.bi.editor.donut') }}
        </label>
      </div>

      </div>

      <p v-if="problem" class="text-sm text-destructive" data-testid="editor-problem">
        {{ t('components.bi.editor.incompatible', { reason: t(`components.bi.reason.${problem}`) }) }}
      </p>
    </div>
  </SbModal>
</template>

<script setup lang="ts">
// BiWidgetEditor：图表配置弹窗。
// 校验全部来自 bi-compat（与类型选择器、Agent 结果校验同一份口径）；
// 保存时只回传一个 BiWidget，由页面决定是新增还是更新。
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { PlusIcon, XIcon } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import SelectField from '@/components/SelectField.vue'
import TextField from '@/components/TextField.vue'
import { Switch } from '@/components/ui/switch'
import SbModal from '@/components/modal/SbModal.vue'
import BiChartTypePicker from '@/components/bi/BiChartTypePicker.vue'
import type { BiSpan, BiWidget, CollectionField } from '@/services/types'
import { resolveAutoType } from '@/utils/bi-auto'
import {
  AGGREGATE_MAX_LIMIT,
  MAX_METRICS,
  POINTS_MAX_LIMIT,
  TIME_UNITS,
  checkType,
  fieldMap,
  formatGroupBy,
  metricAlias,
  parseGroupBy,
  parseMetric
} from '@/utils/bi-compat'
import { newWidgetId } from '@/composables/useBiDashboard'

/** Select 不允许空串作为 value，用哨兵值表示「无」。 */
const NONE = '__none__'
const METRIC_KINDS = ['count', 'sum', 'avg', 'min', 'max', 'distinct'] as const

const props = withDefaults(defineProps<{
  open: boolean
  /** 编辑已有图表 / 调整 Agent 结果时传入；新增时为 null。 */
  widget: BiWidget | null
  fields: CollectionField[]
  /** 数据源是否有内置 created_at / updated_at：集合有，SQL 表没有。 */
  builtinTime?: boolean
}>(), { builtinTime: true })
const emit = defineEmits<{ 'update:open': [value: boolean]; save: [widget: BiWidget] }>()
const { t } = useI18n()

function blank(): BiWidget {
  return { id: newWidgetId(), title: '', type: 'auto', metrics: ['count'], span: 6 }
}

const draft = reactive<BiWidget>(blank())
const isNew = ref(true)

watch(
  () => props.open,
  (open) => {
    if (!open) return
    isNew.value = !props.widget
    const src = props.widget ? { ...props.widget, metrics: [...props.widget.metrics] } : blank()
    for (const key of Object.keys(draft)) delete (draft as unknown as Record<string, unknown>)[key]
    Object.assign(draft, src)
  },
  { immediate: true }
)

const fieldIndex = computed(() => fieldMap(props.fields, props.builtinTime))
const allFields = computed(() => [...fieldIndex.value.values()])
const numberFields = computed(() => allFields.value.filter((f) => f.type === 'number'))
const categoryFields = computed(() => allFields.value.filter((f) => ['text', 'select', 'bool', 'email', 'url'].includes(f.type)))
const groupableFields = computed(() => allFields.value.filter((f) => f.type !== 'json'))
const seriesFields = computed(() => allFields.value.filter((f) => f.type !== 'json' && f.name !== groupField.value))
const mapOptions = (list: CollectionField[]) => list.map((f) => ({ value: f.name, label: f.name }))
const numberOptions = computed(() => mapOptions(numberFields.value))
const categoryOptions = computed(() => mapOptions(categoryFields.value))
const groupableOptions = computed(() => mapOptions(groupableFields.value))
const seriesOptions = computed(() => mapOptions(seriesFields.value))
const noneOption = computed(() => ({ value: NONE, label: t('components.bi.editor.none') }))
const withNone = (list: { value: string; label: string }[]) => [noneOption.value, ...list]
const metricKindOptions = computed(() => METRIC_KINDS.map((kind) => ({ value: kind, label: t(`components.bi.kind.${kind}`) })))
const metricFieldOptions = (kind: string) => mapOptions(metricFieldsFor(kind))
const timeUnitOptions = computed(() => TIME_UNITS.map((u) => ({ value: u, label: t(`components.bi.unit.${u}`) })))
const sortDirOptions = computed(() => [
  { value: 'desc', label: t('components.bi.editor.sortDesc') },
  { value: 'asc', label: t('components.bi.editor.sortAsc') }
])
const spanOptions = computed(() => [
  { value: '4', label: t('components.bi.editor.spanQuarter') },
  { value: '6', label: t('components.bi.editor.spanHalf') },
  { value: '8', label: t('components.bi.editor.spanTwoThirds') },
  { value: '12', label: t('components.bi.editor.spanFull') }
])

const scatterMode = computed(() => draft.type === 'scatter' || Boolean(draft.x || draft.y))

const parsedGroup = computed(() => parseGroupBy(draft.groupBy))
const groupField = computed(() => parsedGroup.value?.field ?? '')
const groupType = computed(() => fieldIndex.value.get(groupField.value)?.type)
const groupIsDate = computed(() => groupType.value === 'date')
const groupIsNumber = computed(() => groupType.value === 'number')
const binText = computed(() => (parsedGroup.value?.bin !== undefined ? String(parsedGroup.value.bin) : ''))

/**
 * 把度量字符串拆成编辑行。必须容忍「已选聚合方式、还没选字段」的草稿态（`sum:`）：
 * parseMetric 把它判为非法并返回 null，若据此回落成 count，用户一选「求和」界面就弹回「记录数」，
 * 字段选择器永远出不来。保存前的合法性仍由 checkType 把关。
 */
function parseMetricRow(raw: string): { kind: string; field: string } {
  const parsed = parseMetric(raw)
  if (parsed) return { kind: parsed.kind, field: parsed.field ?? '' }
  const [kind, field = ''] = raw.split(':')
  return (METRIC_KINDS as readonly string[]).includes(kind) ? { kind, field } : { kind: 'count', field: '' }
}

const metricRows = computed(() => draft.metrics.map(parseMetricRow))

function metricFieldsFor(kind: string): CollectionField[] {
  if (kind === 'sum' || kind === 'avg') return numberFields.value
  if (kind === 'min' || kind === 'max') return allFields.value.filter((f) => f.type === 'number' || f.type === 'date')
  return groupableFields.value
}

function writeMetric(i: number, kind: string, field: string) {
  const next = [...draft.metrics]
  next[i] = kind === 'count' ? 'count' : field ? `${kind}:${field}` : `${kind}:`
  draft.metrics = next
}
function setMetricKind(i: number, kind: unknown) {
  const k = String(kind)
  const current = metricRows.value[i]
  const keep = metricFieldsFor(k).some((f) => f.name === current.field) ? current.field : ''
  writeMetric(i, k, keep)
}
function setMetricField(i: number, field: unknown) {
  writeMetric(i, metricRows.value[i].kind, String(field))
}
function addMetric() {
  if (draft.metrics.length < MAX_METRICS) draft.metrics = [...draft.metrics, 'count']
}
function removeMetric(i: number) {
  if (draft.metrics.length > 1) draft.metrics = draft.metrics.filter((_, idx) => idx !== i)
}

function setGroupField(value: unknown) {
  const name = String(value)
  if (name === NONE) {
    draft.groupBy = undefined
    draft.series = undefined
    return
  }
  const type = fieldIndex.value.get(name)?.type
  // 选中日期字段默认按天分桶；数值字段默认步长 10；其余直接分组。
  draft.groupBy = type === 'date' ? `${name}:day` : type === 'number' ? `${name}:bin=10` : name
  if (draft.series === name) draft.series = undefined
}
function setUnit(unit: unknown) {
  if (groupField.value) draft.groupBy = formatGroupBy({ field: groupField.value, unit: unit as (typeof TIME_UNITS)[number] })
}
function setBin(text: string) {
  const step = Number(text)
  if (!groupField.value) return
  // 非法步长保留原文，让校验给出明确提示，而不是悄悄改成别的值。
  draft.groupBy = Number.isFinite(step) && step > 0 ? formatGroupBy({ field: groupField.value, bin: step }) : `${groupField.value}:bin=${text || 0}`
}

/** 单字段写入：所有「只改一个字段、不联动别的字段」的 setter 走这里。 */
function patch(partial: Partial<BiWidget>) {
  Object.assign(draft, partial)
}

type PlainKey = 'x' | 'y' | 'size' | 'series'
/** 下拉值 → 字段值：哨兵 / 空串表示「无」。 */
const unNone = (value: unknown): string | undefined => {
  const v = String(value)
  return v === NONE || v === '' ? undefined : v
}
const setField = (key: PlainKey, value: unknown) => patch({ [key]: unNone(value) })
/** 空串或非有限数视为未设置（走服务端默认上限）。 */
const toLimit = (text: string): number | undefined => {
  const n = Number(text)
  return text === '' || !Number.isFinite(n) ? undefined : n
}

const limitMax = computed(() => (scatterMode.value ? POINTS_MAX_LIMIT : AGGREGATE_MAX_LIMIT))

/** 可排序的列：维度 / 系列列 / 各度量别名（与后端允许的响应列一致）。 */
const sortOptions = computed(() => {
  const out: Array<{ value: string; label: string }> = []
  if (draft.groupBy) out.push({ value: 'x', label: t('components.bi.editor.sortByDimension', { field: groupField.value }) })
  if (draft.groupBy && draft.series) out.push({ value: 'series', label: t('components.bi.editor.sortBySeries', { field: draft.series }) })
  for (const raw of draft.metrics) {
    const m = parseMetric(raw)
    if (m) out.push({ value: metricAlias(m), label: metricLabel(metricAlias(m)) })
  }
  return out
})
const sortSelectOptions = computed(() => [{ value: NONE, label: t('components.bi.editor.sortDefault') }, ...sortOptions.value])
const sortKey = computed(() => (draft.sort ?? '').replace(/^-/, ''))
const sortDesc = computed(() => (draft.sort ?? '').startsWith('-'))

function metricLabel(alias: string): string {
  if (alias === 'count') return t('components.bi.metric.count')
  const [kind, ...rest] = alias.split('_')
  const field = rest.join('_')
  return ['sum', 'avg', 'min', 'max', 'distinct'].includes(kind) ? t(`components.bi.metric.${kind}`, { field }) : alias
}
function setSortKey(value: unknown) {
  const key = String(value)
  if (key === NONE) {
    draft.sort = undefined
    return
  }
  draft.sort = sortDesc.value ? `-${key}` : key
}
function setSortDir(value: unknown) {
  const key = sortKey.value
  if (!key) return
  draft.sort = String(value) === 'desc' ? `-${key}` : key
}

// 度量 / 维度 / 系列变化后，指向已不存在列的排序必须清掉，否则保存成功但请求必然 400。
// immediate：打开一个带着陈旧 sort 的图表（如度量字段被删）时也先自愈，而不是卡住保存。
watch(
  () => sortOptions.value.map((o) => o.value).join(','),
  () => {
    if (draft.sort && !sortOptions.value.some((o) => o.value === sortKey.value)) draft.sort = undefined
  },
  { immediate: true }
)

/** 当前真正生效的类型：auto 要先按规则解析，用于决定显示哪些样式开关。 */
const resolved = computed(() => resolveAutoType(draft, fieldIndex.value))
const effectiveType = computed(() => (draft.type === 'auto' ? resolved.value : draft.type))
const inferred = computed(() => (draft.type === 'auto' ? resolved.value : null))
const showStyleSwitches = computed(() => effectiveType.value === 'line' || effectiveType.value === 'pie')

const titleMissing = computed(() => draft.title.trim() === '')
const check = computed(() => {
  // 切到散点时清掉聚合配置、切回聚合时清掉散点配置，由校验指出残留冲突。
  return checkType(draft.type, normalized(), fieldIndex.value)
})
const problem = computed(() => (check.value.ok ? '' : check.value.reason))
const valid = computed(() => !titleMissing.value && check.value.ok)

/** 选择散点类型时：保证 metrics 为空；离开散点时：丢掉 x / y / size。 */
function normalized(): BiWidget {
  const out: BiWidget = { ...draft, metrics: [...draft.metrics] }
  if (draft.type === 'scatter') {
    out.metrics = []
    out.groupBy = undefined
  } else if (!draft.x && !draft.y) {
    out.x = out.y = out.size = undefined
  }
  return out
}

watch(
  () => draft.type,
  (type, previous) => {
    if (type === 'scatter') {
      draft.metrics = []
      draft.groupBy = undefined
      return
    }
    // 离开散点：X / Y / 大小只对散点有意义，必须清掉，否则 auto / table 仍会把它当散点配置，
    // 界面停在散点表单、度量行消失，用户无路可退。
    if (previous === 'scatter') {
      draft.x = draft.y = draft.size = undefined
      if (draft.metrics.length === 0) draft.metrics = ['count']
    }
  }
)

function save() {
  if (!valid.value) return
  const out = normalized()
  out.title = out.title.trim()
  if (!out.filter?.trim()) out.filter = undefined
  else out.filter = out.filter.trim()
  // 去掉值为 undefined 的键，避免写进 localStorage 的 JSON 里留下噪音。
  const clean = Object.fromEntries(Object.entries(out).filter(([, v]) => v !== undefined)) as unknown as BiWidget
  emit('save', clean)
  emit('update:open', false)
}
</script>
