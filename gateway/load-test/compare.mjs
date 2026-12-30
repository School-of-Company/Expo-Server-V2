#!/usr/bin/env node
// 같은 요청을 NestJS 와 Go 게이트웨이에 보내 상태 코드, 헤더, 본문, 서비스가 받은 요청을 비교한다(#140). 로컬 Docker 전용이다.
//
//   docker compose -f load-test/docker-compose.compare.yml build nest go
//   node load-test/compare.mjs
//
// 의도한 차이는 요청 옆에 이유를 적는다. 이유 없는 차이가 있거나, 이유를 적은 차이가 사라지면 1로 끝난다.
import { execFile } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';
import { promisify } from 'node:util';

const exec = promisify(execFile);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const LT = import.meta.dirname;
const compose = (env, ...args) =>
  exec('docker', ['compose', '-f', path.join(LT, 'docker-compose.compare.yml'), ...args], { env: { ...process.env, ...env } });
const PORTS = { nest: 19300, go: 19301 };

// ---- 토큰 ----

const KEYS = path.join(LT, '.tmp', 'keys');
fs.mkdirSync(KEYS, { recursive: true });
if (!fs.existsSync(path.join(KEYS, 'private.pem'))) {
  const { publicKey, privateKey } = crypto.generateKeyPairSync('rsa', { modulusLength: 2048 });
  fs.writeFileSync(path.join(KEYS, 'public.pem'), publicKey.export({ type: 'spki', format: 'pem' }));
  fs.writeFileSync(path.join(KEYS, 'private.pem'), privateKey.export({ type: 'pkcs8', format: 'pem' }));
}
const privateKey = fs.readFileSync(path.join(KEYS, 'private.pem'));
const now = Math.floor(Date.now() / 1000);
function jwt(claims = {}, header = { alg: 'RS256', typ: 'JWT' }) {
  const part = (value) => Buffer.from(JSON.stringify(value)).toString('base64url');
  const input = `${part(header)}.${part({ sub: 'user-1', iat: now - 5, exp: now + 800, ...claims })}`;
  return `${input}.${header.alg === 'none' ? '' : crypto.sign('sha256', Buffer.from(input), privateKey).toString('base64url')}`;
}
const bearer = (claims) => `Authorization: Bearer ${jwt(claims)}`;
const basic = (user, password) => `Authorization: Basic ${Buffer.from(`${user}:${password}`).toString('base64')}`;

// ---- 요청 ----

const FRONT = 'Origin: https://expo.example.com';
const FOREIGN = 'Origin: https://evil.example.net';
const PREFLIGHT = 'Access-Control-Request-Method: POST';
const BFF = `X-Bff-Token: ${'t'.repeat(48)}`;
const DOCS = basic('docs-reader', 'correct-horse-battery');
const EMPTY = 'Content-Length: 0';
const from = (ips) => `X-Forwarded-For: ${ips}`;
const stub = (answer) => `X-Stub: ${JSON.stringify(answer)}`;

/** HTTP/1.1 요청 원문. 본문은 Content-Length 를 붙여 보낸다. */
const http = (line, headers = [], body) =>
  [`${line} HTTP/1.1`, 'Host: gw.example', 'Connection: close', ...headers, ...(body === undefined ? [] : [`Content-Length: ${Buffer.byteLength(body)}`])].join('\r\n') + `\r\n\r\n${body ?? ''}`;

const cases = { full: [], open: [] };
let profile = 'full';
/** steps 는 차례로 보내는 요청이다. 숫자는 그만큼 기다린다(ms). differs 는 의도한 차이의 이유다. */
const add = (name, steps, differs) => cases[profile].push({ name, steps: [steps].flat(), differs });
const one = (line, headers, body, differs) => add([line, ...(headers ?? [])].join(' + ').replace(/Bearer \S+/, 'Bearer …'), http(line, headers, body), differs);

const PARSER = 'Go 의 net/http 가 게이트웨이보다 먼저 거절한다. 상태 코드는 같고 본문만 다르다';
const HOP = 'Go 는 hop-by-hop 헤더를 서비스로 보내지 않는다(RFC 9110)';
const RAW_PATH = 'NestJS 는 경로의 // 를 하나로 합친다. Go 는 받은 그대로 보낸다';
const LINES = '여러 줄로 온 헤더를 NestJS 는 한 줄로 합치고 Go 는 여러 줄로 보낸다. 뜻은 같다(RFC 9110)';
const NOT_MODIFIED = 'Go 의 net/http 는 304 에서 Content-Type 을 지운다. 304 에는 본문이 없다(RFC 9110)';
const TRACED = 'Go 는 경로를 해석하지 못한 400 에도 추적 번호를 붙인다';

