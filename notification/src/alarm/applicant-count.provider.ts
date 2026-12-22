import { Inject, Injectable, Logger } from '@nestjs/common';
import { z } from 'zod';
import { getInternal, InternalCallError } from '../common/internal-http';
import { ActiveExpo, expoIdSchema } from '../common/expo-internal-api';
import { AppConfig } from '../config/app-config';
import { APP_CONFIG } from '../config/app-config.constants';
import { ExpoReadProvider } from '../expo-projection/expo-read.provider';

const preregisterSummary = z.object({
  expoId: expoIdSchema,
  confirmedUniqueParticipants: z.number().int().nonnegative(),
  waitingParticipants: z.number().int().nonnegative(),
  sessions: z.array(
    z.object({
      sessionId: z.number().int(),
      confirmedParticipants: z.number().int().nonnegative(),
    }),
  ),
});

export interface SessionApplicantCount {
  title: string;
  confirmed: number;
}

export interface ExpoApplicantCount {
  expoId: string;
  title: string;
  /** 행사 전체 고유 확정 인원. 여러 회차에 신청한 사람도 한 명이라 회차별 합과 다를 수 있다. */
  confirmed: number;
  waiting: number;
  sessions: SessionApplicantCount[];
}

export interface ApplicantCountResult {
  counts: ExpoApplicantCount[];
  /** 인원을 조회하지 못한 박람회. 0명과 구분해야 하므로 `counts`에 넣지 않는다. */
  failed: ActiveExpo[];
}

const TIMEOUT_MS = 5_000;
const MAX_CONCURRENT_EXPOS = 5;

@Injectable()
export class ApplicantCountProvider {
  private readonly logger = new Logger(ApplicantCountProvider.name);

  constructor(
    @Inject(APP_CONFIG) private readonly config: AppConfig,
    private readonly expos: ExpoReadProvider,
  ) {}

  isConfigured(): boolean {
    return Boolean(this.expos.isConfigured() && this.application());
  }

  /** 박람회 목록 조회가 실패하면 던지고, 박람회 하나의 조회가 실패하면 그 박람회만 `failed`에 담는다. */
  async findAll(): Promise<ApplicantCountResult> {
    const expos = await this.expos.activeExpos();
    const results: (ExpoApplicantCount | undefined)[] = [];
    const queue = expos.entries();
    const worker = async (): Promise<void> => {
      for (const [index, expo] of queue) {
        results[index] = await this.tryCount(expo);
      }
    };
    await Promise.all(Array.from({ length: MAX_CONCURRENT_EXPOS }, worker));
    return {
      counts: results.filter((count) => count !== undefined),
      failed: expos.filter((_, index) => results[index] === undefined),
    };
  }

  private async tryCount(
    expo: ActiveExpo,
  ): Promise<ExpoApplicantCount | undefined> {
    try {
      return await this.count(expo);
    } catch (error) {
      this.logger.error(
        `박람회 등록 인원 조회 실패(${expo.expoId}): ${error instanceof Error ? error.message : 'unknown'}`,
        error instanceof Error ? error.stack : undefined,
      );
      return undefined;
    }
  }

  // 순차로 부른다. 병렬이면 한쪽이 먼저 실패했을 때 남은 호출이 다음 박람회와 겹쳐 동시 호출 상한을 넘는다.
  private async count({
    expoId,
    title,
  }: ActiveExpo): Promise<ExpoApplicantCount> {
    const summary = await this.summary(expoId);
    const sessionTitles = await this.expos.preregisterSessionTitles(expoId);
    return {
      expoId,
      title,
      confirmed: summary.confirmedUniqueParticipants,
      waiting: summary.waitingParticipants,
      sessions: summary.sessions.map((session) => ({
        title:
          sessionTitles.get(session.sessionId) ?? `회차 ${session.sessionId}`,
        confirmed: session.confirmedParticipants,
      })),
    };
  }

  private async summary(id: string) {
    const connection = this.application();
    if (!connection) throw new InternalCallError('application not configured');
    const { baseUrl, internalToken } = connection;
    const response = await getInternal(
      'application',
      baseUrl,
      `/internal/expos/${encodeURIComponent(id)}/preregistrations/summary`,
      internalToken,
      TIMEOUT_MS,
    );
    const parsed = preregisterSummary.safeParse(await response.json());
    if (!parsed.success || parsed.data.expoId !== id) {
      throw new InternalCallError(
        'application returned an invalid preregistration summary',
      );
    }
    return parsed.data;
  }

  // 리포트 전용 키를 두지 않고 기존 Application 연결을 재사용한다(#68).
  private application() {
    return (
      this.config.promotionOffer?.application ??
      this.config.promotion?.application
    );
  }
}
