import { context, propagation, trace } from '@opentelemetry/api';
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
  TraceIdRatioBasedSampler,
  TracerProvider,
} from '@opentelemetry/sdk-trace';
import type { TracingConfig } from './tracing.config.js';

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
      }),
      // 서버 span 이름에 라우트를 붙이는 데만 쓴다. express layer마다 span을 만들면 잡음이다.
      new ExpressInstrumentation({
        ignoreLayersType: Object.values(ExpressLayerType),
      }),
    ],
  });
  return provider;
}
