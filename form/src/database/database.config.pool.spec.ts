/* eslint-disable @typescript-eslint/naming-convention -- `pg` 풀 설정 이름과 환경변수 이름은 외부 계약이다. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { readPoolSettings } from './database.config.js';

const reader = (entries: Array<[string, string]>) => {
  const env = new Map(entries);
  return (key: string) => env.get(key);
};

describe('readPoolSettings', () => {
  it.each(['', '  '])(
    '값이 없거나 비어 있으면(%j) 타임아웃 기본값을 쓰고 풀 크기는 정하지 않는다',
    (blank) => {
      const defaults = {
        connectionTimeoutMillis: 5000,
        statement_timeout: 15_000,
        idle_in_transaction_session_timeout: 60_000,
      };
      expect(readPoolSettings(reader([]))).toEqual(defaults);
      expect(readPoolSettings(() => blank)).toEqual(defaults);
    },
  );

  it('환경변수를 pg 풀 설정 이름으로 바꿔 읽는다', () => {
    expect(
      readPoolSettings(
        reader([
          ['DB_POOL_MAX', '20'],
          ['DB_CONNECTION_TIMEOUT_MS', '5000'],
          ['DB_STATEMENT_TIMEOUT_MS', '30000'],
          ['DB_IDLE_IN_TRANSACTION_TIMEOUT_MS', '120000'],
        ]),
      ),
    ).toEqual({
      max: 20,
      connectionTimeoutMillis: 5000,
      statement_timeout: 30_000,
      idle_in_transaction_session_timeout: 120_000,
    });
  });

  it.each(
    [
      'DB_POOL_MAX',
      'DB_CONNECTION_TIMEOUT_MS',
      'DB_STATEMENT_TIMEOUT_MS',
      'DB_IDLE_IN_TRANSACTION_TIMEOUT_MS',
    ].flatMap((key) =>
      ['0', '-1', '1.5', 'abc', '10s'].map((value) => [key, value] as const),
    ),
  )('잘못된 값(%s=%s)은 조용히 무시하지 않고 거부한다', (key, value) => {
    expect(() => readPoolSettings(reader([[key, value]]))).toThrow(key);
  });
});

describe('마이그레이션 데이터 소스', () => {
  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it('앱 풀의 타임아웃 기본값을 받지 않아 오래 걸리는 마이그레이션이 끊기지 않는다', async () => {
    vi.stubEnv('DATABASE_URL', 'postgres://localhost:1/unused');
    const { default: dataSource } = await import('./data-source.js');

    expect(dataSource.options).not.toHaveProperty('extra');
  });
});
