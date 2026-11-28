// Run only against the isolated Docker network created by run-load.py.
// k6 follows no download redirects and never fetches a software binary.
import http from 'k6/http';
import { check, sleep } from 'k6';
import { Trend } from 'k6/metrics';

const base = __ENV.BASE_URL || 'http://app:8080';
const nativeDriver = __ENV.NATIVE_DRIVER === '1';
if (nativeDriver ? !/^http:\/\/127\.0\.0\.1:\d{1,5}$/.test(base) : base !== 'http://app:8080' && !(__ENV.FULL_STACK === '1' && base === 'http://front:8080')) throw new Error('Only the isolated acceptance app is supported');
const metricsURL = nativeDriver ? __ENV.METRICS_URL : 'http://litestream:9090/metrics';
if (nativeDriver && !/^http:\/\/127\.0\.0\.1:\d{1,5}\/metrics$/.test(metricsURL || '')) throw new Error('Only loopback metrics are supported');
const routes = ['home', 'list', 'detail', 'search_specific', 'search_chinese', 'history', 'download'];
const trends = Object.fromEntries(routes.map(name => [name, new Trend(`route_${name}`, true)]));
const readinessDuration = new Trend('route_readiness', true);
const warmup = __ENV.WARMUP === '1';
const preflightMode = __ENV.PREFLIGHT === '1';
const duration = warmup ? '20s' : (__ENV.DURATION || '120s');
export const options = {
  scenarios: preflightMode ? { preflight: { executor: 'shared-iterations', vus: 1, iterations: 1, maxDuration: '70s', exec: 'preflight' } } : {
    traffic: { executor: 'constant-vus', vus: warmup ? 5 : 50, duration, gracefulStop: '30s' },
    readiness: { executor: 'constant-arrival-rate', rate: 1, timeUnit: '1s', duration, preAllocatedVUs: 1, maxVUs: 2, exec: 'readiness', gracefulStop: '3s' },
  },
  maxRedirects: 0,
  discardResponseBodies: true,
  summaryTrendStats: ['avg', 'med', 'p(95)', 'p(99)', 'max', 'count'],
  thresholds: preflightMode ? { checks: ['rate==1'] } : warmup ? {} : {
    checks: ['rate==1'],
    http_req_failed: ['rate==0'],
    dropped_iterations: ['count==0'],
    route_home: ['p(95)<200'],
    route_detail: ['p(95)<200'],
    route_search_specific: ['p(95)<500'],
    route_search_chinese: ['p(95)<500'],
    route_readiness: ['p(95)<2000'],
  },
};
function replicaHealthy(response) {
  const errors = [...(response.body || '').matchAll(/litestream_sync_error_count\{[^\n]*?\}\s+([\d.]+)/g)];
  return response.status === 200 && (response.body || '').includes('litestream_txid{') && errors.length > 0 && errors.every(m => Number(m[1]) === 0);
}
export function preflight() {
  const deadline = Date.now() + 60000;
  while (Date.now() < deadline) {
    const ready = http.get(`${base}/readyz`, { timeout: '2s' });
    const metrics = http.get(metricsURL, { timeout: '2s', responseType: 'text' });
    if (ready.status === 200 && replicaHealthy(metrics)) {
      check(ready, { 'full stack initialized': response => response.status === 200 });
      return;
    }
    sleep(1);
  }
  check(null, { 'full stack initialized': () => false });
}
export function readiness() {
  const r = http.get(`${base}/readyz`, { timeout: '2s', tags: { name: 'readiness' } });
  readinessDuration.add(r.timings.duration);
  check(r, { 'readiness stays available': response => response.status === 200 });
  if (__ENV.FULL_STACK === '1' && __ITER % 5 === 0) {
    const metrics = http.get(metricsURL, { timeout: '2s', responseType: 'text', tags: { name: 'replication_metrics' } });
    check(metrics, { 'Litestream metrics available without sync errors': replicaHealthy });
  }
}
export function setup() {
  if (preflightMode) return;
  const r = http.get(`${base}/api/v1/apps/tool-00001`, { responseType: 'text' });
  if (r.status !== 200 || r.json('data.name') !== 'Tool00001') {
    throw new Error('Synthetic fixture was not found; refuse load test');
  }
}
export default function () {
  // Each of the 50 VUs keeps one request in flight, with no artificial think time.
  const id = 1 + ((__VU * 109 + __ITER * 37) % 4999);
  const publicID = id % 10 === 0 ? id + 1 : id;
  const slug = `tool-${String(publicID).padStart(5, '0')}`;
  const name = routes[(__VU + __ITER) % routes.length];
  const paths = {
    home: '/',
    list: `/apps?platform=windows&page=${1 + (__ITER % 10)}`,
    detail: `/apps/${slug}`,
    search_specific: `/apps?q=Tool${String(publicID).padStart(5, '0')}`,
    search_chinese: '/apps?q=%E5%BC%80%E5%8F%91&platform=windows&category=development',
    history: `/apps/${slug}/releases`,
    download: `/download/${(publicID - 1) * 20 + 1}/${(publicID - 1) * 20 + 1}`,
  };
  const r = http.get(base + paths[name], { tags: { name } });
  trends[name].add(r.timings.duration);
  check(r, {
    'expected status': response => response.status === (name === 'download' ? 302 : 200),
    'dynamic no-store': response => response.headers['Cache-Control'] === 'no-store',
    'download target fixed': response => name !== 'download' || (typeof response.headers.Location === 'string' && response.headers.Location.startsWith('https://github.com/acceptance/')),
  });
}
export function handleSummary(data) {
  return { [nativeDriver ? __ENV.SUMMARY_PATH : '/results/summary.json']: JSON.stringify(data, null, 2) };
}
