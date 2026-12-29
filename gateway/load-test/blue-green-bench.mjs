#!/usr/bin/env node
// Counts failed responses while the gateway is redeployed (#132). Local Docker
// only. It drives the real deploy/deploy.sh; only the image, the state folder
// and the compose project (bench-gw-bg) differ from a real deployment.
//
//   docker compose -f load-test/docker-compose.yml build gateway
//   node load-test/blue-green-bench.mjs [--reps 3]
//   node load-test/blue-green-bench.mjs down
//
// Exits 1 when a deploy, rollback, broken release or repeated switch fails a request, when a
// write reaches the backend twice, or when a slow response makes Nginx leave a healthy gateway.
import { execFile } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import http from 'node:http';
import { createRequire } from 'node:module';
import path from 'node:path';
import { promisify } from 'node:util';

const jwt = createRequire(import.meta.url)('jsonwebtoken');
const exec = promisify(execFile);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const LT = import.meta.dirname;
const DEPLOY = path.join(LT, '..', 'deploy');
const TMP = path.join(LT, '.tmp');
const STATE = path.join(TMP, 'blue-green-state');
const PORT = 13132;
const RATE = 200;
const SWITCHES = 20;
const WRITES = ['POST', 'PUT', 'PATCH', 'DELETE'];
const ADDRESS = { blue: '172.30.132.11', green: '172.30.132.12' };
const repsAt = process.argv.indexOf('--reps');
const REPS = repsAt > 0 ? Number(process.argv[repsAt + 1]) : 3;

const env = {
  ...process.env,
  COMPOSE_PROJECT_NAME: 'bench-gw-bg',
  COMPOSE_FILE: `${DEPLOY}/docker-compose.yml:${LT}/docker-compose.blue-green.yml`,
  STATE_DIR: STATE,
  GATEWAY_ENV_FILE: path.join(TMP, 'blue-green.env'),
  GATEWAY_PORT: String(PORT),
  HEALTH_TIMEOUT: '15',
};
const run = (cmd, args) => exec(cmd, args, { cwd: DEPLOY, env, maxBuffer: 1 << 26 });
const compose = (...args) => run('docker', ['compose', '--env-file', path.join(STATE, 'images.env'), ...args]);
const deploySh = (...args) => run('./deploy.sh', args);
const succeeds = (promise) => promise.then(() => true, () => false);
const active = () => /active: (\w+)/.exec(fs.readFileSync(path.join(STATE, 'upstream.conf'), 'utf8'))[1];

async function buildImage(tag, cmd) {
  const file = path.join(TMP, 'Dockerfile.blue-green');
  fs.writeFileSync(file, `FROM bench-gw-app:local\nCMD ${JSON.stringify(cmd)}\n`);
  await exec('docker', ['build', '-q', '-t', tag, '-f', file, TMP]);
}

function token() {
  const dir = path.join(TMP, 'keys');
  fs.mkdirSync(dir, { recursive: true });
  const privateFile = path.join(dir, 'private.pem');
  if (!fs.existsSync(privateFile)) {
    const { publicKey, privateKey } = crypto.generateKeyPairSync('rsa', { modulusLength: 2048 });
    fs.writeFileSync(path.join(dir, 'public.pem'), publicKey.export({ type: 'spki', format: 'pem' }));
    fs.writeFileSync(privateFile, privateKey.export({ type: 'pkcs8', format: 'pem' }));
  }
  // The gateway rejects tokens that live longer than 15 minutes, so each run signs its own.
  return jwt.sign({ sub: 'load-test-user' }, fs.readFileSync(privateFile), { algorithm: 'RS256', expiresIn: '14m' });
}

const request = (method, name) =>
  fetch(`http://127.0.0.1:${PORT}/svc-a/${name}`, { method, headers: { authorization: `Bearer ${token()}` } });
// How many requests to /silent the backend got so far, and which gateway forwarded this one.
const silentSeen = async () => (await request('GET', 'silent-seen')).json();

function openEvents() {
  const stream = { events: 0, closed: false };
  const req = http.get(
    { host: '127.0.0.1', port: PORT, path: '/svc-a/events', headers: { authorization: `Bearer ${token()}` } },
    (res) => {
      res.on('data', () => stream.events++);
      res.on('close', () => (stream.closed = true));
    },
  );
  req.on('error', () => (stream.closed = true));
  stream.end = () => req.destroy();
  return stream;
}

// The stubs start in any order, so wait until a request reaches the backend.
async function waitForBackend() {
  for (let i = 0; i < 60; i++) {
    const res = await request('GET', 'ready').catch(() => undefined);
    if (res?.status === 200) return;
    await sleep(1000);
  }
  throw new Error('the stub backend never answered through the gateway');
}

// The gateway answers 504 itself when a backend stays silent for 60 s. If Nginx gave up first, it
// would take the gateway for dead and send every request to the standby for 10 s.
async function checkSilentBackend() {
  const { silentRequests } = await silentSeen();
  const pending = ['GET', ...WRITES].map((method) => request(method, 'silent'));
  await Promise.race(pending);
  if ((await silentSeen()).gateway !== ADDRESS[active()]) throw new Error('a slow response made Nginx leave a healthy gateway');
  for (const res of await Promise.all(pending)) {
    if (res.status !== 504 || res.headers.get('content-type') !== 'application/json') throw new Error(`the 504 did not come from the gateway: ${res.status}`);
  }
  if ((await silentSeen()).silentRequests !== silentRequests + pending.length) throw new Error('a slow request reached the backend twice');
}

