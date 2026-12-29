import process from 'node:process';
import { Logger } from '@nestjs/common';
import { FORM_EUREKA_APP_NAME } from './eureka/eureka-options.js';
import { createPino, JsonLogger, readLogEnv } from './logging/json-logger.js';
import { startTracing } from './tracing/start-tracing.js';
import { readTracingConfig } from './tracing/tracing.config.js';

// Nest 앱보다 먼저 설치해 메트릭 listener 기동과 실패 종료까지 표준 JSON 한 줄로 남긴다.
Logger.overrideLogger(
  new JsonLogger(
    createPino({ service: FORM_EUREKA_APP_NAME, ...readLogEnv() }),
  ),
);

try {
  startTracing(
    readTracingConfig((key) => process.env[key]),
    FORM_EUREKA_APP_NAME,
  );
  // tracing을 켠 뒤에 앱을 불러온다. instrumentation은 http·express를 불러올 때 붙는다.
  const { bootstrap } = await import('./bootstrap.js');
  await bootstrap();
} catch (error) {
  new Logger('Bootstrap').fatal(error instanceof Error ? error : String(error));
  // 이미 열린 메트릭 listener가 있어도 기동 실패는 종료해야 한다. 오류를 다시 던지면 Node가 평문 스택을 stderr에 남긴다.
  // eslint-disable-next-line unicorn/no-process-exit
  process.exit(1);
}
