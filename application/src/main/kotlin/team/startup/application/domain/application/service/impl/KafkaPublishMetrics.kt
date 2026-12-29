package team.startup.application.domain.application.service.impl

import io.micrometer.core.instrument.MeterRegistry
import org.apache.kafka.clients.consumer.ConsumerRecord
import org.apache.kafka.clients.producer.ProducerRecord
import org.apache.kafka.common.TopicPartition
import org.springframework.kafka.core.KafkaOperations
import org.springframework.kafka.listener.DeadLetterPublishingRecoverer
import org.springframework.stereotype.Component
import java.util.function.BiFunction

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

    /**
     * dead letter 발행도 실제 dead letter 토픽 이름으로 센다. publish는 브로커 응답을 기다리고 실패하면 예외를 던지므로
     * (failIfSendResultIsError 기본값 true) 한 번 보낼 때 한 번 세며, 예외는 그대로 던져 재시도·복구 동작을 바꾸지 않는다.
     */
    fun deadLetterRecoverer(
        template: KafkaOperations<*, *>,
        destinationResolver: BiFunction<ConsumerRecord<*, *>, Exception, TopicPartition?>,
    ): DeadLetterPublishingRecoverer =
        object : DeadLetterPublishingRecoverer(template, destinationResolver) {
            override fun publish(
                outRecord: ProducerRecord<Any, Any>,
                kafkaTemplate: KafkaOperations<Any, Any>,
                inRecord: ConsumerRecord<*, *>,
            ) {
                record(outRecord.topic()) { super.publish(outRecord, kafkaTemplate, inRecord) }
            }
        }

    private fun count(
        topic: String,
        result: String,
    ) {
        meterRegistry.counter("kafka.events.published", "topic", topic, "result", result).increment()
    }
}
