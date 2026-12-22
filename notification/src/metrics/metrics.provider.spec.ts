import { createAppConfig } from '../../test/fixtures/app-config.fixture';
import { MetricsProvider } from './metrics.provider';

describe('MetricsProvider.countPublish', () => {
  it('성공과 실패를 topic·result 라벨로만 센다', async () => {
    const metrics = new MetricsProvider(createAppConfig());

    await metrics.countPublish('t1', () => Promise.resolve());
    await metrics.countPublish('t1', () => Promise.resolve());
    await expect(
      metrics.countPublish('t2', () => Promise.reject(new Error('down'))),
    ).rejects.toThrow('down');

    const body = await metrics.registry.getSingleMetricAsString(
      'kafka_events_published_total',
    );
    expect(body).toContain(
      'kafka_events_published_total{topic="t1",result="success"} 2',
    );
    expect(body).toContain(
      'kafka_events_published_total{topic="t2",result="failure"} 1',
    );
    expect(body).not.toContain('topic="t1",result="failure"');
  });
});
