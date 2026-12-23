package team.startup.application

import io.kotest.matchers.shouldBe
import io.micrometer.observation.Observation
import io.micrometer.observation.ObservationHandler
import io.micrometer.observation.ObservationRegistry
import org.junit.jupiter.api.Test
import org.springframework.http.server.observation.ServerRequestObservationContext
import org.springframework.mock.web.MockHttpServletRequest
import org.springframework.mock.web.MockHttpServletResponse
import team.startup.application.global.logging.ActuatorObservationConfig

class ActuatorObservationConfigTests {
    private val predicate = ActuatorObservationConfig().skipActuatorObservations("/actuator")

    private fun request(path: String) = ServerRequestObservationContext(MockHttpServletRequest("GET", path), MockHttpServletResponse())

    @Test
    fun `액추에이터 요청은 관측하지 않고 다른 요청은 관측한다`() {
        predicate.test("http.server.requests", request("/actuator/prometheus")) shouldBe false
        predicate.test("http.server.requests", request("/actuator/health/readiness")) shouldBe false
        predicate.test("http.server.requests", request("/application/1")) shouldBe true
    }

    @Test
    fun `부모가 없거나 no-op인 Spring Security 관측만 거르고 다른 관측은 그대로 둔다`() {
        val registry =
            ObservationRegistry.create().apply {
                observationConfig().observationHandler(ObservationHandler<Observation.Context> { true })
            }
        val child = Observation.Context().apply { parentObservation = Observation.start("http.server.requests", registry) }
        val filteredChild = Observation.Context().apply { parentObservation = Observation.NOOP }

        predicate.test("spring.security.http.secured.requests", Observation.Context()) shouldBe false
        predicate.test("spring.security.http.secured.requests", filteredChild) shouldBe false
        predicate.test("spring.security.http.secured.requests", child) shouldBe true
        predicate.test("http.client.requests", Observation.Context()) shouldBe true
    }
}
