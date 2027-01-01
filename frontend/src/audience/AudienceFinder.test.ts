import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'
import AudienceFinder from './AudienceFinder.vue'
import exampleBriefs from './exampleBriefs.json'

const numbers = { matching: 1496, reachable: 416, bySms: 279, byEmail: 320 }
const rule = {
  answer: 'rule',
  conditions: ['live in Istanbul', "haven't bought anything since they last added something to their cart"],
  audience: numbers,
  selection: { answer: 'rule', rule: 'whatever the API sent' },
}
const campaign = { id: 7, version: 1, bySms: 279, byEmail: 320 }
const noNumbers = { matching: 0, reachable: 0, bySms: 0, byEmail: 0 }

// Answers every request except those for the model and the drafts, which the page sends by itself.
const fetchMock = vi.fn()
const modelMock = vi.fn()
const draftsMock = vi.fn()
const checkMock = vi.fn()
let page: VueWrapper

beforeEach(async () => {
  fetchMock.mockReset()
  modelMock.mockReset().mockImplementation(() => answer(200, { provider: 'mock' }))
  draftsMock.mockReset().mockImplementation(noAnswer)
  const mocks: Record<string, typeof fetchMock> = { '/api/model': modelMock, '/api/drafts': draftsMock, '/api/campaigns/7/draft': checkMock }
  vi.stubGlobal('fetch', (url: string, options: RequestInit) => (mocks[url] ?? fetchMock)(url, options))
  await open()
})

