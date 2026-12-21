<template>
  <!-- AgentQuestionCard：对话内的行内提问卡（D1 双通道提问的界面出口）。
       与 AgentConfirmCard 同一形态但语义不同：确认卡放行一次工具调用，提问卡取内容。
       run 停下来等人，不判失败；提交后本地置灰防重复，Esc 等于「无法处理」。 -->
  <Card
    size="sm"
    data-slot="agent-question-card"
    :data-call-id="question.callId"
    class="border-info/50 bg-info/5"
    @keydown.esc.stop.prevent="decline"
  >
    <CardHeader>
      <CardTitle class="flex items-center gap-1.5 text-xs">
        <MessageCircleQuestionIcon class="size-3.5 shrink-0 text-info" aria-hidden="true" />
        <span>{{ question.title || t('components.agentQuestion.title') }}</span>
      </CardTitle>
    </CardHeader>
    <CardContent class="space-y-2 px-3 text-xs">
      <p class="whitespace-pre-wrap text-muted-foreground">{{ question.body }}</p>

      <div v-if="question.options.length" class="space-y-1.5">
        <label
          v-for="option in question.options"
          :key="option.id"
          class="flex cursor-pointer items-start gap-2 rounded-md border border-border px-2 py-1.5"
          :class="selected === option.id ? 'bg-accent' : 'bg-background'"
        >
          <input
            v-model="selected"
            type="radio"
            :name="`question-${question.callId}`"
            :value="option.id"
            :disabled="submitted"
            class="mt-0.5 accent-primary"
            @change="freeText = ''"
          />
          <span class="min-w-0">
            <span class="block text-foreground">{{ option.label }}</span>
            <span v-if="option.description" class="block text-muted-foreground">
              {{ option.description }}
            </span>
          </span>
        </label>
      </div>

      <textarea
        v-if="question.allowFreeText"
        v-model="freeText"
        :disabled="submitted"
        :placeholder="t('components.agentQuestion.freeTextPlaceholder')"
        data-slot="agent-question-textarea"
        rows="2"
        class="w-full resize-y rounded-md border border-input bg-background px-2 py-1.5 text-foreground placeholder:text-muted-foreground"
        @input="selected = ''"
      />

      <div class="flex justify-end gap-2">
        <Button size="sm" variant="outline" :disabled="submitted" @click="decline">
          {{ t('components.agentQuestion.decline') }}
        </Button>
        <Button
          ref="submitBtn"
          size="sm"
          :disabled="submitted || !canSubmit"
          data-slot="agent-question-submit"
          @click="submit"
        >
          {{ submitted ? t('components.agentQuestion.answered') : t('components.agentQuestion.submit') }}
        </Button>
      </div>
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessageCircleQuestionIcon } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type { AgentQuestionEvent } from '@/services/types'

const props = defineProps<{
  /** 待回答的问题（call_id / 正文 / 选项 / 是否允许自由文本）。 */
  question: AgentQuestionEvent
}>()

const emit = defineEmits<{
  /** 提交答案：选项优先；没有选项时提交自由文本。 */
  (e: 'submit', payload: { optionId?: string; answer?: string }): void
  /** 无法处理（Esc 同义）。 */
  (e: 'decline'): void
}>()

const { t } = useI18n()

/** 选中的选项 id（与自由文本互斥）。 */
const selected = ref('')
/** 自由文本答案。 */
const freeText = ref('')
/** 本地已提交标记：提交后立即置灰，不等待父层状态回传。 */
const submitted = ref(false)

const canSubmit = computed(() => {
  if (selected.value) return true
  return props.question.allowFreeText && freeText.value.trim().length > 0
})

const submitBtn = ref<{ $el?: HTMLElement } | null>(null)

/**
 * 提交答案：选项优先于自由文本（两者互斥，输入其一会清空另一个）。
 * 置灰是本地行为，父层失败时由父层保留卡片让用户重试。
 */
function submit() {
  if (submitted.value || !canSubmit.value) return
  submitted.value = true
  if (selected.value) {
    emit('submit', { optionId: selected.value })
    return
  }
  emit('submit', { answer: freeText.value.trim() })
}

/** 无法处理：交回执行内核，run 的终态由模型决定，拒绝本身不构成失败。 */
function decline() {
  if (submitted.value) return
  submitted.value = true
  emit('decline')
}

/** 有选项时聚焦第一个可选，否则聚焦提交按钮；键盘用户可直接操作。 */
onMounted(() => {
  submitBtn.value?.$el?.focus?.()
})
</script>
