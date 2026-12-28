import { Module } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { createProxyMiddleware } from 'http-proxy-middleware';
import { GatewayConfigService } from '../config/gateway-config.service';
import { MetricsService } from '../metrics/metrics.service';
import { HttpDrain } from './http-drain';
import { LoadBalancerService } from './load-balancer.service';
import { ProxyController } from './proxy.controller';
import { RouteResolverService } from './route-resolver.service';
import { createUpstreamAgent } from './upstream-agent';
import {
  UPSTREAM_CONNECT_TIMEOUT_MS,
  UPSTREAM_TIMEOUT_MS,
} from './upstream-timeout';

jest.mock('./upstream-agent');
jest.mock('http-proxy-middleware');

describe('ProxyController shutdown', () => {
  it('destroys the upstream agent only after the HTTP server has closed', async () => {
    const order: string[] = [];
    jest.mocked(createUpstreamAgent).mockReturnValue({
      destroy: () => order.push('agent destroyed'),
    } as never);

    @Module({
      controllers: [ProxyController],
      providers: [
        RouteResolverService,
        LoadBalancerService,
        MetricsService,
        GatewayConfigService,
        HttpDrain,
        UPSTREAM_CONNECT_TIMEOUT_MS,
        UPSTREAM_TIMEOUT_MS,
      ].map((provide) => ({ provide, useValue: {} })),
    })
    class TestModule {}

    const moduleRef = await Test.createTestingModule({
      imports: [TestModule],
    }).compile();
    const app = moduleRef.createNestApplication({ logger: false });
    await app.init();
    const adapter = app.getHttpAdapter();
    jest.spyOn(adapter, 'close').mockImplementation(() => {
      order.push('http server closed');
      return Promise.resolve();
    });

    await app.close();

    expect(order).toEqual(['http server closed', 'agent destroyed']);
  });

  it.each([
    [true, 'close'],
    [false, 'keep-alive'],
  ])(
    'when draining=%s it answers with `Connection: %s`',
    (draining, expected) => {
      new ProxyController(
        {} as RouteResolverService,
        {} as LoadBalancerService,
        {} as MetricsService,
        {
          getCorsAllowedOrigins: () => undefined,
        } as unknown as GatewayConfigService,
        { draining } as HttpDrain,
        0,
        0,
      );
      const options = jest.mocked(createProxyMiddleware).mock.lastCall![0];
      const proxyRes = { headers: { connection: 'keep-alive' } };

      options.on!.proxyRes!(proxyRes, {}, {});

      expect(proxyRes.headers.connection).toBe(expected);
    },
  );
});
