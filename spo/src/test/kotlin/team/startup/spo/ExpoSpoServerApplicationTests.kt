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
import org.springframework.security.oauth2.jwt.JwtValidationException
import org.springframework.test.context.DynamicPropertyRegistry
import org.springframework.test.context.DynamicPropertySource
import team.startup.spo.global.security.SecurityConfig
import team.startup.spo.support.TestJwt
import tools.jackson.databind.json.JsonMapper
import java.net.URI
import java.net.http.HttpClient
import java.net.http.HttpRequest
import java.net.http.HttpResponse
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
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
        token: String? = null,
        accept: String? = null,
    ): HttpResponse<String> {
        val request = HttpRequest.newBuilder(URI("http://127.0.0.1:$port$path"))
        token?.let { request.header("Authorization", "Bearer $it") }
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
    fun `spo paths accept only a valid admin token`() {
        get("/spo/test/admin-id").assertError(401, "인증이 필요합니다.")
        get("/spo/test/admin-id", TestJwt.token("ROLE_ADMIN", signedByOtherKey = true)).assertError(401, "인증이 필요합니다.")
        // 발급 수명이 15분을 넘는 토큰은 거절한다
        get("/spo/test/admin-id", TestJwt.token("ROLE_ADMIN", ttlSeconds = 3600)).assertError(401, "인증이 필요합니다.")
        get("/spo/test/admin-id", TestJwt.token("ROLE_USER")).assertError(403, "접근 권한이 없습니다.")

        val admin = get("/spo/test/admin-id", TestJwt.token("ROLE_ADMIN"))
        assertEquals(200, admin.statusCode())
        assertEquals("1", admin.body())
    }

    @Test
    fun `tokens with missing or malformed claims are rejected`() {
        val rejected =
            mapOf(
                "expired" to TestJwt.token("ROLE_ADMIN", issuedSecondsAgo = 1000),
                "no sub" to TestJwt.token("ROLE_ADMIN", subject = null),
                "non-numeric sub" to TestJwt.token("ROLE_ADMIN", subject = "admin"),
                "zero sub" to TestJwt.token("ROLE_ADMIN", subject = "0"),
                "negative sub" to TestJwt.token("ROLE_ADMIN", subject = "-1"),
                "no role" to TestJwt.token(null),
            )
        rejected.forEach { (case, token) ->
            val response = get("/spo/test/admin-id", token)
            assertEquals(401, response.statusCode(), case)
            assertEquals("""{"status":401,"message":"인증이 필요합니다."}""", response.body(), case)
        }
    }

    @Test
    fun `blank role fails token validation instead of throwing while building authorities`() {
        // HTTP로는 구분되지 않는다: 검증을 통과하면 권한 변환에서 예외(500)가 나고 /error 재진입이 401로 덮는다
        val decoder = SecurityConfig(TestJwt.publicKeyPem, JsonMapper.builder().build()).jwtDecoder()
        assertFailsWith<JwtValidationException> { decoder.decode(TestJwt.token("")) }
    }

    @Test
    fun `open actuator paths are GET only`() {
        val head =
            HttpRequest.newBuilder(URI("http://127.0.0.1:$port/actuator/health")).method("HEAD", HttpRequest.BodyPublishers.noBody())
        assertEquals(401, http.send(head.build(), HttpResponse.BodyHandlers.ofString()).statusCode())
    }

    @Test
    fun `blank public key fails startup`() {
        assertFailsWith<IllegalArgumentException> { SecurityConfig(" ", JsonMapper.builder().build()) }
    }

    @Test
    fun `paths outside spo and actuator are denied even for admins`() {
        get("/internal/anything").assertError(401, "인증이 필요합니다.")
        get("/internal/anything", TestJwt.token("ROLE_ADMIN")).assertError(403, "접근 권한이 없습니다.")
        get("/actuator/env", TestJwt.token("ROLE_ADMIN")).assertError(403, "접근 권한이 없습니다.")
    }

    @Test
    fun `errors share one response shape`() {
        val admin = TestJwt.token("ROLE_ADMIN")
        get("/spo/test/conflict", admin).assertError(409, "충돌했습니다.")
        get("/spo/test/boom", admin).assertError(500, "서버 오류가 발생했습니다.")
        get("/spo/test/nope", admin).assertError(404, "요청을 처리할 수 없습니다.")
    }

    @Test
    fun `errors stay JSON when the client does not accept JSON`() {
        val admin = TestJwt.token("ROLE_ADMIN")
        get("/spo/test/conflict", admin, accept = "text/plain").assertError(409, "충돌했습니다.")
        get("/spo/test/nope", admin, accept = "text/plain").assertError(404, "요청을 처리할 수 없습니다.")
        // 인증 거절 응답도 같은 형식이다
        get("/spo/test/conflict", accept = "text/plain").assertError(401, "인증이 필요합니다.")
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

    companion object {
        @JvmStatic
        @DynamicPropertySource
        fun properties(registry: DynamicPropertyRegistry) {
            registry.add("JWT_PUBLIC_KEY") { TestJwt.publicKeyPem }
        }
    }
}
