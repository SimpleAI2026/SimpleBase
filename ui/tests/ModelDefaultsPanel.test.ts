import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from 'vue-sonner'
import { api, resetApiMocks } from '@/test/api-mock'
import { clickText, installJsdomPolyfills, mountWithApp, pickSelectOption, uiStubs } from '@/test/helpers'
import { useAuthStore } from '@/stores/auth'
import { useProjectStore } from '@/stores/project'
import ModelDefaultsPanel from '@/components/settings/ModelDefaultsPanel.vue'

/**
 * 设置 → 模型：默认供应商 / API Key / Base URL / 采样参数同属 sys_llm_settings 一行。
 * api_key 只单向写，服务端只回掩码（留空保存即沿用既有值）。
 */
vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

/** 真实 Select / Combobox / Slider / Input（弹层 teleport 到 body）：断言的是真实选项与键盘契约。 */
const realStubs = {
  teleport: false,
  Select: false, SelectTrigger: false, SelectValue: false, SelectContent: false, SelectGroup: false, SelectItem: false,
  Combobox: false, ComboboxAnchor: false, ComboboxInput: false, ComboboxList: false, ComboboxViewport: false,
  ComboboxEmpty: false, ComboboxGroup: false, ComboboxItem: false,
  Slider: false
}
const lastPut = () => api.llmSettings.put.mock.calls.at(-1)?.[1]

async function mountPanel() {
  const pinia = createPinia()
  setActivePinia(pinia)
  // 面板依赖项目上下文：无默认项目，需显式选择。
  useProjectStore().setProject('testprj1', '测试项目')
  const wrapper = mount(ModelDefaultsPanel, {
    attachTo: document.body,
    global: { plugins: [pinia], stubs: { ...uiStubs, ...realStubs } }
  })
  await flushPromises()
  return wrapper
}

