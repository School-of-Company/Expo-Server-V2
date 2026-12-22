import { SpanKind, trace } from '@opentelemetry/api';
import {
  InMemorySpanExporter,
  SimpleSpanProcessor,
  TracerProvider,
} from '@opentelemetry/sdk-trace';
import { dropQueryString, startTracing } from './start-tracing.js';

describe('startTracing', () => {
  it('endpoint가 없으면 SDK를 시작하지 않아 span을 기록하지 않는다', () => {
    expect(
      startTracing({ samplingProbability: 1 }, 'expo-form-server'),
    ).toBeUndefined();
    expect(trace.getTracer('test').startSpan('request').isRecording()).toBe(
      false,
    );
  });
});

describe('dropQueryString', () => {
  it('서버 span과 외부 호출 span 어디에도 쿼리 문자열을 남기지 않는다', async () => {
    const exporter = new InMemorySpanExporter();
    const provider = new TracerProvider({
      spanProcessors: [new SimpleSpanProcessor({ exporter })],
    });
    const tracer = provider.getTracer('test');
    const query = 'phoneNumber=01012345678&token=secret';
    // `GET /forms?<query>` 요청과 외부 호출에 http instrumentation이 붙이는 속성이다.
    const server = tracer.startSpan('GET', {
      kind: SpanKind.SERVER,
      attributes: { 'url.path': '/forms', 'url.query': query },
    });
    const client = tracer.startSpan('GET', {
      kind: SpanKind.CLIENT,
      attributes: { 'url.full': `http://10.0.0.1:8080/users?${query}` },
    });

    for (const span of [server, client]) {
      dropQueryString(span);
      span.end();
    }

    await provider.forceFlush();

    const exported = exporter.getFinishedSpans().map((span) => span.attributes);
    expect(exported).toEqual([
      { 'url.path': '/forms', 'url.query': '' },
      { 'url.full': 'http://10.0.0.1:8080/users' },
    ]);
    expect(JSON.stringify(exported)).not.toMatch(
      /phoneNumber|token|01012345678|secret|\?/u,
    );
  });
});