// 전달과 상태 코드
one('GET /forms/1?a=1&b=%20+x&c;d=%zz', [bearer()]);
one('GET /forms/a%2Fb%2f/%c3%a9', [bearer()]);
one('POST /forms', [bearer(), 'Content-Type: application/json'], '{"a":"한글"}');
one('PUT /forms/1', [bearer()], 'x');
one('PATCH /forms/1', [bearer()], '');
one('DELETE /forms/1', [bearer()]);
one('OPTIONS /forms/1', [bearer()]);
add('chunked POST', http('POST /forms', [bearer(), 'Transfer-Encoding: chunked']) + '2\r\nhi\r\n0\r\n\r\n');
for (const status of [201, 204, 301, 304, 400, 404, 409, 429, 500, 503]) one('GET /forms', [bearer(), stub({ status, headers: { Location: 'http://elsewhere.example/', 'Retry-After': '7' }, body: status === 204 || status === 304 ? '' : `{"status":${status}}` })], undefined, status === 304 ? NOT_MODIFIED : undefined);
one('GET /forms', [bearer(), stub({ headers: { 'Set-Cookie': ['a=1; HttpOnly', 'b=2'], 'X-CSRF-TOKEN': 'c', 'Content-Type': 'text/plain; charset=euc-kr' }, body: 'x' })]);
one('HEAD /forms', [bearer()]);
one('GET /none');
one('GET /down');
one('GET /nowhere', [bearer()]);
one('GET /health');
one('GET /health/?x=1');
one('HEAD /health');
one('POST /health', [EMPTY]);
one('GET /health/x?<');
one('GET /HEALTH', [bearer()]);

// 인증
one('GET /forms');
one('GET /nowhere');
for (const [name, header] of Object.entries({
  만료: bearer({ iat: now - 900, exp: now - 1 }), '미래의 iat': bearer({ iat: now + 60, exp: now + 900 }), '15분 초과': bearer({ iat: now - 60, exp: now + 841 }),
  'iat 없음': bearer({ iat: undefined }), 'exp 없음': bearer({ exp: undefined }), 'sub 없음': bearer({ sub: undefined }), 'sub 숫자': bearer({ sub: 7 }), 'sub 줄바꿈': bearer({ sub: 'a\r\nX-User-Role: ADMIN' }),
  role: bearer({ role: 'ROLE_ADMIN' }), 'role 배열': bearer({ role: ['ROLE_ADMIN'] }), 'alg none': `Authorization: Bearer ${jwt({}, { alg: 'none' })}`, 'alg HS256': `Authorization: Bearer ${jwt({}, { alg: 'HS256' })}`,
  '바뀐 서명': `${bearer()}A`, '소문자 bearer': `Authorization: bearer ${jwt()}`, '공백 두 개': `Authorization: Bearer  ${jwt()}`, 'scheme 없음': `Authorization: ${jwt()}`, Basic: basic('a', 'b'),
})) add(`인증: ${name}`, http('GET /forms', [header]));
add('인증: Authorization 두 줄(유효, 무효)', http('GET /forms', [bearer(), 'Authorization: Bearer x']));
add('인증: Authorization 두 줄(무효, 유효)', http('GET /forms', ['Authorization: Bearer x', bearer()]));

// 신원 헤더 위조
const FORGED = ['X-User-Id: evil', 'x-user-role: ROLE_ROOT', 'X-Internal-Token: guess', 'Tracestate: a=b'];
one('GET /forms', [bearer({ role: 'ROLE_ADMIN' }), ...FORGED]);
one('GET /application/public', FORGED);
one('GET /application/public', [bearer({ role: 'ROLE_ADMIN' }), ...FORGED]);
one('GET /forms', [bearer(), 'Connection: X-User-Id, X-User-Role, Authorization', ...FORGED]);
add('트레일러로 보낸 X-User-Id', http('POST /application/public', ['Transfer-Encoding: chunked', 'Trailer: X-User-Id']) + '2\r\nhi\r\n0\r\nX-User-Id: evil\r\n\r\n', HOP);

