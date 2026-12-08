// B11.1: the realistic mix and the knee. Reads run as page views at 1x, 2x, 3x, 4x of the estimated peak (backend-plan §0), one stage after
// the other, each with its own thresholds: the knee is the first stage that fails. Cart (5/s) and orders (1/s, about 25x the peak checkout
// rate of §0) run all the time at absolute rates: the point is browsing under checkout, not the other way round. Needs sessions from
// `signin` (USERS=5010). Run through `scripts/loadtest.sh mix`.
import { check } from 'k6'
import { Counter } from 'k6/metrics'
import { SharedArray } from 'k6/data'
import { gql, authHeaders, loadSessions, pick, session, catalogSetup, page } from './lib.js'

const PAGES = Number(__ENV.READ_PAGES || 200) // page views/s at 1x (~360 backend requests/s)
const STAGE_SEC = Number(__ENV.STAGE_SEC || 240) // per stage
const MULTIPLES = [1, 2, 3, 4]
const sessions = new SharedArray('sessions', loadSessions)
const outcome = new Counter('mix_outcome') // userErrors by code: refusals are data, not failures

const readStage = (m) => ({
  executor: 'constant-arrival-rate', exec: 'read', rate: PAGES * m, timeUnit: '1s', duration: `${STAGE_SEC}s`,
  startTime: `${(m - 1) * STAGE_SEC}s`, preAllocatedVUs: 100, maxVUs: 300, tags: { stage: `${m}x` },
})
const steady = (exec, rate) => ({ executor: 'constant-arrival-rate', exec, rate, timeUnit: '1s', duration: `${MULTIPLES.length * STAGE_SEC}s`, preAllocatedVUs: 20, maxVUs: 60 })

export const options = {
  summaryTrendStats: ['avg', 'p(95)', 'p(99)', 'max'],
  scenarios: { ...Object.fromEntries(MULTIPLES.map((m) => [`read_${m}x`, readStage(m)])), cart: steady('cart', 5), order: steady('order', 1) },
  thresholds: {
    ...Object.fromEntries(MULTIPLES.flatMap((m) => [
      [`http_req_failed{stage:${m}x}`, ['rate<0.005']],
      [`http_req_duration{stage:${m}x}`, ['p(99)<300']], // reads, §7
      [`dropped_iterations{stage:${m}x}`, ['count==0']], // k6 itself ran out of VUs or CPU
      [`checks{stage:${m}x}`, ['rate>0.995']], // a GraphQL error comes back as HTTP 200: only the check sees it
    ])),
    'http_req_duration{scenario:order}': ['p(99)<1000'],
    'http_req_failed{scenario:order}': ['rate<0.005'],
    'http_req_failed{scenario:cart}': ['rate<0.005'],
    'checks{scenario:cart}': ['rate>0.995'],
    'checks{scenario:order}': ['rate>0.995'],
  },
}

export const setup = () => {
  // every VU of cart and order needs its own session (VU ids count the read VUs too: up to ~1,400)
  if (sessions.length < 1400) throw new Error(`${sessions.length} sessions, need 1,400 at least: run  USERS=5010 scripts/loadtest.sh signin`)
  return catalogSetup()
}
export const read = page

const key = () => `lt-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 12)}`

// A shopper adds one unit of a random SKU at its current price, then opens the cart.
export function cart(data) {
  const s = session(sessions)
  const sku = pick(data.vi.skus)
  const add = gql('AddToCart', { skuId: sku.id, qty: 1, expectedUnitPrice: sku.price, locale: 'VI' }, authHeaders(s))
  const errors = add.status === 200 ? add.json('data.addToCart.userErrors') : null
  if (!check(errors, { 'AddToCart answered': (e) => e !== null })) return
  for (const e of errors) outcome.add(1, { op: 'cart', result: e.code })
  check(gql('Cart', { locale: 'VI' }, authHeaders(s)), { 'Cart answered with data': (r) => r.status === 200 && !r.body.includes('"errors"') })
}

// One unit at the price now, cash on delivery.
export function order(data) {
  const s = session(sessions)
  const sku = pick(data.vi.skus)
  const input = { lines: [{ skuId: sku.id, qty: 1, expectedUnitPrice: sku.price }], addressId: s.addressId, paymentMethod: 'COD', locale: 'vi' }
  const res = gql('CreateOrder', { input }, { ...authHeaders(s), 'Idempotency-Key': key() })
  const p = res.status === 200 ? res.json('data.createOrder') : null
  check(p, { 'CreateOrder answered': (x) => !!x })
  outcome.add(1, { op: 'order', result: !p ? 'ERROR' : p.order ? 'ORDERED' : p.userErrors[0]?.code ?? 'ERROR' })
}

// The verdict per stage (the default summary is replaced: the same numbers are in VictoriaMetrics).
export function handleSummary(data) {
  const m = (name, v) => ((data.metrics[name] || {}).values || {})[v] ?? 0
  const rows = MULTIPLES.map((x) => {
    const t = `{stage:${x}x}`
    const verdicts = ['http_req_failed', 'http_req_duration', 'dropped_iterations', 'checks'].flatMap((n) => Object.values((data.metrics[n + t] || {}).thresholds || {}))
    const pass = verdicts.length === 4 && verdicts.every((v) => v.ok) && m('http_req_duration' + t, 'max') > 0 // a stage that never ran is not a pass
    return { x, pass, line: `stage ${x}x (${PAGES * x} pages/s): ${pass ? 'PASS' : 'FAIL'}  p99 ${m('http_req_duration' + t, 'p(99)').toFixed(0)} ms, failed ${(m('http_req_failed' + t, 'rate') * 100).toFixed(2)}%, GraphQL errors ${(100 - m('checks' + t, 'rate') * 100).toFixed(2)}%, dropped ${m('dropped_iterations' + t, 'count')}` }
  })
  const knee = rows.find((r) => !r.pass)
  const out = [...rows.map((r) => r.line), knee ? `knee: stage ${knee.x}x (${PAGES * knee.x} pages/s) is the first to fail` : `no knee up to ${MULTIPLES.at(-1)}x: raise the stages`,
    `orders p99 ${m('http_req_duration{scenario:order}', 'p(99)').toFixed(0)} ms, failed ${(m('http_req_failed{scenario:order}', 'rate') * 100).toFixed(2)}%`]
  return { stdout: out.join('\n') + '\n' }
}
