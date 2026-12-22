import * as crypto from 'node:crypto';
import * as jwt from 'jsonwebtoken';
import { verifyAccessToken } from '../auth/jwt-verify';
import { isPublicPath } from '../auth/public-path.matcher';
import type { GatewayConfig } from '../bootstrap/gateway-config.types';
import { GatewayConfigService } from './gateway-config.service';

const { publicKey, privateKey } = crypto.generateKeyPairSync('rsa', {
  modulusLength: 2048,
});

const baseConfig: GatewayConfig = {
  jwt: {
    publicKey: publicKey.export({ type: 'spki', format: 'pem' }).toString(),
  },
  eureka: { serviceUrl: 'http://localhost:8761/eureka' },
  routing: { prefixes: { '/forms': 'expo-form-server' } },
};

describe('GatewayConfigService.getPublicPaths', () => {
  it('returns the configured list when present', () => {
    const service = new GatewayConfigService({
      ...baseConfig,
      publicPaths: ['/health', 'POST /auth'],
    });
    expect(service.getPublicPaths()).toEqual(['/health', 'POST /auth']);
  });

  describe('default (publicPaths omitted)', () => {
    const publicPaths = new GatewayConfigService(baseConfig).getPublicPaths();

    it('opens health, sign-up, sign-in and token reissue', () => {
      expect(isPublicPath('/health', publicPaths, 'GET')).toBe(true);
      expect(isPublicPath('/auth', publicPaths, 'POST')).toBe(true);
      expect(isPublicPath('/auth/signin', publicPaths, 'POST')).toBe(true);
      expect(isPublicPath('/auth', publicPaths, 'PATCH')).toBe(true);
    });

    it('keeps logout (DELETE /auth) protected', () => {
      expect(isPublicPath('/auth', publicPaths, 'DELETE')).toBe(false);
    });

    it('does not open other methods or sub-paths of /auth', () => {
      expect(isPublicPath('/auth', publicPaths, 'GET')).toBe(false);
      expect(isPublicPath('/auth/withdraw', publicPaths, 'POST')).toBe(false);
    });
  });
});

describe('GatewayConfigService.getJwtPublicKey', () => {
  afterEach(() => jest.restoreAllMocks());

  it('creates the key object once for many verifications', () => {
    const createPublicKey = jest.spyOn(crypto, 'createPublicKey');
    const service = new GatewayConfigService(baseConfig);
    const key = service.getJwtPublicKey();
    const token = jwt.sign({ sub: 'user-1' }, privateKey, {
      algorithm: 'RS256',
      expiresIn: '5m',
    });

    expect(key).toBeInstanceOf(crypto.KeyObject);
    for (let i = 0; i < 5; i++) {
      expect(service.getJwtPublicKey()).toBe(key);
      expect(verifyAccessToken(token, service.getJwtPublicKey()).sub).toBe(
        'user-1',
      );
    }
    expect(createPublicKey).toHaveBeenCalledTimes(1);
  });

  it('fails at construction on an invalid PEM without exposing the value', () => {
    const create = () =>
      new GatewayConfigService({
        ...baseConfig,
        jwt: { publicKey: 'not-a-pem' },
      });
    expect(create).toThrow(
      'Invalid gateway config: jwt.publicKey must be a valid PEM public key',
    );
    expect(create).not.toThrow('not-a-pem');
  });
});
