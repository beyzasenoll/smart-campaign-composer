import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, expect, test, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import App from './App.vue'
import CampaignList from './campaigns/CampaignList.vue'

afterEach(() => vi.unstubAllGlobals())

// Otherwise the same campaign would have two sets of buttons, and only one of them would know what has happened.
test('tells the list which campaign is open above', async () => {
  vi.stubGlobal('EventSource', class extends EventTarget { close() {} })
  const finder = defineComponent({ setup: (_, { expose }) => (expose({ campaignId: 7 }), () => h('div')) })
  const page = mount(App, { global: { stubs: { AudienceFinder: finder, SystemStatus: true } } })
  await flushPromises()
  expect(page.getComponent(CampaignList).props('current')).toBe(7)
  page.unmount()
})
