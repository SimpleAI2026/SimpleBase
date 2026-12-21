import { flushPromises } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { mountWithApp } from '@/test/helpers'
import NotFound from '@/pages/NotFound.vue'

describe('NotFound', () => {
  it('shows the localized empty state with a way back to the console', async () => {
    const { wrapper, router } = await mountWithApp(NotFound, {
      path: '/console/does-not-exist',
      routes: [
        { path: '/console', name: 'console', component: { template: '<div />' } },
        { path: '/console/:pathMatch(.*)*', name: 'console-not-found', component: { template: '<div />' } }
      ]
    })
    expect(wrapper.find('[data-not-found]').exists()).toBe(true)
    expect(wrapper.text()).toContain('页面不存在')
    expect(wrapper.text()).toContain('返回控制台')

    const back = wrapper.findAll('button').find((b) => b.text().includes('返回控制台'))
    expect(back).toBeTruthy()
    await back!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/console')
    wrapper.unmount()
  })
})
