import { mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'
import CampaignList from './CampaignList.vue'
import type { CampaignProgress, ChannelProgress } from './useCampaigns'

const second = 1000

/** Stands for the browser's own EventSource. */
class FakeEventSource extends EventTarget {
  static all: FakeEventSource[] = []
  closed = false
  constructor(readonly url: string) {
    super()
    FakeEventSource.all.push(this)
  }
  close() {
    this.closed = true
  }
}

const fetchMock = vi.fn()
let page: VueWrapper

beforeEach(() => {
  vi.useFakeTimers()
  FakeEventSource.all = []
  fetchMock.mockReset()
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.stubGlobal('fetch', fetchMock)
  page = mount(CampaignList)
})

afterEach(() => {
  page.unmount()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const source = () => FakeEventSource.all.at(-1)!

async function arrives(...campaigns: CampaignProgress[]) {
  source().dispatchEvent(new MessageEvent('campaigns', { data: JSON.stringify(campaigns) }))
  await vi.advanceTimersByTimeAsync(0)
}

async function breaksOff() {
  source().dispatchEvent(new Event('error'))
  await vi.advanceTimersByTimeAsync(0)
}

function channel(name: 'sms' | 'email', numbers: Partial<ChannelProgress> = {}): ChannelProgress {
  const zeros = { waiting: 0, sent: 0, skipped: 0, failed: 0, unknown: 0, requestsPerSecond: 0, repeats: 0, throttled: 0, averageMs: 0, pausedSeconds: 0 }
  return { channel: name, ...zeros, ...numbers }
}

const campaign = (changes: Partial<CampaignProgress> = {}): CampaignProgress => ({
  id: 7,
  version: 3,
  brief: 'Shoes for everyone',
  started: true,
  channels: [
    channel('sms', { waiting: 1200, sent: 790, skipped: 1, failed: 7, unknown: 2, requestsPerSecond: 94.6, repeats: 40, throttled: 3, averageMs: 112.4 }),
    channel('email', { waiting: 5, pausedSeconds: 1.2 }),
  ],
  ...changes,
})
const approved = campaign({ started: false, channels: [channel('sms', { waiting: 1 }), channel('email', { waiting: 2400 })] })

/** What the table says, such as { Sent: ['790', '0'] }. */
const table = () =>
  Object.fromEntries(page.findAll('tbody tr').map((row) => [row.get('th').text(), row.findAll('td').map((cell) => cell.text())]))
const button = (text: string) => page.findAll('button').find((b) => b.text() === text)
const notice = () => page.find('[role=status]').text()

test('says that there are no campaigns only when it knows that', async () => {
  expect(page.text()).toContain('Loading')
  await arrives()
  expect(page.text()).toContain('No campaign has been approved yet')
  expect(source().url).toBe('/api/campaigns/events')
})

// The API sends the 10 newest and all that still have work to do.
test('says when older campaigns can be missing', async () => {
  const campaigns = Array.from({ length: 10 }, (_, i) => campaign({ id: i + 1 }))
  await arrives(...campaigns.slice(1))
  expect(page.text()).not.toContain('newest')
  await arrives(...campaigns)
  expect(page.text()).toContain('10 newest')
})

test('shows the numbers of each channel', async () => {
  await arrives(campaign())
  expect(page.findAll('thead th').map((cell) => cell.text())).toEqual(['', 'SMS', 'Email'])
  expect(table()).toEqual({
    Status: ['Sending', 'Paused for 2 s'],
    Waiting: ['1,200', '5'],
    Sent: ['790', '0'],
    Skipped: ['1', '0'],
    Failed: ['7', '0'],
    Unknown: ['2', '0'],
    'Requests per second': ['94.6', '0'],
    'Repeated requests': ['40', '0'],
    'Answers “too many requests”': ['3', '0'],
    'Average response time': ['112 ms', '–'],
  })
  expect(page.text()).toContain('Shoes for everyone')
  expect(page.text()).toContain('Sending: 800 of 2,005 messages are done')
  expect(page.get('progress').attributes()).toMatchObject({ value: '800', max: '2005' })
})

test('updates the numbers', async () => {
  await arrives(campaign())
  await arrives(campaign({ channels: [channel('sms', { sent: 9, failed: 1, pausedSeconds: 9 })] }))
  expect(table().Sent).toEqual(['9'])
  expect(table().Status).toEqual(['Done']) // a pause doesn't matter anymore
  expect(page.text()).toContain('Finished: 9 of 10 messages were sent')
})

test('explains an unknown result only if there is one', async () => {
  await arrives(campaign({ channels: [channel('sms', { sent: 1 })] }))
  expect(page.text()).not.toContain('may have')
  await arrives(campaign())
  expect(page.text()).toContain('may have')
})

test('folds up campaigns that were finished before, but not while someone is watching', async () => {
  await arrives(campaign({ id: 2 }), campaign({ id: 1, channels: [channel('sms', { sent: 1 })] }))
  const open = () => page.findAll('details').map((d) => (d.element as HTMLDetailsElement).open)
  expect(open()).toEqual([true, false])
  await arrives(campaign({ id: 2, channels: [channel('sms', { sent: 1 })] }), campaign({ id: 1, channels: [channel('sms', { sent: 1 })] }))
  expect(open()).toEqual([true, false])
})

describe('an approved campaign', () => {
  beforeEach(() => arrives(approved))

  test('says that nothing has been sent', () => {
    expect(page.text()).toContain('Approved, not started')
    expect(page.text()).toContain('1 SMS and 2,400 emails')
    expect(page.find('table').exists()).toBe(false)
  })

  test.each([
    ['Start sending', 'POST', '/api/campaigns/7/start', { version: 3 }],
    ['Cancel approval', 'DELETE', '/api/campaigns/7/approval', undefined],
  ])('has a button "%s"', async (name, method, url, body) => {
    fetchMock.mockReturnValue(new Promise(() => {}))
    await button(name)!.trigger('click')
    expect(fetchMock).toHaveBeenCalledOnce()
    expect(fetchMock.mock.calls[0]![0]).toBe(url)
    expect(fetchMock.mock.calls[0]![1].method).toBe(method)
    expect(fetchMock.mock.calls[0]![1].body).toBe(body && JSON.stringify(body))
    expect(page.findAll('button').every((b) => b.element.disabled)).toBe(true)
  })

  test('shows the numbers once it is started', async () => {
    fetchMock.mockResolvedValue({ status: 204 })
    await button('Start sending')!.trigger('click')
    await vi.advanceTimersByTimeAsync(0)
    expect(button('Start sending')!.element.disabled).toBe(true) // until the next numbers
    await arrives(campaign())
    expect(button('Start sending')).toBeUndefined()
    expect(table().Sent).toEqual(['790', '0'])
  })

  test.each([
    ['not_approved', 'was changed somewhere else'],
    ['old_version', 'was changed somewhere else'],
    ['already_started', 'has been started already'],
    ['database_unavailable', "didn't work"],
    ['something else', "didn't work"],
  ])('says why it was not possible: %s', async (error, text) => {
    fetchMock.mockResolvedValue({ status: 409, json: () => Promise.resolve({ error }) })
    await button('Start sending')!.trigger('click')
    await vi.advanceTimersByTimeAsync(0)
    expect(page.get('[role=alert]').text()).toContain(text)
  })

  test('has no buttons while the same campaign is open above', async () => {
    await page.setProps({ current: 7 })
    expect(page.findAll('button')).toEqual([])
    await page.setProps({ current: 8 })
    expect(page.findAll('button')).toHaveLength(2)
  })
})

describe('when the connection is lost', () => {
  test('says that the numbers are old, and connects again', async () => {
    await arrives(campaign())
    expect(notice()).toBe('')
    await breaksOff()
    expect(notice()).toContain('numbers are old')
    expect(table().Sent).toEqual(['790', '0'])
    expect(source().closed).toBe(true)

    await vi.advanceTimersByTimeAsync(2 * second)
    expect(FakeEventSource.all).toHaveLength(2)
    expect(notice()).toContain('numbers are old') // until there are new ones
    await arrives(campaign({ channels: [channel('sms', { sent: 800 })] }))
    expect(notice()).toBe('')
    expect(table().Sent).toEqual(['800'])
  })

  test('notices it without an error too, such as after the computer was asleep', async () => {
    await arrives(campaign())
    await vi.advanceTimersByTimeAsync(5 * second)
    expect(notice()).toContain('numbers are old')
    await vi.advanceTimersByTimeAsync(2 * second)
    expect(FakeEventSource.all).toHaveLength(2)
  })

  test('tries again and again, with one connection at a time', async () => {
    for (let i = 0; i < 5; i++) {
      await breaksOff()
      await vi.advanceTimersByTimeAsync(2 * second)
    }
    expect(FakeEventSource.all).toHaveLength(6)
    expect(FakeEventSource.all.filter((s) => !s.closed)).toHaveLength(1)
    expect(notice()).toContain("can't be loaded")
  })

  test('stops when removed from the page', async () => {
    await arrives(campaign())
    page.unmount()
    expect(source().closed).toBe(true)
    expect(vi.getTimerCount()).toBe(0)
  })
})
