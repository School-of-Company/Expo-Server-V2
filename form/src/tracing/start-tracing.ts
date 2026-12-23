import { Logger } from '@nestjs/common';
import {
  context,
  diag,
  DiagLogLevel,
  propagation,
  type Span,
  trace,
} from '@opentelemetry/api';
import { AsyncLocalStorageContextManager } from '@opentelemetry/context-async-hooks';
import { W3CTraceContextPropagator } from '@opentelemetry/core';
import { OTLPTraceExporter } from '@opentelemetry/exporter-trace-otlp-http';
import { registerInstrumentations } from '@opentelemetry/instrumentation';
import {
  ExpressInstrumentation,
  ExpressLayerType,
} from '@opentelemetry/instrumentation-express';
import { HttpInstrumentation } from '@opentelemetry/instrumentation-http';
import { resourceFromAttributes } from '@opentelemetry/resources';
import {
  BatchSpanProcessor,
  ParentBasedSampler,
  type ReadableSpan,
  TraceIdRatioBasedSampler,
  TracerProvider,
} from '@opentelemetry/sdk-trace';
import type { TracingConfig } from './tracing.config.js';

/**
 * 쿼리 문자열에는 전화번호·토큰이 실릴 수 있어 span에 남기지 않는다. 서버 span의 `url.query`는 비우고 클라이언트
 * span의 `url.full`은 `?` 앞까지만 남긴다. `redactedQueryParams`는 목록 방식이라 새 파라미터를 놓친다.
 */
export function dropQueryString(span: Span): void {
  if (!span.isRecording()) {
    return;
  }

  // hook은 API 타입으로 받지만 실제로는 SDK span(ReadableSpan)이다.
  const { attributes } = span as unknown as ReadableSpan;
  const fullUrl = attributes['url.full'];
  if (typeof fullUrl === 'string') {
    span.setAttribute('url.full', fullUrl.split('?', 1)[0]);
  }

  if (attributes['url.query'] !== undefined) {
    span.setAttribute('url.query', '');
  }
}

/**
 * endpoint가 있으면 span을 OTLP/HTTP로 내보낸다. instrumentation은 http·express를 불러올 때 붙으므로 앱 모듈을
 * 불러오기 전에 부른다. 꺼져 있으면 아무것도 등록하지 않고 undefined를 돌려준다.
 *
 * shortcut: 종료 때 배치에 남은 span(최대 5초 분량)은 버려진다. 빠지는 구간이 문제가 되면 종료 훅에서 provider를 flush한다.
 */
export function startTracing(
  config: TracingConfig,
  serviceName: string,
): TracerProvider | undefined {
  if (config.endpoint === undefined) {
    return undefined;
  }

  // 연결하지 않으면 수집기가 죽어 있어도 전송 실패가 로그에 남지 않는다.
  const log = new Logger('OpenTelemetry');
  diag.setLogger(
    {
      error(message, ...args) {
        log.error(message, ...args);
      },
      warn(message, ...args) {
        log.warn(message, ...args);
      },
      info(message, ...args) {
        log.log(message, ...args);
      },
      debug(message, ...args) {
        log.debug(message, ...args);
      },
      verbose(message, ...args) {
        log.verbose(message, ...args);
      },
    },
    DiagLogLevel.WARN,
  );
  const provider = new TracerProvider({
    resource: resourceFromAttributes({ 'service.name': serviceName }),
    sampler: new ParentBasedSampler({
      root: new TraceIdRatioBasedSampler(config.samplingProbability),
    }),
    spanProcessors: [
      new BatchSpanProcessor({
        exporter: new OTLPTraceExporter({ url: config.endpoint }),
      }),
    ],
  });
  context.setGlobalContextManager(
    new AsyncLocalStorageContextManager().enable(),
  );
  propagation.setGlobalPropagator(new W3CTraceContextPropagator());
  trace.setGlobalTracerProvider(provider);
  registerInstrumentations({
    instrumentations: [
      new HttpInstrumentation({
        // Prometheus 수집과 헬스 체크가 실제 요청을 덮지 않게 한다.
        ignoreIncomingRequestHook: ({ url }) =>
          url === '/metrics' || url === '/health',
        // 요청 밖(컨슈머·릴레이)에는 로그에 남는 trace가 없으므로 새 root span을 만들지 않는다.
        requireParentforOutgoingSpans: true,
        requestHook: dropQueryString,
      }),
      // 서버 span 이름에 라우트를 붙이는 데만 쓴다. express layer마다 span을 만들면 잡음이다.
      new ExpressInstrumentation({
        ignoreLayersType: Object.values(ExpressLayerType),
      }),
    ],
  });
  return provider;
}
