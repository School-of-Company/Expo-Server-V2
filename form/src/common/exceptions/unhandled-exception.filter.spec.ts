import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  type ArgumentsHost,
  BadRequestException,
  Logger,
} from '@nestjs/common';
import { BaseExceptionFilter } from '@nestjs/core';
import { ExternalServiceUnavailableException } from './domain.exception.js';
import {
  maskPath,
  UnhandledExceptionFilter,
} from './unhandled-exception.filter.js';

const host = (originalUrl: string) =>
  ({
    getType: () => 'http',
    switchToHttp: () => ({
      getRequest: () => ({ method: 'GET', originalUrl, body: { phone: '01012345678' } }),
    }),
  }) as unknown as ArgumentsHost;

describe('maskPath', () => {
  it('QR 토큰을 가린다', () => {
    expect(maskPath('/surveys/qr/abc.def')).toBe('/surveys/qr/***');
    expect(maskPath('/api/surveys/qr/abc/x')).toBe('/api/surveys/qr/***/x');
    expect(maskPath('/surveys/qr/:token')).toBe('/surveys/qr/***');
  });

  it('다른 경로는 그대로 둔다', () => {
    expect(maskPath('/forms/1')).toBe('/forms/1');
  });
});

describe('UnhandledExceptionFilter', () => {
  const filter = new UnhandledExceptionFilter();

  const spies = () => {
    vi.spyOn(BaseExceptionFilter.prototype, 'catch').mockImplementation(
      () => undefined,
    );
    return {
      error: vi
        .spyOn(Logger.prototype, 'error')
        .mockImplementation(() => undefined),
      warn: vi.spyOn(Logger.prototype, 'warn').mockImplementation(() => undefined),
    };
  };

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('처리되지 않은 예외는 클래스·메시지·경로와 스택을 ERROR로 남기고, 바디와 토큰은 남기지 않는다', () => {
    const { error } = spies();
    class BoomError extends Error {}

    filter.catch(new BoomError('boom'), host('/surveys/qr/secret-token?x=1'));

    const [message, stack] = error.mock.calls[0] as [string, string];
    expect(message).toBe('BoomError: boom (GET /surveys/qr/***)');
    expect(stack).toContain('BoomError');
    expect(message).not.toContain('01012345678');
  });

  it('의존 서비스 장애는 WARN으로 남긴다', () => {
    const { error, warn } = spies();

    filter.catch(new ExternalServiceUnavailableException(), host('/forms'));

    expect(warn).toHaveBeenCalledTimes(1);
    expect(error).not.toHaveBeenCalled();
  });

  it('4xx는 남기지 않고 응답은 기본 필터에 맡긴다', () => {
    const { error, warn } = spies();

    filter.catch(new BadRequestException(), host('/forms'));

    expect(error).not.toHaveBeenCalled();
    expect(warn).not.toHaveBeenCalled();
    expect(BaseExceptionFilter.prototype.catch).toHaveBeenCalledTimes(1);
  });
});
