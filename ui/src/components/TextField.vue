<template>
  <!-- TextField：FieldLabel + Input 的最小表单字段封装；其余输入框属性经 $attrs 透传。 -->
  <Field :class="fieldClass" :data-invalid="error ? true : undefined">
    <FieldLabel v-if="label" :for="idAttr">{{ label }}</FieldLabel>
    <Input v-bind="$attrs" :model-value="modelValue" @update:model-value="emit('update:modelValue', $event)" />
    <FieldDescription v-if="hint" :id="hintId">{{ hint }}</FieldDescription>
    <FieldError v-if="error" :id="errorId">{{ error }}</FieldError>
  </Field>
</template>

<script setup lang="ts">
/** TextField：单行输入字段的统一封装（label + Input + 可选说明 / 错误）。 */
import { useAttrs } from 'vue'
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'

defineOptions({ inheritAttrs: false })

withDefaults(defineProps<{
  label?: string
  modelValue?: string | number
  hint?: string
  error?: string
  hintId?: string
  errorId?: string
  fieldClass?: string
}>(), { label: '', modelValue: undefined, hint: '', error: '', hintId: undefined, errorId: undefined, fieldClass: undefined })

const emit = defineEmits<{ 'update:modelValue': [value: string | number] }>()
const attrs = useAttrs()
const idAttr = attrs.id as string | undefined
</script>
