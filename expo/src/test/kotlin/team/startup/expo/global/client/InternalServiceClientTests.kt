package team.startup.expo.global.client

import feign.Request
import feign.RequestTemplate
import feign.Response
import io.kotest.matchers.shouldBe
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import org.springframework.http.HttpStatus
import team.startup.expo.global.exception.ExpectedException
import java.io.IOException

/** 부모가 맡은 설정 확인과 503 변환만 확인한다. 회로와 재시도는 [DownstreamCircuitBreakersTests]가 확인한다. */
class InternalServiceClientTests {
    private class FormCaller : InternalServiceClient(DownstreamCircuitBreakers(), "설정 없음", "중단", "연결 실패") {
        fun send(
            baseUrl: String = "http://form",
            token: String? = "token",
            block: () -> Response,
        ): Response = call(Downstream.FORM, baseUrl, token, block = block)

        fun sendWithOwnMessages(block: () -> Response): Response =
            call(
                Downstream.FORM,
                "http://form",
                "token",
                interruptedMessage = "삭제 중단",
                unreachableMessage = "삭제 연결 실패",
                block = block,
            )
    }

    private val client = FormCaller()
    private var sent = 0

    @Test
    fun `주소나 토큰이 비어 있으면 보내지 않고 503으로 끝낸다`() {
        unavailableMessage { client.send(baseUrl = "") { respond(200) } } shouldBe "설정 없음"
        unavailableMessage { client.send(token = " ") { respond(200) } } shouldBe "설정 없음"
        sent shouldBe 0
    }

    @Test
    fun `공개 API는 토큰 없이 보내고 응답은 상태 코드와 상관없이 그대로 돌려준다`() {
        client.send(token = null) { respond(404) }.status() shouldBe 404
        client.send { respond(500) }.status() shouldBe 500
        sent shouldBe 2
    }

    @Test
    fun `연결하지 못하면 503으로 끝낸다`() {
        unavailableMessage { client.send { throw IOException("refused") } } shouldBe "연결 실패"
        unavailableMessage { client.sendWithOwnMessages { throw IOException("refused") } } shouldBe "삭제 연결 실패"
    }

    @Test
    fun `호출 중에 중단되면 503으로 끝내고 스레드의 중단 상태를 남긴다`() {
        unavailableMessage { client.send { throw InterruptedException() } } shouldBe "중단"
        Thread.interrupted() shouldBe true
        unavailableMessage { client.sendWithOwnMessages { throw InterruptedException() } } shouldBe "삭제 중단"
        Thread.interrupted() shouldBe true
    }

    private fun unavailableMessage(block: () -> Unit): String {
        val exception = assertThrows(ExpectedException::class.java) { block() }
        exception.status shouldBe HttpStatus.SERVICE_UNAVAILABLE
        return exception.message
    }

    private fun respond(status: Int): Response {
        sent++
        return Response
            .builder()
            .status(status)
            .request(Request.create(Request.HttpMethod.GET, "http://form", emptyMap(), null, Charsets.UTF_8, RequestTemplate()))
            .build()
    }
}
