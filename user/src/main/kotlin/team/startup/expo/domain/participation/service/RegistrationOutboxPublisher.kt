package team.startup.expo.domain.participation.service

import org.apache.kafka.common.InvalidRecordException
import org.apache.kafka.common.errors.RecordBatchTooLargeException
import org.apache.kafka.common.errors.RecordTooLargeException
import org.slf4j.LoggerFactory
import org.springframework.core.NestedExceptionUtils
import org.springframework.kafka.core.KafkaTemplate
import org.springframework.kafka.support.SendResult
import org.springframework.stereotype.Component
import org.springframework.transaction.support.TransactionTemplate
import team.startup.expo.domain.participation.entity.ParticipationType
import team.startup.expo.domain.participation.entity.RegistrationEventType
import team.startup.expo.domain.participation.entity.RegistrationOutboxEvent
import team.startup.expo.domain.participation.presentation.dto.response.RegistrationCompletedEvent
import team.startup.expo.domain.participation.presentation.dto.response.StandardParticipantCreatedEvent
import team.startup.expo.domain.participation.repository.RegistrationOutboxEventRepository
import team.startup.expo.global.kafka.KafkaPublishMetrics
import team.startup.expo.global.kafka.RegistrationEventProperties
import tools.jackson.core.JacksonException
import tools.jackson.core.type.TypeReference
import tools.jackson.databind.json.JsonMapper
import java.time.LocalDateTime
import java.time.temporal.ChronoUnit
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit

/**
 * 아직 발행하지 않은 아웃박스 이벤트를 Kafka로 보낸다. 오래된 것부터 응답을 기다리지 않고 보낸 뒤 한꺼번에 결과를 기다린다.
 *
 * Kafka 응답을 기다리는 동안에는 행을 잠그지 않는다. 짧은 트랜잭션으로 이벤트를 골라 점유 기한([LEASE_SECONDS]초)을 남기고
 * 커밋한 뒤 트랜잭션 밖에서 보내고, 다시 짧은 트랜잭션으로 결과를 남기며 점유를 푼다. 그래서 박람회 삭제의 DELETE가 발행을
 * 기다리지 않는다. 기한 안에 끝나지 않을 전송은 시작하지 않아(남은 이벤트는 다음 회차에 보낸다) 기한이 지나 다른 릴레이가 같은
 * 이벤트를 가져가는 일을 막고, 결과를 남기기 전에 죽은 릴레이의 이벤트는 기한이 지나면 다시 가져가 같은 `eventId`로 보낸다.
 *
 * 순서는 참가자(`participationType`, `participantId`) 단위로 지킨다. 한 회차에는 참가자당 한 건만 보내고, 한 건이 실패하면
 * 시도 횟수를 올리고 다른 참가자의 이벤트는 계속 보낸다. 레코드 거부가 아닌 실패가 보낸 순서로 연달아 [MAX_FAILURES_IN_ROW]건이면
 * 브로커 장애로 보고 그 뒤의 실패는 시도로 세지 않는다. `send`가 연달아 [MAX_FAILURES_IN_ROW]건 바로 실패하면 새 전송도 멈춘다.
 *
 * 지속 실패는 격리한다([RegistrationOutboxEvent.quarantinedAt]). payload를 읽을 수 없으면 바로, Kafka가 레코드 자체를
 * 거부하면([isRecordRejected]) 시도가 [MAX_ATTEMPTS]번에 이른 그 자리에서 격리하고 다음 이벤트로 넘어간다. 그 밖의 실패는
 * 시도가 [MAX_ATTEMPTS]번에 이르고 같은 회차에 다른 이벤트가 발행됐을 때(브로커는 살아 있고 그 레코드만 실패할 때) 격리한다.
 * 그래서 브로커 장애 동안에는 격리하지 않는다. 격리한 이벤트는 지우거나 발행 완료로 표시하지 않고, 그 참가자의 뒤 이벤트도
 * 계속 멈춘다. `quarantined_at`을 비우면 같은 `eventId`로 다시 발행한다(V17 마이그레이션 참고).
 *
 * 발행 성공 응답을 받은 뒤 커밋 전에 죽으면 같은 이벤트가 다시 나간다. 같은 `eventId`로 나가므로 소비자는
 * `eventId`로 중복을 걸러야 한다. 박람회 삭제는 발행하지 않은 이벤트만 지우므로, 이미 나간 이벤트를 받은 소비자는 처리 전에
 * 참가자가 남아 있는지 확인해야 한다. 발행 중에 박람회가 삭제되면 그 이벤트는 나갈 수 있지만 결과는 남기지 않는다(지운 행을
 * 되살리지 않는다). 조회는 점유 기한과 `SKIP LOCKED`로 인스턴스가 여럿이어도 같은 이벤트를 동시에 보내지 않고, 같은
 * 참가자의 앞선 이벤트가 발행 전이면(다른 인스턴스가 발행 중인 경우 포함) 뒤 이벤트는 조회하지 않으므로 한 회차에 참가자당
 * 한 건씩 나간다.
 */
