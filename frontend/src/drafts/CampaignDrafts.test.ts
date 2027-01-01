import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'
import CampaignDrafts from './CampaignDrafts.vue'

const brief = 'Remind customers in Istanbul.'
const selection = { answer: 'rule', rule: { conditions: [{ field: 'city', operator: 'in', cities: ['Istanbul'] }] } }
const draft = { sms: 'Hi {{first_name}}', subject: 'News <b>today</b>', body: 'Hi {{first_name}},\n\nbye' }
const ready = { ready: true, problems: [] }

const fetchMock = vi.fn()
let page: VueWrapper
/** Sends the next part of the answer to the page. */
let stream: ReadableStreamDefaultController<Uint8Array>

beforeEach(() => {
  fetchMock.mockReset().mockImplementation(streamingAnswer)
  vi.stubGlobal('fetch', fetchMock)
})

afterEach(() => {
  page.unmount()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

test('asks for the drafts by itself', async () => {
  await open()
  expect(fetchMock).toHaveBeenCalledTimes(1)
  const [url, options] = fetchMock.mock.calls[0]!
  expect(url).toBe('/api/drafts')
  expect(options.method).toBe('POST')
  expect(JSON.parse(options.body)).toEqual({ brief, reader: { provider: 'mock' }, audience: selection })
  expect(status()).toContain('working')
  expect(texts()).toEqual({})
})

test('shows the texts while they arrive, as unchecked and not editable', async () => {
  await open()
  await send('text', { part: 'sms', text: 'Hi {{first' })
  expect(texts()).toEqual({ SMS: 'Hi {{first' })
  await send('text', { part: 'sms', text: '_name}}' })
  await send('text', { part: 'subject', text: 'News' })
  await send('text', { part: 'body', text: 'Hi\n\nbye' })
  expect(texts()).toEqual({ SMS: 'Hi {{first_name}}', 'Email subject': 'News', 'Email body': 'Hi\n\nbye' })
  expect(status()).toMatch(/not checked yet/i)
  expect(page.text()).not.toMatch(/ready/i)
  expect(page.findAll('textarea, input, [contenteditable]')).toHaveLength(0)
})

test('reads events that arrive in any pieces', async () => {
  await open()
  const bytes = new TextEncoder().encode(event('text', { part: 'sms', text: 'Ayşe 🙂' }) + event('finished', { draft: { ...draft, sms: 'Ayşe 🙂' }, check: ready }))
  for (const byte of bytes) stream.enqueue(Uint8Array.of(byte))
  stream.close()
  await settle()
  expect(texts().SMS).toBe('Ayşe 🙂')
  expect(status()).toContain('Ready')
})

test('shows the finished draft as plain text, and says that it is not approved', async () => {
  await open()
  await send('text', { part: 'sms', text: 'something else' })
  await finish({ draft, check: ready })
  expect(texts()).toEqual({ SMS: draft.sms, 'Email subject': draft.subject, 'Email body': draft.body })
  expect(page.find('.drafts b').exists()).toBe(false)
  expect(status()).toContain('Ready')
  expect(status()).toMatch(/not approved/i)
  expect(page.find('.problems').exists()).toBe(false)
  expect(page.find('button').exists()).toBe(false)
})

test('says that a draft is being corrected, and removes the old texts', async () => {
  await open()
  await send('text', { part: 'sms', text: 'too long' })
  await send('correcting', {})
  expect(texts()).toEqual({})
  expect(status()).toContain('correct')
  await send('text', { part: 'sms', text: 'short' })
  expect(texts()).toEqual({ SMS: 'short' })
  expect(status()).toMatch(/not checked yet/i)
})

describe('when a draft is not ready', () => {
  test('names every problem', async () => {
    await open()
    await finish({
      draft,
      check: {
        ready: false,
        problems: [
          { part: 'sms', kind: 'too_long', limit: 160, longest: 171, people: 1200 },
          { part: 'sms', kind: 'unknown_variable', found: '{{email}}' },
          { part: 'subject', kind: 'too_long', limit: 80, longest: 81, people: 1 },
          { part: 'subject', kind: 'line_break' },
          { part: 'body', kind: 'empty' },
          { part: 'body', kind: 'too_long', limit: 5000, longest: 5001 },
        ],
      },
    })
    expect(status()).toContain('Not ready')
    expect(texts().SMS).toBe(draft.sms)
    const problems = page.findAll('.problems li').map((line) => line.text())
    expect(problems).toHaveLength(6)
    for (const [i, parts] of [
      ['SMS', '1,200 people', '171', '160'],
      ['SMS', '{{email}}', '{{first_name}}', '{{city}}'],
      ['email subject', '1 person', '81', '80'],
      ['email subject', 'line break'],
      ['email body', 'empty'],
      ['email body', '5,001', '5,000'],
    ].entries()) {
      for (const part of parts) expect(problems[i]).toContain(part)
    }
    expect(problems[5]).not.toContain('people')
  })

  test('can ask for new ones', async () => {
    await open()
    await finish({ draft, check: { ready: false, problems: [{ part: 'body', kind: 'empty' }] } })
    await page.find('button').trigger('click')
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(texts()).toEqual({})
    expect(page.find('.problems').exists()).toBe(false)
  })
})

test('warns when an SMS is split, although the draft is ready', async () => {
  await open()
  await finish({ draft, check: { ...ready, split: { people: 1200, parts: 3 } } })
  expect(status()).toContain('Ready')
  expect(page.find('.warning').text()).toContain('1,200 people')
  expect(page.find('.warning').text()).toContain('3 parts')
})

describe('without drafts, shows an error and can start again', () => {
  const failed = (error: string) => event('failed', { error })
  test.each([
    ['the model fails', () => answer(502, { error: 'model_failed' }), "didn't finish"],
    ['the model refuses', () => answer(422, { error: 'brief_refused' }), 'refused'],
    ['the database is down', () => answer(503, { error: 'database_unavailable' }), 'customer data'],
    ['nobody can be reached', () => answer(409, { error: 'nobody_reachable' }), 'reached'],
    ['the API refuses the request', () => answer(400, { error: 'invalid_request' }), "couldn't read"],
    ['the error is unknown', () => answer(500, { error: 'new_error' }), 'connection'],
    ['there is no connection', () => Promise.reject(new TypeError('Failed to fetch')), 'connection'],
    ['another page answers', () => Promise.resolve(new Response('<html></html>')), 'connection'],
    ['the model breaks off', () => events(event('text', { part: 'sms', text: 'Hi' }) + failed('model_failed')), "didn't finish"],
    ['no answer is usable', () => events(event('correcting', {}) + failed('invalid_answer')), 'no usable'],
    ['the connection ends too early', () => events(event('text', { part: 'sms', text: 'Hi' })), 'connection'],
    ['an event is damaged', () => events('event: text\ndata: {"part"\n\n'), 'connection'],
  ])('when %s', async (_name, reply, problem) => {
    fetchMock.mockImplementation(reply)
    await open()
    expect(status()).toContain(problem)
    expect(texts()).toEqual({})

    fetchMock.mockImplementation(streamingAnswer)
    await page.find('button').trigger('click')
    await finish({ draft, check: ready })
    expect(status()).toContain('Ready')
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  test('when they take more than 65 seconds', async () => {
    vi.useFakeTimers()
    await open()
    await send('text', { part: 'sms', text: 'Hi' })
    await vi.advanceTimersByTimeAsync(64_999)
    expect(texts()).toEqual({ SMS: 'Hi' })
    await vi.advanceTimersByTimeAsync(1)
    expect(status()).toContain('connection')
    expect(texts()).toEqual({})
    expect(vi.getTimerCount()).toBe(0)
  })
})

// The marketer must know who reads the brief. So the page shows the new model first, and then waits.
test('asks nobody by itself when the model has changed', async () => {
  fetchMock.mockImplementation(() => answer(409, { error: 'model_changed' }))
  await open()
  expect(page.emitted('modelChanged')).toHaveLength(1)
  expect(status()).toContain('model has changed')
  await page.setProps({ model: undefined })
  expect(page.find('button').element.disabled).toBe(true)
  const claude = { provider: 'claude' as const, model: 'claude-opus-5-6' }
  await page.setProps({ model: claude })
  expect(fetchMock).toHaveBeenCalledTimes(1)

  fetchMock.mockImplementation(streamingAnswer)
  await page.find('button').trigger('click')
  expect(JSON.parse(fetchMock.mock.calls[1]![1].body).reader).toEqual(claude)
})

test('stops the request when it is removed from the page', async () => {
  vi.useFakeTimers()
  await open()
  await send('text', { part: 'sms', text: 'Hi' })
  page.unmount()
  expect(fetchMock.mock.calls[0]![1].signal.aborted).toBe(true)
  expect(vi.getTimerCount()).toBe(0)
})

// Browsers keep a page in memory for the back button, and its request would go on.
test('stops the request when the marketer goes to another page, and can start again after coming back', async () => {
  await open()
  await send('text', { part: 'sms', text: 'Hi' })
  window.dispatchEvent(new Event('pagehide'))
  await settle()
  expect(fetchMock.mock.calls[0]![1].signal.aborted).toBe(true)
  expect(texts()).toEqual({})
  expect(status()).toContain('connection')
  await page.find('button').trigger('click')
  await finish({ draft, check: ready })
  expect(status()).toContain('Ready')
})

async function open() {
  page = mount(CampaignDrafts, { props: { brief, selection, model: { provider: 'mock' } } })
  await settle()
}

// Reading a stream takes several turns of the event loop.
async function settle() {
  for (let i = 0; i < 5; i++) {
    if (vi.isFakeTimers()) await vi.advanceTimersByTimeAsync(0)
    else await flushPromises()
  }
}

function event(name: string, data: unknown) {
  return `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`
}

async function send(name: string, data: unknown) {
  stream.enqueue(new TextEncoder().encode(event(name, data)))
  await settle()
}

// The page doesn't wait for the end of the connection after this.
async function finish(data: unknown) {
  await send('finished', data)
}

/** An answer that the test continues. Like a real one, it breaks off when the page cancels the request. */
function streamingAnswer(_url: string, options: RequestInit) {
  const body = new ReadableStream<Uint8Array>({ start: (controller) => void (stream = controller) })
  const own = stream
  options.signal!.addEventListener('abort', () => own.error(new DOMException('Aborted', 'AbortError')))
  return Promise.resolve(new Response(body, { headers: { 'Content-Type': 'text/event-stream' } }))
}

function events(text: string) {
  return Promise.resolve(new Response(text, { headers: { 'Content-Type': 'text/event-stream' } }))
}

function answer(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
}

function status() {
  return page.find('[role=status]').text()
}

/** The texts on the page with their names. */
function texts() {
  return Object.fromEntries(page.findAll('.text').map((text) => [text.find('h3').text(), text.find('p').element.textContent]))
}
