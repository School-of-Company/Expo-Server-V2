package team.startup.application

import io.kotest.matchers.shouldBe
import org.junit.jupiter.api.Test
import org.springframework.boot.micrometer.tracing.opentelemetry.autoconfigure.otlp.OtlpTracingConnectionDetails
import org.springframework.boot.micrometer.tracing.opentelemetry.autoconfigure.otlp.Transport
import org.springframework.boot.test.context.runner.ApplicationContextRunner
import team.startup.application.global.logging.OtlpTracingConfig

class OtlpTracingConfigTests {
    private val runner = ApplicationContextRunner().withUserConfiguration(OtlpTracingConfig::class.java)

    @Test
    fun `OTLP_TRACING_ENDPOINT가 없거나 비어 있으면 span exporter 연결 정보를 만들지 않는다`() {
        runner.run { it.getBeansOfType(OtlpTracingConnectionDetails::class.java).size shouldBe 0 }
        runner.withPropertyValues("OTLP_TRACING_ENDPOINT=").run {
            it.getBeansOfType(OtlpTracingConnectionDetails::class.java).size shouldBe 0
        }
    }

    @Test
    fun `OTLP_TRACING_ENDPOINT가 있으면 그 주소로 span을 내보낸다`() {
        runner.withPropertyValues("OTLP_TRACING_ENDPOINT=http://alloy:4318/v1/traces").run {
            it.getBean(OtlpTracingConnectionDetails::class.java).getUrl(Transport.HTTP) shouldBe "http://alloy:4318/v1/traces"
        }
    }
}
