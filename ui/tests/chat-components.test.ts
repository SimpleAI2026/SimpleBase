import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { uiStubs } from '@/test/helpers'
import MessageScroller from '@/components/agent/MessageScroller.vue'

interface ScrollerProps {
  followKey?: string | number
  resetKey?: string | number
}

let resizeCallback: ResizeObserverCallback
let disconnectObserver: ReturnType<typeof vi.fn>

beforeEach(() => {
  resizeCallback = () => undefined
  disconnectObserver = vi.fn()
  vi.stubGlobal('ResizeObserver', class {
    constructor(callback: ResizeObserverCallback) {
      resizeCallback = callback
    }

    observe() {}
    unobserve() {}
    disconnect = disconnectObserver
  })
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function nextFrame() {
  return new Promise<void>((resolve) => requestAnimationFrame(() => resolve()))
}

function mountScroller(props: ScrollerProps = {}) {
  const wrapper = mount(MessageScroller, {
    props: { followKey: '1', ...props },
    slots: { default: '<p>msg</p>' },
    global: { stubs: uiStubs }
  })
  const viewport = wrapper.get('div.overflow-y-auto')
  const el = viewport.element as HTMLElement
  let height = 500
  let top = 0
  Object.defineProperty(el, 'scrollHeight', { configurable: true, get: () => height })
  Object.defineProperty(el, 'clientHeight', { configurable: true, get: () => 200 })
  Object.defineProperty(el, 'scrollTop', {
    configurable: true,
    get: () => top,
    set: (value: number) => {
      top = Math.max(0, Math.min(value, height - 200))
    }
  })
  ;(wrapper.vm as unknown as { scrollToEnd: () => void }).scrollToEnd()
  return {
    wrapper,
    viewport,
    setHeight(value: number) {
      height = value
      el.scrollTop = top
    },
    resize() {
      resizeCallback([], {} as ResizeObserver)
    }
  }
}

describe('MessageScroller', () => {
  it('keeps following when content grows by more than 80px in one frame', async () => {
    const { wrapper, viewport, setHeight, resize } = mountScroller()
    await nextFrame()
    expect(viewport.element.scrollTop).toBe(300)

    setHeight(700)
    await viewport.trigger('scroll')
    expect(wrapper.find('button').exists()).toBe(false)
    resize()
    await nextFrame()

    expect(viewport.element.scrollTop).toBe(500)
    expect(wrapper.find('button').exists()).toBe(false)
    wrapper.unmount()
  })

  it('does not pull the user back after scrolling up', async () => {
    const { wrapper, viewport, setHeight, resize } = mountScroller()
    await nextFrame()
    viewport.element.scrollTop = 100
    await viewport.trigger('scroll')
    expect(wrapper.text()).toContain('跳到最新')

    setHeight(900)
    resize()
    await wrapper.setProps({ followKey: '2' })
    await nextFrame()

    expect(viewport.element.scrollTop).toBe(100)
    expect(wrapper.text()).toContain('跳到最新')
    wrapper.unmount()
  })

  it('resumes following after the user returns to the bottom', async () => {
    const { wrapper, viewport, setHeight, resize } = mountScroller()
    await nextFrame()
    viewport.element.scrollTop = 100
    await viewport.trigger('scroll')
    viewport.element.scrollTop = 300
    await viewport.trigger('scroll')
    expect(wrapper.find('button').exists()).toBe(false)

    setHeight(700)
    resize()
    await nextFrame()

    expect(viewport.element.scrollTop).toBe(500)
    wrapper.unmount()
  })

  it('resumes following after clicking jump to latest', async () => {
    const { wrapper, viewport, setHeight } = mountScroller()
    await nextFrame()
    viewport.element.scrollTop = 100
    await viewport.trigger('scroll')
    await wrapper.get('button').trigger('click')
    expect(viewport.element.scrollTop).toBe(300)
    expect(wrapper.find('button').exists()).toBe(false)

    setHeight(700)
    await wrapper.setProps({ followKey: '2' })
    await nextFrame()

    expect(viewport.element.scrollTop).toBe(500)
    wrapper.unmount()
  })

  it('resets following and scrolls to the bottom when resetKey changes', async () => {
    const { wrapper, viewport } = mountScroller({ resetKey: 'thread-1' })
    await nextFrame()
    viewport.element.scrollTop = 100
    await viewport.trigger('scroll')
    expect(wrapper.text()).toContain('跳到最新')

    await wrapper.setProps({ resetKey: 'thread-2' })
    await nextFrame()

    expect(viewport.element.scrollTop).toBe(300)
    expect(wrapper.find('button').exists()).toBe(false)
    wrapper.unmount()
    expect(disconnectObserver).toHaveBeenCalledOnce()
  })
})
