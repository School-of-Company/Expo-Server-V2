import { Injectable, Logger } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';

const REQUEST_TIMEOUT_MS = 10_000;
const APPLICATION_NAME = 'expo-form-server';
/** 429·5xx·연결 오류는 두 번 더 보낸다(Dicoshot과 같다). */
const MAX_ATTEMPTS = 3;
const DEFAULT_RETRY_DELAY_MS = 1000;
const MAX_RETRY_DELAY_MS = 10_000;

const COLORS = {
  info: 0x34_98_db,
  warning: 0xf3_9c_12,
} as const;

export type DiscordMessage = {
  title: string;
  description: string;
  color?: keyof typeof COLORS;
  fields?: Array<{ name: string; value: string; inline?: boolean }>;
};

/**
 * `DISCORD_WEBHOOK_URL`로 업무 알림을 보낸다. 처리되지 않은 예외 알림은 보내지 않는다(ERROR 로그 → Grafana가 맡는다).
 *
 * 429·5xx·연결 오류는 `Retry-After`(상한 10초)를 따라 두 번 더 보낸다. 실패해도 던지지 않고 false를 돌려준다. 웹훅이 없으면 보내지 않고 true를 돌려준다.
 */
@Injectable()
export class DiscordWebhookClient {
  private readonly logger = new Logger(DiscordWebhookClient.name);

  constructor(private readonly config: ConfigService) {}

  async send(message: DiscordMessage): Promise<boolean> {
    const url = this.config.get<string>('DISCORD_WEBHOOK_URL') ?? '';
    if (url === '') {
      return true;
    }

    const payload = JSON.stringify({
      // 본문에 `@everyone`·멘션이 섞여도 아무도 호출하지 않는다.
      // eslint-disable-next-line @typescript-eslint/naming-convention -- Discord API 필드 이름
      allowed_mentions: { parse: [] },
      embeds: [
        {
          title: message.title,
          description: message.description,
          color: COLORS[message.color ?? 'info'],
          fields: message.fields ?? [],
          footer: { text: APPLICATION_NAME },
          timestamp: new Date().toISOString(),
        },
      ],
    });

    for (let attempt = 1; ; attempt++) {
      // eslint-disable-next-line no-await-in-loop -- 재시도는 순서대로 보내야 한다.
      const delayMs = await this.post(url, payload);
      if (delayMs === undefined) {
        return true;
      }

      if (delayMs === false || attempt >= MAX_ATTEMPTS) {
        return false;
      }

      // eslint-disable-next-line no-await-in-loop -- 재시도 사이에 기다린다.
      await new Promise((resolve) => {
        setTimeout(resolve, delayMs);
      });
    }
  }

  /** 성공이면 undefined, 다시 보낼 수 있으면 기다릴 시간(ms), 아니면 false를 돌려준다. */
  private async post(
    url: string,
    payload: string,
  ): Promise<number | false | undefined> {
    try {
      const response = await fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: payload,
        signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
      });
      if (response.ok) {
        return undefined;
      }

      this.logger.error(`Discord 웹훅이 ${response.status}로 응답했습니다.`);
      if (response.status !== 429 && response.status < 500) {
        return false;
      }

      const retryAfterSeconds = Number(response.headers.get('Retry-After'));
      return Number.isFinite(retryAfterSeconds) && retryAfterSeconds > 0
        ? Math.min(retryAfterSeconds * 1000, MAX_RETRY_DELAY_MS)
        : DEFAULT_RETRY_DELAY_MS;
    } catch (error) {
      this.logger.error(
        `Discord 웹훅에 연결하지 못했습니다: ${error instanceof Error ? error.name : String(error)}`,
      );
      return DEFAULT_RETRY_DELAY_MS;
    }
  }
}
