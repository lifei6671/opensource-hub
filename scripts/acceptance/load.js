// Run only against the isolated Docker network created by run-load.py.
// k6 follows no download redirects and never fetches a software binary.
import http from 'k6/http';
import { check } from 'k6';
import { Trend } from 'k6/metrics';

const base = __ENV.BASE_URL || 'http://app:8080';
if (base !== 'http://app:8080') throw new Error('Only the isolated acceptance app is supported');
const routes = ['home', 'list', 'detail', 'search_specific', 'search_chinese', 'history', 'download'];
const trends = Object.fromEntries(routes.map(name => [name, new Trend(`route_${name}`, true)]));
const warmup = __ENV.WARMUP === '1';
export const options = {
  vus: warmup ? 5 : 50,
  duration: warmup ? '20s' : (__ENV.DURATION || '120s'),
  maxRedirects: 0,
  discardResponseBodies: true,
  summaryTrendStats: ['avg', 'med', 'p(95)', 'p(99)', 'max', 'count'],
  thresholds: warmup ? {} : {
    checks: ['rate==1'],
    http_req_failed: ['rate==0'],
    route_home: ['p(95)<200'],
    route_detail: ['p(95)<200'],
    route_search_specific: ['p(95)<500'],
    route_search_chinese: ['p(95)<500'],
  },
};
export function setup() {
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
  return { '/results/summary.json': JSON.stringify(data, null, 2) };
}
