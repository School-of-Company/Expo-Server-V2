#!/usr/bin/env node
// NestJS 와 Go 게이트웨이의 처리량, 응답 시간, 메모리를 같은 조건으로 잰다(#140). 로컬 Docker 전용이다.
//
//   docker compose -f load-test/docker-compose.compare.yml build nest go
//   node load-test/compare-bench.mjs [--reps 3]          게이트웨이에 4코어를 준다
//   GATEWAY_CPUSET=1 node load-test/compare-bench.mjs    1코어를 준다
//   node load-test/compare-bench.mjs down
import { execFile } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { promisify } from 'node:util';

const exec = promisify(execFile);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const LT = import.meta.dirname;
const compose = (...args) => exec('docker', ['compose', '-f', path.join(LT, 'docker-compose.compare.yml'), ...args], { maxBuffer: 1 << 26 });
const METRICS = { nest: 'http://127.0.0.1:19464/metrics', go: 'http://127.0.0.1:19465/metrics' };
const repsAt = process.argv.indexOf('--reps');
const REPS = repsAt > 0 ? Number(process.argv[repsAt + 1]) : 3;
const RATE = 1000;

function token() {
  const dir = path.join(LT, '.tmp', 'keys');
  fs.mkdirSync(dir, { recursive: true });
  const privateFile = path.join(dir, 'private.pem');
  if (!fs.existsSync(privateFile)) {
    const { publicKey, privateKey } = crypto.generateKeyPairSync('rsa', { modulusLength: 2048 });
    fs.writeFileSync(path.join(dir, 'public.pem'), publicKey.export({ type: 'spki', format: 'pem' }));
    fs.writeFileSync(privateFile, privateKey.export({ type: 'pkcs8', format: 'pem' }));
  }
  // 게이트웨이는 15분보다 오래 쓰는 토큰을 거부하므로 측정마다 새로 만든다.
  const now = Math.floor(Date.now() / 1000);
  const part = (value) => Buffer.from(JSON.stringify(value)).toString('base64url');
  const input = `${part({ alg: 'RS256', typ: 'JWT' })}.${part({ sub: 'load-test-user', iat: now, exp: now + 840 })}`;
  return `${input}.${crypto.sign('sha256', Buffer.from(input), fs.readFileSync(privateFile)).toString('base64url')}`;
}

async function processMetrics(gateway) {
  const text = await (await fetch(METRICS[gateway])).text();
  const value = (name) => Number(new RegExp(`^${name}(?:\\{[^}]*\\})? (\\S+)`, 'm').exec(text)[1]);
  return { memoryMb: value('process_resident_memory_bytes') / 2 ** 20, cpuSeconds: value('process_cpu_seconds_total') };
}

async function measure(gateway, name, rate, seconds = 5) {
  const out = `compare-${gateway}-${name}`;
  let running = true;
  const before = await processMetrics(gateway);
  let memoryMb = before.memoryMb;
  const load = compose('run', '--rm', '-T', '--no-deps', 'k6', 'run', '--quiet', '/scripts/compare.js',
    '-e', `TARGET_URL=http://${gateway}:3000/svc-a/item/1`, '-e', `TOKEN=${token()}`,
    '-e', `RATE=${rate}`, '-e', `DURATION_S=${seconds}`, '-e', `OUT=${out}`).finally(() => (running = false));
  while (running) {
    await Promise.race([sleep(1000), load]);
    memoryMb = Math.max(memoryMb, (await processMetrics(gateway)).memoryMb);
  }
  await load;
  const result = { gateway, name, ...JSON.parse(fs.readFileSync(path.join(LT, 'results', `${out}.json`), 'utf8')), memoryMb };
  console.log(JSON.stringify(result));
  return result;
}

const median = (values) => values.toSorted((a, b) => a - b)[values.length >> 1];

async function main() {
  if (process.argv[2] === 'down') return void (await compose('--profile', 'run', 'down'));
  token();
  fs.mkdirSync(path.join(LT, 'results'), { recursive: true });
  fs.chmodSync(path.join(LT, 'results'), 0o777);
  await compose('up', '-d', '--force-recreate', 'stubs', 'backend', 'nest', 'go');
  for (const gateway of ['nest', 'go']) {
    for (let i = 0; !(await processMetrics(gateway).catch(() => undefined)); i++) {
      if (i > 60) throw new Error(`${gateway} did not start`);
      await sleep(1000);
    }
  }
  await sleep(5000);
  const idle = { nest: (await processMetrics('nest')).memoryMb, go: (await processMetrics('go')).memoryMb };
  console.log(JSON.stringify({ idle }));

  // V8 은 자주 도는 코드를 최적화한 뒤에 제 속도가 난다. 예열하지 않으면 NestJS 만 느리게 나온다.
  for (const gateway of ['nest', 'go']) await measure(gateway, 'warmup', 0, 10);
  const runs = [];
  for (let rep = 0; rep < REPS; rep++) {
    // 순서의 영향을 줄이려고 회차마다 먼저 재는 쪽을 바꾼다.
    for (const gateway of rep % 2 ? ['go', 'nest'] : ['nest', 'go']) {
      runs.push(await measure(gateway, 'max', 0));
      runs.push(await measure(gateway, 'rate', RATE));
    }
  }
  const stat = (gateway, name, key) => median(runs.filter((r) => r.gateway === gateway && r.name === name).map((r) => r[key]));
  const row = (label, name, key, digits = 0) => {
    const [nest, go] = [stat('nest', name, key), stat('go', name, key)];
    console.log(`| ${label} | ${nest.toFixed(digits)} | ${go.toFixed(digits)} | ${(Math.max(nest, go) / Math.min(nest, go)).toFixed(1)}배 |`);
  };
  console.log(`\n${REPS}회의 중앙값\n\n| 항목 | NestJS | Go | 차이 |\n|---|---|---|---|`);
  row('최대 처리량 (req/s)', 'max', 'rps');
  row(`p95, 초당 ${RATE}건 (ms)`, 'rate', 'p95', 2);
  row(`p99, 초당 ${RATE}건 (ms)`, 'rate', 'p99', 2);
  row('메모리 최댓값, 최대 부하 (MB)', 'max', 'memoryMb');
  console.log(`| 유휴 메모리 (MB) | ${idle.nest.toFixed(0)} | ${idle.go.toFixed(0)} | ${(idle.nest / idle.go).toFixed(1)}배 |`);
  if (runs.some((r) => r.failures > 0)) throw new Error('some requests did not get 200');
}

main().catch((err) => {
  console.error(err.stderr || err);
  process.exit(1);
});
