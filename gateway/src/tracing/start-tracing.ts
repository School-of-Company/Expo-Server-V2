import { type Context, context, propagation, trace } from '@opentelemetry/api';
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
import type { TracingEnv } from '../bootstrap/env';

/** The gateway is the edge: a client's `traceparent` must not pick the trace, so nothing is extracted. */
class EdgePropagator extends W3CTraceContextPropagator {
  extract(carrierContext: Context): Context {
    return carrierContext;
  }
}

/**
 * Starts span export (OTLP/HTTP) when an endpoint is set. Call it before the app is imported: the
 * instrumentation patches http and express when they load. Returns undefined when export is off.
 *
 * shortcut: spans still in the batch (up to 5s) are lost on shutdown; flush the provider in a
 * shutdown hook if that gap matters.
 */
export function startTracing(
  env: TracingEnv,
  serviceName: string,
): TracerProvider | undefined {
  if (env.endpoint === undefined) {
    return undefined;
  }
  const provider = new TracerProvider({
    resource: resourceFromAttributes({ 'service.name': serviceName }),
    sampler: new ParentBasedSampler({
      root: new TraceIdRatioBasedSampler(env.samplingProbability),
    }),
    spanProcessors: [
      new BatchSpanProcessor({
        exporter: new OTLPTraceExporter({ url: env.endpoint }),
      }),
    ],
  });
  context.setGlobalContextManager(
    new AsyncLocalStorageContextManager().enable(),
  );
  propagation.setGlobalPropagator(new EdgePropagator());
  trace.setGlobalTracerProvider(provider);
  registerInstrumentations({
    instrumentations: [
      new HttpInstrumentation({
        // Prometheus scrapes and health checks would bury the real requests.
        ignoreIncomingRequestHook: ({ url }) =>
          url === '/metrics' || url === '/health',
        // Outside a request there is no logged trace to join, so no root span is started.
        requireParentforOutgoingSpans: true,
      }),
      // Only names the server span by its route; a span per express layer is noise.
      new ExpressInstrumentation({
        ignoreLayersType: Object.values(ExpressLayerType),
      }),
    ],
  });
  return provider;
}
