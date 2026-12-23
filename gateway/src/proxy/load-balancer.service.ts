import { Injectable, Logger, Optional } from '@nestjs/common';
import {
  EurekaService,
  type EurekaInstance,
} from '@school-of-company/nestjs-eureka';
import { GatewayConfigService } from '../config/gateway-config.service';
import { MetricsService } from '../metrics/metrics.service';
import type { ConnectFailureReason } from './connect-failure';
import { healthyInstances } from './healthy-instances';
import { InstanceQuarantine } from './instance-quarantine';
import { EurekaLookupError, NoHealthyInstanceError } from './proxy.errors';
import { compileUpstreamPolicy, type UpstreamPolicy } from './upstream-policy';

const MAX_LOGGED_REJECTIONS = 1000;

// Short next to Eureka's own ~30s response cache, so it adds little staleness.
export const INSTANCE_CACHE_TTL_MS = 2_000;
// How long the last answer may stand in for a Eureka that fails or hangs.
export const MAX_STALE_MS = 30_000;
// A healthy lookup takes milliseconds (load-test/RESULTS.md). Past this the
// last answer is used and the lookup goes on in the background, so a hanging
// Eureka does not hold every request for its 5s timeout.
export const LOOKUP_WAIT_MS = 200;

/** What is known about one app. Times are `performance.now()` (monotonic). */
interface InstanceCache {
  instances: EurekaInstance[];
  fetchedAt: number;
  failedAt: number;
  error?: Error;
  staleLogged: boolean;
  /** The running lookup. `brief` also ends after LOOKUP_WAIT_MS. */
  lookup?: { done: Promise<void>; brief: Promise<void> };
}

function ageOf(since: number): number {
  return performance.now() - since;
}

@Injectable()
export class LoadBalancerService {
  private readonly logger = new Logger(LoadBalancerService.name);
  private readonly cursors = new Map<string, number>();
  private readonly caches = new Map<string, InstanceCache>();
  private readonly policy: UpstreamPolicy;
  // Warn once per rejected address, not once per request.
  private readonly loggedRejections = new Set<string>();

  constructor(
    private readonly eureka: EurekaService,
    private readonly metrics: MetricsService,
    gatewayConfig: GatewayConfigService,
    // Not a provider: Nest passes undefined, so the default is used. Tests
    // hand in one with a fake clock.
    @Optional() private readonly quarantine = new InstanceQuarantine(),
  ) {
    this.policy = compileUpstreamPolicy(gatewayConfig.getUpstream());
  }

  /**
   * Resolves one healthy instance URL for `appName` via round-robin. Only
   * the raw instance list is cached (see `instancesOf`); the upstream policy,
   * the quarantine and the choice itself run on every call. Instances that
   * recently refused or timed out a connection are skipped, unless that would
   * leave none (see `reachable`).
   */
  async pickInstanceUrl(appName: string): Promise<string> {
    const urls = await this.candidateUrls(appName);
    const cursor = this.cursors.get(appName) ?? 0;
    this.cursors.set(appName, cursor + 1);
    return urls[cursor % urls.length];
  }

  /**
   * Another instance than `failedUrl` for the one retry after a connection
   * failure, or undefined when there is none left to try.
   */
  async pickRetryUrl(
    appName: string,
    failedUrl: string,
  ): Promise<string | undefined> {
    const urls = (await this.candidateUrls(appName)).filter(
      (url) => url !== failedUrl,
    );
    if (urls.length === 0) return undefined;
    const cursor = this.cursors.get(appName) ?? 0;
    this.cursors.set(appName, cursor + 1);
    return urls[cursor % urls.length];
  }

  /** Called by the proxy when a connection to `url` could not be opened. */
  reportConnectFailure(
    appName: string,
    url: string,
    reason: ConnectFailureReason,
  ): void {
    this.metrics.recordConnectFailure(appName, reason);
    if (this.quarantine.add(appName, url)) {
      this.metrics.recordQuarantine(appName);
      this.logger.warn(
        `Excluding ${appName} instance ${url} for a while: connection ${reason}`,
      );
    }
  }

  private async candidateUrls(appName: string): Promise<string[]> {
    const instances = await this.instancesOf(appName);
    const healthy = this.allowedInstances(appName, healthyInstances(instances));
    if (healthy.length === 0) {
      throw new NoHealthyInstanceError(appName);
    }

    return this.reachable(
      appName,
      healthy.map((i) => `http://${i.ipAddr}:${i.port}`),
    );
  }

