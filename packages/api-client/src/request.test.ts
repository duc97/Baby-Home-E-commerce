import assert from 'node:assert/strict'
import { afterEach, describe, it, mock } from 'node:test'
import { GatewayError, request } from './request.ts'

const doc = { __meta__: { hash: 'abc123' } } as never

const reply = (body: unknown, init: ResponseInit = {}) =>
  mock.method(globalThis, 'fetch', async () => new Response(typeof body === 'string' ? body : JSON.stringify(body), init))

const failure = async () => request('http://gw', doc, {}).then(() => assert.fail('resolved'), (e: unknown) => e as GatewayError)

describe('request', () => {
  afterEach(() => mock.restoreAll())

  it('sends the hash and the variables, never the document', async () => {
    const fetch = reply({ data: { ok: true } })
    const data = await request('http://gw', doc, { locale: 'VI' }, { cache: 'no-store', headers: { 'X-Edge-Secret': 's' } })

    assert.deepEqual(data, { ok: true })
    const [url, init] = fetch.mock.calls[0].arguments as [string, RequestInit]
    assert.equal(url, 'http://gw')
    assert.equal(init.method, 'POST')
    assert.equal(init.cache, 'no-store')
    assert.deepEqual(init.headers, { 'X-Edge-Secret': 's', 'Content-Type': 'application/json' })
    assert.deepEqual(JSON.parse(init.body as string), {
      variables: { locale: 'VI' },
      extensions: { persistedQuery: { version: 1, sha256Hash: 'abc123' } },
    })
  })

  it('treats a null field as an answer, not a failure', async () => {
    reply({ data: { product: null } })
    assert.deepEqual(await request('http://gw', doc, {}), { product: null })
  })

  const cases: [string, unknown, ResponseInit, string, number, number?][] = [
    ['rate limited', { errors: [{ extensions: { code: 'RATE_LIMITED' } }] }, { status: 429, headers: { 'Retry-After': '3' } }, 'RATE_LIMITED', 429, 3],
    ['a GraphQL error with status 200', { errors: [{ extensions: { code: 'SERVICE_UNAVAILABLE' } }] }, {}, 'SERVICE_UNAVAILABLE', 200],
    ['partial data with an error', { data: { a: 1 }, errors: [{ extensions: { code: 'X' } }] }, {}, 'X', 200],
    ['an error without a code', { errors: [{}] }, {}, 'BAD_RESPONSE', 200],
    ['no data and no error', {}, {}, 'BAD_RESPONSE', 200],
    ['a body that is not JSON', '<html>', { status: 502 }, 'BAD_RESPONSE', 502],
    ['Retry-After as a date', { errors: [{ extensions: { code: 'RATE_LIMITED' } }] }, { status: 429, headers: { 'Retry-After': 'Wed, 21 Oct 2026 07:28:00 GMT' } }, 'RATE_LIMITED', 429],
  ]
  for (const [name, body, init, code, status, retryAfter] of cases) {
    it(`throws on ${name}`, async () => {
      reply(body, init)
      const err = await failure()
      assert.ok(err instanceof GatewayError)
      assert.deepEqual([err.code, err.status, err.retryAfter], [code, status, retryAfter])
    })
  }

  it('passes the reason on', async () => {
    reply({ errors: [{ extensions: { code: 'FORBIDDEN', reason: 'CSRF' } }] }, { status: 403 })
    const err = await failure()
    assert.deepEqual([err.code, err.reason], ['FORBIDDEN', 'CSRF'])
  })

  it('throws UNREACHABLE when the gateway cannot be reached', async () => {
    const cause = new TypeError('fetch failed')
    mock.method(globalThis, 'fetch', async () => Promise.reject(cause))
    const err = await failure()
    assert.deepEqual([err.code, err.status, err.cause], ['UNREACHABLE', 0, cause])
  })

  it('tells a timeout from an unreachable gateway, also while the body is read', async () => {
    const timeout = new DOMException('timed out', 'TimeoutError')
    mock.method(globalThis, 'fetch', async () => Promise.reject(timeout))
    assert.equal((await failure()).code, 'TIMEOUT')

    const stalled = new ReadableStream({ pull: (c) => c.error(timeout) })
    mock.method(globalThis, 'fetch', async () => new Response(stalled))
    const err = await failure()
    assert.deepEqual([err.code, err.status], ['TIMEOUT', 0])

    mock.method(globalThis, 'fetch', async () => new Response(new ReadableStream({ pull: (c) => c.error(new Error('reset')) })))
    assert.equal((await failure()).code, 'UNREACHABLE')
  })

  it('refuses a document that was never registered', async () => {
    const fetch = reply({ data: {} })
    await assert.rejects(request('http://gw', {} as never, {}), TypeError)
    assert.equal(fetch.mock.callCount(), 0)
  })
})
