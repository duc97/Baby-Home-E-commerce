// B11.2: BUYERS shoppers (5,000) each try to buy one unit of a flash-sale SKU (quota 100) within 60 s, while 10 greedy shoppers fire 10
// parallel orders each at a second item (2 per shopper allowed) and a light browse keeps running. Run through
// `scripts/loadtest.sh flashsale`, which starts the sale (promoseed -flash), passes its SKU*/SALE_ID variables and then checks the databases.
// Losers get PRICE_CHANGED (the quota is gone: the regular price is the price now) or PURCHASE_LIMIT_EXCEEDED, as userErrors, and stop.
import http from 'k6/http'
import { check } from 'k6'
import exec from 'k6/execution'
import { SharedArray } from 'k6/data'
import { Counter } from 'k6/metrics'
import browse, { setup as browseSetup } from './browse.js'
import { gqlRequest, authHeaders, loadSessions } from './lib.js'

const BUYERS = Number(__ENV.BUYERS || 5000)
const GREEDY = 10
const SKU = [__ENV.SKU1, __ENV.SKU2]
const PRICE = [Number(__ENV.SKU1_SALE_PRICE), Number(__ENV.SKU2_SALE_PRICE)]
const sessions = new SharedArray('sessions', loadSessions) // buyers first, then the greedy ones
const outcome = new Counter('flash_outcome')

export const options = {
  batchPerHost: GREEDY, // k6 sends 6 at once per host by default; 10 is also the gateway's per-address burst for createOrder
  scenarios: {
    buyers: { executor: 'constant-arrival-rate', exec: 'buyer', rate: BUYERS, timeUnit: '60s', duration: '60s', preAllocatedVUs: 300, maxVUs: 1000 },
    greedy: { executor: 'per-vu-iterations', exec: 'greedy', vus: GREEDY, iterations: 1, startTime: '15s' },
    browse: { executor: 'constant-arrival-rate', exec: 'visit', rate: 20, timeUnit: '1s', duration: '60s', preAllocatedVUs: 20, maxVUs: 100 },
  },
  thresholds: {
    'http_req_duration{scenario:buyers}': ['p(99)<1000'], // losers must be told quickly
    'http_req_failed{scenario:buyers}': ['rate==0'], // a 429 or 5xx is a finding
    'flash_outcome{result:ERROR}': ['count==0'], // anything but an order or a userError, UNAVAILABLE (a 2 s lock wait) included
    'dropped_iterations{scenario:buyers}': ['count==0'],
    'http_req_duration{scenario:browse}': ['p(99)<300'], // the rest of the site keeps working
    'http_req_failed{scenario:browse}': ['rate<0.005'],
    checks: ['rate==1'],
  },
}

export function setup() {
  if (!SKU[0] || !SKU[1]) throw new Error('SKU1/SKU2 are missing: run this through scripts/loadtest.sh flashsale')
  if (sessions.length < BUYERS + GREEDY) throw new Error(`${sessions.length} sessions, need ${BUYERS + GREEDY}: run loadtest.sh signin with USERS=${BUYERS + GREEDY}`)
  return browseSetup()
}

// One unit at the sale price, cash on delivery. A fresh Idempotency-Key per attempt; `key` is reused to retry after a network error.
function request(s, item, key) {
  const input = { lines: [{ skuId: SKU[item], qty: 1, expectedUnitPrice: PRICE[item] }], addressId: s.addressId, paymentMethod: 'COD', locale: 'vi' }
  return gqlRequest('CreateOrder', { input }, { ...authHeaders(s), 'Idempotency-Key': key })
}

const keyFor = () => `lt-${exec.scenario.name}-${exec.scenario.iterationInTest}-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`

function tally(res) {
  const p = res.status === 200 ? res.json('data.createOrder') : null
  outcome.add(1, { result: !p ? 'ERROR' : p.order ? 'ORDERED' : p.userErrors[0].code })
  return p && p.order
}

export function buyer() {
  const s = sessions[exec.scenario.iterationInTest]
  const key = keyFor()
  let res = http.request(...request(s, 0, key))
  if (res.status === 0) res = http.request(...request(s, 0, key)) // a network error: the same key gives the same answer
  tally(res)
}

export function greedy() {
  const s = sessions[BUYERS + exec.scenario.iterationInTest]
  const ordered = http.batch(Array.from({ length: 10 }, () => request(s, 1, keyFor()))).filter(tally).length
  check(ordered, { 'exactly 2 of 10 parallel orders succeed (limit 2)': (n) => n === 2 })
}

export const visit = browse
