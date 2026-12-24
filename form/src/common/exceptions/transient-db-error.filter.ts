import { type ArgumentsHost, Catch, Logger } from '@nestjs/common';
import { DicoshotExceptionFilter } from 'dicoshot-nest';
import { TemporarilyUnavailableException } from './domain.exception.js';
import { isTransientDbError } from './postgres-error.util.js';

const logger = new Logger('TransientDbErrorFilter');

/**
 * 아무도 처리하지 않은 일시적 DB 오류({@link isTransientDbError})를 500 대신 503으로 응답한다. 나머지 예외는 Dicoshot
 * 필터가 그대로 처리한다.
 *
 * Nest는 나중에 등록한 전역 필터를 먼저 고르고, `AppModule`의 `APP_FILTER`는 Dicoshot의 catch-all보다 먼저 등록된다.
 * 그래서 이 필터는 Dicoshot 모듈의 provider 끝에 등록한다(`app.module.ts`). 상속한 이유는 503으로 바꾼 뒤에도 Discord
 * 알림이 지금과 같은 설정으로 나가게 하기 위해서다. Dicoshot은 로그를 남기지 않으므로 원본 오류는 여기서 남긴다.
 */
@Catch()
export class TransientDbErrorFilter extends DicoshotExceptionFilter {
  override catch(exception: unknown, host: ArgumentsHost): void {
    if (!isTransientDbError(exception)) {
      super.catch(exception, host);
      return;
    }

    logger.error(exception);
    super.catch(new TemporarilyUnavailableException(exception as Error), host);
  }
}
