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

const IDLE_SWEEP_INTERVAL_MS = 100;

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
  private sweep?: NodeJS.Timeout;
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
    // close() only drops connections that are idle right now. One that becomes
    // idle later would stay open for Node's keep-alive timeout (over 5s).
    this.sweep = setInterval(
      () => server.closeIdleConnections(),
      IDLE_SWEEP_INTERVAL_MS,
    );
    this.deadline = setTimeout(() => {
      this.logger.warn(
        `Connections still open ${SHUTDOWN_DEADLINE_MS}ms after the shutdown signal; closing them`,
      );
      server.closeAllConnections();
    }, SHUTDOWN_DEADLINE_MS);
  }

  onApplicationShutdown(): void {
    clearInterval(this.sweep);
    clearTimeout(this.deadline);
  }
}
