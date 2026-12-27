import { mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'
import SystemStatus from './SystemStatus.vue'

const second = 1000

const ready = () => jsonResponse(200, { status: 'ok' })
const databaseDown = () => jsonResponse(503, { status: 'unavailable' })
const noConnection = () => Promise.reject(new TypeError('Failed to fetch'))
// Like a real request that gets no answer, it ends only when it's canceled.
const noAnswer = (_url: string, options: RequestInit) => untilAborted(options.signal!)

const working = { API: 'Working', Database: 'Working' }
const databaseNotAvailable = { API: 'Working', Database: 'Not available' }
const unreachable = { API: "Can't be reached", Database: 'Unknown' }

const fetchMock = vi.fn()
let page: VueWrapper

beforeEach(() => {
  vi.useFakeTimers()
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})

afterEach(() => {
  page.unmount()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

test('says that it is checking until the first answer', async () => {
  fetchMock.mockImplementation(noAnswer)
  await open()
  expect(shown()).toEqual({ API: 'Checking…', Database: 'Checking…' })
})

test.each([
  ['the API says it is ready', ready, working],
  ['the API says the database is down', databaseDown, databaseNotAvailable],
  ['there is no connection', noConnection, unreachable],
  ['the web server reports an error', () => htmlResponse(502), unreachable],
  ['the web server answers 503 itself', () => jsonResponse(503, { error: 'busy' }), unreachable],
  ['another page answers', () => htmlResponse(200), unreachable],
  ['the content is unexpected', () => jsonResponse(200, { status: 'unavailable' }), unreachable],
  ['the content is empty', () => jsonResponse(200, null), unreachable],
])('when %s', async (_name, answer, expected) => {
  fetchMock.mockImplementation(answer)
  await open()
  expect(shown()).toEqual(expected)
})

describe('when there is no answer', () => {
  test('cancels the request after 3 seconds', async () => {
    fetchMock.mockImplementation(noAnswer)
    await open()

    await vi.advanceTimersByTimeAsync(3 * second - 1)
    expect(requestSignal(0).aborted).toBe(false)
    await vi.advanceTimersByTimeAsync(1)
    expect(requestSignal(0).aborted).toBe(true)
    expect(shown()).toEqual(unreachable)
  })

  test('also cancels when the answer starts but never ends', async () => {
    fetchMock.mockImplementation((_url: string, options: RequestInit) =>
      Promise.resolve({ status: 200, json: () => untilAborted(options.signal!) }),
    )
    await open()
    await vi.advanceTimersByTimeAsync(3 * second)
    expect(shown()).toEqual(unreachable)
  })
})

// The worst moment for a change is right after a check began or ended, and open() stops exactly there.
test.each([
  ['the database goes down', ready, databaseDown, databaseNotAvailable],
  ['the database comes back', databaseDown, ready, working],
  ['the API stops answering', ready, noAnswer, unreachable],
  ['the API answers again', noAnswer, ready, working],
])('shows within 10 seconds that %s', async (_name, before, after, expected) => {
  fetchMock.mockImplementation(before)
  await open()
  expect(shown()).not.toEqual(expected)

  fetchMock.mockImplementation(after)
  await vi.advanceTimersByTimeAsync(10 * second)
  expect(shown()).toEqual(expected)
})

test('never runs two checks at the same time', async () => {
  let running = 0
  let mostAtOnce = 0
  fetchMock.mockImplementation(async (url: string, options: RequestInit) => {
    mostAtOnce = Math.max(mostAtOnce, ++running)
    try {
      return await noAnswer(url, options)
    } finally {
      running--
    }
  })
  await open()
  await vi.advanceTimersByTimeAsync(60 * second)
  expect(fetchMock.mock.calls.length).toBeGreaterThan(5)
  expect(mostAtOnce).toBe(1)
})

describe('when removed from the page', () => {
  test('cancels the running check', async () => {
    fetchMock.mockImplementation(noAnswer)
    await open()
    expect(requestSignal(0).aborted).toBe(false)

    page.unmount()
    expect(requestSignal(0).aborted).toBe(true)
    await expectNothingMoreHappens()
  })

  test('drops the next check', async () => {
    fetchMock.mockImplementation(ready)
    await open()

    page.unmount()
    await expectNothingMoreHappens()
  })

  async function expectNothingMoreHappens() {
    await vi.advanceTimersByTimeAsync(0)
    expect(vi.getTimerCount()).toBe(0)
    await vi.advanceTimersByTimeAsync(60 * second)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  }
})

async function open() {
  page = mount(SystemStatus)
  await vi.advanceTimersByTimeAsync(0) // lets the first answer arrive
}

/** What the page shows, such as { API: 'Working', Database: 'Working' }. */
function shown() {
  const names = page.findAll('dt').map((name) => name.text())
  const values = page.findAll('dd').map((value) => value.text())
  return Object.fromEntries(names.map((name, i) => [name, values[i]]))
}

function requestSignal(call: number): AbortSignal {
  return fetchMock.mock.calls[call]![1].signal
}

function untilAborted(signal: AbortSignal) {
  return new Promise<never>((_resolve, reject) => {
    signal.addEventListener('abort', () => reject(signal.reason))
  })
}

function jsonResponse(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }))
}

function htmlResponse(status: number) {
  return Promise.resolve(new Response('<html></html>', { status }))
}
