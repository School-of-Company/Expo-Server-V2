import {
  type ArgumentsHost,
  Catch,
  HttpException,
  HttpStatus,
  Logger,
} from '@nestjs/common';
import { BaseExceptionFilter } from '@nestjs/core';
import type { Request } from 'express';
import {
  ExternalServiceUnavailableException,
  ProgramFormReservationUnavailableException,
  TemporarilyUnavailableException,
} from './domain.exception.js';
import { isTransientDbError } from './postgres-error.util.js';

/** 의존 서비스 장애라 이 서비스의 버그가 아니다. WARN으로 남겨 Grafana 알림에서 뺀다. */
const DEPENDENCY_FAILURES = [
  ExternalServiceUnavailableException,
  ProgramFormReservationUnavailableException,
];

/** 로그의 경로에서 QR 토큰(`/surveys/qr/:token`)을 가린다. */
export function maskPath(path: string): string {
  return path.replace(/(?<=\/surveys\/qr\/)[^/?]+/u, '***');
}

/**
 * 부모 필터에는 항상 HttpException을 넘긴다. 그래야 부모가 한 번 더 ERROR로 남기지 않고,
 * `statusCode`를 가진 일반 Error(바디 크기·charset 오류 등)의 상태 코드나 내부 메시지가 응답에 나가지 않는다.
 */
function toHttpException(exception: unknown): HttpException {
  if (exception instanceof HttpException) {
    return exception;
  }

  if (isTransientDbError(exception)) {
    return new TemporarilyUnavailableException(exception as Error);
  }

  return new HttpException(
    {
      statusCode: HttpStatus.INTERNAL_SERVER_ERROR,
      message: 'Internal server error',
    },
    HttpStatus.INTERNAL_SERVER_ERROR,
  );
}

/**
 * 처리되지 않은 예외와 5xx를 ERROR 로그로 남긴다. Grafana가 Loki의 ERROR 로그로 Discord에 알린다.
 * 요청 바디(전화번호·설문 답변)는 남기지 않는다. traceId는 로거가 붙인다.
 * 응답은 Nest 기본 필터에 맡겨서 바디 모양이 바뀌지 않는다. 아무도 처리하지 않은 일시적 DB 오류({@link isTransientDbError})는
 * 원본 오류를 ERROR로 남긴 뒤 내부 정보 없이 503으로 응답한다.
 */
@Catch()
export class UnhandledExceptionFilter extends BaseExceptionFilter {
  private readonly logger = new Logger('UnhandledException');

  override catch(exception: unknown, host: ArgumentsHost): void {
    this.log(exception, host);
    super.catch(toHttpException(exception), host);
  }

  private log(exception: unknown, host: ArgumentsHost): void {
    if (host.getType() !== 'http') {
      return;
    }

    const status =
      exception instanceof HttpException
        ? exception.getStatus()
        : HttpStatus.INTERNAL_SERVER_ERROR;
    if (status < 500) {
      return;
    }

    const request = host.switchToHttp().getRequest<Request>();
    const error =
      exception instanceof Error ? exception : new Error(String(exception));
    const message = `${error.constructor.name}: ${error.message} (${request.method} ${maskPath(request.originalUrl.split('?', 1)[0] ?? '')})`;
    if (DEPENDENCY_FAILURES.some((type) => exception instanceof type)) {
      this.logger.warn(message);
      return;
    }

    this.logger.error(message, error.stack);
  }
}
