<template>
  <div class="flex min-h-svh flex-col bg-background text-foreground [--header-height:3.5rem] sm:[--header-height:4.5rem]">
    <header class="sticky top-0 z-30 border-b border-border bg-background">
      <div class="mx-auto flex h-14 w-full max-w-7xl items-center justify-between gap-3 px-5 sm:h-18 sm:px-8 lg:px-12">
        <div class="flex min-w-0 items-center gap-3">
          <router-link to="/" class="inline-flex items-center no-underline" :title="t('layout.backToHome')">
            <BrandLogo size="lg" wordmark-class="hidden sm:inline" />
          </router-link>
          <div class="hidden items-center gap-3 md:flex">
            <span class="text-border" aria-hidden="true">/</span>
            <router-link to="/docs" class="truncate text-sm font-medium text-foreground no-underline transition-colors hover:text-primary">{{ t('layout.docs') }}</router-link>
          </div>
        </div>
        <div class="flex shrink-0 items-center gap-1 sm:gap-2">
          <DocsSearch />
          <LocaleSelect class="h-8 rounded-lg border-0 bg-transparent text-muted-foreground shadow-none hover:bg-muted hover:text-foreground dark:bg-transparent dark:hover:bg-muted/50" />
          <Button variant="ghost" size="sm" as-child class="text-muted-foreground hover:text-foreground">
            <router-link :to="{ name: 'agents' }">
              <span class="hidden sm:inline">{{ t('layout.backToConsole') }}</span>
              <span class="sm:hidden">{{ t('layout.console') }}</span>
            </router-link>
          </Button>
          <a
            href="https://github.com/linkxzhou/SimpleBase"
            target="_blank"
            rel="noopener noreferrer"
            aria-label="GitHub"
            class="inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-sm text-muted-foreground no-underline transition-colors hover:bg-muted hover:text-foreground"
          >
            <GithubIcon class="size-3.5" />
            <span class="hidden lg:inline">GitHub</span>
            <ArrowUpRightIcon aria-hidden="true" class="hidden size-3 lg:inline" />
          </a>
        </div>
      </div>
    </header>
    <main class="min-h-0 w-full flex-1">
      <router-view />
    </main>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ArrowUpRightIcon } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import BrandLogo from '@/components/BrandLogo.vue'
import GithubIcon from '@/components/GithubIcon.vue'
import LocaleSelect from '@/components/LocaleSelect.vue'
import DocsSearch from '@/components/docs/DocsSearch.vue'

const { t } = useI18n()
</script>
