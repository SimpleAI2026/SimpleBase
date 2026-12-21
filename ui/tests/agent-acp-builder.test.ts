// ACP 运行时前端：新建 / 配置向导的完整 5 步走查、MCP 工具树与护栏表单的编辑路径。
//
// 覆盖：AgentBuilderModal（身份 → 模型与指令 → 工具与 MCP → 护栏与并发 → 确认 → 提交 / 失败 / 取消）、
// AgentMcpToolTree（分组、只读 / 破坏性标注、勾选切换）、AgentGuardrailsForm（身份模式 + 全部阈值 + props 同步）、
// useAgentBuilder（编辑模式灌入、工具勾选、护栏补丁、提交失败与无项目 id）。
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { api, resetApiMocks } from '@/test/api-mock'
import { dialogTitle, inDialog, installJsdomPolyfills, mountDialog, realDialogStubs, uiStubs } from '@/test/helpers'
import { useAgentBuilder } from '@/composables/useAgentBuilder'
import AgentBuilderModal from '@/components/agent/fleet/AgentBuilderModal.vue'
import AgentMcpToolTree from '@/components/agent/detail/AgentMcpToolTree.vue'
import AgentGuardrailsForm from '@/components/agent/detail/AgentGuardrailsForm.vue'
import type { AgentModuleInfo, McpBuiltinServer, McpServer } from '@/services/types'
import type { AgentView } from '@/components/agent/agent-view'

vi.mock('@/services/api', async () => {
  const m = await import('@/test/api-mock')
  return { api: m.api }
})

// 真实 reka 弹层（向导跑在 SbModal 里）需要的 jsdom 补齐；按 helper 约定在文件顶层调用一次。
installJsdomPolyfills()

// reka Select 在 jsdom 里要先点开弹层再点选项；这里换成原生 select 桩，只验证向导与表单的接线。
const nativeSelectStubs = {
  Select: {
    props: ['modelValue'],
    emits: ['update:modelValue'],
    template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><slot /></select>'
  },
  SelectTrigger: { template: '<span class="select-trigger"><slot /></span>' },
  SelectValue: { template: '<span class="select-value" />' },
  SelectContent: { template: '<slot />' },
  SelectItem: { props: ['value'], template: '<option :value="value"><slot /></option>' }
}

const modules: AgentModuleInfo[] = [
  { id: 'database', name: '数据库', description: '', default_tools: ['list_databases', 'run_sql'], team_supported: true }
]

const guardrails = { repeatWarn: 4, repeatPause: 8, maxConcurrency: 3, idleTimeoutSeconds: 300, hardTimeoutSeconds: 1800 }

const agentRow = {
  id: 'ag-1',
  name: '分析助手',
  module: 'database',
  description: '只读查询',
  system_prompt: '只读查询',
  tool_ids: ['list_databases'],
  team_enabled: false,
  created_at: 't',
  updated_at: 't',
  identityMode: 'autonomous' as const,
  framework: 'codex-acp',
  guardrails
}

const agentView: AgentView = {
  id: 'ag-1',
  name: 'SQL 分析助手',
  module: 'database',
  description: '只读查询',
  systemPrompt: '只读查询',
  toolIds: ['list_databases'],
  modelOverride: '',
  identityMode: 'delegated',
  framework: 'codex-acp',
  guardrails,
  enabled: true
}

const builtinServers: McpBuiltinServer[] = [
  {
    name: 'simplebase',
    enabled: true,
    transport: 'http',
    url: '',
    tools: [
      { name: 'db_query', read_only: true, destructive: false },
      { name: 'db_exec', read_only: false, destructive: true }
    ]
  }
]

const mcpServers: McpServer[] = [
  {
    id: 'srv-1',
    name: '外部检索',
    transport: 'http',
    url: 'https://example.test/mcp',
    timeout_s: 30,
    enabled: false,
    tools_policy: { search: { read_only: true } },
    header_names: [],
    has_credential: false,
    created_at: 't',
    updated_at: 't'
  },
  {
    id: 'srv-2',
    name: '空工具表',
    transport: 'http',
    url: 'https://example.test/empty',
    timeout_s: 30,
    enabled: true,
    tools_policy: {},
    header_names: [],
    has_credential: false,
    created_at: 't',
    updated_at: 't'
  }
]

beforeEach(() => {
  resetApiMocks()
})

