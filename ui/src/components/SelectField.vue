<template>
  <!-- SelectField：带标签的 Select 统一封装；bare 用于无标签的裸下拉，其余属性（id / class / data-*）透传到触发器。 -->
  <component :is="bare ? 'div' : Field" :class="bare ? 'contents' : fieldClass">
    <FieldLabel v-if="label" :for="idAttr">{{ label }}</FieldLabel>
    <Select :model-value="modelValue" :disabled="disabled" @update:model-value="emit('update:modelValue', $event)">
      <SelectTrigger v-bind="$attrs" :size="size" :disabled="disabled || undefined">
        <SelectValue :placeholder="placeholder" />
      </SelectTrigger>
      <SelectContent>
        <SelectItem v-for="option in options" :key="option.value" :value="option.value">
          {{ option.label }}
        </SelectItem>
      </SelectContent>
    </Select>
    <FieldDescription v-if="hint">{{ hint }}</FieldDescription>
    <slot />
  </component>
</template>

<script setup lang="ts">
/** SelectField：带标签的 Select 统一封装（表单字段与筛选栏共用同一套选项渲染）。 */
import { useAttrs } from 'vue'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'

interface SelectOption {
  value: string
  label: string
}

defineOptions({ inheritAttrs: false })

withDefaults(defineProps<{
  modelValue?: string | number
  label?: string
  options: SelectOption[]
  placeholder?: string
  size?: 'sm' | 'default'
  disabled?: boolean
  /** 无标签的裸下拉：不包 Field，用于行内筛选与开关组合。 */
  bare?: boolean
  hint?: string
  fieldClass?: string
}>(), {
  modelValue: undefined,
  label: '',
  placeholder: undefined,
  size: 'default',
  disabled: false,
  bare: false,
  hint: '',
  fieldClass: undefined
})

const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
const attrs = useAttrs()
const idAttr = attrs.id as string | undefined
</script>
