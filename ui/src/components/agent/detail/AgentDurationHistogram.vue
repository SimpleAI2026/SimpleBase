<template>
  <!-- 耗时直方图：区间标签 + 相对高度条。 -->
  <div class="flex flex-col gap-3">
    <div class="flex h-24 items-end gap-2">
      <div v-for="bucket in bars" :key="bucket.label" class="flex min-w-0 flex-1 flex-col items-center gap-1">
        <span class="text-xs tabular-nums text-muted-foreground">{{ bucket.count }}</span>
        <div class="flex w-full flex-1 items-end">
          <div
            class="w-full rounded-t bg-primary/70"
            :style="{ height: bucket.height + '%' }"
            :title="bucket.label + ': ' + bucket.count"
          />
        </div>
      </div>
    </div>
    <div class="flex gap-2">
      <span v-for="bucket in bars" :key="bucket.label" class="min-w-0 flex-1 truncate text-center text-xs text-muted-foreground">
        {{ bucket.label }}
      </span>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * AgentDurationHistogram：单助手耗时分布。
 *
 * 数据来自 GET /agents/:id/overview 的 durations（后端已分桶），前端只画相对高度。
 */
import { computed } from 'vue'

const props = defineProps<{
  buckets: { label: string; count: number }[]
}>()

const bars = computed(() => {
  const max = Math.max(1, ...props.buckets.map((bucket) => bucket.count))
  return props.buckets.map((bucket) => ({
    label: bucket.label,
    count: bucket.count,
    height: Math.round((bucket.count / max) * 100)
  }))
})
</script>
