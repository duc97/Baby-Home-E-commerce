// B11.1: anonymous browsing at the estimated peak (backend-plan §0). Reads: p99 < 300 ms (§7), under 0.5% failures (a 429 is a failure).
const PEAK = Number(__ENV.PEAK_RPS || 200) // page views/s (~1.8 backend requests each: ~360 req/s) at the evening peak

export const options = {
  scenarios: {
    browse: {
      executor: 'ramping-arrival-rate',
      startRate: 10,
      preAllocatedVUs: 200,
      maxVUs: 1000, // 5,000 shoppers are not 5,000 JS VMs; the arrival rate is what counts
      stages: [{ target: PEAK, duration: '2m' }, { target: PEAK, duration: '5m' }, { target: 0, duration: '30s' }],
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.005'],
    http_req_duration: ['p(99)<300'],
    checks: ['rate>0.995'], // a GraphQL error is an HTTP 200: only the check sees it
    dropped_iterations: ['count==0'], // k6 itself ran out of VUs or CPU: the numbers would be k6's, not the backend's
  },
}

export { catalogSetup as setup, page as default } from './lib.js'
