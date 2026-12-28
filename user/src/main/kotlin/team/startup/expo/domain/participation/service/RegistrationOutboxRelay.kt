package team.startup.expo.domain.participation.service

import org.slf4j.LoggerFactory
import org.springframework.boot.autoconfigure.condition.ConditionalOnProperty
import org.springframework.scheduling.annotation.Scheduled
import org.springframework.stereotype.Component

/**
 * 주기적으로 아웃박스를 비운다. `registration-events.relay.enabled=false`로 끌 수 있다(브로커 없이 도는 테스트용).
 * 한 회차를 가득 채워 모두 발행했으면 남은 이벤트가 있다고 보고 다음 주기를 기다리지 않고 이어서 발행한다.
 * 발행 실패는 다음 주기에 다시 시도하므로 여기서는 기록만 하고 삼킨다.
 */
@Component
@ConditionalOnProperty(prefix = "registration-events.relay", name = ["enabled"], havingValue = "true", matchIfMissing = true)
class RegistrationOutboxRelay(
    private val registrationOutboxPublisher: RegistrationOutboxPublisher,
) {
    private val log = LoggerFactory.getLogger(javaClass)

    @Scheduled(fixedDelayString = "\${registration-events.relay.interval-ms:2000}")
    fun relay() {
        try {
            repeat(MAX_ROUNDS) {
                if (registrationOutboxPublisher.publishPending() < RegistrationOutboxPublisher.BATCH_SIZE) return
            }
        } catch (exception: Exception) {
            log.warn("등록 이벤트 릴레이 실패", exception)
        }
    }

    private companion object {
        // 적체가 길어도 한 번의 실행이 끝나게 회차를 제한한다. 다른 @Scheduled 작업은 따로 둔 스레드에서 돈다(spring.task.scheduling.pool.size)
        const val MAX_ROUNDS = 10
    }
}
