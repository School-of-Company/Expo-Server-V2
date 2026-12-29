import { Logger } from '@nestjs/common';
import { readLogEnv, readTracingEnv } from './bootstrap/env';
import { GATEWAY_EUREKA_APP_NAME } from './eureka/eureka-options.factory';
import { createPino, defaultLogDir, JsonLogger } from './logging/json-logger';
import { startTracing } from './tracing/start-tracing';

Logger.overrideLogger(
  new JsonLogger(
    createPino({
      service: GATEWAY_EUREKA_APP_NAME,
      ...readLogEnv(defaultLogDir()),
    }),
  ),
);

async function main(): Promise<void> {
  startTracing(readTracingEnv(), GATEWAY_EUREKA_APP_NAME);
  // Loaded only after tracing starts: the instrumentation patches http and express as they load.
  const { runBootstrap } = await import('./bootstrap/run');
  await runBootstrap();
}

main().catch((err: unknown) => {
  new Logger('Bootstrap').fatal(err instanceof Error ? err : String(err));
  process.exit(1);
});
