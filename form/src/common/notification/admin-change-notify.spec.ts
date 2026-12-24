import { describe, expect, it, vi } from 'vitest';
import type { CallHandler, ExecutionContext } from '@nestjs/common';
import { Reflector } from '@nestjs/core';
import type { Request } from 'express';
import { lastValueFrom, of, throwError } from 'rxjs';
import {
  AdminChangeNotify,
  AdminChangeNotifyInterceptor,
} from './admin-change-notify.js';
import type { DiscordWebhookClient } from './discord-webhook.client.js';

class Sample {
  @AdminChangeNotify('폼 생성')
  handler() {
    return undefined;
  }
}

async function run(request: Partial<Request>, handle = of('ok')) {
  const send = vi.fn().mockResolvedValue(true);
  const interceptor = new AdminChangeNotifyInterceptor(
    new Reflector(),
    { send } as unknown as DiscordWebhookClient,
  );
  const context = {
    getHandler: () => Sample.prototype.handler,
    switchToHttp: () => ({ getRequest: () => request }),
  } as unknown as ExecutionContext;
  await lastValueFrom(
    interceptor.intercept(context, { handle: () => handle } as CallHandler),
  ).catch(() => undefined);
  return send;
}

describe('AdminChangeNotify', () => {
  it('제목은 행위이고, 요청자와 대상 식별자를 알린다', async () => {
    const send = await run({
      headers: { 'x-user-id': '42' },
      params: { expoId: 'expo-1', formId: 'form-1', ignored: 'x' },
    });

    expect(send).toHaveBeenCalledWith({
      title: '폼 생성',
      description: '요청자: 42\n대상: expoId=expo-1, formId=form-1',
    });
  });

  it('요청자 헤더가 없으면 알 수 없음으로 쓴다', async () => {
    const send = await run({ headers: {}, params: {} });

    expect(send.mock.calls[0]?.[0]).toMatchObject({
      description: '요청자: 알 수 없음\n대상: -',
    });
  });

  it('식별자 모양이 아닌 헤더(멘션·마크다운)는 알림에 싣지 않는다', async () => {
    const send = await run({
      headers: { 'x-user-id': '@everyone hi' },
      params: {},
    });

    const { description } = send.mock.calls[0]?.[0] as { description: string };
    expect(description).not.toContain('everyone');
    expect(description).toContain('알 수 없음');
  });

  it('핸들러가 실패하면 알리지 않는다', async () => {
    const send = await run(
      { headers: {}, params: {} },
      throwError(() => new Error('fail')),
    );

    expect(send).not.toHaveBeenCalled();
  });
});
