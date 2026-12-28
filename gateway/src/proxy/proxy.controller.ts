import {
  All,
  Controller,
  Inject,
  Logger,
  Next,
  OnApplicationShutdown,
  Req,
  Res,
} from '@nestjs/common';
import type { NextFunction, Request, Response } from 'express';
import { createProxyMiddleware } from 'http-proxy-middleware';
import type { ClientRequest } from 'node:http';
import { GatewayConfigService } from '../config/gateway-config.service';
import { stripUpstreamCorsHeaders } from '../cors/cors.policy';
import { isDocsPath } from '../docs/docs.paths';
import { MetricsService } from '../metrics/metrics.service';
import { currentTrace } from '../tracing/trace-context';
import { INTERNAL_TOKEN_HEADER, isBlockedPath } from './blocked-paths';
import { BFF_TOKEN_HEADER } from './client-ip';
import { connectFailureReason } from './connect-failure';
import { UPSTREAM_CONNECT_TIMEOUT_MS } from './upstream-timeout';
import { isGatewayOwnedPath } from './gateway-owned-paths';
import { HttpDrain } from './http-drain';
import { RouteResolverService } from './route-resolver.service';
import { LoadBalancerService } from './load-balancer.service';
import { EurekaLookupError, NoHealthyInstanceError } from './proxy.errors';
import { createUpstreamAgent } from './upstream-agent';
import {
  logUpstreamFailure,
  socketAddresses,
  type UpstreamFailureContext,
} from './upstream-failure-log';
import { UPSTREAM_TIMEOUT_MS } from './upstream-timeout';

interface ProxyContext extends UpstreamFailureContext {
  timedOut?: boolean;
  // Per attempt: reset when the request is retried on another instance.
  connected: boolean;
  connectTimedOut: boolean;
  retried: boolean;
  next: NextFunction;
}

/**
 * Only a request without a body is retried: http-proxy pipes the incoming
 * stream into the upstream request, so a body is already consumed by the
 * failed attempt and cannot be sent again without buffering every upload.
 */
function hasNoBody(req: Request): boolean {
  const length = req.headers['content-length'];
  return (
    req.headers['transfer-encoding'] === undefined &&
    (length === undefined || length === '0')
  );
}

@Controller()
export class ProxyController implements OnApplicationShutdown {
  private readonly logger = new Logger(ProxyController.name);

  // One long-lived proxy: http-proxy-middleware registers a `close` listener
  // on the HTTP server per instance, so creating one per request leaks
  // listeners and memory. Per-request state is handed over via this map.
  private readonly contexts = new WeakMap<object, ProxyContext>();

  private readonly upstreamAgent = createUpstreamAgent();

  private readonly proxy = createProxyMiddleware({
    changeOrigin: true,
    agent: this.upstreamAgent,
    router: (req) => {
      const context = this.contexts.get(req);
      if (!context) {
        throw new Error('Proxy target was not resolved for this request');
      }
      return context.target;
    },
    on: {
      proxyReq: (proxyReq, req, res) => {
        this.armConnectTimeout(proxyReq, req);
        // Set here rather than via `proxyTimeout` so the abort can be told
        // apart from an upstream reset and answered 504 instead of 502.
        // Armed only once the client body is in: a client stalling its own
        // upload is not an upstream timeout (Node's requestTimeout covers it).
        const armTimeout = () =>
          proxyReq.setTimeout(this.upstreamTimeoutMs, () => {
            const context = this.contexts.get(req);
            if (res.headersSent) {
              if (context) {
                logUpstreamFailure(this.logger, req as Request, context, {
                  message: 'upstream_stalled',
                  status: res.statusCode,
                  error: new Error('idle timeout'),
                });
              }
              // Too late for a 504, and pipe() would never end `res`.
              res.destroy();
              return;
            }
            if (context) context.timedOut = true;
            proxyReq.destroy();
          });
        if (req.readableEnded) armTimeout();
        else req.once('end', armTimeout);
        // http-proxy only aborts on `aborted`, which Node no longer emits once
        // the request body has been read — a client leaving while we wait for
        // the response would otherwise keep the upstream request open.
        res.on('close', () => {
          if (!res.writableFinished) proxyReq.destroy();
        });
      },
      proxyRes: (proxyRes, req) => {
        if (this.gatewayConfig.getCorsAllowedOrigins()) {
          stripUpstreamCorsHeaders(proxyRes.headers);
        }
        // Otherwise the upstream's own `keep-alive` is passed on and the client
        // sends its next request on a connection that is about to close.
        if (this.drain.draining) proxyRes.headers.connection = 'close';
        const context = this.contexts.get(req);
        if (context) {
          const seconds =
            Number(process.hrtime.bigint() - context.startedAt) / 1e9;
          this.metrics.observeUpstream(context.app, seconds);
        }
      },
      error: (err, req, res) => {
        const context = this.contexts.get(req);
        const reason = context && connectFailureReason(err, context);
        if (context && reason) {
          this.loadBalancer.reportConnectFailure(
            context.app,
            context.target,
            reason,
          );
          // The instance never got a byte, so trying another one cannot run
          // the request twice — whatever the method.
          if (
            !context.retried &&
            'headersSent' in res &&
            !res.headersSent &&
            hasNoBody(req as Request)
          ) {
            context.retried = true;
            void this.retryElsewhere(
              req as Request,
              res as Response,
              context,
              err,
            );
            return;
          }
        }
        // A connection that could not be opened (refused, unreachable, or
        // the connect timeout) stays 502 like before, not 504: nothing was
        // waited on upstream, and GatewayUpstream502Rate keeps covering a
        // crashed process and a vanished host alike. 503 stays reserved for
        // "Eureka has no instance".
        const timedOut = context?.timedOut === true;
        if (context && 'headersSent' in res) {
          const status = timedOut ? 504 : 502;
          logUpstreamFailure(this.logger, req as Request, context, {
            message: timedOut ? 'upstream_timeout' : 'upstream_error',
            status: res.headersSent ? res.statusCode : status,
            // Our own abort surfaces as ECONNRESET, which would read as a
            // reset by the upstream.
            error: timedOut ? new Error('idle timeout') : err,
          });
        }
        if ('writeHead' in res && !res.headersSent) {
          res.writeHead(timedOut ? 504 : 502, {
            'Content-Type': 'application/json',
          });
        }
        if ('end' in res) {
          res.end(
            JSON.stringify({
              message: timedOut ? 'Gateway Timeout' : 'Bad Gateway',
            }),
          );
        }
      },
    },
  });

