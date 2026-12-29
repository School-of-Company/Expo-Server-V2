package team.startup.expo.global.security

import jakarta.servlet.http.HttpServletRequest
import jakarta.servlet.http.HttpServletResponse
import org.springframework.http.HttpStatus
import org.springframework.stereotype.Component
import org.springframework.web.method.HandlerMethod
import org.springframework.web.servlet.HandlerInterceptor
import org.springframework.web.servlet.HandlerMapping
import org.springframework.web.servlet.config.annotation.InterceptorRegistry
import org.springframework.web.servlet.config.annotation.WebMvcConfigurer
import team.startup.expo.domain.expo.service.ExpoAccess
import team.startup.expo.domain.expo.service.ExpoRoleSupport
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.global.exception.ExpectedException

@Component
class ExpoRoleInterceptor(
    private val roles: ExpoRoleSupport,
    private val programs: ProgramRepository,
) : HandlerInterceptor,
    WebMvcConfigurer {
    override fun addInterceptors(registry: InterceptorRegistry) {
        registry.addInterceptor(this).addPathPatterns("/expo/**", "/standard/**", "/training/**")
    }

    override fun preHandle(
        request: HttpServletRequest,
        response: HttpServletResponse,
        handler: Any,
    ): Boolean {
        if (!roles.enabled) return true
        if (handler !is HandlerMethod || !handler.beanType.packageName.startsWith("team.startup.expo.domain.")) return true
        val pattern = request.getAttribute(HandlerMapping.BEST_MATCHING_PATTERN_ATTRIBUTE) as? String ?: return true
        if (ApiPaths.isPublicInDocumentation(request.method, pattern) || pattern in ApiPaths.publicExpoGetPaths) return true
        @Suppress("UNCHECKED_CAST")
        val variables = request.getAttribute(HandlerMapping.URI_TEMPLATE_VARIABLES_ATTRIBUTE) as? Map<String, String> ?: emptyMap()
        val programRoute = PROGRAM_ROUTES[pattern]
        val expoId =
            if (programRoute != null) {
                val (type, variable) = programRoute
                val programId =
                    variables[variable]?.toLongOrNull()
                        ?: throw ExpectedException(HttpStatus.BAD_REQUEST, "프로그램 ID가 올바르지 않습니다.")
                programs.findByLegacyId(type, programId)?.expo?.id
                    ?: throw ExpectedException(HttpStatus.NOT_FOUND, "프로그램을 찾지 못 했습니다.")
            } else {
                variables["expo_id"]
            }
        if (expoId != null) {
            val access =
                when {
                    pattern.contains("/members") || pattern.contains("/staff-invites") -> ExpoAccess.OWNER
                    pattern == "/expo/{expo_id}" && request.method == "DELETE" -> ExpoAccess.OWNER
                    programRoute != null || request.method != "GET" -> ExpoAccess.WRITE
                    else -> ExpoAccess.READ
                }
            roles.require(expoId, access)
        } else {
            roles.current()
        }
        return true
    }

    private companion object {
        // 프로그램 ID만 받는 옛 경로. 경로 변수는 유형별 옛 ID다.
        val PROGRAM_ROUTES =
            mapOf(
                "/standard/{standardPro_id}" to (ProgramType.STANDARD to "standardPro_id"),
                "/training/{trainingPro_id}" to (ProgramType.TRAINING to "trainingPro_id"),
            )
    }
}
