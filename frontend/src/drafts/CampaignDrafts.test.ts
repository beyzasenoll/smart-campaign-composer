import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'
import CampaignDrafts from './CampaignDrafts.vue'

const brief = 'Remind customers in Istanbul.'
const selection = { answer: 'rule', rule: { conditions: [{ field: 'city', operator: 'in', cities: ['Istanbul'] }] } }
const draft = { sms: 'Hi {{first_name}}', subject: 'News <b>today</b>', body: 'Hi {{first_name}},\n\nbye' }
const preview = { sms: 'Hi Muhammed Abdurrahman', subject: 'News <b>today</b>', body: 'Hi Muhammed Abdurrahman,\n\nbye' }
const ready = { ready: true, problems: [], preview }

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
        preview,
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
    await finish({ draft, check: { ready: false, preview, problems: [{ part: 'body', kind: 'empty' }] } })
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

describe('shows each text as the recipient with the longest result gets it', () => {
  const previews = () => page.findAll('.preview').map((text) => text.text())

  test('with its length', async () => {
    await open()
    await finish({ draft, check: ready })
    expect(previews()).toHaveLength(3)
    expect(previews()[0]).toContain('Hi Muhammed Abdurrahman')
    expect(previews()[0]).toContain('23 / 160 characters')
    expect(previews()[1]).toContain('News <b>today</b>')
    expect(previews()[1]).toContain('17 / 80 characters')
    expect(previews()[2]).toContain('Hi Muhammed Abdurrahman,')
    expect(page.find('.preview b').exists()).toBe(false)
  })

  test('counting an emoji as one character, like the API', async () => {
    await open()
    await finish({ draft, check: { ...ready, preview: { ...preview, sms: 'ş🙂' } } })
    expect(previews()[0]).toContain('2 / 160 characters')
  })

  test('or says that nobody gets it', async () => {
    await open()
    await finish({ draft, check: { ...ready, preview: { subject: 'a', body: 'b' } } })
    expect(previews()[0]).toContain('Nobody in this audience can be reached by SMS')
    expect(previews()[1]).not.toContain('Nobody')
  })

  test('without that note for an empty text, which nobody can get', async () => {
    await open()
    await finish({ draft: { ...draft, sms: '' }, check: { ready: false, preview: { subject: 'a', body: 'b' }, problems: [{ part: 'sms', kind: 'empty' }] } })
    expect(page.text()).not.toContain('Nobody')
  })
})

