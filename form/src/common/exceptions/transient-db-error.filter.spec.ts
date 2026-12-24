import type { Server } from 'node:http';
import {
  type CanActivate,
  Controller,
  Get,
  type INestApplication,
  Logger,
  Module,
  UseGuards,
} from '@nestjs/common';
import { APP_FILTER } from '@nestjs/core';
import { Test } from '@nestjs/testing';
import request from 'supertest';
import { QueryFailedError } from 'typeorm';
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  type MockInstance,
  vi,
} from 'vitest';
import {
  ExternalServiceUnavailableException,
  FormNotFoundException,
} from './domain.exception.js';
import { DomainExceptionFilter } from './domain-exception.filter.js';
import { UnhandledExceptionFilter } from './unhandled-exception.filter.js';

const SQL = 'INSERT INTO survey_secret_table (phone) VALUES ($1)';
const PHONE = '01012345678';

function queryFailed(message: string, code?: string) {
  return new QueryFailedError(
    SQL,
    [PHONE],
    Object.assign(new Error(message), code === undefined ? {} : { code }),
  );
}

let thrown: unknown;

class ThrowingGuard implements CanActivate {
  canActivate(): boolean {
    throw thrown;
  }
}

@Controller('boom')
class BoomController {
  @Get('handler/:id')
  handler(): void {
    throw thrown;
  }

  @Get('guard/:id')
  @UseGuards(ThrowingGuard)
  guarded(): void {
    // 가드가 먼저 던진다.
  }
}

// `AppModule`과 같은 순서로 등록한다. Nest는 나중에 등록한 전역 필터를 먼저 고른다.
@Module({
  controllers: [BoomController],
  providers: [
    { provide: APP_FILTER, useClass: DomainExceptionFilter },
    { provide: APP_FILTER, useClass: UnhandledExceptionFilter },
  ],
})
class BoomModule {}

describe('일시적 DB 오류의 HTTP 응답', () => {
  let app: INestApplication<Server>;
  let logged: MockInstance<Logger['error']>;
  let requestCount = 0;

  const call = async (error: unknown, route = 'handler') => {
    thrown = error;
    requestCount += 1;
    return request(app.getHttpServer()).get(`/boom/${route}/${requestCount}`);
  };

  beforeEach(async () => {
    logged = vi.spyOn(Logger.prototype, 'error').mockReturnValue(undefined);
    const fixture = await Test.createTestingModule({
      imports: [BoomModule],
    }).compile();
    app = fixture.createNestApplication();
    await app.init();
  });

  afterEach(async () => {
    await app.close();
    vi.restoreAllMocks();
  });

  const transientErrors: Array<[string, Error]> = [
    ['풀 대기 초과', new Error('timeout exceeded when trying to connect')],
    [
      '쿼리 시간 제한 초과(57014)',
      queryFailed('canceling statement due to statement timeout', '57014'),
    ],
    ['연결 끊김', queryFailed('Connection terminated unexpectedly')],
  ];

  it.each(transientErrors)(
    '%s는 내부 정보 없이 503으로 응답한다',
    async (_name, error) => {
      const response = await call(error);

      expect(response.status).toBe(503);
      expect(response.body).toEqual({
        code: 'TEMPORARILY_UNAVAILABLE',
        message: '일시적인 오류가 발생했습니다. 잠시 후 다시 시도해 주세요.',
      });
    },
  );

  it.each(transientErrors)(
    '%s는 원본 오류를 ERROR 로그로 한 번 남긴다',
    async (_name, error) => {
      await call(error);

      expect(logged).toHaveBeenCalledExactlyOnceWith(
        expect.stringContaining(error.message),
        expect.anything(),
      );
      expect(logged).not.toHaveBeenCalledWith(
        expect.stringContaining(PHONE),
        expect.anything(),
      );
    },
  );

  it('가드에서 난 일시적 DB 오류도 503이다', async () => {
    const response = await call(
      new Error('timeout exceeded when trying to connect'),
      'guard',
    );

    expect(response.status).toBe(503);
  });

  it.each([
    ['유니크 위반', queryFailed('duplicate key value', '23505')],
    ['알 수 없는 오류', new TypeError('x is undefined')],
  ])('%s는 지금처럼 500이고 ERROR 로그를 남긴다', async (_name, error) => {
    const response = await call(error);

    expect(response.status).toBe(500);
    expect(response.body).toEqual({
      statusCode: 500,
      message: 'Internal server error',
    });
    expect(logged).toHaveBeenCalledOnce();
  });

  it('도메인 예외는 지금처럼 응답하고 ERROR 로그를 남기지 않는다', async () => {
    const notFound = await call(new FormNotFoundException());
    const unavailable = await call(new ExternalServiceUnavailableException());

    expect(notFound.status).toBe(404);
    expect(notFound.body).toEqual({
      code: 'FORM_NOT_FOUND',
      message: '해당 폼을 찾을 수 없습니다.',
    });
    expect(unavailable.status).toBe(503);
    expect(unavailable.body).toMatchObject({
      code: 'EXTERNAL_SERVICE_UNAVAILABLE',
    });
    expect(logged).not.toHaveBeenCalled();
  });
});
