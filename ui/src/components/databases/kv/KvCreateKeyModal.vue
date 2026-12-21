<template>
  <SbModal
    :open="open"
    :title="t('components.kvCreate.title')"
    :max-width="520"
    :confirm-loading="submitting"
    :ok-button-props="{ disabled: !canSubmit }"
    :ok-text="t('components.kvCreate.create')"
    @ok="submit"
    @update:open="emit('update:open', $event)"
  >
    <FieldGroup>
      <TextField :label="t('components.kvCreate.keyLabel')" id="kv-create-key" v-model="keyName" :placeholder="t('components.kvCreate.keyPlaceholder')" />
      <SelectField v-model="keyType" :label="t('components.kvCreate.typeLabel')" :placeholder="t('components.kvCreate.typePlaceholder')" :options="keyTypeOptions" />

      <Field v-if="keyType === 'string'">
        <FieldLabel for="kv-create-string">{{ t('components.kvCreate.valueLabel') }}</FieldLabel>
        <Textarea id="kv-create-string" v-model="stringValue" :rows="3" :placeholder="t('components.kvCreate.valuePlaceholder')" />
      </Field>

      <template v-if="keyType === 'hash'">
        <Field v-for="(pair, i) in hashPairs" :key="i">
          <FieldLabel v-if="i === 0">{{ t('components.kvCreate.initialField') }}</FieldLabel>
          <div class="flex flex-wrap items-center gap-2">
            <Input v-model="pair.field" :placeholder="t('components.kvCreate.fieldPlaceholder')" class="min-w-32 flex-1" />
            <Input v-model="pair.value" :placeholder="t('components.kvCreate.fieldValuePlaceholder')" class="min-w-32 flex-1" />
            <Button
              v-if="hashPairs.length > 1"
              variant="ghost"
              size="sm"
              class="shrink-0"
              @click="hashPairs.splice(i, 1)"
            >{{ t('components.kvCreate.del') }}</Button>
          </div>
        </Field>
        <Button variant="outline" size="sm" class="self-start" @click="hashPairs.push({ field: '', value: '' })">
          {{ t('components.kvCreate.addField') }}
        </Button>
      </template>

      <Field v-if="keyType === 'list'">
        <FieldLabel for="kv-create-list">{{ t('components.kvCreate.listLabel') }}</FieldLabel>
        <Textarea id="kv-create-list" v-model="listText" :rows="3" placeholder="a&#10;b&#10;c" />
      </Field>

      <Field v-if="keyType === 'set'">
        <FieldLabel for="kv-create-set">{{ t('components.kvCreate.setLabel') }}</FieldLabel>
        <Textarea id="kv-create-set" v-model="setText" :rows="3" placeholder="tag-a&#10;tag-b" />
      </Field>

      <template v-if="keyType === 'zset'">
        <Field v-for="(pair, i) in zsetPairs" :key="i">
          <FieldLabel v-if="i === 0">{{ t('components.kvCreate.initialMember') }}</FieldLabel>
          <div class="flex flex-wrap items-center gap-2">
            <Input v-model="pair.elem" :placeholder="t('components.kvCreate.memberPlaceholder')" class="min-w-32 flex-1" />
            <Input v-model="pair.score" :placeholder="t('components.kvCreate.scorePlaceholder')" type="number" class="w-28 shrink-0" />
            <Button
              v-if="zsetPairs.length > 1"
              variant="ghost"
              size="sm"
              class="shrink-0"
              @click="zsetPairs.splice(i, 1)"
            >{{ t('components.kvCreate.del') }}</Button>
          </div>
        </Field>
        <Button variant="outline" size="sm" class="self-start" @click="zsetPairs.push({ elem: '', score: '' })">
          {{ t('components.kvCreate.addMember') }}
        </Button>
      </template>

      <Field>
        <FieldLabel>{{ t('components.kvCreate.expiryLabel') }}</FieldLabel>
        <div class="flex flex-wrap items-center gap-2">
          <SelectField v-model="ttlMode" bare class="w-36 shrink-0" :options="ttlModeOptions" />
          <Input
            v-if="ttlMode === 'custom'"
            v-model="ttlSeconds"
            type="number"
            min="1"
            class="min-w-32 flex-1 sm:w-40 sm:flex-none"
            :placeholder="t('components.kvCreate.secondsPlaceholder')"
          />
          <span v-if="ttlMode === 'custom'" class="text-xs text-muted-foreground">{{ t('components.kvCreate.secondsPlaceholder') }}</span>
        </div>
      </Field>
    </FieldGroup>
  </SbModal>
</template>

<script setup lang="ts">
import SelectField from '@/components/SelectField.vue'
import TextField from '@/components/TextField.vue'
import { errorMessage } from '@/utils/format'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { api } from '../../../services/api'
import SbModal from '../../modal/SbModal.vue'