describe('editing', () => {
  const notReady = { ready: false, preview: { ...preview, sms: '' }, problems: [{ part: 'sms', kind: 'empty' }] }
  const checks = () => fetchMock.mock.calls.filter(([url]) => url === '/api/drafts/check')

  /** What the API answers to the checks, in this order. */
  async function openFinished(...answers: (() => Promise<Response>)[]) {
    vi.useFakeTimers()
    fetchMock.mockImplementation((url: string, options: RequestInit) =>
      url === '/api/drafts/check' ? cancelable(answers.shift()!(), options.signal!) : streamingAnswer(url, options),
    )
    await open()
    await finish({ draft, check: ready })
  }

  async function edit(name: string, text: string) {
    await page.findAll('.text').find((field) => field.find('.name').text() === name)!.find('textarea').setValue(text)
  }

  test('checks the new text, and shows it as ready only after that', async () => {
    await openFinished(() => answer(200, { ...ready, preview: { ...preview, sms: 'new' } }))
    await edit('SMS', 'new')
    expect(status()).toContain('Checking')
    expect(page.text()).not.toMatch(/ready/i)
    expect(page.find('.good').exists()).toBe(false)
    expect(checks()).toHaveLength(0)
    await vi.advanceTimersByTimeAsync(400)
    await settle()
    expect(JSON.parse(checks()[0]![1].body)).toEqual({ brief, audience: selection, draft: { ...draft, sms: 'new' } })
    expect(status()).toContain('Ready')
    expect(page.find('.preview').text()).toContain('new')
    expect(texts().SMS).toBe('new')
  })

  test.each([
    ['SMS', 'sms'],
    ['Email subject', 'subject'],
    ['Email body', 'body'],
  ])('is possible for the %s, and names new problems', async (name, part) => {
    await openFinished(() => answer(200, notReady))
    await edit(name, 'changed')
    await vi.advanceTimersByTimeAsync(400)
    await settle()
    expect(JSON.parse(checks()[0]![1].body).draft).toEqual({ ...draft, [part]: 'changed' })
    expect(texts()[name]).toBe('changed')
    expect(status()).toContain('Not ready')
    expect(page.find('.problems').text()).toContain('The SMS is empty')
  })

  test('sends one check for fast typing', async () => {
    await openFinished(() => answer(200, ready))
    for (const text of ['n', 'ne', 'new']) {
      await edit('SMS', text)
      await vi.advanceTimersByTimeAsync(399)
    }
    expect(checks()).toHaveLength(0)
    await vi.advanceTimersByTimeAsync(1)
    expect(checks()).toHaveLength(1)
    expect(JSON.parse(checks()[0]![1].body).draft.sms).toBe('new')
  })

  test('ignores the answer for an older text', async () => {
    const replies: ((response: Response) => void)[] = []
    const later = () => new Promise<Response>((resolve) => replies.push(resolve))
    await openFinished(later, later)
    await edit('SMS', '')
    await vi.advanceTimersByTimeAsync(400)
    await edit('SMS', 'new')
    expect(checks()[0]![1].signal.aborted).toBe(true)
    replies[0]!(await answer(200, ready))
    await settle()
    expect(status()).toContain('Checking')
    await vi.advanceTimersByTimeAsync(400)
    replies[0]!(await answer(200, ready))
    await settle()
    expect(status()).toContain('Checking')
    replies[1]!(await answer(200, notReady))
    await settle()
    expect(status()).toContain('Not ready')
  })

  test.each([
    ['there is no connection', () => Promise.reject(new TypeError('Failed to fetch')), 0, 'connection'],
    ['the database is down', () => answer(503, { error: 'database_unavailable' }), 0, "customer data isn't available"],
    ['another page answers', () => Promise.resolve(new Response('<html></html>')), 0, 'connection'],
    ['the answer is no check', () => answer(200, {}), 0, 'connection'],
    ['there is no answer', () => new Promise<Response>(() => {}), 12_000, 'connection'],
  ])('does not show a text as ready when %s, and can check it again', async (_name, reply, after, message) => {
    await openFinished(reply, () => answer(200, ready))
    await edit('SMS', 'new')
    await vi.advanceTimersByTimeAsync(400 + after)
    await settle()
    expect(status()).toContain("couldn't be checked")
    expect(status()).toContain(message)
    expect(page.text()).not.toContain('Ready')
    expect(texts().SMS).toBe('new')
    await page.find('button').trigger('click')
    await settle()
    expect(status()).toContain('Ready')
    expect(JSON.parse(checks()[1]![1].body).draft.sms).toBe('new')
    expect(vi.getTimerCount()).toBe(0)
  })

  describe('asks before the model replaces the edited texts', () => {
    const confirm = vi.fn()
    const drafts = () => fetchMock.mock.calls.filter(([url]) => url === '/api/drafts')
    const writeAgain = () => page.findAll('button').find((button) => button.text() === 'Write the messages again')!.trigger('click')

    beforeEach(() => {
      confirm.mockReset()
      vi.stubGlobal('confirm', confirm)
    })

    async function editTo(text: string) {
      await edit('SMS', text)
      await vi.advanceTimersByTimeAsync(400)
      await settle()
    }

    test('and keeps them if the answer is no', async () => {
      await openFinished(() => answer(200, notReady))
      await editTo('mine')
      confirm.mockReturnValue(false)
      await writeAgain()
      await settle()
      expect(confirm).toHaveBeenCalledTimes(1)
      expect(confirm.mock.calls[0]![0]).toContain('your changes')
      expect(drafts()).toHaveLength(1)
      expect(texts().SMS).toBe('mine')
      expect(status()).toContain('Not ready')
    })

    test('and writes new ones if the answer is yes', async () => {
      await openFinished(() => answer(200, notReady))
      await editTo('mine')
      confirm.mockReturnValue(true)
      await writeAgain()
      await settle()
      expect(drafts()).toHaveLength(2)
      expect(texts()).toEqual({})
      // The new texts have no edits.
      await finish({ draft, check: notReady })
      await writeAgain()
      expect(confirm).toHaveBeenCalledTimes(1)
      expect(drafts()).toHaveLength(3)
    })

    test('but not if nothing has been edited, or every edit was undone', async () => {
      await openFinished(() => answer(200, notReady), () => answer(200, notReady))
      await editTo('mine')
      await editTo(draft.sms)
      await writeAgain()
      expect(confirm).not.toHaveBeenCalled()
      expect(drafts()).toHaveLength(2)
    })
  })

  test('stops when it is removed from the page', async () => {
    await openFinished()
    await edit('SMS', 'new')
    page.unmount()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(checks()).toHaveLength(0)
    expect(vi.getTimerCount()).toBe(0)
  })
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

/** Like a real request, it ends when the page cancels it. */
function cancelable(reply: Promise<Response>, signal: AbortSignal) {
  return new Promise<Response>((resolve, reject) => {
    reply.then(resolve, reject)
    signal.addEventListener('abort', () => reject(signal.reason))
  })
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
  return Object.fromEntries(
    page.findAll('.text').map((text) => {
      const field = text.find('textarea')
      return [text.find('.name').text(), field.exists() ? field.element.value : text.find('p').element.textContent]
    }),
  )
}