// 경로
for (const target of [
  '/internal/x', '/forms/internal', '/forms/%69nternal/x', '/forms/%2569nternal', '/forms/internal;a=1', '/forms/../internal', '/forms/%2e%2e/internal', '/forms/..;/internal', '/forms/a%2F..%2Fb', '/forms/a\\internal',
  '/forms/./x', '/forms/a;b=c', '/forms/%00', '/forms/%25zz', '/forms/|"<>^{}', '/formsx', '/Forms', 'http://evil.example/forms/a?x=1',
]) one(`GET ${target}`, [bearer()]);
one('GET /forms//a///b', [bearer()], undefined, RAW_PATH);
one('GET //forms/a', [bearer()]);
one('GET /forms/%ff', [bearer()], undefined, TRACED);
for (const target of ['/forms/%zz', '/forms/%', '/forms/a\tb']) one(`GET ${target}`, [bearer()], undefined, PARSER);

// 중복 헤더와 이상한 헤더
one('POST /forms', [bearer(), 'Content-Type: a/a', 'Content-Type: b/b'], 'x');
one('GET /forms', [bearer(), 'Cookie: a=1', 'Cookie: b=2'], undefined, LINES);
one('GET /forms', [bearer(), 'X-A: 1', 'X-A: 2'], undefined, LINES);
one('GET /forms', [bearer(), 'Upgrade: websocket', 'Proxy-Authorization: Basic x', 'TE: trailers'], undefined, HOP);
one('GET /forms', [bearer(), 'Accept-Encoding: gzip', 'User-Agent: test', 'Referer: http://a/', 'Range: bytes=0-1', 'If-None-Match: "x"']);
add('Content-Length 와 Transfer-Encoding 을 함께 보냄', http('POST /forms', [bearer(), 'Content-Length: 5', 'Transfer-Encoding: chunked']) + '0\r\n\r\n', 'NestJS 는 400 이다. Go 는 chunked 로 읽고 답한 뒤 연결을 닫아 다음 요청과 섞이지 않는다(RFC 9112)');
add('Content-Length 가 숫자가 아님', http('POST /forms', [bearer(), 'Content-Length: abc']), PARSER);
add('Host 없음', `GET /forms HTTP/1.1\r\nConnection: close\r\n${bearer()}\r\n\r\n`, PARSER);
add('모르는 메서드', http('FOO /forms', [bearer()]), 'NestJS 는 파서가 400 으로 거절한다. Go 는 서비스로 보내고, 받을지는 서비스가 정한다');

// CORS
one('OPTIONS /forms/1', [FRONT, PREFLIGHT, 'Access-Control-Request-Headers: content-type,x-xsrf-token']);
one('OPTIONS /forms/1', [FOREIGN, PREFLIGHT]);
one('OPTIONS /forms/1', [PREFLIGHT]);
one('OPTIONS /application/public', [FRONT, EMPTY]);
for (const method of ['POST', 'PUT', 'PATCH', 'DELETE', 'GET']) {
  one(`${method} /application/public`, [FRONT, EMPTY]);
  one(`${method} /application/public`, [FOREIGN, EMPTY]);
}
for (const origin of ['null', '', 'https://expo.example.com/', 'https://EXPO.example.com', 'http://expo.example.com', 'https://expo.example.com.evil.net']) one('POST /application/public', [`Origin: ${origin}`, EMPTY]);
one('POST /application/public', [FRONT, FOREIGN, EMPTY]);
one('GET /forms', [FRONT]);
for (const Vary of ['Accept-Encoding', '*', 'origin, Accept', '']) one('GET /application/public', [FRONT, stub({ headers: { Vary, 'Access-Control-Allow-Origin': '*', 'Access-Control-Allow-Methods': 'GET' } })]);
one('GET /application/public', [FOREIGN, stub({ headers: { 'Access-Control-Allow-Origin': '*' } })]);

