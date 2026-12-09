<template>
  <SbListCard :title="t('pages.databases.external.title')" :description="t('pages.databases.external.description')">
    <template #actions>
      <SbRefreshButton :pending="pending" @click="load" />
      <Button v-if="canAttach" size="sm" :disabled="items.length >= 1" @click="open = true">
        <PlusIcon data-icon="inline-start" />
        {{ t('pages.databases.external.attach') }}
      </Button>
    </template>
    <CardContent>
      <SbAsyncRegion :state="loadState" :empty-description="t('pages.databases.external.empty')" @retry="load">
        <div class="flex flex-col gap-4">
          <article v-for="item in items" :key="item.id" class="rounded-lg border p-4" data-testid="external-data-source">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <Badge variant="outline">{{ item.kind }}</Badge>
                <span class="font-medium">{{ item.database }}</span>
                <Badge :variant="item.status === 'ready' ? 'success' : 'outline'">{{ item.status }}</Badge>
              </div>
              <p class="mt-2 break-all font-mono text-xs text-muted-foreground">{{ item.username }} @ {{ item.host }}:{{ item.port }} / {{ item.database }}</p>
              <p class="mt-1 text-xs text-muted-foreground">{{ item.readOnly ? t('pages.databases.external.readOnly') : t('pages.databases.external.readWrite') }}</p>
            </div>
            <div class="flex flex-wrap gap-2">
              <Button size="sm" variant="outline" @click="showMetadata(item.id)">{{ t('pages.databases.external.metadata') }}</Button>
              <ConfirmAction v-if="canAttach" :title="t('pages.databases.external.detachConfirm')" @confirm="remove(item.id)">
                <Button size="sm" variant="destructiveGhost">{{ t('common.del') }}</Button>
              </ConfirmAction>
            </div>
          </div>
          <div v-if="metadataFor === item.id" class="mt-3 border-t pt-3" data-testid="external-metadata">
            <p v-if="metadataError" class="text-sm text-destructive">{{ metadataError }}</p>
            <div v-for="table in metadata" :key="table.name" class="py-2 text-xs">
              <p class="font-mono font-medium">{{ table.name }}</p>
              <p class="mt-1 text-muted-foreground">{{ table.columns.map((column) => `${column.name}: ${column.dataType}`).join(', ') }}</p>
            </div>
            <p v-if="!metadata.length && !metadataError" class="text-xs text-muted-foreground">{{ t('pages.databases.external.noMetadata') }}</p>
          </div>
          </article>
        </div>
      </SbAsyncRegion>
    </CardContent>
  </SbListCard>

  <SbModal v-model:open="open" :title="t('pages.databases.external.formTitle')">
    <FieldGroup>
      <Field>
        <FieldLabel>{{ t('pages.databases.external.kind') }}</FieldLabel>
        <Select v-model="form.kind">
          <SelectTrigger><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="postgres">Postgres</SelectItem>
            <SelectItem value="mysql">MySQL</SelectItem>
          </SelectContent>
        </Select>
      </Field>
      <div class="grid gap-4 sm:grid-cols-2">
        <Field><FieldLabel>Host</FieldLabel><Input v-model="form.host" autocomplete="off" /></Field>
        <Field><FieldLabel>Port</FieldLabel><Input v-model="form.port" type="number" min="1" max="65535" /></Field>
        <Field><FieldLabel>User</FieldLabel><Input v-model="form.username" autocomplete="off" /></Field>
        <Field>
          <FieldLabel>Database</FieldLabel>
          <Select v-model="form.database">
            <SelectTrigger :disabled="probing || databases.length === 0">
              <SelectValue :placeholder="t('pages.databases.external.databasePlaceholder')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="database in databases" :key="database" :value="database">{{ database }}</SelectItem>
            </SelectContent>
          </Select>
        </Field>
      </div>
      <Field>
        <FieldLabel>{{ t('pages.databases.external.password') }}</FieldLabel>
        <Input v-model="form.password" type="password" autocomplete="new-password" />
      </Field>
      <Field>
        <FieldLabel>{{ t('pages.databases.external.credentialRef') }}</FieldLabel>
        <Input v-model="form.credentialRef" autocomplete="off" />
        <FieldDescription>{{ t('pages.databases.external.credentialHint') }}</FieldDescription>
      </Field>
      <div class="flex items-center gap-3">
        <Switch v-model="form.readOnly" />
        <span class="text-sm">{{ t('pages.databases.external.readOnlyDefault') }}</span>
      </div>
      <p class="text-xs text-muted-foreground">{{ t('pages.databases.external.securityHint') }}</p>
      <p v-if="probeMessage" class="text-sm text-success" role="status">{{ probeMessage }}</p>
      <FieldError v-if="formError">{{ formError }}</FieldError>
    </FieldGroup>
    <template #footer>
      <Button variant="outline" :disabled="saving || probing" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button variant="outline" :disabled="saving || probing" @click="submit('probe')">
        <Spinner v-if="probing" data-icon="inline-start" />
        {{ t('pages.databases.external.probe') }}
      </Button>
      <Button :disabled="saving || probing" @click="submit('attach')">
        <Spinner v-if="saving" data-icon="inline-start" />
        {{ t('common.ok') }}
      </Button>
    </template>
  </SbModal>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { PlusIcon } from '@lucide/vue'
