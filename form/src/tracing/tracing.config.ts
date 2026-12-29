import type { EnvReader } from '../metrics/metrics.config.js';

export type TracingConfig = {
  /** OTLP/HTTP traces URL(`http://<alloy-host>:4318/v1/traces`). 없으면 span을 내보내지 않는다. */
  endpoint?: string;
  /** 새 trace 중 내보낼 비율(0~1). 호출한 쪽의 sampled 플래그는 그대로 따른다. */
  samplingProbability: number;
};

/** span 내보내기 설정. 빈 값은 설정하지 않은 것으로 본다(새 필수 env 없음). 잘못된 값은 기동 때 거부한다. */
export function readTracingConfig(env: EnvReader): TracingConfig {
  const endpoint = env('OTLP_TRACING_ENDPOINT')?.trim() ?? '';
  if (
    endpoint !== '' &&
    !/^https?:$/u.test(URL.parse(endpoint)?.protocol ?? '')
  ) {
    throw new Error('Invalid OTLP_TRACING_ENDPOINT: must be an http(s) URL');
  }

  const raw = env('TRACING_SAMPLING_PROBABILITY')?.trim() ?? '';
  const samplingProbability = raw === '' ? 1 : Number(raw);
  if (
    Number.isNaN(samplingProbability) ||
    samplingProbability < 0 ||
    samplingProbability > 1
  ) {
    throw new Error(
      `Invalid TRACING_SAMPLING_PROBABILITY: ${raw} (must be 0 to 1)`,
    );
  }

  return {
    endpoint: endpoint === '' ? undefined : endpoint,
    samplingProbability,
  };
}
