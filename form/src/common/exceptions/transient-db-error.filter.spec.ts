import type { Server } from 'node:http';
import {
  type CanActivate,
  Controller,
  type DynamicModule,
  Get,
  type INestApplication,
  Logger,
  Module,
  UseGuards,
} from '@nestjs/common';
import { APP_FILTER, Reflector } from '@nestjs/core';
import { Test } from '@nestjs/testing';
import { DicoshotModule } from 'dicoshot-nest';
import request from 'supertest';
import { QueryFailedError } from 'typeorm';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AppModule } from '../../app.module.js';
import {
  ExternalServiceUnavailableException,
  FormNotFoundException,
} from './domain.exception.js';
import { DomainExceptionFilter } from './domain-exception.filter.js';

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

// 필터 우선순위는 모듈 등록 순서로 정해지므로 `AppModule`이 실제로 등록한 Dicoshot 모듈을 그대로 쓴다.
const alertModule = new Reflector()
  .get<DynamicModule[]>('imports', AppModule)
  .find((imported) => imported.module === DicoshotModule)!;

@Module({
  imports: [alertModule],
  controllers: [BoomController],
  providers: [{ provide: APP_FILTER, useClass: DomainExceptionFilter }],
})
class BoomModule {}

describe('일시적 DB 오류의 HTTP 응답', () => {
  let app: INestApplication<Server>;
  let sendTo: ReturnType<typeof vi.fn>;
  let logged: ReturnType<typeof vi.spyOn>;
  let requestCount = 0;

  /** 알림 억제 키가 경로라서 요청마다 다른 경로를 쓴다. */
  const call = async (error: unknown, route = 'handler') => {
    thrown = error;
    requestCount += 1;
    return request(app.getHttpServer()).get(`/boom/${route}/${requestCount}`);
  };

  beforeEach(async () => {
    vi.stubEnv('DISCORD_WEBHOOK_URL', 'https://discord.invalid/webhook');
    sendTo = vi.fn().mockResolvedValue(undefined);
    logged = vi.spyOn(Logger.prototype, 'error').mockReturnValue(undefined);
    const fixture = await Test.createTestingModule({ imports: [BoomModule] })
      .overrideProvider('DICOSHOT_CLIENT')
      .useValue({ send: vi.fn().mockResolvedValue(undefined), sendTo })
      .compile();
    app = fixture.createNestApplication();
    await app.init();
  });

  afterEach(async () => {
    await app.close();
    vi.restoreAllMocks();
    vi.unstubAllEnvs();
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
    '%s는 원본 오류를 로그에 남기고 원본 스택으로 알린다',
    async (_name, error) => {
      await call(error);

      expect(logged).toHaveBeenCalledExactlyOnceWith(error);
      expect(sendTo).toHaveBeenCalledTimes(1);
      const alert = JSON.stringify(sendTo.mock.calls[0]);
      expect(alert).toContain(error.message);
      expect(alert).not.toContain(PHONE);
      expect(alert).not.toContain('survey_secret_table');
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
  ])('%s는 지금처럼 500이고 알린다', async (_name, error) => {
    const response = await call(error);

    expect(response.status).toBe(500);
    expect(response.body).toEqual({
      statusCode: 500,
      message: 'Internal server error',
    });
    expect(sendTo).toHaveBeenCalledTimes(1);
  });

  it('도메인 예외는 지금처럼 응답하고 알리지 않는다', async () => {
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
    expect(sendTo).not.toHaveBeenCalled();
    expect(logged).not.toHaveBeenCalled();
  });
});
