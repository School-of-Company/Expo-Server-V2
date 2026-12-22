import type { Logger } from '@nestjs/common';
import type { SpanContext } from '@opentelemetry/api';
import type { Request } from 'express';
import type { Socket } from 'node:net';
import { runWithTrace } from '../tracing/trace-context';

export type SocketAddresses = Pick<
  Socket,
  'localAddress' | 'localPort' | 'remoteAddress' | 'remotePort'
>;

export interface UpstreamFailureContext {
  app: string;
  target: string;
  startedAt: bigint;
  client: SocketAddresses;
  /** Of the current attempt; empty when no connection was opened. */
  upstream: Partial<SocketAddresses>;
  // Captured per request: AsyncLocalStorage can be lost in socket callbacks.
  trace?: SpanContext;
  failureLogged?: boolean;
}

export interface UpstreamFailure {
  message: 'upstream_timeout' | 'upstream_error' | 'upstream_stalled';
  status: number;
  error: Error;
}

/** A copy: Node drops the addresses once the socket is destroyed. */
export function socketAddresses(socket: Socket): SocketAddresses {
  const { localAddress, localPort, remoteAddress, remotePort } = socket;
  return { localAddress, localPort, remoteAddress, remotePort };
}

/**
 * One line per failed request, with both 4-tuples so it can be matched to a
 * tcpdump taken on either side of the gateway. A client that already left is
 * not an upstream failure (the access log has it as 499). One failure can
 * emit `error` twice (e.g. the rest of an upload hits the destroyed request).
 * The url never carries the query string: it can hold phone numbers or tokens.
 */
export function logUpstreamFailure(
  logger: Logger,
  req: Request,
  context: UpstreamFailureContext,
  { message, status, error }: UpstreamFailure,
): void {
  if (context.failureLogged || req.socket.destroyed) return;
  context.failureLogged = true;
  const elapsedNs = process.hrtime.bigint() - context.startedAt;
  const emit = () =>
    logger.error({
      message,
      status,
      method: req.method,
      url: req.originalUrl.split('?')[0],
      app: context.app,
      target: context.target,
      elapsedMs: Math.round(Number(elapsedNs) / 1e6),
      error: (error as NodeJS.ErrnoException).code ?? error.message,
      client: context.client,
      upstream: context.upstream,
    });
  if (context.trace) runWithTrace(context.trace, emit);
  else emit();
}
