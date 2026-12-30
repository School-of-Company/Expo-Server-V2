// env: TARGET_URL, TOKEN(선택), RATE(없으면 연결 64개로 쉬지 않고 보낸다), WARMUP_S, DURATION_S, OUT
import http from 'k6/http';
import { Counter, Trend } from 'k6/metrics';

const RATE = Number(__ENV.RATE || 0);
const WARMUP_S = Number(__ENV.WARMUP_S || 2);
const DURATION_S = Number(__ENV.DURATION_S || 5);
const duration = new Trend('measured_duration', true);
const requests = new Counter('measured_requests');
const failures = new Counter('measured_failures');

const scenario = (exec, seconds, start) => ({
  exec, duration: `${seconds}s`, startTime: `${start}s`, gracefulStop: '2s',
  ...(RATE
    ? { executor: 'constant-arrival-rate', rate: RATE, timeUnit: '1s', preAllocatedVUs: 200, maxVUs: 1000 }
    : { executor: 'constant-vus', vus: 64 }),
});
export const options = {
  discardResponseBodies: true,
  scenarios: { warmup: scenario('warmup', WARMUP_S, 0), measure: scenario('measure', DURATION_S, WARMUP_S) },
  summaryTrendStats: ['med', 'p(95)', 'p(99)', 'max'],
};

const headers = __ENV.TOKEN ? { Authorization: `Bearer ${__ENV.TOKEN}` } : {};
const send = () => {
  const user = Math.floor(Math.random() * 10_000);
  return http.get(__ENV.TARGET_URL, { headers: { ...headers, 'X-Forwarded-For': `203.0.${user >> 8}.${user & 255}` } });
};
export const warmup = () => void send();
export function measure() {
  const res = send();
  duration.add(res.timings.duration);
  requests.add(1);
  if (res.status !== 200) failures.add(1);
}

export function handleSummary({ metrics }) {
  const value = (name) => metrics[name]?.values.count ?? 0;
  const ms = metrics.measured_duration.values;
  return {
    [`/results/${__ENV.OUT}.json`]: JSON.stringify({
      rps: value('measured_requests') / DURATION_S, failures: value('measured_failures'), dropped: value('dropped_iterations'),
      p50: ms.med, p95: ms['p(95)'], p99: ms['p(99)'],
    }),
  };
}
