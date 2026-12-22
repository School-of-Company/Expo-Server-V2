import { createPublicKey, type KeyObject } from 'node:crypto';
import { Inject, Injectable } from '@nestjs/common';
import type {
  DocsConfig,
  GatewayConfig,
  RateLimitConfig,
  RoutingConfig,
} from '../bootstrap/gateway-config.types';
import { InvalidGatewayConfigError } from '../bootstrap/gateway-config.validate';
import type { UpstreamPolicyConfig } from '../proxy/upstream-policy';
import { GATEWAY_CONFIG } from './gateway-config.tokens';
import { DEFAULT_RATE_LIMIT } from './gateway-config.defaults';

@Injectable()
export class GatewayConfigService {
  private readonly jwtPublicKey: KeyObject;

  constructor(@Inject(GATEWAY_CONFIG) private readonly config: GatewayConfig) {
    // Parsed once: given a PEM string, jsonwebtoken re-parses it per request.
    try {
      this.jwtPublicKey = createPublicKey(config.jwt.publicKey);
    } catch {
      throw new InvalidGatewayConfigError(
        'jwt.publicKey must be a valid PEM public key',
      );
    }
  }

  getJwtPublicKey(): KeyObject {
    return this.jwtPublicKey;
  }

  getEureka() {
    return this.config.eureka;
  }

  getRouting(): RoutingConfig {
    return this.config.routing;
  }

  getRateLimit(): RateLimitConfig {
    return this.config.rateLimit ?? DEFAULT_RATE_LIMIT;
  }

  getPublicPaths(): string[] {
    return (
      this.config.publicPaths ?? [
        '/health',
        'POST /auth',
        'POST /auth/signin',
        'PATCH /auth',
      ]
    );
  }

  /** 통합 API 문서 설정. 꺼져 있거나 없으면 `undefined`. */
  getDocs(): DocsConfig | undefined {
    return this.config.docs?.enabled ? this.config.docs : undefined;
  }

  /** Exact allowed browser origins; `undefined` turns CORS and the `Origin` check off. */
  getCorsAllowedOrigins(): readonly string[] | undefined {
    return this.config.cors?.allowedOrigins;
  }

  getUpstream(): UpstreamPolicyConfig | undefined {
    return this.config.upstream;
  }

  getPort(): number | undefined {
    return this.config.port;
  }
}
