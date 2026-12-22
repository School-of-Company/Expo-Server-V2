import { SpanKind, trace } from '@opentelemetry/api';
import {
  InMemorySpanExporter,
  SimpleSpanProcessor,
  TracerProvider,
} from '@opentelemetry/sdk-trace';
import { dropQueryString, startTracing } from './start-tracing';

describe('startTracing', () => {
  it('starts no SDK without an endpoint, so no span is recorded', () => {
    expect(
      startTracing({ samplingProbability: 1 }, 'expo-gateway'),
    ).toBeUndefined();
    expect(trace.getTracer('test').startSpan('request').isRecording()).toBe(
      false,
    );
  });
});

describe('dropQueryString', () => {
  it('keeps no query string in the server or the upstream span', async () => {
    const exporter = new InMemorySpanExporter();
    const provider = new TracerProvider({
      spanProcessors: [new SimpleSpanProcessor({ exporter })],
    });
    const tracer = provider.getTracer('test');
    const query = 'phoneNumber=01012345678&token=secret';
    // The attributes the http instrumentation sets for `GET /sms?<query>` and its proxied call.
    const server = tracer.startSpan('GET', {
      kind: SpanKind.SERVER,
      attributes: { 'url.path': '/sms', 'url.query': query },
    });
    const client = tracer.startSpan('GET', {
      kind: SpanKind.CLIENT,
      attributes: { 'url.full': `http://10.0.0.1:8080/sms?${query}` },
    });

    for (const span of [server, client]) {
      dropQueryString(span);
      span.end();
    }
    await provider.forceFlush();

    const exported = exporter.getFinishedSpans().map((span) => span.attributes);
    expect(exported).toEqual([
      { 'url.path': '/sms', 'url.query': '' },
      { 'url.full': 'http://10.0.0.1:8080/sms' },
    ]);
    expect(JSON.stringify(exported)).not.toMatch(
      /phoneNumber|token|01012345678|secret|\?/,
    );
  });
});
