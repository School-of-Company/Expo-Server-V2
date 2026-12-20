package team.startup.spo

import org.junit.jupiter.api.Test
import org.junit.jupiter.api.extension.ExtendWith
import org.slf4j.LoggerFactory
import org.springframework.beans.factory.annotation.Autowired
import org.springframework.beans.factory.annotation.Value
import org.springframework.boot.test.context.SpringBootTest
import org.springframework.boot.test.system.CapturedOutput
import org.springframework.boot.test.system.OutputCaptureExtension
import org.springframework.jdbc.core.JdbcTemplate
import tools.jackson.databind.json.JsonMapper
import java.net.URI
import java.net.http.HttpClient
import java.net.http.HttpRequest
import java.net.http.HttpResponse
import kotlin.test.assertEquals
import kotlin.test.assertTrue

// 로컬 Compose PostgreSQL이 떠 있어야 한다(CI도 같은 Compose를 쓴다).
@ExtendWith(OutputCaptureExtension::class)
@SpringBootTest(webEnvironment = SpringBootTest.WebEnvironment.RANDOM_PORT)
class ExpoSpoServerApplicationTests(
    @Value("\${local.server.port}") private val port: Int,
    @Autowired private val jdbc: JdbcTemplate,
) {
    private val http = HttpClient.newHttpClient()

    private fun get(
        path: String,
        accept: String? = null,
    ): HttpResponse<String> {
        val request = HttpRequest.newBuilder(URI("http://127.0.0.1:$port$path"))
        accept?.let { request.header("Accept", it) }
        return http.send(request.build(), HttpResponse.BodyHandlers.ofString())
    }

    private fun HttpResponse<String>.assertError(
        status: Int,
        message: String,
    ) {
        assertEquals(status, statusCode())
        assertEquals("""{"status":$status,"message":"$message"}""", body())
    }

    @Test
    fun `health and prometheus are open without a token`() {
        val health = get("/actuator/health")
        assertEquals(200, health.statusCode())
        assertTrue(health.body().contains(""""status":"UP""""))
        assertEquals(200, get("/actuator/prometheus").statusCode())
    }

    @Test
    fun `flyway applies migrations to the spo schema`() {
        val applied =
            jdbc.queryForObject(
                "SELECT count(*) FROM spo.flyway_schema_history WHERE version = '1' AND success",
                Int::class.java,
            )
        assertEquals(1, applied)
    }

    @Test
    fun `errors share one response shape`() {
        get("/spo/test/conflict").assertError(409, "충돌했습니다.")
        get("/spo/test/boom").assertError(500, "서버 오류가 발생했습니다.")
        get("/spo/test/nope").assertError(404, "요청을 처리할 수 없습니다.")
    }

    @Test
    fun `errors stay JSON when the client does not accept JSON`() {
        get("/spo/test/conflict", accept = "text/plain").assertError(409, "충돌했습니다.")
        get("/spo/test/nope", accept = "text/plain").assertError(404, "요청을 처리할 수 없습니다.")
    }

    @Test
    fun `stdout log line is one JSON object with the standard keys`(output: CapturedOutput) {
        LoggerFactory.getLogger("team.startup.spo.domain.sample.service.SampleService").info("log-format-probe")

        val line = output.out.lines().single { it.contains("log-format-probe") }
        val json = JsonMapper().readTree(line)
        assertEquals("log-format-probe", json["message"].asString())
        assertEquals("INFO", json["level"].asString())
        assertEquals("expo-spo-server", json["service"].asString())
        assertEquals("sample", json["module"].asString())
        assertTrue(json.has("@timestamp"))
    }
}