  constructor(
    private readonly routeResolver: RouteResolverService,
    private readonly loadBalancer: LoadBalancerService,
    private readonly metrics: MetricsService,
    private readonly gatewayConfig: GatewayConfigService,
    private readonly drain: HttpDrain,
    @Inject(UPSTREAM_CONNECT_TIMEOUT_MS)
    private readonly connectTimeoutMs: number,
    @Inject(UPSTREAM_TIMEOUT_MS) private readonly upstreamTimeoutMs: number,
  ) {}

  // Not onModuleDestroy: that runs before the HTTP server closes, and
  // destroying the agent also kills the sockets of in-flight requests (502).
  onApplicationShutdown(): void {
    // Idle keep-alive sockets are unref'd, but closing them lets the backend
    // see a clean FIN instead of a reset when the gateway exits.
    this.upstreamAgent.destroy();
  }

  // Express 5 (path-to-regexp v8) rejects the bare '*' wildcard used in
  // older examples — '/{*splat}' is the equivalent that also matches '/'.
  @All('/{*splat}')
  async handleAll(
    @Req() req: Request,
    @Res() res: Response,
    @Next() next: NextFunction,
  ): Promise<void> {
    if (
      isGatewayOwnedPath(req.path) ||
      (this.gatewayConfig.getDocs() && isDocsPath(req.path))
    ) {
      next();
      return;
    }

    const appName = isBlockedPath(req.path)
      ? undefined
      : this.routeResolver.resolve(req.path);
    if (!appName) {
      res.status(404).json({ message: 'Not Found' });
      return;
    }

    let targetUrl: string;
    try {
      targetUrl = await this.loadBalancer.pickInstanceUrl(appName);
    } catch (err) {
      if (err instanceof NoHealthyInstanceError) {
        res.status(503).json({ message: 'Service Unavailable' });
        return;
      }
      if (err instanceof EurekaLookupError) {
        res.status(502).json({ message: 'Bad Gateway' });
        return;
      }
      throw err;
    }

    // The client left during the lookup: its `close` already fired, so the
    // cancel listener in `proxyReq` would never run.
    if (req.socket.destroyed) return;

    delete req.headers[INTERNAL_TOKEN_HEADER];
    delete req.headers[BFF_TOKEN_HEADER];
    // Node already answered `100 Continue` to the client; forwarding `Expect`
    // also makes http-proxy skip the `proxyReq` hook (timeout, cancel).
    delete req.headers.expect;
    this.contexts.set(req, {
      target: targetUrl,
      app: appName,
      startedAt: process.hrtime.bigint(),
      connected: false,
      connectTimedOut: false,
      retried: false,
      client: socketAddresses(req.socket),
      upstream: {},
      trace: currentTrace(),
      next,
    });
    await this.proxy(req, res, next);
  }

  /**
   * Bounds the TCP connect of a new socket. A pooled socket that is already
   * connected is left alone. The idle timeout set in `proxyReq` only starts
   * once the socket connects, so without this a host that drops SYNs holds
   * the request until the client gives up.
   */
  private armConnectTimeout(proxyReq: ClientRequest, req: object): void {
    // http-proxy emits `proxyReq` from the request's own `socket` event, so
    // the socket is already assigned here (and listening for `socket` would
    // be too late).
    const socket = proxyReq.socket;
    const context = this.contexts.get(req);
    if (!socket || !context) return;
    if (!socket.connecting) {
      context.connected = true;
      context.upstream = socketAddresses(socket);
      return;
    }
    const timer = setTimeout(() => {
      context.connectTimedOut = true;
      // The local port is already bound, so the unanswered SYN can be found.
      context.upstream = socketAddresses(socket);
      proxyReq.destroy(new Error('upstream connect timeout'));
    }, this.connectTimeoutMs);
    const clear = () => clearTimeout(timer);
    socket.once('connect', () => {
      clear();
      context.connected = true;
      context.upstream = socketAddresses(socket);
    });
    socket.once('close', clear);
  }

  private async retryElsewhere(
    req: Request,
    res: Response,
    context: ProxyContext,
    err: Error,
  ): Promise<void> {
    let target: string | undefined;
    try {
      target = await this.loadBalancer.pickRetryUrl(
        context.app,
        context.target,
      );
    } catch {
      target = undefined; // Eureka failed now: answer as the first attempt would
    }
    if (req.socket.destroyed || res.headersSent) return;
    if (!target) {
      logUpstreamFailure(this.logger, req, context, {
        message: 'upstream_error',
        status: 502,
        error: err,
      });
      res.status(502).json({ message: 'Bad Gateway' });
      return;
    }
    this.metrics.recordUpstreamRetry(context.app);
    context.target = target;
    context.connected = false;
    context.connectTimedOut = false;
    context.upstream = {};
    await this.proxy(req, res, context.next);
  }
}