describe('ModelDefaultsPanel', () => {
  installJsdomPolyfills()
  beforeEach(() => {
    resetApiMocks()
  })

  it('loads remote defaults and patches model parameters', async () => {
    // 真实服务端回写保存后的值：让 put 回显入参，后续控件读到的是刚保存的供应商
    api.llmSettings.put.mockImplementation(async (_p, body) => ({ apiKeyMasked: '', hasApiKey: false, ...body }) as never)
    const models = await mountPanel()
    // 供应商：真实 Select，选项来自预设列表；选 Anthropic
    await pickSelectOption(models.get('button[role="combobox"]'), 'Anthropic')
    expect(lastPut()).toMatchObject({ defaultProvider: 'anthropic' })

    // 默认模型：真实 Combobox，输入过滤后选第一个候选
    const input = models.get('input[role="combobox"]')
    await input.setValue('claude')
    await flushPromises()
    const suggestions = Array.from(document.body.querySelectorAll<HTMLElement>('[data-slot="combobox-item"]'))
    expect(suggestions.length).toBeGreaterThan(0)
    const picked = suggestions[0].textContent!.trim()
    suggestions[0].click()
    await flushPromises()
    expect(lastPut()).toMatchObject({ defaultModel: picked })

    // 温度：真实 Slider，键盘右箭头一步 +0.1（0.7 → 0.8）
    await models.get('[role="slider"]').trigger('keydown', { key: 'ArrowRight' })
    await flushPromises()
    expect(lastPut()).toMatchObject({ temperature: 0.8 })

    const max = models.get('#max-tokens')
    await max.setValue('2048')
    await flushPromises()
    expect(lastPut()).toMatchObject({ maxTokens: 2048 })
    models.unmount()
  })

  it('saves the API key and clears the input, leaving only the mask', async () => {
    api.llmSettings.put.mockResolvedValueOnce({
      defaultProvider: 'openai',
      defaultModel: 'gpt-4o-mini',
      baseUrl: '',
      apiKeyMasked: 'sk-...7890',
      hasApiKey: true,
      temperature: 0.7,
      maxTokens: 1024
    })
    const wrapper = await mountPanel()
    const key = wrapper.get('#model-api-key')
    await key.setValue('sk-live-1234567890')
    await clickText(wrapper, '保存')
    await flushPromises()
    expect(api.llmSettings.put).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({ defaultProvider: 'openai' }),
      'sk-live-1234567890'
    )
    expect(toast.success).toHaveBeenCalledWith('已保存到服务端')
    // 保存后输入框清空，占位符展示服务端掩码
    expect((key.element as HTMLInputElement).value).toBe('')
    expect(key.attributes('placeholder')).toContain('sk-...7890')
    wrapper.unmount()
  })

  it('surfaces a save failure for the key', async () => {
    const wrapper = await mountPanel()
    api.llmSettings.put.mockRejectedValueOnce(new Error('nope'))
    await wrapper.get('#model-api-key').setValue('sk-x')
    await clickText(wrapper, '保存')
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('nope')
    wrapper.unmount()
  })

  it('keeps local defaults when remote load fails and toasts put errors', async () => {
    api.llmSettings.get.mockRejectedValueOnce(new Error('nope'))
    const failed = await mountPanel()
    expect(failed.text()).toContain('加载失败')
    expect(failed.text()).toContain('nope')
    // 加载失败：整块表单（含供应商下拉）都不渲染
    expect(failed.find('button[role="combobox"]').exists()).toBe(false)
    failed.unmount()

    api.llmSettings.put.mockRejectedValueOnce(new Error('save def'))
    const models = await mountPanel()
    await pickSelectOption(models.get('button[role="combobox"]'), 'Anthropic')
    expect(toast.error).toHaveBeenCalledWith('save def')
    models.unmount()
  })

  it('reloads panel data when the project changes', async () => {
    const { wrapper, pinia } = await mountWithApp(ModelDefaultsPanel)
    const before = api.llmSettings.get.mock.calls.length
    const { useProjectStore } = await import('@/stores/project')
    useProjectStore(pinia).setProject('other-proj')
    await flushPromises()
    expect(api.llmSettings.get.mock.calls.length).toBeGreaterThan(before)
    wrapper.unmount()
  })

  it('shows an empty state when no project is selected', async () => {
    const { wrapper, pinia } = await mountWithApp(ModelDefaultsPanel)
    const { useProjectStore } = await import('@/stores/project')
    useProjectStore(pinia).projectId = ''
    await flushPromises()
    expect(wrapper.text()).toMatch(/请先在右上角|创建项目/)
    wrapper.unmount()
  })

  describe('Max Tokens 钳制与回填（A-16）', () => {
    const maxInput = (w: Awaited<ReturnType<typeof mountPanel>>) => w.get('#max-tokens').element as HTMLInputElement

    beforeEach(() => {
      // 服务端回的是已保存的值：put 回显请求体，才能观察「保存值」与「输入框显示值」是否一致
      api.llmSettings.put.mockImplementation(async (_pid: string, body: Record<string, unknown>) => ({ ...body }))
    })

    it.each([
      ['0', 1],
      ['-5', 1],
      ['999999', 128000],
      ['128001', 128000],
      ['2048', 2048],
      ['1', 1],
      ['128000', 128000],
      ['1.6', 2]
    ])('输入 %s → 保存并回填 %d', async (typed, expected) => {
      const w = await mountPanel()
      await w.get('#max-tokens').setValue(typed)
      await flushPromises()
      expect(lastPut()).toMatchObject({ maxTokens: expected })
      expect(maxInput(w).value).toBe(String(expected))
      w.unmount()
    })

    it('清空输入框 → 缺省 1024，输入框同步显示 1024', async () => {
      const w = await mountPanel()
      await w.get('#max-tokens').setValue('4096')
      await flushPromises()
      expect(maxInput(w).value).toBe('4096')

      await w.get('#max-tokens').setValue('')
      await flushPromises()
      expect(lastPut()).toMatchObject({ maxTokens: 1024 })
      expect(maxInput(w).value).toBe('1024')
      w.unmount()
    })

    it('已保存值就是上限时再输入越界值：钳制结果与当前值相同，输入框仍被改回 128000', async () => {
      const w = await mountPanel()
      await w.get('#max-tokens').setValue('128000')
      await flushPromises()
      expect(maxInput(w).value).toBe('128000')

      // 钳制后仍是 128000：依赖保存值的响应式不会变化，输入框必须由本地显示值强制重绘
      await w.get('#max-tokens').setValue('999999')
      await flushPromises()
      expect(lastPut()).toMatchObject({ maxTokens: 128000 })
      expect(maxInput(w).value).toBe('128000')

      // 下限同理
      await w.get('#max-tokens').setValue('1')
      await flushPromises()
      await w.get('#max-tokens').setValue('0')
      await flushPromises()
      expect(lastPut()).toMatchObject({ maxTokens: 1 })
      expect(maxInput(w).value).toBe('1')
      w.unmount()
    })

    it('服务端值变化（如重新加载）时输入框跟随；输入框的 min / max 提示与钳制区间一致', async () => {
      const w = await mountPanel()
      expect(maxInput(w).value).toBe('1024')
      expect(maxInput(w).min).toBe('1')
      expect(maxInput(w).max).toBe('128000')
      await (w.vm as unknown as { patchDefaults: (p: Record<string, unknown>) => Promise<void> }).patchDefaults({ maxTokens: 8192 })
      await flushPromises()
      expect(maxInput(w).value).toBe('8192')
      w.unmount()
    })
  })

  it('handles non-Error responses', async () => {
    const settings = await mountPanel()
    const st = settings.vm as Record<string, any>
    api.llmSettings.put.mockRejectedValueOnce({ nope: true })
    await st.patchDefaults({ maxTokens: 1 })
    if (settings.find('#max-tokens').exists()) {
      await settings.get('#max-tokens').setValue('')
      await flushPromises()
    }
    settings.unmount()
  })

  describe('免费模型卡片', () => {
    it('展示调用 API、脱敏 Key、默认模型与无限 token，并指向使用文档', async () => {
      const { wrapper, pinia } = await mountWithApp(ModelDefaultsPanel)
      useAuthStore(pinia).apiKey = 'sb_live_abcdefghijklmnop'
      await flushPromises()

      const card = wrapper.get('[data-testid="free-model-card"]')
      expect(card.classes()).toContain('bg-success/10')
      expect(card.get('[data-testid="free-model-base-url"]').text()).toBe(
        `${window.location.origin}/v1/projects/testprj1/v1`
      )
      const keyText = card.get('[data-testid="free-model-key"]').text()
      expect(keyText).toContain('sb_live')
      expect(keyText).toContain('mnop')
      expect(keyText).not.toContain('abcdefghijklmnop')
      expect(card.text()).toContain('无限 token')
      expect(card.get('[data-testid="free-model-docs"]').attributes('to')).toBe(
        '/docs/getting-started/openai-compatible'
      )
      wrapper.unmount()
    })

    it('未设置默认模型与 Key 时给出提示，复制 Key 按钮禁用', async () => {
      api.llmSettings.get.mockResolvedValueOnce({ defaultProvider: '', defaultModel: '', temperature: 0.7, maxTokens: 1024 })
      const { wrapper } = await mountWithApp(ModelDefaultsPanel)
      const card = wrapper.get('[data-testid="free-model-card"]')
      expect(card.get('[data-testid="free-model-name"]').text()).toContain('未设置')
      expect(card.get('[data-testid="free-model-key"]').text()).toContain('暂无配置')
      const keyCopy = card.findAll('button').find((b) => b.attributes('aria-label') === '复制 API Key')
      expect(keyCopy?.attributes('disabled')).toBeDefined()
      wrapper.unmount()
    })

    it('复制地址与 Key 走剪贴板并提示，失败时给错误提示', async () => {
      const writeText = vi.fn().mockResolvedValueOnce(undefined).mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error('denied'))
      Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
      const { wrapper, pinia } = await mountWithApp(ModelDefaultsPanel)
      useAuthStore(pinia).apiKey = 'sb_live_abcdefghijklmnop'
      await flushPromises()

      const copyApi = wrapper.findAll('button').find((b) => b.attributes('aria-label') === '复制调用 API 地址')!
      await copyApi.trigger('click')
      await flushPromises()
      expect(writeText).toHaveBeenLastCalledWith(`${window.location.origin}/v1/projects/testprj1/v1`)
      expect(toast.success).toHaveBeenCalledWith('调用 API已复制')

      const copyKey = wrapper.findAll('button').find((b) => b.attributes('aria-label') === '复制 API Key')!
      await copyKey.trigger('click')
      await flushPromises()
      expect(writeText).toHaveBeenLastCalledWith('sb_live_abcdefghijklmnop')

      await copyKey.trigger('click')
      await flushPromises()
      expect(toast.error).toHaveBeenCalledWith('无法复制到剪贴板')
      wrapper.unmount()
    })

    it('文档链接是纯导航：面板已迁至独立页面，不再操作设置弹窗', async () => {
      const { wrapper, pinia } = await mountWithApp(ModelDefaultsPanel)
      const auth = useAuthStore(pinia)
      const before = auth.settingsOpen
      await wrapper.get('[data-testid="free-model-docs"]').trigger('click')
      // planv6.5：模型页迁出弹窗后，链接不再携带 closeSettings 副作用。
      expect(auth.settingsOpen).toBe(before)
      wrapper.unmount()
    })

    it('无项目时不渲染卡片', async () => {
      const { wrapper, pinia } = await mountWithApp(ModelDefaultsPanel)
      useProjectStore(pinia).projectId = ''
      await flushPromises()
      expect(wrapper.find('[data-testid="free-model-card"]').exists()).toBe(false)
      wrapper.unmount()
    })
  })

  it('covers extended panel helpers', async () => {
    const models = await mountPanel()
    const mvm = models.vm as any
    await mvm.loadServerDefaults()
    api.llmSettings.get.mockRejectedValueOnce(new Error('x'))
    await mvm.loadServerDefaults()
    await mvm.patchDefaults({ temperature: 0.1 })
    api.llmSettings.put.mockRejectedValueOnce(new Error('x'))
    await mvm.patchDefaults({})
    api.llmSettings.put.mockRejectedValueOnce({ nope: true })
    await mvm.saveConnection()
    models.unmount()
  })
})