afterEach(() => {
  page.unmount()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

test('sends the brief to the API', async () => {
  fetchMock.mockImplementation(() => answer(200, rule))
  await send('Remind "everyone"')
  expect(fetchMock).toHaveBeenCalledTimes(1)
  const [url, options] = fetchMock.mock.calls[0]!
  expect(url).toBe('/api/audience')
  expect(options.method).toBe('POST')
  expect(JSON.parse(options.body)).toEqual({ brief: 'Remind "everyone"', reader: { provider: 'mock' } })
})

describe('shows the audience', () => {
  test('with all conditions and four separate numbers', async () => {
    fetchMock.mockImplementation(() => answer(200, rule))
    await send()
    expect(page.findAll('.conditions li').map((line) => line.text())).toEqual(rule.conditions)
    expect(shownNumbers()).toEqual({ 'People who match': '1,496', 'Can be reached': '416', 'By SMS': '279', 'By email': '320' })
    expect(result()).not.toMatch(/nobody|everyone/i)
  })

  test('and says clearly when it is everyone', async () => {
    fetchMock.mockImplementation(() => answer(200, { answer: 'everyone', audience: numbers }))
    await send()
    expect(result()).toContain('Everyone: all customers')
    expect(shownNumbers()['People who match']).toBe('1,496')
  })

  test.each([
    [['Istanbul'], "Istanbul is in your brief, but wasn't used to choose people."],
    [['Ankara', 'Izmir'], "Ankara and Izmir are in your brief, but weren't used to choose people."],
  ])('and names cities that were not used: %s', async (otherCities, expected) => {
    for (const found of [rule, { answer: 'everyone', audience: numbers }]) {
      fetchMock.mockImplementation(() => answer(200, { ...found, otherCities }))
      await send()
      expect(result()).toContain(expected)
    }
  })

  test('without a note when every city was used', async () => {
    fetchMock.mockImplementation(() => answer(200, rule))
    await send()
    expect(result()).not.toContain('in your brief')
  })

  test('with a note when nobody matches', async () => {
    fetchMock.mockImplementation(() => answer(200, { ...rule, audience: noNumbers }))
    await send()
    expect(shownNumbers()['People who match']).toBe('0')
    expect(result()).toContain('Nobody matches')
    expect(result()).not.toContain('none of them can be reached')
  })

  test('with a note when nobody can be reached', async () => {
    fetchMock.mockImplementation(() => answer(200, { ...rule, audience: { ...noNumbers, matching: 12 } }))
    await send()
    expect(shownNumbers()['People who match']).toBe('12')
    expect(result()).toContain('none of them can be reached')
    expect(result()).not.toContain('Nobody matches')
  })
})

describe('without an audience, shows no numbers and helps', () => {
  test('when we cannot filter by a part', async () => {
    fetchMock.mockImplementation(() =>
      answer(200, { answer: 'unsupported', parts: ['women', '<b>over 40</b>'], cities: ['Ankara', 'Istanbul'] }),
    )
    await send()
    expect(page.findAll('.parts li').map((part) => part.text())).toEqual(['women', '<b>over 40</b>'])
    expect(page.find('.parts b').exists()).toBe(false)
    for (const possible of ['Ankara, Istanbul', 'signed up', 'cart', 'bought', 'spent', '365 days']) {
      expect(result()).toContain(possible)
    }
    expectNoNumbers()
  })

  test('when the brief names no audience', async () => {
    fetchMock.mockImplementation(() => answer(200, { answer: 'no_audience' }))
    await send()
    expect(result()).toContain("doesn't say who should get the message")
    expect(page.findAll('.examples li').length).toBeGreaterThanOrEqual(2)
    expectNoNumbers()
  })

  test.each([
    ['the model fails', () => answer(502, { error: 'model_failed' }), "The model didn't answer", 'Try again'],
    ['the model answers nonsense', () => answer(502, { error: 'invalid_answer' }), 'no usable answer', 'simpler words'],
    ['the model refuses', () => answer(422, { error: 'brief_refused' }), 'refused', 'Reword'],
    ['the database is down', () => answer(503, { error: 'database_unavailable' }), 'customer data', 'Try again'],
    ['the brief is too long', () => answer(400, { error: 'brief_too_long' }), 'too long', '2,000 characters'],
    ['the brief is empty', () => answer(400, { error: 'brief_empty' }), 'empty', 'Write who'],
    ['the API refuses the request', () => answer(400, { error: 'invalid_request' }), "couldn't read", 'Reload'],
    ['there is no connection', () => Promise.reject(new TypeError('Failed to fetch')), "can't be reached", 'Try again'],
    ['the web server reports an error', () => html(502), "can't be reached", 'Try again'],
    ['another page answers', () => html(200), "can't be reached", 'Try again'],
    ['the error is unknown', () => answer(500, { error: 'new_error' }), "can't be reached", 'Try again'],
    ['the answer is unknown', () => answer(200, { answer: 'maybe' }), "can't be reached", 'Try again'],
  ])('when %s', async (_name, reply, problem, advice) => {
    fetchMock.mockImplementation(reply)
    await send()
    expect(result()).toContain(problem)
    expect(result()).toContain(advice)
    expectNoNumbers()
  })

  test('when there is no answer after 35 seconds', async () => {
    vi.useFakeTimers()
    fetchMock.mockImplementation(noAnswer)
    await send()
    await vi.advanceTimersByTimeAsync(34_999)
    expect(result()).toContain('Finding')
    await vi.advanceTimersByTimeAsync(1)
    expect(result()).toContain("can't be reached")
    expect(vi.getTimerCount()).toBe(0)
  })
})

describe('while waiting', () => {
  test('shows that it is working and sends nothing twice', async () => {
    fetchMock.mockImplementation(noAnswer)
    await send()
    expect(result()).toContain('Finding')
    expect(button().disabled).toBe(true)
    await page.find('form').trigger('submit')
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  test('cancels when the brief changes, and ignores a late answer', async () => {
    let reply = (_response: Response) => {}
    fetchMock.mockImplementation(() => new Promise<Response>((resolve) => (reply = resolve)))
    await send('first')
    await page.find('textarea').setValue('second')
    expect(signal(0).aborted).toBe(true)
    expect(result()).toBe('')

    reply(await answer(200, rule))
    await flushPromises()
    expect(result()).toBe('')
    expect(button().disabled).toBe(false)
  })

  test('keeps waiting for the second brief when the first answer is late', async () => {
    const replies: ((response: Response) => void)[] = []
    fetchMock.mockImplementation(() => new Promise<Response>((resolve) => replies.push(resolve)))
    await send('first')
    await send('second')
    replies[0]!(await answer(200, rule))
    await flushPromises()
    expect(result()).toContain('Finding')
    replies[1]!(await answer(200, { answer: 'no_audience' }))
    await flushPromises()
    expect(result()).toContain("doesn't say who")
  })

  test('cancels when it is removed from the page', async () => {
    vi.useFakeTimers()
    fetchMock.mockImplementation(noAnswer)
    await send()
    page.unmount()
    await vi.advanceTimersByTimeAsync(0)
    expect(signal(0).aborted).toBe(true)
    expect(vi.getTimerCount()).toBe(0)
  })
})

test('removes the old result when the brief changes, and can send again', async () => {
  fetchMock.mockImplementation(() => answer(200, rule))
  await send('first')
  expect(result()).not.toBe('')
  await page.find('textarea').setValue('second')
  expect(result()).toBe('')
  await send('second')
  expect(fetchMock).toHaveBeenCalledTimes(2)
  expect(shownNumbers()['People who match']).toBe('1,496')
})

test.each([
  ['nothing', '', true],
  ['only spaces', ' \n ', true],
  ['one character', 'a', false],
  ['2,000 characters', 'ş'.repeat(2000), false],
  ['2,000 emojis', '🙂'.repeat(2000), false],
  ['2,001 characters', 'a'.repeat(2001), true],
])('with %s, sending is impossible: %s', async (_name, brief, impossible) => {
  await page.find('textarea').setValue(brief)
  expect(button().disabled).toBe(impossible)
  await page.find('form').trigger('submit')
  expect(fetchMock).toHaveBeenCalledTimes(impossible ? 0 : 1)
  expect(page.text()).toContain(`${[...brief].length.toLocaleString('en-US')} / 2,000`)
})

describe('before sending, says who will answer', () => {
  const claude = () => answer(200, { provider: 'claude', model: 'claude-opus-5-6' })

  test('the mock', () => {
    expect(note()).toMatch(/mock model/i)
    expect(note()).toMatch(/only simple wording/i)
    expect(note()).not.toContain('Anthropic')
  })

  test('or Claude, which means that the brief is sent to Anthropic', async () => {
    modelMock.mockImplementation(claude)
    await reopen()
    expect(note()).toContain('claude-opus-5-6')
    expect(note()).toContain('sent to Anthropic')
    expect(note()).not.toMatch(/mock/i)
  })

  // The API refuses a brief if it has another model than the page showed.
  test('and says so when the model has changed since then', async () => {
    fetchMock.mockImplementation(() => answer(409, { error: 'model_changed' }))
    modelMock.mockImplementation(claude)
    await send('Remind everyone.')
    expect(note()).toContain('claude-opus-5-6')
    expect(result()).toContain('changed')
    expect(result()).toContain('has not been read')
    expectNoNumbers()

    fetchMock.mockImplementation(() => answer(200, rule))
    await page.find('form').trigger('submit')
    await flushPromises()
    expect(JSON.parse(fetchMock.mock.calls[1]![1].body).reader).toEqual({ provider: 'claude', model: 'claude-opus-5-6' })
    expect(shownNumbers()['People who match']).toBe('1,496')
  })

  test.each([
    ['there is no connection', () => Promise.reject(new TypeError('Failed to fetch'))],
    ['the web server reports an error', () => html(502)],
    ['another page answers', () => html(200)],
    ['the provider is unknown', () => answer(200, { provider: 'other' })],
    ['the model has no name', () => answer(200, { provider: 'claude' })],
    ['there is no answer', noAnswer],
  ])('and nothing can be sent while it is unknown, because %s', async (_name, reply) => {
    vi.useFakeTimers()
    modelMock.mockImplementation(reply)
    await reopen()
    await page.find('textarea').setValue('Remind everyone.')
    await vi.advanceTimersByTimeAsync(3_000)
    expect(note()).toMatch(/which model/i)
    expect(button().disabled).toBe(true)
    await page.find('form').trigger('submit')
    expect(fetchMock).not.toHaveBeenCalled()

    modelMock.mockImplementation(claude)
    await vi.advanceTimersByTimeAsync(5_000)
    expect(note()).toContain('claude-opus-5-6')
    expect(button().disabled).toBe(false)
    expect(vi.getTimerCount()).toBe(0)
  })

  test.each([
    ['while it asks', noAnswer, 0],
    ['before it asks again', () => html(502), 1_000],
  ])('and stops asking when it is removed from the page %s', async (_name, reply, after) => {
    vi.useFakeTimers()
    modelMock.mockReset().mockImplementation(reply)
    await reopen()
    await vi.advanceTimersByTimeAsync(after)
    page.unmount()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(modelMock).toHaveBeenCalledTimes(1)
    expect(vi.getTimerCount()).toBe(0)
  })
})

describe('the drafts', () => {
  test('start by themselves when someone can be reached', async () => {
    fetchMock.mockImplementation(() => answer(200, rule))
    await send('Remind everyone.')
    expect(draftsMock).toHaveBeenCalledTimes(1)
    expect(JSON.parse(draftsMock.mock.calls[0]![1].body)).toEqual({
      brief: 'Remind everyone.',
      reader: { provider: 'mock' },
      audience: rule.selection,
    })
    expect(page.find('.drafts').exists()).toBe(true)
  })

  test.each([
    ['nobody matches', () => answer(200, { ...rule, audience: noNumbers }), 'nobody can be reached'],
    ['nobody can be reached', () => answer(200, { ...rule, audience: { ...noNumbers, matching: 12 } }), 'nobody can be reached'],
    ['the brief names no audience', () => answer(200, { answer: 'no_audience' }), 'there is no audience'],
    ['a part is unsupported', () => answer(200, { answer: 'unsupported', parts: ['women'], cities: [] }), 'there is no audience'],
    ['the model fails', () => answer(502, { error: 'model_failed' }), 'there is no audience'],
  ])('are not requested when %s, and the page says why', async (_name, reply, why) => {
    fetchMock.mockImplementation(reply)
    await send()
    expect(draftsMock).not.toHaveBeenCalled()
    expect(page.find('.drafts').exists()).toBe(false)
    expect(result()).toContain(`No messages are written, because ${why}`)
  })

  test('disappear and stop when the brief changes, and start again for the next one', async () => {
    fetchMock.mockImplementation(() => answer(200, rule))
    await send('first')
    await page.find('textarea').setValue('second')
    expect(page.find('.drafts').exists()).toBe(false)
    expect(draftsMock.mock.calls[0]![1].signal.aborted).toBe(true)
    await send('second')
    expect(draftsMock).toHaveBeenCalledTimes(2)
    expect(JSON.parse(draftsMock.mock.calls[1]![1].body).brief).toBe('second')
  })

  test.each([false, true])('are replaced after an edit only if the marketer agrees: %s', async (agrees) => {
    const confirm = vi.fn(() => agrees)
    vi.stubGlobal('confirm', confirm)
    const draft = { sms: 'a', subject: 'b', body: 'c' }
    const finished = JSON.stringify({ draft, check: { ready: true, problems: [], preview: draft }, campaign })
    draftsMock.mockImplementation(() => Promise.resolve(new Response(`event: finished\ndata: ${finished}\n\n`)))
    fetchMock.mockImplementation(() => answer(200, rule))
    await send()
    await page.find('.drafts textarea').setValue('mine')
    await send()
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(fetchMock).toHaveBeenCalledTimes(agrees ? 2 : 1)
    expect(page.find<HTMLTextAreaElement>('.drafts textarea').element.value).toBe(agrees ? 'a' : 'mine')
  })

  describe('with edits, when the brief changes', () => {
    const draft = { sms: 'a', subject: 'b', body: 'c' }
    const check = { ready: true, problems: [], preview: draft }
    const confirm = vi.fn()
    const status = () => page.find('.drafts [role=status]').text()
    const sms = () => page.find<HTMLTextAreaElement>('.drafts textarea').element.value

    beforeEach(async () => {
      vi.useFakeTimers()
      vi.stubGlobal('confirm', confirm.mockReset())
      checkMock.mockReset().mockImplementation(() => answer(200, { check, campaign }))
      draftsMock.mockImplementation(() =>
        Promise.resolve(new Response(`event: finished\ndata: ${JSON.stringify({ draft, check, campaign })}\n\n`)),
      )
      fetchMock.mockImplementation(() => answer(200, rule))
      await send('first')
      await page.find('.drafts textarea').setValue('mine')
      await vi.advanceTimersByTimeAsync(400)
      expect(status()).toContain('Ready')
      await page.find('textarea').setValue('second')
    })

    test('stay, but are outdated and not ready', () => {
      expect(sms()).toBe('mine')
      expect(status()).toContain('Outdated')
      expect(status()).toContain("can't be approved")
      expect(page.find('.drafts').text()).not.toContain('Ready')
      expect(page.find('.drafts .good').exists()).toBe(false)
      expect(page.findAll('.conditions li')).toHaveLength(0) // the audience was for the old brief
      expect(fetchMock).toHaveBeenCalledTimes(1)
      expect(draftsMock).toHaveBeenCalledTimes(1)
    })

    test('are up to date again with the old brief, without asking a model', async () => {
      await page.find('textarea').setValue('first')
      expect(sms()).toBe('mine')
      expect(status()).toContain('Ready')
      expect(shownNumbers()['People who match']).toBe('1,496')
      expect(fetchMock).toHaveBeenCalledTimes(1)
      expect(draftsMock).toHaveBeenCalledTimes(1)
    })

    test('can still be edited, and stay outdated after the check', async () => {
      await page.find('.drafts textarea').setValue('mine too')
      await vi.advanceTimersByTimeAsync(400)
      expect(checkMock).toHaveBeenCalledTimes(2)
      expect(status()).toContain('Outdated')
      expect(page.find('.drafts').findAll('button')).toHaveLength(0)
    })

    test('are replaced with a new audience if the marketer agrees', async () => {
      confirm.mockReturnValue(true)
      await page.find('form').trigger('submit')
      await vi.advanceTimersByTimeAsync(0)
      expect(JSON.parse(draftsMock.mock.calls[1]![1].body).brief).toBe('second')
      expect(sms()).toBe('a')
      expect(status()).toContain('Ready')
    })

    test('stay outdated if not', async () => {
      confirm.mockReturnValue(false)
      await page.find('form').trigger('submit')
      expect(confirm).toHaveBeenCalledTimes(1)
      expect(fetchMock).toHaveBeenCalledTimes(1)
      expect(sms()).toBe('mine')
      expect(status()).toContain('Outdated')
    })
  })

  // Otherwise an approved campaign could stand next to another brief.
  test('lock the brief after approval, until the marketer starts a new campaign', async () => {
    const draft = { sms: 'a', subject: 'b', body: 'c' }
    const finished = JSON.stringify({ draft, check: { ready: true, problems: [], preview: draft }, campaign })
    draftsMock.mockImplementation(() => Promise.resolve(new Response(`event: finished\ndata: ${finished}\n\n`)))
    fetchMock.mockImplementation((url: string) =>
      url === '/api/audience' ? answer(200, rule) : Promise.resolve(new Response(null, { status: 204 })),
    )
    const brief = () => page.find('textarea').element
    const click = async (name: string) => {
      await page.findAll('button').find((button) => button.text().startsWith(name))!.trigger('click')
      await flushPromises()
    }
    await send('first')
    expect(brief().readOnly).toBe(false)
    await click('Approve')
    expect(brief().readOnly).toBe(true)
    expect(button().disabled).toBe(true)
    await page.find('form').trigger('submit')
    expect(draftsMock).toHaveBeenCalledTimes(1)
    await click('Change')
    expect(brief().readOnly).toBe(false)
    expect(button().disabled).toBe(false)
    await click('Approve')
    await click('Start sending')
    expect(brief().readOnly).toBe(true)
    await click('New campaign')
    expect(brief().readOnly).toBe(false)
    expect(brief().value).toBe('')
    expect(page.find('.drafts').exists()).toBe(false)
    expect(result()).toBe('')
  })

  test('show the new model when it has changed, and keep the audience', async () => {
    fetchMock.mockImplementation(() => answer(200, rule))
    draftsMock.mockImplementation(() => answer(409, { error: 'model_changed' }))
    modelMock.mockImplementation(() => answer(200, { provider: 'claude', model: 'claude-opus-5-6' }))
    await send()
    await flushPromises()
    expect(note()).toContain('claude-opus-5-6')
    expect(shownNumbers()['People who match']).toBe('1,496')
    expect(draftsMock).toHaveBeenCalledTimes(1)
  })
})

// A Go test sends these briefs to the mock.
test('shows only example briefs from the shared file', async () => {
  expect(page.find('textarea').attributes('placeholder')).toBe(exampleBriefs.placeholder)
  fetchMock.mockImplementation(() => answer(200, { answer: 'no_audience' }))
  await send()
  expect(page.findAll('.examples li').map((example) => example.text())).toEqual(exampleBriefs.examples)
})

async function open() {
  page = mount(AudienceFinder)
  await flushPromises()
}

async function reopen() {
  page.unmount()
  await open()
}

/** What is above the form. */
function note() {
  return page.find('.model-note').text()
}

async function send(brief = 'Remind customers in Istanbul.') {
  await page.find('textarea').setValue(brief)
  await page.find('form').trigger('submit')
  await flushPromises()
}

/** Everything that appears after sending. */
function result() {
  return page.find('[aria-live]').text()
}

function shownNumbers() {
  const names = page.findAll('dt').map((name) => name.text())
  const values = page.findAll('dd').map((value) => value.text())
  return Object.fromEntries(names.map((name, i) => [name, values[i]]))
}

function expectNoNumbers() {
  expect(page.find('dl').exists()).toBe(false)
}

function button() {
  return page.find('button').element
}

function signal(call: number): AbortSignal {
  return fetchMock.mock.calls[call]![1].signal
}

// Like a real request that gets no answer, it ends only when it's canceled.
function noAnswer(_url: string, options: RequestInit) {
  return new Promise<never>((_resolve, reject) => {
    options.signal!.addEventListener('abort', () => reject(options.signal!.reason))
  })
}

function answer(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }))
}

function html(status: number) {
  return Promise.resolve(new Response('<html></html>', { status }))
}
