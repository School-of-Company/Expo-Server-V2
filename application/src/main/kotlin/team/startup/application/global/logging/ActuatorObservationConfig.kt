package team.startup.application.global.logging

import io.micrometer.observation.Observation
import io.micrometer.observation.ObservationPredicate
import org.springframework.beans.factory.annotation.Value
import org.springframework.context.annotation.Bean
import org.springframework.context.annotation.Configuration
import org.springframework.http.server.observation.ServerRequestObservationContext

/**
 * trace는 실제 요청에만 만든다. `/actuator` 요청(헬스체크·Prometheus 수집)은 관측하지 않는다(span, 로그 traceId, http.server.requests 메트릭 없음).
 * `@Scheduled` 실행은 application.yaml의 `management.observations.enable.tasks.scheduled: false`가 끈다.
 */
@Configuration(proxyBeanMethods = false)
class ActuatorObservationConfig {
    @Bean
    fun skipActuatorObservations(
        @Value("\${management.endpoints.web.base-path:/actuator}") basePath: String,
    ): ObservationPredicate =
        ObservationPredicate { name, context ->
            when {
                context is ServerRequestObservationContext -> context.carrier?.requestURI?.startsWith(basePath) != true

                // 거른 요청 안의 Spring Security 관측은 부모가 no-op이라 따로 trace가 된다. 실제 요청 안에서는 항상 http.server.requests가 부모다
                name.startsWith("spring.security.") -> (context.parentObservation as? Observation)?.isNoop == false

                else -> true
            }
        }
}
