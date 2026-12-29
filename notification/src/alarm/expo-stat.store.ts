import { Inject, Injectable } from '@nestjs/common';
import { Redis } from 'ioredis';
import { REDIS_CLIENT } from '../redis/redis.constants';

// 다음 자정 리포트가 읽기 전에 사라지지 않을 만큼만 둔다. 끝난 박람회 키는 저절로 정리된다.
const YESTERDAY_TTL_SECONDS = 2 * 24 * 60 * 60;
// ponytail: 인원이 30일 넘게 그대로면 키가 만료되어 한 번 다시 보낸다.
const LAST_SENT_TTL_SECONDS = 30 * 24 * 60 * 60;
// 날짜를 키에 넣어, 스냅샷을 건너뛴 날에 이전 날짜 값이 어제 인원으로 읽히지 않게 한다.
const yesterdayKey = (expoId: string, date: string) =>
  `alarm:yesterday:${expoId}:${date}`;
const lastSentKey = (expoId: string) => `alarm:last-sent:${expoId}`;

@Injectable()
export class ExpoStatStore {
  constructor(@Inject(REDIS_CLIENT) private readonly redis: Redis) {}

  /** `date`(KST) 자정 스냅샷. 없으면 0명과 구분하도록 null이다. */
  async findYesterday(
    expoIds: readonly string[],
    date: string,
  ): Promise<(number | null)[]> {
    if (expoIds.length === 0) return [];
    const values = await this.redis.mget(
      expoIds.map((expoId) => yesterdayKey(expoId, date)),
    );
    return values.map((value) => (value === null ? null : Number(value)));
  }

  async saveYesterday(
    expoId: string,
    confirmed: number,
    date: string,
  ): Promise<void> {
    await this.redis.set(
      yesterdayKey(expoId, date),
      confirmed,
      'EX',
      YESTERDAY_TTL_SECONDS,
    );
  }

  async findLastSent(expoIds: readonly string[]): Promise<(string | null)[]> {
    if (expoIds.length === 0) return [];
    return this.redis.mget(expoIds.map(lastSentKey));
  }

  async saveLastSent(
    entries: readonly { expoId: string; signature: string }[],
  ): Promise<void> {
    await Promise.all(
      entries.map(({ expoId, signature }) =>
        this.redis.set(
          lastSentKey(expoId),
          signature,
          'EX',
          LAST_SENT_TTL_SECONDS,
        ),
      ),
    );
  }
}
