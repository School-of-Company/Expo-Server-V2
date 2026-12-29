import {
  Injectable,
  Logger,
  OnApplicationShutdown,
  OnModuleDestroy,
} from '@nestjs/common';
import { HttpAdapterHost } from '@nestjs/core';
import type { Server } from 'node:http';

// From the signal to the forced close of whatever is still open (an SSE stream
// never ends on its own). Must stay below the stop timeout of whatever runs the
// gateway: Docker kills after 10s by default, pm2 already after 1.6s.
export const SHUTDOWN_DEADLINE_MS = 8_000;

// Counted from the moment a response is fully sent. Not lower: a client that was
// promised `keep-alive` before the signal may send its next request right away.
export const DRAIN_KEEP_ALIVE_MS = 100;

/**
 * Lets in-flight requests finish on shutdown. It starts in `onModuleDestroy`,
 * Nest's first shutdown hook, and does not wait there: Eureka deregistration
 * (`beforeApplicationShutdown`) then runs during the drain instead of using up
 * the deadline. Nest itself waits for the server to close before it calls
 * `onApplicationShutdown`.
 */
@Injectable()
export class HttpDrain implements OnModuleDestroy, OnApplicationShutdown {
  private readonly logger = new Logger(HttpDrain.name);
  private deadline?: NodeJS.Timeout;

  /** Responses started while this is true must tell the client to reconnect. */
  draining = false;

  constructor(private readonly adapterHost: HttpAdapterHost) {}

  onModuleDestroy(): void {
    this.draining = true;
    // Typed as always set, but absent when the module runs without an HTTP server.
    const adapter = this.adapterHost.httpAdapter as
      HttpAdapterHost['httpAdapter'] | undefined;
    if (!adapter) return;
    const server = adapter.getHttpServer() as Server;
    server.close();
    // close() only drops connections that are idle right now. Later ones would
    // stay for the keep-alive timeout (over 5s), so shorten it. Do not poll
    // closeIdleConnections() instead: it also destroys a connection whose
    // finished response is still being sent to a slow client.
    server.keepAliveTimeout = DRAIN_KEEP_ALIVE_MS;
    server.keepAliveTimeoutBuffer = 0;
    this.deadline = setTimeout(() => {
      this.logger.warn(
        `Connections still open ${SHUTDOWN_DEADLINE_MS}ms after the shutdown signal; closing them`,
      );
      server.closeAllConnections();
    }, SHUTDOWN_DEADLINE_MS);
  }

  onApplicationShutdown(): void {
    clearTimeout(this.deadline);
  }
}
