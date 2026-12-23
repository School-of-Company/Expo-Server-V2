import { Injectable, Logger } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';

const REQUEST_TIMEOUT_MS = 10_000;
const APPLICATION_NAME = 'expo-form-server';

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
 * 실패해도 던지지 않고 false를 돌려준다. 웹훅이 없으면 보내지 않고 true를 돌려준다.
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

    try {
      const response = await fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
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
        }),
        signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
      });
      if (response.ok) {
        return true;
      }

      this.logger.error(`Discord 웹훅이 ${response.status}로 응답했습니다.`);
      return false;
    } catch (error) {
      this.logger.error(
        `Discord 웹훅에 연결하지 못했습니다: ${error instanceof Error ? error.name : String(error)}`,
      );
      return false;
    }
  }
}
