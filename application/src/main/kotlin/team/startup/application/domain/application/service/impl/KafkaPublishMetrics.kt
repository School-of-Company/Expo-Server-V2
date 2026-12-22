package team.startup.application.domain.application.service.impl

import io.micrometer.core.instrument.MeterRegistry
import org.springframework.stereotype.Component

/** Kafka 발행 결과를 `kafka.events.published`(Prometheus `kafka_events_published_total`)에 topic·result 태그로 센다. */
@Component
class KafkaPublishMetrics(
    private val meterRegistry: MeterRegistry,
) {
    /** 브로커 응답까지 기다리는 [send]가 끝나면 success, 예외를 던지면 failure로 세고 예외는 그대로 던진다. */
    fun <T> record(
        topic: String,
        send: () -> T,
    ): T {
        val result =
            try {
                send()
            } catch (exception: Exception) {
                count(topic, "failure")
                throw exception
            }
        count(topic, "success")
        return result
    }

    private fun count(
        topic: String,
        result: String,
    ) {
        meterRegistry.counter("kafka.events.published", "topic", topic, "result", result).increment()
    }
}
