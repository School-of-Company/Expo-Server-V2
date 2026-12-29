import { Logger } from '@nestjs/common';
import { AppConfig } from './config/app-config';
import { APP_CONFIG } from './config/app-config.constants';
import { loadTracingConfig } from './config/load-config';
import { EUREKA_APP_NAME } from './eureka/eureka-options.factory';
import { createPino, JsonLogger, readLogEnv } from './logging/json-logger';
import { startTracing } from './tracing/start-tracing';
import { traceContextMiddleware } from './tracing/trace-context.middleware';

// Installed before Nest exists so config loading and fail-fast exits are JSON too.
Logger.overrideLogger(
  new JsonLogger(createPino({ service: EUREKA_APP_NAME, ...readLogEnv() })),
);

async function bootstrap() {
  startTracing(loadTracingConfig(), EUREKA_APP_NAME);
  // tracing을 시작한 뒤에 불러온다. instrumentation은 http·express를 불러올 때 붙는다.
  const { NestFactory } = await import('@nestjs/core');
  const { AppModule } = await import('./app.module');
  const { setupSwagger } = await import('./swagger');

  const app = await NestFactory.create(AppModule);
  try {
    app.enableShutdownHooks();
    app.use(traceContextMiddleware);
    setupSwagger(app);
    await app.listen(app.get<AppConfig>(APP_CONFIG).port);
  } catch (error) {
    await app.close();
    throw error;
  }
}

bootstrap().catch((err: unknown) => {
  new Logger('Bootstrap').fatal(err instanceof Error ? err : String(err));
  process.exit(1);
});
