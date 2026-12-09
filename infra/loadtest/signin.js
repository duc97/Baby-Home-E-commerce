// B11: signs USERS synthetic shoppers in through the real OTP flow (new accounts via sign-up, an existing one via login; +8498 and seven digits: a valid mobile format, so only ever with the dev `log` sender, which sends nothing) and
// gives each an address, which createOrder needs. Run it through scripts/loadtest.sh signin: one SESSION line per shopper goes to
// .build/loadtest/sessions.ndjson. Needs the dev OTP sender (`log`), USER_OTP_BUDGET_PER_HOUR above USERS, Turnstile's test secret
// and the seeded provinces (tools/userseed). A re-run logs the same phones in again: wait 60 s, at most 5 runs an hour (per-phone OTP limits). Access tokens last ~15 min: sign in again before a longer run.
import http from 'k6/http'
import { check, sleep } from 'k6'
import exec from 'k6/execution'
import { BASE, clientIP, gql, authHeaders } from './lib.js'

export const options = {
  // 200 VUs sign USERS shoppers in; shopper i has its own phone and client address (a per-address OTP limit is 10 an hour)
  scenarios: { signin: { executor: 'shared-iterations', vus: 200, iterations: Number(__ENV.USERS || 100), maxDuration: '10m' } },
  thresholds: { checks: ['rate==1'] },
}

const VL = __ENV.VL_URL || 'http://victorialogs:9428'
const PASSWORD = __ENV.LOADTEST_PASSWORD || 'load-test-password-1' // the same for every synthetic shopper: a sign-up sets it, a login checks it
const TERMS = __ENV.TERMS_VERSION || '2026-09-01' // model.PolicyVersion of the user service
const post = (i, path, body, name) =>
  http.post(`${BASE}${path}`, JSON.stringify(body), { headers: { 'Content-Type': 'application/json', 'CF-Connecting-IP': clientIP(i) }, tags: { name } })

export default function () {
  const i = exec.scenario.iterationInTest
  const phone = `+8498${String(i).padStart(7, '0')}`
  // Cloudflare's documented dummy token, accepted only with Turnstile's test secret.
  // A new phone signs up; a re-run finds the account (409 ACCOUNT_EXISTS) and logs in with the same password.
  const request = (mode) =>
    post(i, '/api/v1/auth/otp/request', { phone, captchaToken: 'XXXX.DUMMY.TOKEN.XXXX', mode, ...(mode === 'login' && { password: PASSWORD }) }, 'otp_request')
  let mode = 'signup'
  let req = request(mode)
  if (req.status === 409) {
    mode = 'login'
    req = request(mode)
  }
  const requestId = req.json('data.requestId')
  if (!check(requestId, { 'OTP requested': (id) => !!id })) return

  let code // the dev sender writes it into the log message, keyed by the request id
  for (let i = 0; i < 30 && !code; i++) {
    sleep(1)
    const q = http.get(`${VL}/select/logsql/query?query=${encodeURIComponent(`otp_request_id:"${requestId}"`)}`, { tags: { name: 'otp_code' } })
    code = (q.body.match(/DEV ONLY otp code (\d+)/) || [])[1]
  }
  if (!check(code, { 'OTP code found in the log': (c) => !!c })) return

  const v = post(i, '/api/v1/auth/otp/verify', { requestId, phone, otp: code, termsVersion: TERMS, mode, ...(mode === 'signup' && { fullName: 'Load Test', password: PASSWORD }) }, 'otp_verify')
  const c = v.cookies
  if (!check(v, { 'signed in': (r) => r.status === 200 && c['__Host-access'] && c['__Host-csrf'] })) return
  const s = { i, access: c['__Host-access'][0].value, csrf: c['__Host-csrf'][0].value, refresh: (c['__Secure-refresh'] || [{}])[0].value }

  const ip = { 'CF-Connecting-IP': clientIP(i) }
  const province = gql('Provinces', {}, ip).json('data.provinces.0.code')
  const ward = gql('Wards', { provinceCode: province }, ip).json('data.wards.0.code')
  const input = { label: 'Home', recipientName: 'Load Test', phone, provinceCode: province, wardCode: ward, streetLine: '1 Test Street' }
  const addressId = gql('AddAddress', { input }, authHeaders(s)).json('data.addAddress.address.id')
  if (check(addressId, { 'address added': (id) => !!id })) console.log('SESSION ' + JSON.stringify({ ...s, addressId }))
}