// Runs `action` 4 s into a steady load and returns the responses k6 counted.
async function underLoad(name, target, seconds, action) {
  const load = compose(
    'run', '--rm', '-T', '--no-deps', 'k6', 'run', '--quiet', '/scripts/connect-failure.js',
    '-e', `TARGET_URL=${target}`, '-e', `TOKEN=${token()}`, '-e', `RATE=${RATE}`,
    '-e', `DURATION_S=${seconds}`, '-e', 'WRITE_EVERY=5', '-e', `OUT=${name}`,
  );
  await sleep(4000);
  const started = Date.now();
  await Promise.all([action(), load]);
  const summary = JSON.parse(fs.readFileSync(path.join(LT, 'results', `${name}.json`), 'utf8'));
  const total = Object.values(summary.statusCounts).reduce((a, b) => a + b, 0);
  const failed = total - summary.statusCounts[200];
  const result = { name, total, failed, dropped: summary.droppedIterations, ...summary.statusCounts, seconds: Math.round((Date.now() - started) / 1000) };
  console.log(JSON.stringify(result));
  return result;
}

const NGINX = 'http://nginx';
const scenarios = {
  // Baseline: one gateway, no Nginx, restarted in place. Production runs PM2, which kills
  // the process 1.6 s after the stop signal; -t 2 is the closest docker allows.
  restart: () => underLoad('bg-restart', 'http://172.30.132.11:3000', 15, () => compose('restart', '-t', '2', 'blue')),
  // A deploy to a healthy version, then a rollback, with one open SSE connection. From the second
  // rep on it follows `kill`: Nginx then still sends traffic to the standby when the deploy starts.
  deploy: async () => {
    const stream = openEvents();
    const result = await underLoad('bg-deploy', NGINX, 35, async () => {
      await deploySh('deploy', 'bench-gw-bg:good');
      await deploySh('rollback');
    });
    if (stream.closed || stream.events < 30) throw new Error(`SSE connection was cut: ${JSON.stringify(stream)}`);
    stream.end();
    return result;
  },
  broken: () =>
    underLoad('bg-broken', NGINX, 35, async () => {
      const before = active();
      if ((await succeeds(deploySh('deploy', 'bench-gw-bg:broken'))) || active() !== before) throw new Error('a broken release was accepted');
    }),
  switches: () =>
    underLoad('bg-switches', NGINX, 40, async () => {
      for (let i = 0; i < SWITCHES; i++) await deploySh('rollback');
    }),
  // Writes that are in flight when the gateway dies are not sent again, so a few failures are expected.
  kill: async () => {
    const color = active();
    const { silentRequests } = await silentSeen();
    const result = await underLoad('bg-kill', NGINX, 15, async () => {
      for (const method of WRITES) request(method, 'silent').catch(() => {});
      await sleep(500);
      await compose('kill', '-s', 'KILL', color);
    });
    if ((await silentSeen()).silentRequests !== silentRequests + WRITES.length) throw new Error('a write reached the backend twice');
    await compose('up', '-d', '--no-deps', color);
    await sleep(5000);
    return result;
  },
};

async function main() {
  if (process.argv[2] === 'down') {
    await compose('--profile', 'run', 'down');
    fs.rmSync(STATE, { recursive: true, force: true });
    return;
  }
  token();
  fs.mkdirSync(STATE, { recursive: true });
  fs.mkdirSync(path.join(LT, 'results'), { recursive: true });
  fs.chmodSync(path.join(LT, 'results'), 0o777);
  fs.writeFileSync(env.GATEWAY_ENV_FILE, 'CONFIG_SERVER_URL=http://config:8888\nPROFILE=loadtest\n');
  await buildImage('bench-gw-bg:good', ['node', 'dist/main']);
  await buildImage('bench-gw-bg:broken', ['node', '-e', 'process.exit(1)']);
  if (!fs.existsSync(path.join(STATE, 'images.env'))) {
    // A first deploy that fails must not block the next one.
    if (await succeeds(deploySh('deploy', 'bench-gw-bg:missing'))) throw new Error('a missing image was deployed');
    await deploySh('deploy', 'bench-gw-bg:good');
  }
  await waitForBackend();
  await checkSilentBackend();

  const failures = {};
  for (let rep = 1; rep <= REPS; rep++) {
    for (const [name, scenario] of Object.entries(scenarios)) (failures[name] ??= []).push((await scenario()).failed);
  }
  console.log('\n| 시험 | 실패 응답 |\n|---|---|');
  for (const [name, counts] of Object.entries(failures)) console.log(`| ${name} | ${counts.join(' / ')} |`);
  const mustBeZero = ['deploy', 'broken', 'switches'].flatMap((name) => failures[name]);
  if (mustBeZero.some((n) => n > 0)) throw new Error('requests failed during a switch');
}

main().catch((err) => {
  console.error(err.stderr || err);
  process.exit(1);
});