describe('AgentMcpToolTree', () => {
  it('只读模式按 Server 分组并标注只读 / 破坏性', () => {
    const wrapper = mount(AgentMcpToolTree, {
      props: { servers: mcpServers, builtin: builtinServers },
      global: { stubs: uiStubs }
    })
    const text = wrapper.text()
    expect(text).toContain('simplebase')
    expect(text).toContain('外部检索')
    expect(text).toContain('空工具表')
    expect(text).toContain('db_exec')
    // db_query 与 search 标只读，db_exec 标破坏性。
    expect(wrapper.findAll('[data-tool-readonly]')).toHaveLength(2)
    expect(wrapper.findAll('[data-tool-destructive]')).toHaveLength(1)
    // 只读模式不渲染勾选框。
    expect(wrapper.find('input[type="checkbox"]').exists()).toBe(false)
    // 没有工具的 Server 只渲染说明，不渲染工具列表。
    expect(wrapper.findAll('ul')).toHaveLength(2)
  })

  it('可编辑模式勾选 / 取消工具时抛出新的选中列表', async () => {
    const wrapper = mount(AgentMcpToolTree, {
      props: { servers: [], builtin: builtinServers, selected: ['db_query'], readonly: false },
      global: { stubs: uiStubs }
    })
    const boxes = wrapper.findAll('input[type="checkbox"]')
    expect(boxes).toHaveLength(2)
    expect((boxes[0].element as HTMLInputElement).checked).toBe(true)

    await boxes[1].trigger('change')
    expect(wrapper.emitted('update:selected')![0]).toEqual([['db_query', 'db_exec']])

    await boxes[0].trigger('change')
    expect(wrapper.emitted('update:selected')![1]).toEqual([[]])
  })

  it('没有任何 Server 时给出空态', () => {
    const wrapper = mount(AgentMcpToolTree, {
      props: { servers: [], builtin: [] },
      global: { stubs: uiStubs }
    })
    expect(wrapper.findAll('li')).toHaveLength(0)
    expect(wrapper.findAll('p')).toHaveLength(1)
  })
})

describe('AgentGuardrailsForm', () => {
  it('身份模式与全部阈值可编辑，非法值归零后提交', async () => {
    const wrapper = mount(AgentGuardrailsForm, {
      props: { identityMode: 'delegated' as const, guardrails },
      global: { stubs: { ...uiStubs, ...nativeSelectStubs } }
    })

    await wrapper.find('select').setValue('autonomous')
    await wrapper.find('#sb-guardrail-warn').setValue('0')
    await wrapper.find('#sb-guardrail-pause').setValue('12')
    await wrapper.find('#sb-guardrail-concurrency').setValue('5')
    await wrapper.find('#sb-guardrail-idle').setValue('600')
    await wrapper.find('#sb-guardrail-hard').setValue('3600')
    await wrapper.find('[data-guardrail-save]').trigger('click')

    const emitted = wrapper.emitted('save')
    expect(emitted).toBeTruthy()
    expect(emitted![0][0]).toMatchObject({
      identityMode: 'autonomous',
      guardrails: { repeatWarn: 0, repeatPause: 12, maxConcurrency: 5, idleTimeoutSeconds: 600, hardTimeoutSeconds: 3600 }
    })
  })

  it('未知身份值按委托处理，props 变化时同步本地副本', async () => {
    const wrapper = mount(AgentGuardrailsForm, {
      props: { identityMode: 'autonomous' as const, guardrails },
      global: { stubs: { ...uiStubs, ...nativeSelectStubs } }
    })

    await wrapper.find('select').setValue('whatever')
    await wrapper.setProps({ identityMode: 'delegated', guardrails: { ...guardrails, repeatWarn: 9 } })
    await nextTick()
    await wrapper.find('[data-guardrail-save]').trigger('click')

    expect(wrapper.emitted('save')![0][0]).toMatchObject({
      identityMode: 'delegated',
      guardrails: expect.objectContaining({ repeatWarn: 9 })
    })
  })
})

