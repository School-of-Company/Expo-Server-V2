import { readTracingConfig } from './tracing.config.js';

const envOf = (entries: Array<[string, string]>) => {
  const env = new Map(entries);
  return (key: string) => env.get(key);
};

describe('readTracingConfig', () => {
  it('설정이 없거나 비어 있으면 내보내지 않고 새 trace를 모두 샘플링한다', () => {
    const off = { endpoint: undefined, samplingProbability: 1 };

    expect(readTracingConfig(envOf([]))).toEqual(off);
    expect(
      readTracingConfig(
        envOf([
          ['OTLP_TRACING_ENDPOINT', ' '],
          ['TRACING_SAMPLING_PROBABILITY', ''],
        ]),
      ),
    ).toEqual(off);
  });

  it('endpoint와 샘플링 비율을 읽는다', () => {
    expect(
      readTracingConfig(
        envOf([
          ['OTLP_TRACING_ENDPOINT', ' http://alloy:4318/v1/traces '],
          ['TRACING_SAMPLING_PROBABILITY', '0.25'],
        ]),
      ),
    ).toEqual({
      endpoint: 'http://alloy:4318/v1/traces',
      samplingProbability: 0.25,
    });
  });

  it.each(['alloy:4318', 'not a url', 'ftp://alloy/v1/traces'])(
    'http(s) URL이 아닌 endpoint(%s)는 기동 때 거부한다',
    (value) => {
      expect(() =>
        readTracingConfig(envOf([['OTLP_TRACING_ENDPOINT', value]])),
      ).toThrow(/OTLP_TRACING_ENDPOINT/u);
    },
  );

  it.each(['-0.1', '1.5', 'half'])(
    '0~1 밖의 샘플링 비율(%s)은 기동 때 거부한다',
    (value) => {
      expect(() =>
        readTracingConfig(envOf([['TRACING_SAMPLING_PROBABILITY', value]])),
      ).toThrow(/TRACING_SAMPLING_PROBABILITY/u);
    },
  );
});
