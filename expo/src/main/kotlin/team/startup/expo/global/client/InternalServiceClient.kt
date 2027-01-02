package team.startup.expo.global.client

import feign.Response
import org.springframework.http.HttpStatus
import team.startup.expo.global.exception.ExpectedException
import java.io.IOException

/**
 * 다른 서비스를 HTTP로 부르는 클래스의 부모다. 설정 확인, 서킷브레이커, 보내지 못한 호출을 503으로 바꾸는 일을 맡는다.
 * 같은 상태 코드도 호출마다 뜻이 다르므로 응답은 해석하지 않고 그대로 돌려준다.
 */
abstract class InternalServiceClient(
    private val downstreamCircuitBreakers: DownstreamCircuitBreakers,
    private val notConfiguredMessage: String,
    private val interruptedMessage: String = "내부 연동이 중단됐습니다.",
    private val unreachableMessage: String = "내부 서비스에 연결할 수 없습니다.",
) {
    protected fun requireConfigured(vararg settings: String?) {
        if (settings.any { it?.isBlank() == true }) {
            throw ExpectedException(HttpStatus.SERVICE_UNAVAILABLE, notConfiguredMessage)
        }
    }

    /** [token]은 설정이 비었는지만 본다. 헤더는 Feign 설정이 붙인다. 토큰이 필요 없는 공개 API는 `null`을 준다. */
    protected fun call(
        downstream: Downstream,
        baseUrl: String,
        token: String?,
        idempotent: Boolean = false,
        interruptedMessage: String = this.interruptedMessage,
        unreachableMessage: String = this.unreachableMessage,
        block: () -> Response,
    ): Response {
        requireConfigured(baseUrl, token)
        try {
            return downstreamCircuitBreakers.call(downstream, idempotent, block)
        } catch (exception: InterruptedException) {
            Thread.currentThread().interrupt()
            throw ExpectedException(HttpStatus.SERVICE_UNAVAILABLE, interruptedMessage)
        } catch (exception: IOException) {
            throw ExpectedException(HttpStatus.SERVICE_UNAVAILABLE, unreachableMessage)
        }
    }
}