describe('useAgentBuilder 编辑模式与工具勾选', () => {
  it('编辑模式灌入已有助手，工具与护栏可改，reset 清空', () => {
    const scope = effectScope()
    const builder = scope.run(() =>
      useAgentBuilder({ projectId: () => 'p1', modules: () => modules, models: () => ['gpt-5.3-codex'], agent: () => agentView })
    )!

    builder.open()
    expect(builder.editing.value).toBe(true)
    expect(builder.form.name).toBe('SQL 分析助手')
    expect(builder.form.instruction).toBe('只读查询')
    expect(builder.availableTools.value).toEqual(['list_databases', 'run_sql'])

    builder.toggleTool('run_sql')
    expect(builder.form.toolIds).toEqual(['list_databases', 'run_sql'])
    builder.toggleTool('run_sql')
    expect(builder.form.toolIds).toEqual(['list_databases'])

    builder.setGuardrails({ repeatWarn: 6 })
    expect(builder.form.guardrails.repeatWarn).toBe(6)

    builder.reset()
    expect(builder.form.name).toBe('')
    expect(builder.step.value).toBe('identity')

    scope.stop()
  })

  it('编辑模式提交走 PATCH，失败时返回 null 并写入错误', async () => {
    api.agents.patch.mockResolvedValue(agentRow)
    api.agents.updateIdentityAndGuardrails.mockResolvedValue(agentRow)
    const scope = effectScope()
    const builder = scope.run(() =>
      useAgentBuilder({ projectId: () => 'p1', modules: () => modules, models: () => [], agent: () => agentView })
    )!
    builder.open()
    builder.form.name = '新名字'

    expect(await builder.submit()).toBe('ag-1')
    expect(api.agents.patch).toHaveBeenCalledWith('p1', 'ag-1', expect.objectContaining({ name: '新名字' }))
    // 只提交改名，系统提示词/描述/工具/模型覆盖不能被空值或默认值覆盖。
    expect(api.agents.patch.mock.calls[0][2]).toEqual({ name: '新名字' })

    api.agents.patch.mockRejectedValue(new Error('保存失败'))
    expect(await builder.submit()).toBeNull()
    expect(builder.error.value).toBe('保存失败')
    expect(builder.saving.value).toBe(false)

    scope.stop()
  })

  it('未修改字段不提交，系统提示词与描述分离', async () => {
    const richAgent: AgentView = {
      ...agentView,
      description: '卡片上展示的描述',
      systemPrompt: '负责人设与工具边界的真实提示词',
      toolIds: ['list_databases', 'mcp:search:run'],
      modelOverride: 'gpt-5.3-codex'
    }
    const scope = effectScope()
    const builder = scope.run(() =>
      useAgentBuilder({ projectId: () => 'p1', modules: () => modules, models: () => [], agent: () => richAgent })
    )!
    builder.open()
    expect(builder.form.instruction).toBe('负责人设与工具边界的真实提示词')
    expect(builder.form.toolIds).toEqual(['list_databases', 'mcp:search:run'])
    expect(builder.form.model).toBe('gpt-5.3-codex')

    expect(await builder.submit()).toBe('ag-1')
    expect(api.agents.patch).not.toHaveBeenCalled()
    expect(api.agents.updateIdentityAndGuardrails).not.toHaveBeenCalled()

    builder.form.guardrails = { ...builder.form.guardrails, repeatWarn: 7 }
    api.agents.updateIdentityAndGuardrails.mockResolvedValue(agentRow)
    expect(await builder.submit()).toBe('ag-1')
    expect(api.agents.patch).not.toHaveBeenCalled()
    expect(api.agents.updateIdentityAndGuardrails).toHaveBeenCalledWith('p1', 'ag-1', expect.objectContaining({
      guardrails: expect.objectContaining({ repeatWarn: 7 })
    }))
    scope.stop()
  })

  it('没有项目 id 时不提交', async () => {
    const scope = effectScope()
    const builder = scope.run(() => useAgentBuilder({ projectId: () => '', modules: () => [], models: () => [] }))!
    expect(await builder.submit()).toBeNull()
    expect(api.agents.create).not.toHaveBeenCalled()
    scope.stop()
  })
})

/** 走完向导 5 步（停在确认步）：每一步都填满，提交前的状态由各用例自己断言。 */
async function walkToConfirm(): Promise<void> {
  await inDialog().find('#sb-builder-name').setValue('分析助手')
  await inDialog().findAll('select')[0].setValue('database')
  await inDialog().findAll('select')[1].setValue('autonomous')
  await nextTick()
  await inDialog().find('[data-builder-next]').trigger('click')

  await inDialog().find('#sb-builder-instruction').setValue('只读查询')
  await inDialog().findAll('select')[0].setValue('gpt-5.3-codex')
  await nextTick()
  await inDialog().find('[data-builder-next]').trigger('click')

  // 工具步骤：勾选第一个内置工具（内置 MCP 工具树默认只读，不渲染勾选框）。
  await inDialog().findAll('input[type="checkbox"]')[0].trigger('change')
  await inDialog().find('[data-builder-next]').trigger('click')

  await inDialog().find('#sb-builder-warn').setValue('6')
  await inDialog().find('#sb-builder-pause').setValue('12')
  await inDialog().find('#sb-builder-concurrency').setValue('5')
  await inDialog().find('#sb-builder-idle').setValue('600')
  await inDialog().find('#sb-builder-hard').setValue('3600')
  await inDialog().find('[data-builder-next]').trigger('click')
}

function modalStubs() {
  return { ...uiStubs, ...realDialogStubs, ...nativeSelectStubs }
}

