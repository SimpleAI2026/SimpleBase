<template>
  <!-- 消耗分布：默认只按 token 展示；配置了模型单价时才追加「估算 $」。 -->
  <Card size="sm" class="min-w-0">
    <CardHeader class="border-b">
      <CardTitle class="text-sm">{{ resolvedTitle }}</CardTitle>
      <CardDescription v-if="description" class="text-xs">{{ description }}</CardDescription>
    </CardHeader>
    <CardContent class="flex flex-col gap-3 pt-4">
      <p v-if="!rows.length" class="text-sm text-muted-foreground">{{ t('pages.agentRuns.empty') }}</p>
      <ul v-else class="flex flex-col gap-3">
        <li v-for="row in rows" :key="row.agentId" class="flex flex-col gap-1">
          <div class="flex items-center justify-between gap-3 text-xs">
            <span class="min-w-0 truncate">{{ row.name }}</span>
            <span class="shrink-0 tabular-nums text-muted-foreground">
              {{ toPercent(row.share) }} · {{ formatTokenCount(row.totalTokens) }}
              <template v-if="estimatedCost(row.totalTokens)"> · {{ estimatedCost(row.totalTokens) }}</template>
            </span>
          </div>
          <div class="flex h-1.5 w-full overflow-hidden rounded-full bg-muted">
            <span class="h-full bg-primary" :style="{ width: Math.min(100, row.share * 100) + '%' }" />
          </div>
        </li>
      </ul>
      <p v-if="!priceConfigured" class="text-xs text-muted-foreground">{{ t('pages.agentFleet.spendFootnote') }}</p>
    </CardContent>
  </Card>
</template>

<script setup lang="ts">
/**
 * AgentsSpendCard：按助手的 token 占比卡片（监控大盘使用）。
 *
 * 实例没有配置模型单价时不展示金额（也不编造单价），只展示 token 与占比。
 * 配置了单价（pricePerMillion > 0）时才追加「估算 $」。
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { formatTokenCount, toPercent } from '@/components/agent/agent-view'

export interface SpendAgentRow {
  agentId: string
  name: string
  totalTokens: number
  share: number
}

const props = withDefaults(
  defineProps<{
    rows: SpendAgentRow[]
    /** 每百万 token 的价格；未配置（null / 0）时只显示 token。 */
    pricePerMillion?: number | null
    title?: string
    description?: string
  }>(),
  {
    pricePerMillion: null,
    title: '',
    description: ''
  }
)

const { t } = useI18n()

const priceConfigured = computed(() => typeof props.pricePerMillion === 'number' && props.pricePerMillion > 0)

const resolvedTitle = computed(() => props.title || t('pages.agentFleet.spendTitle'))

/** 估算金额：按每百万 token 单价折算，标注「估算」。 */
function estimatedCost(tokens: number): string {
  if (!priceConfigured.value) return ''
  const price = (props.pricePerMillion ?? 0) / 1_000_000
  const amount = tokens * price
  return `≈ $${amount.toFixed(2)} ${t('pages.agentFleet.spendEstimated')}`
}
</script>