  /**
   * The raw instance list, from the cache when it is fresh. The previous answer
   * is used only when the lookup fails or outlasts LOOKUP_WAIT_MS, and only up
   * to MAX_STALE_MS after the last successful lookup.
   */
  private async instancesOf(appName: string): Promise<EurekaInstance[]> {
    let cache = this.caches.get(appName);
    if (!cache) {
      cache = {
        instances: [],
        fetchedAt: -Infinity,
        failedAt: -Infinity,
        staleLogged: false,
      };
      this.caches.set(appName, cache);
    }
    if (ageOf(cache.fetchedAt) < INSTANCE_CACHE_TTL_MS) return cache.instances;

    const usable = ageOf(cache.fetchedAt) <= MAX_STALE_MS;
    // The last lookup just failed: do not repeat it for every request.
    if (usable && ageOf(cache.failedAt) < INSTANCE_CACHE_TTL_MS) {
      return this.staleInstances(appName, cache);
    }

    const lookup = (cache.lookup ??= this.startLookup(appName, cache));
    if (usable) await lookup.brief;
    if (ageOf(cache.fetchedAt) > MAX_STALE_MS) await lookup.done;

    if (ageOf(cache.fetchedAt) < INSTANCE_CACHE_TTL_MS) return cache.instances;
    if (ageOf(cache.fetchedAt) <= MAX_STALE_MS) {
      return this.staleInstances(appName, cache);
    }
    throw new EurekaLookupError(
      appName,
      cache.error ?? new Error('no usable answer'),
    );
  }

  private startLookup(
    appName: string,
    cache: InstanceCache,
  ): NonNullable<InstanceCache['lookup']> {
    const done = this.refresh(appName, cache).finally(() => {
      cache.lookup = undefined;
    });
    const wait = new Promise<void>((resolve) => {
      setTimeout(resolve, LOOKUP_WAIT_MS).unref();
    });
    return { done, brief: Promise.race([done, wait]) };
  }

  /**
   * Never rejects (the outcome goes into `cache`), so a lookup nobody waits
   * for any more cannot become an unhandled rejection.
   */
  private async refresh(appName: string, cache: InstanceCache): Promise<void> {
    const startedAt = process.hrtime.bigint();
    let ok = false;
    try {
      cache.instances = await this.eureka.getInstances(appName);
      cache.fetchedAt = performance.now();
      cache.staleLogged = false;
      ok = true;
    } catch (err) {
      cache.error = err as Error;
      cache.failedAt = performance.now();
    }
    this.recordLookup(appName, startedAt, ok);
  }

  /** Warns once until the next successful lookup, not once per request. */
  private staleInstances(
    appName: string,
    cache: InstanceCache,
  ): EurekaInstance[] {
    if (!cache.staleLogged) {
      cache.staleLogged = true;
      const reason = cache.lookup
        ? `no answer within ${LOOKUP_WAIT_MS}ms`
        : cache.error?.message;
      this.logger.warn(
        `Eureka lookup for ${appName} failed (${reason}), using the last known instances for up to ${MAX_STALE_MS / 1000}s`,
      );
    }
    return cache.instances;
  }

  /**
   * Drops quarantined instances. When every instance is quarantined all of
   * them are tried anyway (fail-open, like Envoy's panic threshold): turning a
   * single-instance blip into QUARANTINE_MS of guaranteed 503s would be worse
   * than letting each request find out, which the connect timeout keeps short.
   */
  private reachable(appName: string, urls: string[]): string[] {
    const out = this.quarantine.quarantined(appName, urls);
    this.metrics.setQuarantinedInstances(appName, out.size);
    if (out.size === 0 || out.size === urls.length) return urls;
    return urls.filter((url) => !out.has(url));
  }

  /**
   * Eureka is trusted to say who is UP, not where traffic may go: an address
   * outside the upstream policy is skipped rather than proxied to.
   */
  private allowedInstances(
    appName: string,
    instances: EurekaInstance[],
  ): EurekaInstance[] {
    const allowed = instances.filter((i) =>
      this.policy.isAllowed(i.ipAddr, i.port),
    );
    const rejected = instances.length - allowed.length;
    if (rejected > 0) {
      this.metrics.recordRejectedInstances(appName, rejected);
      for (const i of instances) {
        if (this.policy.isAllowed(i.ipAddr, i.port)) continue;
        const key = `${appName}|${String(i.ipAddr)}:${String(i.port)}`;
        if (this.loggedRejections.has(key)) continue;
        if (this.loggedRejections.size >= MAX_LOGGED_REJECTIONS) {
          this.loggedRejections.clear();
        }
        this.loggedRejections.add(key);
        this.logger.warn(
          `Skipping ${appName} instance outside the upstream policy: ${String(i.ipAddr)}:${String(i.port)}`,
        );
      }
    }
    return allowed;
  }

  private recordLookup(appName: string, startedAt: bigint, ok: boolean): void {
    const seconds = Number(process.hrtime.bigint() - startedAt) / 1e9;
    this.metrics.recordEurekaLookup(appName, seconds, ok);
  }
}
