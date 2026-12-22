import { trace } from '@opentelemetry/api';
import { startTracing } from './start-tracing';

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
