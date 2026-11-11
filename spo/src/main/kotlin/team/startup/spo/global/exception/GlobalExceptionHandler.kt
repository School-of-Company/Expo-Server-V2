package team.startup.spo.global.exception

import org.springframework.http.HttpHeaders
import org.springframework.http.HttpStatus
import org.springframework.http.HttpStatusCode
import org.springframework.http.MediaType
import org.springframework.http.ResponseEntity
import org.springframework.web.bind.annotation.ExceptionHandler
import org.springframework.web.bind.annotation.RestControllerAdvice
import org.springframework.web.client.RestClientException
import org.springframework.web.context.request.WebRequest
import org.springframework.web.servlet.mvc.method.annotation.ResponseEntityExceptionHandler
import team.startup.spo.global.client.ProviderException

@RestControllerAdvice
class GlobalExceptionHandler : ResponseEntityExceptionHandler() {
    @ExceptionHandler(ExpectedException::class)
    fun handleExpectedException(exception: ExpectedException): ResponseEntity<ErrorResponse> =
        errorResponse(exception.status, exception.message)

    // 상대 서비스 장애·연결 실패·응답 해석 실패. 상대 응답 본문은 로그와 응답에 넣지 않는다
    @ExceptionHandler(ProviderException::class, RestClientException::class)
    fun handleProviderFailure(exception: Exception): ResponseEntity<ErrorResponse> {
        logger.warn("Provider call failed: ${exception.message}")
        return errorResponse(HttpStatus.BAD_GATEWAY, "연동 서비스 호출에 실패했습니다.")
    }

    @ExceptionHandler(Exception::class)
    fun handleUnexpected(exception: Exception): ResponseEntity<ErrorResponse> {
        logger.error("Unhandled API exception", exception)
        return errorResponse(HttpStatus.INTERNAL_SERVER_ERROR, "서버 오류가 발생했습니다.")
    }

    // Spring MVC 기본 예외(400, 404, 405, 415 등, 경로·쿼리 숫자 변환 실패 포함)는 원래 상태 코드를 유지하고 응답 형식만 맞춘다
    override fun handleExceptionInternal(
        ex: Exception,
        body: Any?,
        headers: HttpHeaders,
        statusCode: HttpStatusCode,
        request: WebRequest,
    ): ResponseEntity<Any> {
        val message = if (statusCode.value() == HttpStatus.BAD_REQUEST.value()) "잘못된 요청입니다." else "요청을 처리할 수 없습니다."
        return ResponseEntity
            .status(statusCode)
            .headers(headers)
            .contentType(MediaType.APPLICATION_JSON)
            .body(ErrorResponse(status = statusCode.value(), message = message))
    }

    private fun errorResponse(
        status: HttpStatus,
        message: String,
    ): ResponseEntity<ErrorResponse> =
        ResponseEntity
            .status(status)
            // Accept가 JSON이 아니어도 오류 본문은 항상 JSON으로 쓴다(안 정하면 406 처리 중 본문이 비어 나간다)
            .contentType(MediaType.APPLICATION_JSON)
            .body(ErrorResponse(status = status.value(), message = message))
}