// 요청 제한. 요청마다 IP 가 다르므로 여기서만 같은 IP 를 쓴다
const repeat = (n, raw) => Array(n).fill(raw);
add('기본 한도와 429', repeat(8, http('GET /application/public', [from('203.0.113.1')])));
add('한도를 넘어도 상태 확인은 따로 센다', [...repeat(7, http('GET /application/public', [from('203.0.113.2')])), ...repeat(8, http('GET /health', [from('203.0.113.2')]))]);
add('인증에 실패한 요청도 센다', repeat(8, http('GET /forms', [from('203.0.113.3')])));
add('허용한 origin 의 429', repeat(7, http('GET /application/public', [from('203.0.113.4'), FRONT])));
add('preflight 와 403 은 세지 않는다', [...repeat(8, http('OPTIONS /forms', [from('203.0.113.5'), FRONT, PREFLIGHT])), http('POST /application/public', [from('203.0.113.5'), FOREIGN, EMPTY]), http('GET /application/public', [from('203.0.113.5')])]);
const budget = (name, ip, lines) => add(`${name} 한도`, lines.map((line) => http(line, [from(ip), EMPTY])));
budget('sms', '203.0.113.10', ['POST /sms', 'GET /sms?phoneNumber=0', 'POST /sms/verify/', 'POST /sms', 'POST /auth']);
budget('survey', '203.0.113.11', ['POST /surveys/answer/public/1', 'POST /surveys/answer/public/1', 'POST /surveys/answer/public/2', 'GET /surveys/answer/public/1']);
budget('participantAuthCode', '203.0.113.12', ['POST /participant-auth/code', 'POST /participant-auth/%63ode', 'POST /participant-auth/code;x', 'POST /participant-auth/code/', 'GET /participant-auth/code']);
budget('signin', '203.0.113.13', ['POST /auth/signin', 'POST /auth/%73ignin', 'POST /auth/signin;x=1', 'POST /auth/signin//', 'POST /auth/signin%3Bx', 'POST /auth']);
add('차단이 끝나면 다시 받는다', [...repeat(3, http('POST /auth/signin', [from('203.0.113.14'), EMPTY])), 1000, http('POST /auth/signin', [from('203.0.113.14'), EMPTY]), 1200, ...repeat(3, http('POST /auth/signin', [from('203.0.113.14'), EMPTY]))]);
const signins = (name, forwarded, extra = []) => add(`IP 판별: ${name}`, forwarded.map((ips) => http('POST /auth/signin', [from(ips), EMPTY, ...extra])));
signins('위조한 X-Forwarded-For', ['10.0.0.1, 203.0.113.20', '10.0.0.2, 203.0.113.20', '10.0.0.3, 203.0.113.20']);
signins('믿는 프록시를 지나온 사용자', ['203.0.113.21, 172.30.140.200', '203.0.113.22, ::ffff:172.30.140.200', '203.0.113.21, 172.30.140.200', '203.0.113.21, 172.30.140.200']);
signins('IPv6 는 /64 로 묶는다', ['2001:db8::1', '2001:db8::2', '2001:db8:0:0:9::3', '2001:db8:0:1::1']);
signins('BFF 토큰', ['203.0.113.30, 198.51.100.7', '203.0.113.31, 198.51.100.7', '203.0.113.30, 198.51.100.7', '203.0.113.30, 198.51.100.7'], [BFF]);
signins('틀린 BFF 토큰', ['203.0.113.32, 198.51.100.8', '203.0.113.33, 198.51.100.8', '203.0.113.34, 198.51.100.8'], [`${BFF}x`]);
signins('BFF 가 보낸 IPv4-mapped IPv6', ['::ffff:1.1.1.1, 198.51.100.9', '::ffff:2.2.2.2, 198.51.100.9', '::ffff:3.3.3.3, 198.51.100.9'], [BFF]);
add('여러 줄로 온 X-Forwarded-For', repeat(3, http('POST /auth/signin', ['X-Forwarded-For: 10.0.0.1', from('203.0.113.40'), EMPTY])), LINES);

// API 문서(Basic 인증)
const PAGES = ['/docs', '/docs/', '/docs/config.json', '/docs/swagger-initializer.js', '/docs/assets/swagger-ui.css', '/docs/assets/swagger-ui-bundle.js', '/docs/assets/swagger-ui-standalone-preset.js', '/docs/assets/favicon-16x16.png', '/docs/assets/favicon-32x32.png'];
for (const page of [...PAGES, '/attendance/v3/api-docs']) {
  one(`GET ${page}`);
  one(`GET ${page}`, [DOCS]);
}
one('HEAD /docs', [DOCS]);
for (const [name, header] of Object.entries({ '틀린 비밀번호': basic('docs-reader', 'wrong-password-1'), '틀린 이름': basic('x', 'correct-horse-battery'), JWT: bearer(), '콜론 없음': 'Authorization: Basic YWJj', 소문자: DOCS.replace('Basic', 'basic') })) {
  add(`문서: ${name}`, http('GET /docs', [header]));
  add(`서비스 문서: ${name}`, http('GET /attendance/v3/api-docs', [header]));
}
one('GET /docs/nothing', [DOCS]);
one('GET /docs/assets/package.json', [DOCS], undefined, 'NestJS 는 인증을 두 번 검사하면서 자격 증명을 잃어 401 이고 로그인 창을 다시 띄운다. Go 는 404 다');
one('GET /attendance/entries', [DOCS]);
one('POST /docs', [DOCS, EMPTY]);
one('POST /docs', [bearer(), EMPTY]);
add('문서가 읽는 /sms/v3/api-docs 는 문자 한도를 쓰지 않는다', [...repeat(4, http('GET /sms/v3/api-docs', [from('203.0.113.50'), DOCS])), http('POST /sms', [from('203.0.113.50'), EMPTY])]);

