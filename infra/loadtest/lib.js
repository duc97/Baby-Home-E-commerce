import http from 'k6/http'
import exec from 'k6/execution'
import { check } from 'k6'

// The gateway only runs registered documents; their hashes come from the storefront's own manifest (mounted at /documents.json).
const hash = {}
for (const [h, text] of Object.entries(JSON.parse(open('/documents.json')))) {
  const m = text.match(/(?:query|mutation) (\w+)/)
  if (m) hash[m[1]] = h
}

export const BASE = __ENV.BASE_URL || 'http://envoy:8080'

// One client address per VU: Envoy and the gateway rate-limit on CF-Connecting-IP, so every limit stays on, as for real shoppers.
// 198.18.0.0/15 is the RFC 2544 benchmarking range, never a real customer.
// Anonymous VUs start at 10,000 so they never share an address with a signed-in shopper (index = signin order).
export const clientIP = (i = __VU + 10000) => `198.${18 + ((i >> 16) & 1)}.${(i >> 8) & 255}.${i & 255}`

// `name` is the metric tag, so 50k product slugs do not become 50k series.
export const gqlRequest = (op, variables, headers = {}) => [
  'POST',
  `${BASE}/api/graphql`,
  JSON.stringify({ variables, extensions: { persistedQuery: { version: 1, sha256Hash: hash[op] } } }),
  { headers: { 'Content-Type': 'application/json', 'CF-Connecting-IP': clientIP(), ...headers }, tags: { name: op } },
]
export const gql = (op, variables, headers) => http.request(...gqlRequest(op, variables, headers))

export const pick = (a) => a[Math.floor(Math.random() * a.length)]

// Sessions made by signin.js (one line per shopper in sessions.ndjson). The cookies are Secure and the hop to Envoy is plain HTTP,
// so k6's jar would not send them: the Cookie header is built by hand, and the CSRF cookie's value goes back in X-CSRF-Token.
export const loadSessions = () =>
  open('/sessions/sessions.ndjson').split('\n').map((l) => l.match(/SESSION (\{.*\})/)).filter(Boolean).map((m) => JSON.parse(m[1].replace(/\\"/g, '"')))
// A shopper keeps the client address they signed in from (s.i): the gateway's limits are per address.
export const authHeaders = (s) => ({ Cookie: `__Host-access=${s.access}; __Host-csrf=${s.csrf}`, 'X-CSRF-Token': s.csrf, 'CF-Connecting-IP': clientIP(s.i) })

// ---- the storefront's pages, as the storefront sends them (apps/storefront/app/[locale]) ----
const LOCALES = ['vi', 'en']
const ok = (r) => r.status === 200 && !r.body.includes('"errors"')

// Per locale: categories with the cursor of each of their pages, every product (slug, a search word) and every buyable SKU (id, price).
// The calls come from 100 different addresses, so setup does not run into the per-address read limit.
export function catalogSetup() {
  const data = {}
  let n = 0
  const call = (op, vars) => {
    const res = gql(op, vars, { 'CF-Connecting-IP': clientIP(20000 + (n++ % 100)) })
    if (res.status !== 200) throw new Error(`setup: ${op} answered ${res.status}: is the stack up and the catalog seeded?`)
    return res.json('data')
  }
  for (const locale of LOCALES) {
    const products = new Map()
    const skus = []
    const categories = call('Categories', { locale }).categories.map((c) => ({ id: c.id, cursors: [null] }))
    for (const c of categories) {
      for (let after = null, i = 0; i < 40 && (i === 0 || after); i++) {
        const page = call('Catalog', { locale, first: 24, categoryId: c.id, after }).products
        for (const p of page.nodes) {
          if (products.has(p.slug)) continue
          products.set(p.slug, p.name.split(' ')[0])
          skus.push(...p.skus.filter((k) => k.isActive && k.price > 0).map((k) => ({ id: k.id, price: k.price })))
        }
        after = page.pageInfo.hasNextPage ? page.pageInfo.endCursor : null
        if (after) c.cursors.push(after)
      }
    }
    if (products.size === 0) throw new Error(`no products in ${locale}: seed the catalog first`)
    data[locale] = { categories, slugs: [...products.keys()], terms: [...products.values()], skus }
  }
  return data
}

// One iteration = one page view with the calls that page makes: Product and Catalog(related) in parallel, Categories then Catalog one after
// the other, Home and RatingSummary in parallel. Mix by page: Product 45, Catalog 25, Search 15, Home 10, Categories 5.
export function page(data) {
  const locale = pick(LOCALES)
  const { categories, slugs, terms } = data[locale]
  const roll = Math.random()
  const g = (op, vars) => gqlRequest(op, vars)
  let rs
  if (roll < 0.45) rs = http.batch([g('Product', { locale, slug: pick(slugs) }), g('Catalog', { locale, first: 5, categoryId: pick(categories).id })])
  else if (roll < 0.7) {
    const c = pick(categories)
    rs = [gql('Categories', { locale }), gql('Catalog', { locale, first: 24, categoryId: c.id, after: pick(c.cursors) })]
  } else if (roll < 0.85) rs = [gql('Search', { locale, query: pick(terms) })]
  else if (roll < 0.95) rs = http.batch([g('Home', { locale }), g('RatingSummary', {})])
  else rs = [gql('Categories', { locale })]
  check(rs, { 'every call answered with data': (a) => a.every(ok) })
}

// The calling VU's own session, refreshed on first use and then every 12 minutes (access tokens last 15). One session per VU: two VUs
// refreshing the same one would trip the refresh-reuse detection and revoke it. Needs as many sessions as VUs.
let mine
export function session(all) {
  if (!mine) mine = { ...all[(exec.vu.idInTest - 1) % all.length], at: 0 }
  if (Date.now() - mine.at > 12 * 60 * 1000) {
    const r = http.post(`${BASE}/api/v1/auth/refresh`, '{}', {
      headers: { 'Content-Type': 'application/json', 'CF-Connecting-IP': clientIP(mine.i), Cookie: `__Secure-refresh=${mine.refresh}` },
      tags: { name: 'refresh' },
    })
    const c = r.cookies
    if (!check(r, { 'session refreshed': (x) => x.status === 200 && c['__Host-access'] && c['__Host-csrf'] && c['__Secure-refresh'] })) return (mine.at = Date.now(), mine) // not again at every iteration
    mine = { ...mine, access: c['__Host-access'][0].value, csrf: c['__Host-csrf'][0].value, refresh: c['__Secure-refresh'][0].value, at: Date.now() }
  }
  return mine
}