const props = defineProps<{
  open: boolean
  projectId: string
  readonly?: boolean
}>()

const emit = defineEmits<{
  'update:open': [open: boolean]
  created: [key: string]
}>()

const { t } = useI18n()

const keyName = ref('')
const keyType = ref<'string' | 'hash' | 'list' | 'set' | 'zset'>('string')
const keyTypeOptions = [
  { value: 'string', label: 'String' },
  { value: 'hash', label: 'Hash' },
  { value: 'list', label: 'List' },
  { value: 'set', label: 'Set' },
  { value: 'zset', label: 'ZSet' }
]
const ttlModeOptions = computed(() => [
  { value: 'none', label: t('components.kvCreate.ttlForever') },
  { value: 'custom', label: t('components.kvCreate.ttlCustom') }
])
const stringValue = ref('')
const hashPairs = ref([{ field: '', value: '' }])
const listText = ref('')
const setText = ref('')
const zsetPairs = ref([{ elem: '', score: '' }])
const ttlMode = ref<'none' | 'custom'>('none')
const ttlSeconds = ref('')
const submitting = ref(false)

watch(
  () => props.open,
  (v) => {
    if (v) {
      keyName.value = ''
      keyType.value = 'string'
      stringValue.value = ''
      hashPairs.value = [{ field: '', value: '' }]
      listText.value = ''
      setText.value = ''
      zsetPairs.value = [{ elem: '', score: '' }]
      ttlMode.value = 'none'
      ttlSeconds.value = ''
    }
  }
)

const canSubmit = computed(() => {
  if (!keyName.value.trim()) return false
  if (ttlMode.value === 'custom') {
    const s = Number(ttlSeconds.value)
    if (!Number.isFinite(s) || s <= 0) return false
  }
  switch (keyType.value) {
    case 'hash':
      return hashPairs.value.some((p) => p.field.trim())
    case 'list':
      return listText.value.trim().length > 0
    case 'set':
      return setText.value.trim().length > 0
    case 'zset':
      return zsetPairs.value.some((p) => p.elem.trim() && p.score !== '' && Number.isFinite(Number(p.score)))
    default:
      return true // string 允许空值
  }
})

function lines(text: string): string[] {
  return text.split('\n').map((s) => s.trim()).filter((s) => s.length > 0)
}

/** 重名：提示后保持弹窗打开，便于直接改名重试。 */
function rejectExisting(key: string) {
  toast.error(t('components.kvCreate.keyExists', { key }))
}

async function submit() {
  const key = keyName.value.trim()
  if (!key) return
  submitting.value = true
  try {
    const pid = props.projectId
    // 新建不是覆盖：同名 Key 已存在时拒绝。String 的 SET 会静默覆盖旧值，
    // Hash / List / Set / ZSet 的写入则会合并进已有结构，都不是用户点「创建」想要的结果。
    const exists = await api.kv.exec(pid, { type: 'cmd', argvs: ['EXISTS', key] })
    if (typeof exists === 'number' && exists > 0) return rejectExisting(key)
    // 类型化写入统一带 ttl_ms（0 之外的正数相对过期），不再区分命令补 expire
    const ttlMs = ttlMode.value === 'custom' ? Number(ttlSeconds.value) * 1000 : undefined
    const common = ttlMs !== undefined ? { ttl_ms: ttlMs } : {}
    switch (keyType.value) {
      case 'string': {
        // nx 兜底查重与写入之间被他人抢先创建的窗口；条件不满足时后端返回 null（成功为 "OK"）
        const reply = await api.kv.exec(pid, {
          type: 'String',
          args: { key, value: stringValue.value, nx: true, ...common }
        })
        if (reply === null) return rejectExisting(key)
        break
      }
      case 'hash': {
        const fields: Record<string, string> = {}
        for (const p of hashPairs.value) {
          if (p.field.trim()) fields[p.field.trim()] = p.value
        }
        await api.kv.exec(pid, { type: 'Hash', args: { key, fields, ...common } })
        break
      }
      case 'list':
        await api.kv.exec(pid, {
          type: 'List',
          args: { key, elems: lines(listText.value), side: 'back', ...common }
        })
        break
      case 'set':
        await api.kv.exec(pid, { type: 'Set', args: { key, elems: lines(setText.value), ...common } })
        break
      case 'zset':
        await api.kv.exec(pid, {
          type: 'ZSet',
          args: {
            key,
            items: zsetPairs.value
              .filter((p) => p.elem.trim() && p.score !== '')
              .map((p) => ({ elem: p.elem.trim(), score: Number(p.score) })),
            ...common
          }
        })
        break
    }
    toast.success(t('components.kvCreate.created'))
    emit('update:open', false)
    emit('created', key)
  } catch (e) {
    toast.error(errorMessage(e, t('components.kvCreate.createFailed')))
  } finally {
    submitting.value = false
  }
}
</script>
