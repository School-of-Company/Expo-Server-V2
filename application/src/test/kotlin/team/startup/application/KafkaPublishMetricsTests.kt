package team.startup.application

import io.kotest.matchers.shouldBe
import io.micrometer.core.instrument.simple.SimpleMeterRegistry
import org.apache.kafka.clients.consumer.ConsumerRecord
import org.apache.kafka.clients.producer.ProducerRecord
import org.apache.kafka.clients.producer.RecordMetadata
import org.apache.kafka.common.TopicPartition
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import org.springframework.kafka.KafkaException
import org.springframework.kafka.core.DefaultKafkaProducerFactory
import org.springframework.kafka.core.KafkaTemplate
import org.springframework.kafka.support.SendResult
import team.startup.application.domain.application.service.impl.KafkaPublishMetrics
import java.util.concurrent.CompletableFuture

class KafkaPublishMetricsTests {
    private val meterRegistry = SimpleMeterRegistry()
    private val kafkaPublishMetrics = KafkaPublishMetrics(meterRegistry)

    private fun count(
        topic: String,
        result: String,
    ) = meterRegistry.counter("kafka.events.published", "topic", topic, "result", result).count()

    // 브로커 없이 send 결과만 정하는 템플릿으로 recoverer를 만든다
    private fun deadLetterRecoverer(sendResult: (ProducerRecord<Any, Any>) -> CompletableFuture<SendResult<Any, Any>>) =
        kafkaPublishMetrics.deadLetterRecoverer(
            object : KafkaTemplate<Any, Any>(DefaultKafkaProducerFactory(emptyMap())) {
                override fun send(record: ProducerRecord<Any, Any>) = sendResult(record)
            },
        ) { record, _ -> TopicPartition(record.topic() + ".dlt", -1) }

    private val failedRecord = ConsumerRecord("expo.expo.changed", 0, 0, "key", "value")

    @Test
    fun `발행이 끝나면 토픽의 success를 하나 센다`() {
        kafkaPublishMetrics.record("expo.expo.changed") { "ack" } shouldBe "ack"

        // Prometheus 수집이 service 라벨을 붙이므로 태그는 topic과 result만 둔다
        meterRegistry.meters.map { meter -> meter.id.tags.map { it.key } } shouldBe listOf(listOf("result", "topic"))
        count("expo.expo.changed", "success") shouldBe 1.0
        count("expo.expo.changed", "failure") shouldBe 0.0
    }

    @Test
    fun `발행이 실패하면 토픽의 failure를 하나 세고 예외를 그대로 던진다`() {
        val failure = IllegalStateException("broker down")

        val thrown =
            assertThrows(IllegalStateException::class.java) {
                kafkaPublishMetrics.record("notification.sms.requested") { throw failure }
            }

        (thrown === failure) shouldBe true
        count("notification.sms.requested", "failure") shouldBe 1.0
        count("notification.sms.requested", "success") shouldBe 0.0
    }

    @Test
    fun `dead letter 발행이 끝나면 dead letter 토픽의 success를 하나 센다`() {
        deadLetterRecoverer { record ->
            CompletableFuture.completedFuture(SendResult(record, RecordMetadata(TopicPartition(record.topic(), 0), 0, 0, 0, 0, 0)))
        }.accept(failedRecord, IllegalStateException("handler failed"))

        count("expo.expo.changed.dlt", "success") shouldBe 1.0
        count("expo.expo.changed.dlt", "failure") shouldBe 0.0
    }

    @Test
    fun `dead letter 발행이 실패하면 dead letter 토픽의 failure를 하나 세고 예외를 그대로 던진다`() {
        val recoverer = deadLetterRecoverer { CompletableFuture.failedFuture(IllegalStateException("broker down")) }

        assertThrows(KafkaException::class.java) { recoverer.accept(failedRecord, IllegalStateException("handler failed")) }

        count("expo.expo.changed.dlt", "failure") shouldBe 1.0
        count("expo.expo.changed.dlt", "success") shouldBe 0.0
    }
}
