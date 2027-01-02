package team.startup.expo.domain.expo.service

import org.springframework.beans.factory.annotation.Value
import org.springframework.context.annotation.Lazy
import org.springframework.http.HttpStatus
import org.springframework.stereotype.Component
import team.startup.expo.global.client.AdminUserClient
import team.startup.expo.global.client.Downstream
import team.startup.expo.global.client.DownstreamCircuitBreakers
import team.startup.expo.global.client.InternalServiceClient
import team.startup.expo.global.exception.ExpectedException
import tools.jackson.core.JacksonException
import tools.jackson.databind.ObjectMapper

@Component
class AdminAuthorityClient(
    @Value("\${expo.standard.user-service-url:}") private val userServiceUrl: String,
    @Lazy private val users: AdminUserClient,
    breakers: DownstreamCircuitBreakers,
    private val mapper: ObjectMapper = ObjectMapper(),
) : InternalServiceClient(
        breakers,
        notConfiguredMessage = UNAVAILABLE,
        interruptedMessage = UNAVAILABLE,
        unreachableMessage = UNAVAILABLE,
    ) {
    fun requireCurrentAdmin(authorization: String) {
        isSuperAdmin(authorization)
    }

    fun isSuperAdmin(authorization: String): Boolean {
        try {
            call(Downstream.USER, userServiceUrl, token = null, idempotent = true) { users.current(authorization) }.use { response ->
                return when (response.status()) {
                    200 -> {
                        response.body()?.asInputStream()?.use { input ->
                            val body = mapper.readTree(input)
                            body?.get("superAdmin")?.takeIf { it.isBoolean }?.asBoolean() ?: false
                        } ?: false
                    }

                    401 -> {
                        throw ExpectedException(HttpStatus.UNAUTHORIZED, "관리자 인증이 유효하지 않습니다.")
                    }

                    403 -> {
                        throw ExpectedException(HttpStatus.FORBIDDEN, "접근 권한이 없습니다.")
                    }

                    else -> {
                        unavailable()
                    }
                }
            }
        } catch (exception: JacksonException) {
            unavailable()
        }
    }

    private fun unavailable(): Nothing = throw ExpectedException(HttpStatus.SERVICE_UNAVAILABLE, UNAVAILABLE)

    private companion object {
        const val UNAVAILABLE = "현재 관리자 권한을 확인할 수 없습니다."
    }
}
