package team.startup.application

import io.kotest.matchers.shouldBe
import io.micrometer.core.instrument.simple.SimpleMeterRegistry
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import team.startup.application.domain.application.service.impl.KafkaPublishMetrics

class KafkaPublishMetricsTests {
    private val meterRegistry = SimpleMeterRegistry()
    private val kafkaPublishMetrics = KafkaPublishMetrics(meterRegistry)

    private fun count(
        topic: String,
        result: String,
    ) = meterRegistry.counter("kafka.events.published", "topic", topic, "result", result).count()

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
}
