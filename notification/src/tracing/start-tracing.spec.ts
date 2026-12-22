import { trace } from '@opentelemetry/api';
import { startTracing } from './start-tracing';

describe('startTracing', () => {
  it('endpoint가 없으면 SDK를 시작하지 않아 span을 기록하지 않는다', () => {
    expect(
      startTracing({ samplingProbability: 1 }, 'expo-notification-server'),
    ).toBeUndefined();
    expect(trace.getTracer('test').startSpan('request').isRecording()).toBe(
      false,
    );
  });
});
