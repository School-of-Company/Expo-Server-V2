import { afterEach, describe, expect, it, vi } from 'vitest';
import { Logger } from '@nestjs/common';
import type { ConfigService } from '@nestjs/config';
import { DiscordWebhookClient } from './discord-webhook.client.js';

const clientWith = (url: string | undefined) =>
  new DiscordWebhookClient({ get: () => url } as unknown as ConfigService);

const message = { title: '제목', description: '@everyone 본문' };

describe('DiscordWebhookClient', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it('웹훅 URL이 없으면 보내지 않고 true를 돌려준다', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);

    await expect(clientWith('').send(message)).resolves.toBe(true);
    await expect(clientWith(undefined).send(message)).resolves.toBe(true);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('임베드를 보내고 멘션은 막는다', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 204 });
    vi.stubGlobal('fetch', fetchMock);

    await expect(
      clientWith('https://discord.test/hook').send({
        ...message,
        color: 'warning',
        fields: [{ name: 'a', value: '1' }],
      }),
    ).resolves.toBe(true);

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('https://discord.test/hook');
    expect(init.signal).toBeInstanceOf(AbortSignal);
    const body = JSON.parse(init.body as string) as {
      allowed_mentions: unknown;
      embeds: Array<Record<string, unknown>>;
    };
    expect(body.allowed_mentions).toEqual({ parse: [] });
    expect(body.embeds[0]).toMatchObject({
      title: '제목',
      description: '@everyone 본문',
      color: 0xf3_9c_12,
      fields: [{ name: 'a', value: '1' }],
    });
  });

  it('응답이 실패면 false를 돌려주고 오류 로그를 남긴다', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 400 }));
    const errorLog = vi
      .spyOn(Logger.prototype, 'error')
      .mockImplementation(() => undefined);

    await expect(
      clientWith('https://discord.test/hook').send(message),
    ).resolves.toBe(false);
    expect(String(errorLog.mock.calls[0]?.[0])).toContain('400');
  });

  it('시간 초과·연결 실패면 던지지 않고 false를 돌려주며 URL은 로그에 남기지 않는다', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockRejectedValue(new DOMException('timeout', 'TimeoutError')),
    );
    const errorLog = vi
      .spyOn(Logger.prototype, 'error')
      .mockImplementation(() => undefined);
    vi.useFakeTimers();

    const sent = clientWith('https://discord.test/secret').send(message);
    await vi.runAllTimersAsync();
    await expect(sent).resolves.toBe(false);
    const logged = String(errorLog.mock.calls[0]?.[0]);
    expect(logged).toContain('TimeoutError');
    expect(logged).not.toContain('secret');
  });

  const response = (status: number, retryAfter?: string) => ({
    ok: status < 300,
    status,
    headers: new Headers(
      retryAfter === undefined ? {} : { 'Retry-After': retryAfter },
    ),
  });

  it('429 뒤에 성공하면 다시 보내고 true를 돌려준다', async () => {
    vi.spyOn(Logger.prototype, 'error').mockImplementation(() => undefined);
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(response(429))
      .mockResolvedValueOnce(response(200));
    vi.stubGlobal('fetch', fetchMock);
    vi.useFakeTimers();

    const sent = clientWith('https://discord.test/hook').send(message);
    await vi.runAllTimersAsync();

    await expect(sent).resolves.toBe(true);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('Retry-After만큼 기다린 뒤 다시 보낸다', async () => {
    vi.spyOn(Logger.prototype, 'error').mockImplementation(() => undefined);
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(response(429, '3'))
      .mockResolvedValueOnce(response(204));
    vi.stubGlobal('fetch', fetchMock);
    vi.useFakeTimers();

    const sent = clientWith('https://discord.test/hook').send(message);
    await vi.advanceTimersByTimeAsync(2999);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);

    await expect(sent).resolves.toBe(true);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('5xx가 세 번 나면 false를 돌려준다', async () => {
    vi.spyOn(Logger.prototype, 'error').mockImplementation(() => undefined);
    const fetchMock = vi.fn().mockResolvedValue(response(503));
    vi.stubGlobal('fetch', fetchMock);
    vi.useFakeTimers();

    const sent = clientWith('https://discord.test/hook').send(message);
    await vi.runAllTimersAsync();

    await expect(sent).resolves.toBe(false);
    expect(fetchMock).toHaveBeenCalledTimes(3);
  });
});
