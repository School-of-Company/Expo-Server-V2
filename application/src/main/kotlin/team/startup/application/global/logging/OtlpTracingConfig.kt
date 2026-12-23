package team.startup.application.global.logging

import org.springframework.beans.factory.annotation.Value
import org.springframework.boot.autoconfigure.condition.ConditionalOnExpression
import org.springframework.boot.micrometer.tracing.opentelemetry.autoconfigure.otlp.OtlpTracingConnectionDetails
import org.springframework.context.annotation.Bean
import org.springframework.context.annotation.Configuration

/**
 * `OTLP_TRACING_ENDPOINT`(예: `http://<alloy-host>:4318/v1/traces`)가 있을 때만 span을 OTLP/HTTP로 내보낸다. 비었거나 없으면 exporter를 만들지 않는다.
 * Boot 속성 `management.opentelemetry.tracing.export.otlp.endpoint`는 값이 비어도 exporter를 만들다 기동에 실패하므로 쓰지 않는다.
 */
@Configuration(proxyBeanMethods = false)
@ConditionalOnExpression("!'\${OTLP_TRACING_ENDPOINT:}'.isBlank()")
class OtlpTracingConfig {
    @Bean
    fun otlpTracingConnectionDetails(
        @Value("\${OTLP_TRACING_ENDPOINT}") endpoint: String,
    ): OtlpTracingConnectionDetails = OtlpTracingConnectionDetails { endpoint.trim() }
}