// CORS 와 제한을 설정하지 않고 문서를 인증 없이 연 설정
profile = 'open';
for (const page of [...PAGES, '/attendance/v3/api-docs', '/docs/nothing?x=1', '/docs/assets/..%2Fpackage.json', '/docs/assets/swagger-ui-bundle.js.map']) one(`GET ${page}`);
one('POST /docs', [EMPTY]);
one('GET /attendance/v3/api-docs/other');
one('POST /application/public', [FOREIGN, EMPTY]);
one('GET /application/public', [FOREIGN, stub({ headers: { 'Access-Control-Allow-Origin': '*' } })]);
one('OPTIONS /application/public', [FRONT, PREFLIGHT, EMPTY]);
one('GET /docs', [bearer()]);

// ---- 보내고 비교하기 ----

/** 원문을 보내고 연결이 닫힐 때까지 읽는다. */
function send(port, raw) {
  return new Promise((resolve) => {
    const chunks = [];
    const socket = net.connect(port, '127.0.0.1', () => socket.write(raw));
    socket.setTimeout(5000, () => socket.destroy());
    socket.on('data', (chunk) => chunks.push(chunk));
    socket.on('error', () => {});
    socket.on('close', () => resolve(parse(Buffer.concat(chunks))));
  });
}

function parse(bytes) {
  const end = bytes.indexOf('\r\n\r\n');
  if (end < 0) return { status: 0, headers: {}, body: bytes.toString() };
  const [line, ...lines] = bytes.subarray(0, end).toString('latin1').split('\r\n');
  const headers = {};
  for (const header of lines) {
    const at = header.indexOf(':');
    (headers[header.slice(0, at).toLowerCase()] ??= []).push(header.slice(at + 1).trim());
  }
  let body = bytes.subarray(end + 4);
  if (headers['transfer-encoding']) {
    const parts = [];
    for (let at = 0; ; ) {
      const eol = body.indexOf('\r\n', at);
      const size = parseInt(body.subarray(at, eol).toString(), 16);
      if (!size) break;
      parts.push(body.subarray(eol + 2, eol + 2 + size));
      at = eol + 4 + size;
    }
    body = Buffer.concat(parts);
  }
  return { status: Number(line.split(' ')[1]), headers, body: body.toString('latin1') };
}

// 값이 요청마다 다르거나, 서버가 응답을 끊어 보내는 방식이라 뜻이 같은 헤더.
const IGNORED = ['date', 'connection', 'keep-alive', 'content-length', 'transfer-encoding'];
// Express 가 붙이는 이름표와 캐시 값. Go 는 X-Powered-By 를 붙이지 않고 ETag 를 다르게 계산한다.
const EXPRESS = ['x-powered-by', 'etag', 'last-modified', 'accept-ranges'];

function normalize({ status, headers, body }) {
  const shown = Object.fromEntries(Object.entries(headers).filter(([name]) => ![...IGNORED, ...EXPRESS].includes(name)).sort());
  if (shown['x-trace-id']) shown['x-trace-id'] = [/^[0-9a-f]{32}$/.test(shown['x-trace-id'][0]) ? '추적 번호' : shown['x-trace-id'][0]];
  let received;
  try {
    received = JSON.parse(Buffer.from(body, 'latin1').toString());
  } catch { /* 서비스가 받은 요청이 아니다 */ }
  if (!received?.url) return { status, headers: shown, body: body.length > 300 ? crypto.hash('sha256', body) : body };
  const seen = [];
  for (let i = 0; i < received.headers.length; i += 2) {
    const name = received.headers[i].toLowerCase();
    // 본문이 없다는 뜻이라 있어도 없어도 같다. NestJS 는 GET, DELETE, OPTIONS 에도 더하고 Go 는 지운다.
    if (name === 'connection' || (name === 'content-length' && received.headers[i + 1] === '0')) continue;
    seen.push(`${name}: ${name === 'traceparent' ? received.headers[i + 1].replace(/[0-9a-f]{32}-[0-9a-f]{16}/, '추적 번호') : received.headers[i + 1]}`);
  }
  return { status, headers: shown, received: { ...received, headers: seen.sort() } };
}

