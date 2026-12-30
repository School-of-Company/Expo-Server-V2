// compare.mjs 와 compare-bench.mjs 의 Config Server, Eureka, 백엔드 대역. 설정은 게이트웨이의 PROFILE 로 고른다.
import fs from 'node:fs';
import http from 'node:http';

const jwt = { publicKey: fs.readFileSync(new URL('.tmp/keys/public.pem', import.meta.url), 'utf8') };
const eureka = { serviceUrl: 'http://stubs:8761/eureka' };
const trustedProxies = ['172.30.140.0/24'];
const cors = { allowedOrigins: ['https://expo.example.com'] };
const docs = { enabled: true, title: 'Expo API <문서>', services: [{ name: '참여', url: '/attendance/v3/api-docs' }, { name: '알림', url: '/sms/v3/api-docs' }] };
const prefixes = Object.fromEntries(
  ['/forms', '/auth', '/sms', '/surveys', '/participant-auth', '/application', '/attendance', '/internal'].map((prefix) => [prefix, 'echo']),
);
const publicPaths = ['/health', '/auth', '/sms', '/surveys/answer/public', '/participant-auth', '/application/public', '/internal', '/down', '/none', 'GET /attendance/v3/api-docs'];

const configs = {
  // 막히지 않을 만큼 크다. k6 가 IP 10,000개로 나눠 보내므로 IP 하나의 기록은 운영과 비슷하게 짧다.
  bench: { routing: { prefixes: { '/svc-a': 'nginx' } }, publicPaths: ['/health'], rateLimit: { ttlSeconds: 60, limit: 1_000_000 }, cors },
  full: {
    routing: { prefixes: { ...prefixes, '/down': 'down', '/none': 'none' } },
    publicPaths,
    rateLimit: {
      ttlSeconds: 60, limit: 6,
      sms: { ttlSeconds: 60, limit: 2 }, survey: { ttlSeconds: 60, limit: 2 }, participantAuthCode: { ttlSeconds: 600, limit: 2 }, signin: { ttlSeconds: 2, limit: 2 },
    },
    cors,
    bff: { token: 't'.repeat(48) },
    docs: { ...docs, tryItOut: false, requireAuth: true, basicAuth: { username: 'docs-reader', password: 'correct-horse-battery' } },
  },
  open: { routing: { prefixes }, publicPaths, docs },
};

const instanceOf = (app, ipAddr, port) => ({
  instanceId: app, hostName: app, app, ipAddr, status: 'UP', port: { $: port, '@enabled': 'true' }, securePort: { $: 443, '@enabled': 'false' }, metadata: {},
  dataCenterInfo: { '@class': 'com.netflix.appinfo.InstanceInfo$DefaultDataCenterInfo', name: 'MyOwn' },
});
const instances = {
  nginx: instanceOf('NGINX', '172.30.140.10', 80),
  echo: instanceOf('ECHO', '172.30.140.11', 4000),
  down: instanceOf('DOWN', '172.30.140.11', 1), // 아무도 듣지 않는 포트
};

const json = (res, body) => {
  res.writeHead(200, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(body));
};
http.createServer((req, res) => json(res, { jwt, eureka, trustedProxies, ...configs[req.url.split('/').at(-1)] })).listen(8888);
http
  .createServer((req, res) => {
    if (req.method !== 'GET') return res.writeHead(req.method === 'POST' ? 204 : 200).end();
    const instance = instances[req.url.split('/').at(-1).toLowerCase()];
    if (instance) return json(res, { application: { name: instance.app, instance: [instance] } });
    res.writeHead(404).end();
  })
  .listen(8761);
// 받은 요청을 그대로 돌려준다. X-Stub 헤더가 있으면 거기 적힌 상태 코드, 헤더, 본문으로 답한다.
http
  .createServer((req, res) => {
    const chunks = [];
    req.on('data', (chunk) => chunks.push(chunk));
    req.on('end', () => {
      const stub = JSON.parse(req.headers['x-stub'] ?? '{}');
      const received = { method: req.method, url: req.url, headers: req.rawHeaders, body: Buffer.concat(chunks).toString(), trailers: req.rawTrailers };
      res.writeHead(stub.status ?? 200, { 'Content-Type': 'application/json', ...stub.headers });
      res.end(stub.body ?? JSON.stringify(received));
    });
  })
  .listen(4000);
