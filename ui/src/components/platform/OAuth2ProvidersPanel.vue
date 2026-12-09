<template>
  <div class="flex flex-col gap-6">
    <SbListCard :title="t('pages.users.oauth.callbackTitle')" :description="t('pages.users.oauth.callbackDesc')">
      <template #actions>
        <SbRefreshButton :pending="pending" @click="load" />
      </template>
      <CardContent>
        <div class="flex flex-wrap gap-3">
          <Input :model-value="callbackUrl" readonly class="min-w-0 flex-1 font-mono" />
          <Button size="sm" variant="outline" class="w-full sm:w-auto" :disabled="!callbackUrl" @click="copyCallback">
            <CopyIcon data-icon="inline-start" />
            {{ t('common.copy') }}
          </Button>
        </div>
      </CardContent>
    </SbListCard>

    <SbAsyncRegion :state="loadState" :empty-description="t('pages.users.oauth.empty')" @retry="load">
      <div class="flex flex-col gap-6">
        <SbListCard v-for="provider in providers" :key="provider.name" :title="provider.displayName" :description="t('pages.users.oauth.providerDesc')">
          <CardContent>
            <div class="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel>{{ t('pages.users.oauth.clientId') }}</FieldLabel>
                <Input v-model="drafts[provider.name].clientId" autocomplete="off" />
              </Field>
              <Field>
                <FieldLabel>{{ t('pages.users.oauth.clientSecret') }}</FieldLabel>
                <Input v-model="drafts[provider.name].secret" type="password" autocomplete="new-password" :placeholder="secretPlaceholder(provider)" />
              </Field>
            </div>
            <div class="mt-5 flex flex-wrap items-center justify-between gap-4">
              <div class="flex items-center gap-3">
                <Switch v-model="drafts[provider.name].enabled" :aria-label="t('pages.users.oauth.enabled')" />
                <span class="text-sm">{{ t('pages.users.oauth.enabled') }}</span>
                <Badge v-if="provider.secretConfigured" variant="outline">{{ t('pages.users.oauth.secretConfigured') }}</Badge>
              </div>
              <Button size="sm" class="w-full sm:w-auto" :disabled="saving === provider.name" @click="saveProvider(provider.name)">
                {{ t('common.save') }}
              </Button>
            </div>
          </CardContent>
        </SbListCard>

        <SbListCard :title="t('pages.users.oauth.settingsTitle')" :description="t('pages.users.oauth.settingsDesc')">
          <CardContent>
            <Field>
              <FieldLabel>{{ t('pages.users.oauth.returnOrigins') }}</FieldLabel>
              <Textarea v-model="originsText" class="min-h-28 font-mono text-sm" :placeholder="t('pages.users.oauth.originsPlaceholder')" />
              <p class="text-xs text-muted-foreground">{{ t('pages.users.oauth.originsHint') }}</p>
            </Field>
            <div class="mt-5 flex items-center gap-3">
              <Switch v-model="autoSignup" :aria-label="t('pages.users.oauth.autoSignup')" />
              <span class="text-sm">{{ t('pages.users.oauth.autoSignup') }}</span>
            </div>
            <div class="mt-5 flex justify-end">
              <Button size="sm" class="w-full sm:w-auto" :disabled="saving === 'settings'" @click="saveSettings">
                {{ t('common.save') }}
              </Button>
            </div>
          </CardContent>
        </SbListCard>
      </div>
    </SbAsyncRegion>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { CopyIcon } from '@lucide/vue'
import { api } from '@/services/api'
import type { OAuthProviderItem } from '@/services/types'
import { errorMessage } from '@/utils/format'
import { copyText } from '@/utils/clipboard'
import { useLoadState } from '@/composables/useLoadState'
import SbListCard from '@/components/SbListCard.vue'
import SbAsyncRegion from '@/components/SbAsyncRegion.vue'
import SbRefreshButton from '@/components/SbRefreshButton.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CardContent } from '@/components/ui/card'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

const props = defineProps<{ projectId: string }>()
const { t } = useI18n()

interface ProviderDraft {
  enabled: boolean
  clientId: string
  secret: string
}

const providers = ref<OAuthProviderItem[]>([])
const drafts = ref<Record<string, ProviderDraft>>({})
const callbackUrl = ref('')
const originsText = ref('')
const autoSignup = ref(true)
const saving = ref('')
const loadState = useLoadState({ fallback: 'pages.users.oauth.loadFailed' })
const { pending, run } = loadState

async function load() {
  await run(async () => {
    const config = await api.oauth2.list(props.projectId)
    providers.value = config.providers
    callbackUrl.value = config.callbackUrl
    originsText.value = config.returnOrigins.join('\n')
    autoSignup.value = config.autoSignup
    drafts.value = Object.fromEntries(config.providers.map((provider) => [provider.name, {
      enabled: provider.enabled,
      clientId: provider.clientId,
      secret: ''
    }]))
    return config.providers.length > 0
  }, { replace: true })
}

function secretPlaceholder(provider: OAuthProviderItem): string {
  return provider.secretConfigured ? t('pages.users.oauth.secretKeep') : '<CLIENT_SECRET>'
}

async function saveProvider(name: string) {
  const draft = drafts.value[name]
  if (!draft) return
  saving.value = name
  try {
    await api.oauth2.updateProvider(props.projectId, name, {
      enabled: draft.enabled,
      clientId: draft.clientId,
      clientSecret: draft.secret || undefined
    })
    draft.secret = ''
    toast.success(t('pages.users.oauth.saved'))
    await load()
  } catch (error) {
    toast.error(errorMessage(error, t('pages.users.oauth.saveFailed')))
  } finally {
    saving.value = ''
  }
}

async function saveSettings() {
  saving.value = 'settings'
  try {
    await api.oauth2.updateSettings(props.projectId, {
      returnOrigins: originsText.value.split(/\r?\n/).map((origin) => origin.trim()).filter(Boolean),
      autoSignup: autoSignup.value
    })
    toast.success(t('pages.users.oauth.saved'))
    await load()
  } catch (error) {
    toast.error(errorMessage(error, t('pages.users.oauth.saveFailed')))
  } finally {
    saving.value = ''
  }
}

async function copyCallback() {
  await copyText(callbackUrl.value, t('pages.users.oauth.copied'), t('pages.users.oauth.copyFailed'))
}

watch(() => props.projectId, () => void load(), { immediate: true })
</script>
