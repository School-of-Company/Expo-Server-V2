import { Logger } from '@nestjs/common';
import type { HttpAdapterHost } from '@nestjs/core';
import {
  DRAIN_KEEP_ALIVE_MS,
  HttpDrain,
  SHUTDOWN_DEADLINE_MS,
} from './http-drain';

function setup() {
  const server = {
    close: jest.fn(),
    closeIdleConnections: jest.fn(),
    closeAllConnections: jest.fn(),
    keepAliveTimeout: 5_000,
    keepAliveTimeoutBuffer: 1_000,
  };
  const drain = new HttpDrain({
    httpAdapter: { getHttpServer: () => server },
  } as unknown as HttpAdapterHost);
  return { server, drain };
}

describe('HttpDrain', () => {
  beforeEach(() => jest.useFakeTimers());
  afterEach(() => {
    jest.useRealTimers();
    jest.restoreAllMocks();
  });

  it('stops accepting connections in the first shutdown hook without cutting open ones', () => {
    const { server, drain } = setup();
    expect(drain.draining).toBe(false);

    drain.onModuleDestroy();

    expect(drain.draining).toBe(true);
    expect(server.close).toHaveBeenCalledTimes(1);
    expect(server.closeAllConnections).not.toHaveBeenCalled();
  });

  it('leaves closing of finished connections to the keep-alive timeout, which waits for the flush', () => {
    const { server, drain } = setup();
    drain.onModuleDestroy();

    expect(server.keepAliveTimeout).toBe(DRAIN_KEEP_ALIVE_MS);
    expect(server.keepAliveTimeoutBuffer).toBe(0);
    jest.advanceTimersByTime(1_000);
    expect(server.closeIdleConnections).not.toHaveBeenCalled();
  });

  it('closes what is still open at the deadline, not before', () => {
    jest.spyOn(Logger.prototype, 'warn').mockImplementation();
    const { server, drain } = setup();
    drain.onModuleDestroy();

    jest.advanceTimersByTime(SHUTDOWN_DEADLINE_MS - 1);
    expect(server.closeAllConnections).not.toHaveBeenCalled();

    jest.advanceTimersByTime(1);
    expect(server.closeAllConnections).toHaveBeenCalledTimes(1);
  });

  it('leaves no timer behind when the drain ends before the deadline', () => {
    const { server, drain } = setup();
    drain.onModuleDestroy();

    drain.onApplicationShutdown();

    expect(jest.getTimerCount()).toBe(0);
    expect(server.closeAllConnections).not.toHaveBeenCalled();
  });

  it('does nothing when the module runs without an HTTP server', () => {
    const drain = new HttpDrain({} as HttpAdapterHost);

    expect(() => drain.onModuleDestroy()).not.toThrow();
    expect(jest.getTimerCount()).toBe(0);
  });
});
