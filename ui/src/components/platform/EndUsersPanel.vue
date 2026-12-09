<template>
  <SbListCard
    :title="t('pages.users.endUsers.cardTitle')"
    :description="t('pages.users.endUsers.cardDesc')"
    :pager="{ page, pageSize, total, pageCount }"
    @update:page="goToPage"
  >
    <template #actions>
      <SbRefreshButton :pending="pending" @click="load" />
    </template>
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>{{ t('pages.users.endUsers.colIdentity') }}</TableHead>
          <TableHead>{{ t('pages.users.endUsers.colStatus') }}</TableHead>
          <TableHead>{{ t('pages.users.endUsers.colCreatedAt') }}</TableHead>
          <TableHead>{{ t('pages.users.endUsers.colOAuth') }}</TableHead>
        </TableRow>
      </TableHeader>
      <SbAsyncRegion
        as="tbody"
        :columns="4"
        :state="loadState"
        :empty-description="t('pages.users.endUsers.empty')"
        @retry="load"
      >
        <TableRow v-for="user in users" :key="user.id">
          <TableCell>
            <div class="font-medium">{{ user.displayName || user.externalId || user.id }}</div>
            <div class="font-mono text-xs text-muted-foreground">{{ user.id }}</div>
            <div v-if="user.email" class="text-xs text-muted-foreground">{{ user.email }}</div>
          </TableCell>
          <TableCell>
            <Badge :variant="user.status === 'active' ? 'success' : 'outline'">
              {{ user.status === 'active' ? t('pages.users.activeBadge') : t('pages.users.disabledBadge') }}
            </Badge>
          </TableCell>
          <TableCell class="text-xs text-muted-foreground">{{ formatTime(user.createdAt, '—') }}</TableCell>
          <TableCell>
            <div v-if="user.identities.length" class="flex flex-col gap-2">
              <div v-for="identity in user.identities" :key="identity.provider" class="flex flex-wrap items-center gap-2">
                <Badge variant="outline">{{ identity.provider }}</Badge>
                <span class="min-w-0 break-all font-mono text-xs">{{ identity.providerUserId }}</span>
                <span class="text-xs text-muted-foreground">{{ formatTime(identity.createdAt, '—') }}</span>
                <Button size="sm" variant="destructiveGhost" @click="askUnlink(user.id, identity.provider)">
                  {{ t('pages.users.endUsers.unlink') }}
                </Button>
              </div>
            </div>
            <span v-else class="text-xs text-muted-foreground">{{ t('pages.users.endUsers.noIdentity') }}</span>
          </TableCell>
        </TableRow>
      </SbAsyncRegion>
    </Table>
  </SbListCard>

  <ConfirmAction
    controlled
    :open="Boolean(unlinkTarget)"
    :title="t('pages.users.endUsers.unlinkTitle')"
    :description="t('pages.users.endUsers.unlinkDesc', { provider: unlinkTarget?.provider || '' })"
    @update:open="!$event && (unlinkTarget = null)"
    @confirm="unlink"
  />
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { api } from '@/services/api'
import type { EndUserItem } from '@/services/types'
import { errorMessage, formatTime } from '@/utils/format'
import { useLoadState } from '@/composables/useLoadState'
import SbListCard from '@/components/SbListCard.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbRefreshButton from '@/components/SbRefreshButton.vue'
import ConfirmAction from '@/components/ConfirmAction.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Table, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

const props = defineProps<{ projectId: string }>()
const { t } = useI18n()
const users = ref<EndUserItem[]>([])
const page = ref(1)
const pageSize = 20
const total = ref(0)
const pageCount = computed(() => Math.max(1, Math.ceil(total.value / pageSize)))
const unlinkTarget = ref<{ endUserId: string; provider: string } | null>(null)
const loadState = useLoadState({ fallback: 'pages.users.endUsers.loadFailed' })
const { pending, run } = loadState

async function load() {
  await run(async () => {
    const result = await api.endUsers.list(props.projectId, page.value, pageSize)
    users.value = result.items
    total.value = result.total
    return result.items.length > 0
  })
}

function goToPage(value: number) {
  if (value < 1 || value > pageCount.value || value === page.value) return
  page.value = value
  void load()
}

function askUnlink(endUserId: string, provider: string) {
  unlinkTarget.value = { endUserId, provider }
}

async function unlink() {
  const target = unlinkTarget.value
  if (!target) return
  try {
    await api.endUsers.unlinkIdentity(props.projectId, target.endUserId, target.provider)
    toast.success(t('pages.users.endUsers.unlinked'))
    unlinkTarget.value = null
    await load()
  } catch (error) {
    toast.error(errorMessage(error, t('pages.users.endUsers.unlinkFailed')))
  }
}

watch(() => props.projectId, () => {
  page.value = 1
  unlinkTarget.value = null
  void load()
}, { immediate: true })
</script>
