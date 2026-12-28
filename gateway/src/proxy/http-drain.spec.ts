import { Logger } from '@nestjs/common';
import type { HttpAdapterHost } from '@nestjs/core';
import { HttpDrain, SHUTDOWN_DEADLINE_MS } from './http-drain';

function setup() {
  const server = {
    close: jest.fn(),
    closeIdleConnections: jest.fn(),
    closeAllConnections: jest.fn(),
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

  it('keeps closing connections that become idle during the drain', () => {
    const { server, drain } = setup();
    drain.onModuleDestroy();

    jest.advanceTimersByTime(1_000);

    expect(server.closeIdleConnections.mock.calls.length).toBeGreaterThan(1);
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
