package team.startup.spo

import org.junit.jupiter.api.Test
import org.springframework.beans.factory.annotation.Autowired
import org.springframework.boot.test.context.SpringBootTest
import org.springframework.http.HttpStatus
import org.springframework.test.context.DynamicPropertyRegistry
import org.springframework.test.context.DynamicPropertySource
import team.startup.spo.global.client.ClientsProperties
import team.startup.spo.global.client.expo.ExpoApi
import team.startup.spo.global.client.form.FormApi
import team.startup.spo.global.exception.ExpectedException
import team.startup.spo.support.TestJwt
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse

// 연동 주소·토큰 없이도 기동하고(이 컨텍스트가 뜨는 것 자체가 증거), 호출할 때만 503이다
@SpringBootTest(
    properties = ["clients.expo.url=", "clients.expo.internal-token=", "clients.form.url=", "clients.form.internal-token="],
)
class ClientsUnconfiguredTests(
    @Autowired private val expoApi: ExpoApi,
    @Autowired private val formApi: FormApi,
) {
    @Test
    fun `calling an unconfigured provider answers 503`() {
        assertEquals(HttpStatus.SERVICE_UNAVAILABLE, assertFailsWith<ExpectedException> { expoApi.expo("e1") }.status)
        assertEquals(
            HttpStatus.SERVICE_UNAVAILABLE,
            assertFailsWith<ExpectedException> { formApi.publicSurveyAnswerPage("e1", null, 1) }.status,
        )
    }

    @Test
    fun `a url without a token fails at startup`() {
        assertFailsWith<IllegalArgumentException> {
            ClientsProperties(expo = ClientsProperties.Provider(url = "http://localhost:1"))
        }
    }

    @Test
    fun `provider toString hides the internal token`() {
        assertFalse(
            ClientsProperties(expo = ClientsProperties.Provider("http://localhost:1", "real-token")).toString().contains("real-token"),
        )
    }

    companion object {
        @JvmStatic
        @DynamicPropertySource
        fun properties(registry: DynamicPropertyRegistry) {
            registry.add("JWT_PUBLIC_KEY") { TestJwt.publicKeyPem }
        }
    }
}