describe('AgentBuilderModal 向导', () => {
  it('走完 5 步后提交：先建助手再写身份与护栏', async () => {
    api.agents.create.mockResolvedValue(agentRow)
    api.agents.updateIdentityAndGuardrails.mockResolvedValue(agentRow)

    const wrapper = await mountDialog(AgentBuilderModal, {
      props: {
        open: true,
        projectId: 'p1',
        modules,
        models: ['gpt-5.3-codex'],
        mcpServers,
        builtinServers
      },
      global: { stubs: modalStubs() }
    })

    expect(dialogTitle()).toContain('新建助手')
    await walkToConfirm()

    // 确认步：回显名称 / 模块 / 指令，且不再有「下一步」。
    const text = inDialog().text()
    expect(text).toContain('分析助手')
    expect(text).toContain('只读查询')
    expect(inDialog().find('[data-builder-next]').exists()).toBe(false)

    await inDialog().find('[data-builder-submit]').trigger('click')
    await flushPromises()

    expect(api.agents.create).toHaveBeenCalledWith('p1', expect.objectContaining({
      name: '分析助手',
      module: 'database',
      tool_ids: ['list_databases'],
      model_override: 'gpt-5.3-codex'
    }))
    expect(api.agents.updateIdentityAndGuardrails).toHaveBeenCalledWith('p1', 'ag-1', expect.objectContaining({
      identityMode: 'autonomous',
      guardrails: expect.objectContaining({ repeatWarn: 6, repeatPause: 12, maxConcurrency: 5 })
    }))
    expect(wrapper.emitted('saved')![0]).toEqual(['ag-1'])
    expect(wrapper.emitted('update:open')!.at(-1)).toEqual([false])

    wrapper.unmount()
  })

  it('可以回退到上一步，取消则关闭弹窗', async () => {
    const wrapper = await mountDialog(AgentBuilderModal, {
      props: { open: true, projectId: 'p1', modules, models: ['gpt-5.3-codex'] },
      global: { stubs: modalStubs() }
    })

    await inDialog().find('#sb-builder-name').setValue('分析助手')
    await inDialog().findAll('select')[0].setValue('database')
    await nextTick()
    await inDialog().find('[data-builder-next]').trigger('click')
    expect(inDialog().find('#sb-builder-instruction').exists()).toBe(true)

    // 回到上一步：名称框回来，指令框消失。
    await inDialog().findAll('button').find((b) => b.text().includes('上一步'))!.trigger('click')
    expect(inDialog().find('#sb-builder-name').exists()).toBe(true)
    expect(inDialog().find('#sb-builder-instruction').exists()).toBe(false)

    await inDialog().findAll('button').find((b) => b.text().includes('取消'))!.trigger('click')
    expect(wrapper.emitted('update:open')!.at(-1)).toEqual([false])

    wrapper.unmount()
  })

  it('提交失败时保留弹窗并显示错误', async () => {
    api.agents.create.mockRejectedValue(new Error('创建失败'))

    const wrapper = await mountDialog(AgentBuilderModal, {
      props: { open: true, projectId: 'p1', modules, models: ['gpt-5.3-codex'] },
      global: { stubs: modalStubs() }
    })

    await walkToConfirm()
    await inDialog().find('[data-builder-submit]').trigger('click')
    await flushPromises()

    expect(inDialog().text()).toContain('创建失败')
    expect(wrapper.emitted('saved')).toBeUndefined()

    wrapper.unmount()
  })

  it('编辑模式：标题与表单灌入已有助手', async () => {
    const wrapper = await mountDialog(AgentBuilderModal, {
      props: { open: true, projectId: 'p1', modules, models: ['gpt-5.3-codex'], agent: agentView },
      global: { stubs: modalStubs() }
    })

    expect(dialogTitle()).toContain('配置助手')
    expect((inDialog().find('#sb-builder-name').element as HTMLInputElement).value).toBe('SQL 分析助手')

    wrapper.unmount()
  })

  it('新建模式：选择模块且未自定义名称时从通用映射表自动填充默认名称，自定义后不再覆盖', async () => {
    const wrapper = await mountDialog(AgentBuilderModal, {
      props: {
        open: true,
        projectId: 'p1',
        modules: [...modules, { id: 'custom', name: '自定义模块', description: '', default_tools: [], team_supported: false }],
        models: ['gpt-5.3-codex']
      },
      global: { stubs: modalStubs() }
    })

    await inDialog().findAll('select')[0].setValue('database')
    await nextTick()
    expect((inDialog().find('#sb-builder-name').element as HTMLInputElement).value).toBe('数据库助手')

    // 未手动修改前再次切换模块会随映射表更新默认名
    await inDialog().findAll('select')[0].setValue('custom')
    await nextTick()
    expect((inDialog().find('#sb-builder-name').element as HTMLInputElement).value).toBe('自定义模块')

    // 手动输入自定义名后再选模块不会覆盖
    await inDialog().find('#sb-builder-name').setValue('我的助手')
    await inDialog().findAll('select')[0].setValue('database')
    await nextTick()
    expect((inDialog().find('#sb-builder-name').element as HTMLInputElement).value).toBe('我的助手')

    wrapper.unmount()
  })
})
