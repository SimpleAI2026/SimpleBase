import pluginVue from 'eslint-plugin-vue'
import tseslint from 'typescript-eslint'
import vueParser from 'vue-eslint-parser'

export default tseslint.config(
  {
    ignores: ['dist/**', 'coverage/**', 'node_modules/**']
  },
  ...pluginVue.configs['flat/essential'],
  ...tseslint.configs.recommended,
  {
    files: ['src/**/*.vue'],
    languageOptions: {
      parser: vueParser,
      parserOptions: {
        parser: tseslint.parser
      }
    }
  },
  {
    files: ['src/**/*.{ts,vue}', 'tests/**/*.ts'],
    rules: {
      'vue/multi-word-component-names': 'off',
      'vue/no-reserved-component-names': 'off',
      '@typescript-eslint/consistent-type-definitions': ['error', 'interface'],
      '@typescript-eslint/no-unused-vars': ['error', {
        argsIgnorePattern: '^_',
        varsIgnorePattern: '^_',
        caughtErrorsIgnorePattern: '^_'
      }]
    }
  },
  {
    files: ['src/**/*.{ts,vue}'],
    rules: {
      '@typescript-eslint/no-explicit-any': 'error',
      'no-alert': 'error'
    }
  },
  {
    files: ['src/pages/**/*.{ts,vue}', 'src/components/**/*.{ts,vue}'],
    rules: {
      'no-restricted-imports': ['error', {
        paths: [
          { name: 'axios', message: '页面与组件不得直接 import axios，请经 @/services/api 调用。' },
          { name: '@/services/http', message: '页面与组件不得直接 import @/services/http，请经 @/services/api 调用。' },
          { name: '@/services/http-api', message: '页面与组件不得直接 import @/services/http-api，请经 @/services/api 调用。' }
        ],
        patterns: [{
          group: ['@/services/http-api/*'],
          message: '页面与组件不得直接 import @/services/http-api/*，请经 @/services/api 调用。'
        }]
      }]
    }
  },
  {
    files: ['src/composables/**/*.ts', 'src/services/**/*.ts', 'src/utils/**/*.ts', 'src/stores/**/*.ts'],
    ignores: ['src/composables/useLocale.ts'],
    rules: {
      'no-restricted-imports': ['error', {
        paths: [{
          name: 'vue-i18n',
          importNames: ['useI18n'],
          message: '组件外（composables/services/utils/stores）请使用 @/locales 导出的 t()，勿调用 useI18n()。'
        }]
      }]
    }
  },
  {
    files: ['src/**/*.{ts,vue}'],
    ignores: ['src/composables/useTour.ts'],
    rules: {
      'no-restricted-imports': ['error', {
        paths: [{
          name: 'driver.js',
          allowTypeImports: true,
          message: '仅允许通过 src/composables/useTour.ts 动态导入 driver.js。'
        }]
      }]
    }
  },
  {
    files: ['src/**/*.{ts,vue}'],
    ignores: ['src/components/bi/BiChart.vue', 'src/components/TrendChart.vue'],
    rules: {
      'no-restricted-imports': ['error', {
        paths: [{
          name: 'echarts',
          allowTypeImports: true,
          message: '仅允许图表组件直接导入 echarts（纯类型请用 import type）。'
        }]
      }]
    }
  },
  {
    files: ['tests/**/*.ts'],
    rules: {
      '@typescript-eslint/no-explicit-any': 'off'
    }
  }
)
