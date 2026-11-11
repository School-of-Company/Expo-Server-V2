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
import org.springframework.web.client.RestClientException
import team.startup.spo.global.client.ProviderException
import team.startup.spo.global.client.expo.ExpoApi
import team.startup.spo.global.client.form.FormApi
import team.startup.spo.global.security.SecurityConfig
import team.startup.spo.support.StubProvider
import team.startup.spo.support.TestJwt
import tools.jackson.databind.json.JsonMapper
import java.net.URI
import java.net.http.HttpClient
import java.net.http.HttpRequest
import java.net.http.HttpResponse
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

// 로컬 Compose PostgreSQL이 떠 있어야 한다(CI도 같은 Compose를 쓴다). Expo·Form은 StubProvider가 대신한다.
@ExtendWith(OutputCaptureExtension::class)
@SpringBootTest(webEnvironment = SpringBootTest.WebEnvironment.RANDOM_PORT)
class ExpoSpoServerApplicationTests(
    @Value("\${local.server.port}") private val port: Int,
    @Autowired private val jdbc: JdbcTemplate,
    @Autowired private val expoApi: ExpoApi,
    @Autowired private val formApi: FormApi,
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

    @Test
    fun `expo api sends the internal token and maps the response`() {
        val expo = expoApi.expo("e1")
        assertEquals("예시 박람회", expo.title)
        assertEquals("2030-01-01", expo.startedDay)
        assertEquals("2030-01-02", expo.finishedDay)
        assertNull(expo.location)
        val received = StubProvider.requests.last { it.path == "/internal/expo/e1" }
        assertEquals(StubProvider.TOKEN, received.internalToken)
    }

    @Test
    fun `admin access forwards the caller authorization`() {
        val access = expoApi.adminAccess("e1", "Bearer caller-token")
        assertEquals(1L, access.adminId)
        assertEquals("APPLICATION_READ", access.permission)
        val received = StubProvider.requests.last { it.path == "/internal/expo/e1/admin-access" }
        assertEquals("Bearer caller-token", received.authorization)
        assertEquals(StubProvider.TOKEN, received.internalToken)
    }

    @Test
    fun `provider errors and timeouts become ProviderException`() {
        assertEquals(404, assertFailsWith<ProviderException> { expoApi.expo("missing") }.status)
        assertEquals(500, assertFailsWith<ProviderException> { expoApi.expo("broken") }.status)
        assertNull(assertFailsWith<ProviderException> { expoApi.expo("slow") }.status)
    }

    @Test
    fun `a 2xx response that cannot be read is a provider failure, not a null result`() {
        // 필수 필드가 빠진 본문
        assertFailsWith<RestClientException> { expoApi.expo("malformed") }
        // 빈 본문: 프록시가 non-null 반환형에 null을 돌려주면 안 된다
        assertFailsWith<RestClientException> { expoApi.expo("empty") }
    }

    @Test
    fun `unhandled provider failure answers 502 without the upstream body`(output: CapturedOutput) {
        listOf("broken", "malformed", "empty").forEach {
            get("/spo/test/expo/$it", TestJwt.token("ROLE_ADMIN")).assertError(502, "연동 서비스 호출에 실패했습니다.")
        }
        assertTrue(output.out.contains("Provider call failed"))
        assertFalse(output.all.contains("secret"))
    }

    @Test
    fun `form api reads a cursor page`() {
        val first = formApi.publicSurveyAnswerPage("e1", null, 1000)
        assertEquals("s1", first.survey.id)
        assertEquals(1L, first.totalCount)
        assertEquals(
            "체험이 좋았어요",
            first.answers
                .single()
                .answers["1"]
                .asString(),
        )
        assertEquals("c2", first.nextCursor)
        assertEquals("limit=1000", StubProvider.requests.last { it.path.startsWith("/internal/surveys") }.query)

        formApi.publicSurveyAnswerPage("e1", "c2", 1000)
        val second = StubProvider.requests.last { it.path.startsWith("/internal/surveys") }
        assertEquals("cursor=c2&limit=1000", second.query)
        assertEquals(StubProvider.TOKEN, second.internalToken)
    }

    companion object {
        @JvmStatic
        @DynamicPropertySource
        fun properties(registry: DynamicPropertyRegistry) {
            registry.add("JWT_PUBLIC_KEY") { TestJwt.publicKeyPem }
            registry.add("clients.read-timeout") { "500ms" }
            listOf("expo", "form").forEach {
                registry.add("clients.$it.url") { StubProvider.url }
                registry.add("clients.$it.internal-token") { StubProvider.TOKEN }
            }
        }
    }
}