/** 두 값이 다른 곳만 "경로: NestJS → Go" 로 적는다. */
function diff(nest, go, at = '') {
  if (JSON.stringify(nest) === JSON.stringify(go)) return [];
  if (nest && go && typeof nest === 'object' && typeof go === 'object' && !Array.isArray(nest)) {
    return [...new Set([...Object.keys(nest), ...Object.keys(go)])].flatMap((key) => diff(nest[key], go[key], `${at}.${key}`));
  }
  // 남은 시간은 두 요청 사이에 초가 바뀌면 1 이 다를 수 있다.
  if (/retry-after|reset/.test(at) && nest && go && Math.abs(nest[0] - go[0]) <= 1) return [];
  const only = (a, b) => (Array.isArray(a) && Array.isArray(b) ? a.filter((x) => !b.includes(x)) : a);
  return [`${at.slice(1)}: ${JSON.stringify(only(nest, go))} → ${JSON.stringify(only(go, nest))}`];
}

let users = 0;
const withUser = (raw, ip) => (/^x-forwarded-for:/im.test(raw) ? raw : raw.replace('\r\n', `\r\nX-Forwarded-For: ${ip}\r\n`));

async function play(port, steps, ip) {
  const answers = [];
  for (const step of steps) {
    if (typeof step === 'number') await sleep(step);
    else answers.push(normalize(await send(port, withUser(step, ip))));
  }
  return answers;
}

async function main() {
  const intended = [];
  const problems = [];
  let same = 0;
  let requests = 0;
  for (const [name, list] of Object.entries(cases)) {
    await compose({ PROFILE: name }, 'up', '-d', '--force-recreate', 'stubs', 'nest', 'go');
    for (const [gateway, port] of Object.entries(PORTS)) {
      for (let i = 0; (await send(port, http('GET /health', [from('192.0.2.1')]))).status !== 200; i++) {
        if (i > 60) throw new Error(`${gateway} did not start`);
        await sleep(500);
      }
    }
    await Promise.all(list.map(async ({ name: title, steps, differs }) => {
      const ip = `198.18.${users >> 8}.${users++ & 255}`;
      const [nest, go] = await Promise.all([play(PORTS.nest, steps, ip), play(PORTS.go, steps, ip)]);
      requests += nest.length;
      if (process.argv.includes('--verbose')) console.log(`[${name}] ${title}: ${nest.map(({ status }) => status).join(' ')}`);
      const found = [...new Set(nest.flatMap((answer, i) => diff(answer, go[i]).map((text) => (nest.length > 1 ? `#${i + 1} ${text}` : text))))];
      if (nest.some((answer) => answer.status === 0) && !differs) found.push('NestJS 가 답하지 않았다');
      if (found.length && differs) intended.push([title, differs, found]);
      else if (found.length) problems.push(`이유 없는 차이: [${name}] ${title}\n    ${found.join('\n    ')}`);
      else if (differs) problems.push(`차이가 사라졌다. 이유를 지운다: [${name}] ${title}`);
      else same++;
    }));
  }
  console.log(`시험 ${same + intended.length + problems.length}개, 게이트웨이마다 요청 ${requests}개: 같음 ${same}개, 의도한 차이 ${intended.length}개, 확인할 것 ${problems.length}개\n`);
  console.log('| 의도한 차이 | 이유 |\n|---|---|');
  for (const [title, reason, found] of intended.sort()) {
    console.log(`| ${title.replaceAll('|', '\\|')} | ${reason} |`);
    if (process.argv.includes('--verbose')) console.log(`    ${found.join('\n    ').replace(/Bearer [\w.-]+/g, 'Bearer …')}`);
  }
  if (problems.length) throw new Error(`\n${problems.sort().join('\n').replace(/Bearer [\w.-]+/g, 'Bearer …')}`);
}

main().then(
  () => compose({}, '--profile', 'run', 'down'),
  (err) => {
    console.error(err.stderr || err.message);
    process.exitCode = 1;
  },
);