@Component
class RegistrationOutboxPublisher(
    private val registrationOutboxEventRepository: RegistrationOutboxEventRepository,
    private val kafkaTemplate: KafkaTemplate<String, String>,
    private val kafkaPublishMetrics: KafkaPublishMetrics,
    private val jsonMapper: JsonMapper,
    private val properties: RegistrationEventProperties,
    private val transactionTemplate: TransactionTemplate,
) {
    private val log = LoggerFactory.getLogger(javaClass)

    /** 이번 회차에 발행한 건수를 돌려준다. */
    fun publishPending(): Int {
        // DB는 마이크로초까지 저장하므로 잘라야 결과를 남길 때 점유 기한이 같은지 비교할 수 있다
        val now = LocalDateTime.now().truncatedTo(ChronoUnit.MICROS)
        val claimedUntil = now.plusSeconds(LEASE_SECONDS)
        val events = claim(now, claimedUntil)
        if (events.isEmpty()) return 0
        val published = sendAll(events, claimedUntil.minusSeconds(MAX_SEND_SECONDS))
        transactionTemplate.executeWithoutResult {
            val (succeeded, rest) = events.partition { it.publishedAt != null }
            if (succeeded.isNotEmpty()) {
                registrationOutboxEventRepository.releasePublished(succeeded.map { it.id!! }, claimedUntil, LocalDateTime.now())
            }
            rest.forEach {
                registrationOutboxEventRepository.release(
                    it.id!!,
                    claimedUntil,
                    it.attempts,
                    it.lastError,
                    it.quarantinedAt,
                )
            }
        }
        return published
    }

    private fun claim(
        now: LocalDateTime,
        claimedUntil: LocalDateTime,
    ): List<RegistrationOutboxEvent> =
        transactionTemplate.execute {
            registrationOutboxEventRepository.findPendingForUpdate(BATCH_SIZE, now).onEach { it.claimedUntil = claimedUntil }
        }!!

    /**
     * 점유한 이벤트를 트랜잭션 밖에서 보내고 결과를 [events]에 적는다. 응답을 기다리지 않고 모두 보낸 뒤 한꺼번에 기다린다.
     * [sendDeadline]이 지나면 새 전송을 시작하지 않는다.
     */
    private fun sendAll(
        events: List<RegistrationOutboxEvent>,
        sendDeadline: LocalDateTime,
    ): Int {
        val participants = mutableSetOf<Pair<ParticipationType, Long>>()
        val sendings = mutableListOf<Sending>()
        var sendFailuresInRow = 0
        for (event in events) {
            if (LocalDateTime.now().isAfter(sendDeadline)) break
            // 앞 이벤트의 결과를 아직 모르므로 같은 참가자의 뒤 이벤트는 다음 회차로 미룬다
            if (!participants.add(event.participationType to event.participantId)) continue
            val sending =
                try {
                    send(event)
                } catch (exception: JacksonException) {
                    recordFailure(event, exception)
                    quarantine(event)
                    continue
                }
            sendings += sending
            // 메타데이터를 못 받는 장애는 send가 max.block.ms만큼 막혔다가 실패로 끝난다. 건마다 막히지 않게 새 전송을 멈춘다
            val failedAtOnce = sending.result.isCompletedExceptionally && !isRecordRejected(sending.result.exceptionNow())
            sendFailuresInRow = if (failedAtOnce) sendFailuresInRow + 1 else 0
            if (sendFailuresInRow >= MAX_FAILURES_IN_ROW) break
        }
        // 응답이 온 순서로 판정하면 결과가 같아도 응답 속도에 따라 시도 횟수가 달라진다. 모두 보낸 순서로 판정한다
        val round = Round()
        val waitUntil = System.nanoTime() + TimeUnit.SECONDS.toNanos(SEND_TIMEOUT_SECONDS)
        sendings.forEach { settle(it, round, waitUntil) }
        if (round.published > 0) round.failed.filter { it.attempts >= MAX_ATTEMPTS }.forEach(::quarantine)
        return round.published
    }

    /** [waitUntil](`System.nanoTime()` 기준)까지 응답을 기다려 결과를 적는다. */
    private fun settle(
        sending: Sending,
        round: Round,
        waitUntil: Long,
    ) {
        val event = sending.event
        try {
            kafkaPublishMetrics.record(sending.topic) {
                sending.result.get((waitUntil - System.nanoTime()).coerceAtLeast(0), TimeUnit.NANOSECONDS)
            }
        } catch (exception: Exception) {
            // 레코드 거부는 브로커 장애가 아니므로 연속 실패로 세지 않는다. 세면 거부 두 건이 맨 앞을 계속 막는다
            if (isRecordRejected(exception)) {
                recordFailure(event, exception)
                if (event.attempts >= MAX_ATTEMPTS) quarantine(event)
                return
            }
            // 이미 브로커 장애로 본 뒤의 실패는 그 이벤트 탓이 아니므로 시도로 세지 않고 다음 회차에 다시 보낸다
            if (round.failuresInRow >= MAX_FAILURES_IN_ROW) return
            recordFailure(event, exception)
            round.failed += event
            round.failuresInRow += 1
            return
        }
        round.failuresInRow = 0
        event.publishedAt = LocalDateTime.now()
        round.published += 1
    }

    private fun recordFailure(
        event: RegistrationOutboxEvent,
        exception: Exception,
    ) {
        event.attempts += 1
        // Kafka 오류는 ExecutionException·KafkaProducerException에 감싸여 오므로 원인을 남긴다
        event.lastError = NestedExceptionUtils.getMostSpecificCause(exception).toString().take(MAX_ERROR_LENGTH)
        log.warn("등록 이벤트 발행 실패: eventId={}, attempts={}", event.eventId, event.attempts, exception)
    }

    /** 브로커 상태와 무관하게 그 레코드만 계속 실패하는 오류. */
    private fun isRecordRejected(exception: Throwable): Boolean =
        when (NestedExceptionUtils.getMostSpecificCause(exception)) {
            is RecordTooLargeException, is RecordBatchTooLargeException, is InvalidRecordException -> true
            else -> false
        }

    private fun quarantine(event: RegistrationOutboxEvent) {
        event.quarantinedAt = LocalDateTime.now()
        log.error(
            "등록 이벤트 격리: eventId={}, participant={}:{}, attempts={}",
            event.eventId,
            event.participationType,
            event.participantId,
            event.attempts,
        )
    }

    private fun send(event: RegistrationOutboxEvent): Sending =
        when (event.eventType) {
            RegistrationEventType.REGISTERED -> {
                val participants =
                    event.participantsJson?.let { jsonMapper.readValue(it, object : TypeReference<List<RegisteredParticipant>>() {}) }
                val message =
                    RegistrationCompletedEvent(
                        eventId = event.eventId,
                        expoId = event.expoId,
                        participationType = event.participationType,
                        id = event.participantId,
                        phoneNumber = event.phoneNumber,
                        representativeId = if (participants != null) event.participantId else null,
                        participants = participants,
                    )
                publish(event, properties.registeredTopic, "${event.participationType}:${event.participantId}", message)
            }

            RegistrationEventType.STANDARD_CREATED -> {
                val message = StandardParticipantCreatedEvent(event.eventId, event.expoId, event.participantId)
                publish(event, properties.standardCreatedTopic, "${event.expoId}:${event.participantId}", message)
            }
        }

    private fun publish(
        event: RegistrationOutboxEvent,
        topic: String,
        key: String,
        message: Any,
    ): Sending {
        val value = jsonMapper.writeValueAsString(message)
        val result: CompletableFuture<SendResult<String, String>> =
            try {
                kafkaTemplate.send(topic, key, value)
            } catch (exception: Exception) {
                CompletableFuture.failedFuture(exception)
            }
        return Sending(event, topic, result)
    }

    private class Sending(
        val event: RegistrationOutboxEvent,
        val topic: String,
        val result: CompletableFuture<SendResult<String, String>>,
    )

    /** 한 회차의 집계. */
    private class Round {
        var published = 0
        var failuresInRow = 0
        val failed = mutableListOf<RegistrationOutboxEvent>()
    }

    companion object {
        const val BATCH_SIZE = 50
        private const val SEND_TIMEOUT_SECONDS = 10L

        // 한 건 전송이 걸릴 수 있는 최대 시간. 프로듀서가 메타데이터를 기다리는 max.block.ms(기본 60초)와 응답 대기를 더했다
        private const val MAX_SEND_SECONDS = 60L + SEND_TIMEOUT_SECONDS

        // 한 회차는 (기한 - MAX_SEND_SECONDS) 동안만 새 전송을 시작하고 남은 이벤트는 다음 회차로 미룬다. 처리량이 모자라면 늘린다
        private const val LEASE_SECONDS = 120L
        private const val MAX_ATTEMPTS = 5
        private const val MAX_FAILURES_IN_ROW = 2
        private const val MAX_ERROR_LENGTH = 1000
    }
}
