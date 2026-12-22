import type { Logger } from '@nestjs/common';
import type { Request } from 'express';
import type { Socket } from 'node:net';
import { createTraceContext, currentTrace } from '../tracing/trace-context';
import {
  logUpstreamFailure,
  socketAddresses,
  type UpstreamFailureContext,
} from './upstream-failure-log';

const clientSocket = {
  localAddress: '10.0.0.1',
  localPort: 8080,
  remoteAddress: '10.0.0.9',
  remotePort: 51000,
};
const upstreamSocket = {
  localAddress: '10.0.0.1',
  localPort: 42000,
  remoteAddress: '10.0.0.2',
  remotePort: 9000,
};

function setup(overrides: Partial<UpstreamFailureContext> = {}) {
  const error = jest.fn();
  const logger = { error } as unknown as Logger;
  const socket = { destroyed: false };
  const req = {
    method: 'GET',
    originalUrl: '/forms/1?phone=01012345678&token=secret',
    headers: { authorization: 'Bearer secret', cookie: 'sid=secret' },
    socket,
  } as unknown as Request;
  const context: UpstreamFailureContext = {
    app: 'expo-form-server',
    target: 'http://10.0.0.2:9000',
    startedAt: process.hrtime.bigint() - 1_500_000_000n,
    client: clientSocket,
    upstream: upstreamSocket,
    ...overrides,
  };
  return { error, logger, req, socket, context };
}

describe('logUpstreamFailure', () => {
  it('logs the request, the cause and both captured 4-tuples', () => {
    const { error, logger, req, context } = setup();

    logUpstreamFailure(logger, req, context, {
      message: 'upstream_error',
      status: 502,
      error: Object.assign(new Error('read ECONNRESET'), {
        code: 'ECONNRESET',
      }),
    });

    expect(error).toHaveBeenCalledTimes(1);
    expect(error).toHaveBeenCalledWith({
      message: 'upstream_error',
      status: 502,
      method: 'GET',
      url: '/forms/1',
      app: 'expo-form-server',
      target: 'http://10.0.0.2:9000',
      elapsedMs: expect.any(Number) as number,
      error: 'ECONNRESET',
      client: clientSocket,
      upstream: upstreamSocket,
    });
    const [[entry]] = error.mock.calls as [[{ elapsedMs: number }]];
    expect(entry.elapsedMs).toBeGreaterThanOrEqual(1500);
    expect(entry.elapsedMs).toBeLessThan(2500);
  });

  it('never writes the query string, headers or cookies', () => {
    const { error, logger, req, context } = setup();

    logUpstreamFailure(logger, req, context, {
      message: 'upstream_timeout',
      status: 504,
      error: new Error('idle timeout'),
    });

    const line = JSON.stringify(error.mock.calls);
    expect(line).not.toContain('01012345678');
    expect(line).not.toContain('secret');
  });

  it('falls back to the error message when there is no code', () => {
    const { error, logger, req, context } = setup();

    logUpstreamFailure(logger, req, context, {
      message: 'upstream_error',
      status: 502,
      error: new Error('upstream connect timeout'),
    });

    expect(error).toHaveBeenCalledWith(
      expect.objectContaining({ error: 'upstream connect timeout' }),
    );
  });

  it('logs one request only once', () => {
    const { error, logger, req, context } = setup();
    const failure = {
      message: 'upstream_error',
      status: 502,
      error: new Error('x'),
    } as const;

    logUpstreamFailure(logger, req, context, failure);
    logUpstreamFailure(logger, req, context, failure);

    expect(error).toHaveBeenCalledTimes(1);
  });

  it('does not log when the client has already left', () => {
    const { error, logger, req, socket, context } = setup();
    socket.destroyed = true;

    logUpstreamFailure(logger, req, context, {
      message: 'upstream_error',
      status: 502,
      error: new Error('socket hang up'),
    });

    expect(error).not.toHaveBeenCalled();
  });

  it('logs inside the trace of the request', () => {
    const trace = createTraceContext();
    const { error, logger, req, context } = setup({ trace });
    let seen: string | undefined;
    error.mockImplementation(() => (seen = currentTrace()?.traceId));

    logUpstreamFailure(logger, req, context, {
      message: 'upstream_error',
      status: 502,
      error: new Error('x'),
    });

    expect(seen).toBe(trace.traceId);
  });
});

describe('socketAddresses', () => {
  it('copies the 4-tuple so it survives the socket being destroyed', () => {
    const socket = { ...upstreamSocket };

    const captured = socketAddresses(socket as Socket);
    Object.assign(socket, {
      localAddress: undefined,
      localPort: undefined,
      remoteAddress: undefined,
      remotePort: undefined,
    });

    expect(captured).toEqual(upstreamSocket);
  });
});