import { api } from '@/services/api'
import type { ExternalDataSource, ExternalDataSourceInput, ExternalDataSourceTable } from '@/services/types'
import { errorMessage } from '@/utils/format'
import { useLoadState } from '@/composables/useLoadState'
import { useCanWrite } from '@/composables/useCanWrite'
import { useAuthStore } from '@/stores/auth'
import SbListCard from '@/components/SbListCard.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbRefreshButton from '@/components/SbRefreshButton.vue'
import ConfirmAction from '@/components/ConfirmAction.vue'
import SbModal from '@/components/modal/SbModal.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CardContent } from '@/components/ui/card'
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'

const props = defineProps<{ projectId: string }>()
const { t } = useI18n()
const auth = useAuthStore()
const canWrite = useCanWrite()
const canAttach = computed(() => canWrite.value && auth.canManageProject)
const items = ref<ExternalDataSource[]>([])
const open = ref(false)
const saving = ref(false)
const probing = ref(false)
const databases = ref<string[]>([])
const probeMessage = ref('')
const formError = ref('')
const metadataFor = ref('')
const metadata = ref<ExternalDataSourceTable[]>([])
const metadataError = ref('')
const form = ref({ kind: 'postgres' as 'postgres' | 'mysql', host: '', port: '5432', database: '', username: '', password: '', credentialRef: '', readOnly: true })
const loadState = useLoadState({ fallback: 'pages.databases.external.loadFailed' })
const { pending, run } = loadState

async function load() {
  await run(async () => {
    items.value = await api.dataSources.list(props.projectId)
    return items.value.length > 0
  }, { replace: true })
}

async function submit(mode: 'probe' | 'attach') {
  formError.value = ''
  probeMessage.value = ''
  if (!form.value.host.trim() || !form.value.username.trim() || (!form.value.password && !form.value.credentialRef.trim())) {
    formError.value = t('pages.databases.external.probeRequired')
    return
  }
  if (mode === 'attach' && !form.value.database.trim()) {
    formError.value = t('pages.databases.external.required')
    return
  }
  const input: ExternalDataSourceInput = {
    kind: form.value.kind,
    host: form.value.host.trim(),
    port: Number(form.value.port),
    database: form.value.database.trim(),
    username: form.value.username.trim(),
    password: form.value.password || undefined,
    credentialRef: form.value.credentialRef.trim() || undefined,
    readOnly: form.value.readOnly
  }
  if (mode === 'probe') {
    probing.value = true
  } else {
    saving.value = true
  }
  try {
    if (mode === 'probe') {
      databases.value = await api.dataSources.probe(props.projectId, input)
      if (!databases.value.includes(form.value.database)) {
        form.value.database = databases.value.length === 1 ? databases.value[0] : ''
      }
      probeMessage.value = t('pages.databases.external.probeSucceeded', { count: databases.value.length })
    } else {
      await api.dataSources.attach(props.projectId, input)
      toast.success(t('pages.databases.external.attached'))
      open.value = false
      form.value.password = ''
      await load()
    }
  } catch (error) {
    if (mode === 'probe') {
      databases.value = []
      form.value.database = ''
    }
    formError.value = errorMessage(error, t(mode === 'probe' ? 'pages.databases.external.probeFailed' : 'pages.databases.external.attachFailed'))
  } finally {
    probing.value = false
    saving.value = false
  }
}

async function showMetadata(id: string) {
  metadataFor.value = id
  metadataError.value = ''
  try {
    metadata.value = await api.dataSources.metadata(props.projectId, id)
  } catch (error) {
    metadata.value = []
    metadataError.value = errorMessage(error, t('pages.databases.external.metadataFailed'))
  }
}

async function remove(id: string) {
  try {
    await api.dataSources.remove(props.projectId, id)
    toast.success(t('pages.databases.external.detached'))
    metadataFor.value = ''
    await load()
  } catch (error) {
    toast.error(errorMessage(error, t('pages.databases.external.detachFailed')))
  }
}

watch(() => [form.value.kind, form.value.host, form.value.port, form.value.username, form.value.password, form.value.credentialRef], () => {
  databases.value = []
  form.value.database = ''
  probeMessage.value = ''
  formError.value = ''
})

watch(() => props.projectId, () => {
  open.value = false
  metadataFor.value = ''
  databases.value = []
  probeMessage.value = ''
  formError.value = ''
  void load()
}, { immediate: true })
</script>
