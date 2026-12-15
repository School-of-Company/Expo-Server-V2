package team.startup.expo.global.security

import jakarta.servlet.http.HttpServletResponse
import org.springframework.beans.factory.annotation.Value
import org.springframework.context.annotation.Bean
import org.springframework.context.annotation.Configuration
import org.springframework.http.HttpMethod
import org.springframework.http.MediaType
import org.springframework.security.config.annotation.web.builders.HttpSecurity
import org.springframework.security.config.annotation.web.configuration.EnableWebSecurity
import org.springframework.security.config.http.SessionCreationPolicy
import org.springframework.security.crypto.bcrypt.BCryptPasswordEncoder
import org.springframework.security.crypto.password.PasswordEncoder
import org.springframework.security.web.SecurityFilterChain
import org.springframework.security.web.authentication.UsernamePasswordAuthenticationFilter
import team.startup.expo.domain.user.entity.Authority
import team.startup.expo.domain.user.repository.AdminRepository
import team.startup.expo.global.exception.ErrorResponse
import team.startup.expo.global.security.jwt.JwtProvider
import tools.jackson.databind.ObjectMapper

/**
 * 관리자 인증은 `Authorization` 토큰을 직접 검증해 한다(`AccessTokenAuthenticationFilter`). 서비스 간
 * 호출은 `/internal` 하위 경로에서 `X-Internal-Token`으로 한다(`InternalTokenAuthenticationFilter`).
 * 명시하지 않은 경로는 전부 막아 두고, 도메인을 추가할 때 경로별 규칙을 여기에 더한다.
 */
@Configuration
@EnableWebSecurity
class SecurityConfig {
    @Bean
    fun passwordEncoder(): PasswordEncoder = BCryptPasswordEncoder()

    @Bean
    fun securityFilterChain(
        http: HttpSecurity,
        objectMapper: ObjectMapper,
        adminRepository: AdminRepository,
        jwtProvider: JwtProvider,
        internalProperties: InternalProperties,
        @Value("\${springdoc.api-docs.enabled:false}") swaggerEnabled: Boolean,
    ): SecurityFilterChain {
        http
            .csrf { it.disable() }
            .cors { it.disable() }
            .formLogin { it.disable() }
            .httpBasic { it.disable() }
            .sessionManagement { it.sessionCreationPolicy(SessionCreationPolicy.STATELESS) }
            .addFilterBefore(
                AccessTokenAuthenticationFilter(adminRepository, jwtProvider),
                UsernamePasswordAuthenticationFilter::class.java,
            ).addFilterBefore(InternalTokenAuthenticationFilter(internalProperties), UsernamePasswordAuthenticationFilter::class.java)
            .exceptionHandling { exceptions ->
                exceptions
                    .authenticationEntryPoint { _, response, _ ->
                        writeError(objectMapper, response, HttpServletResponse.SC_UNAUTHORIZED, "인증이 필요합니다.")
                    }.accessDeniedHandler { _, response, _ ->
                        writeError(objectMapper, response, HttpServletResponse.SC_FORBIDDEN, "접근 권한이 없습니다.")
                    }
            }.authorizeHttpRequests { requests ->
                requests
                    .requestMatchers(HttpMethod.GET, "/actuator/health", "/actuator/health/**", "/actuator/prometheus")
                    .permitAll()
                    .requestMatchers(HttpMethod.POST, "/auth", "/auth/signin", "/staff-auth")
                    .permitAll()
                    .requestMatchers(HttpMethod.PATCH, "/auth")
                    .permitAll()
                    .requestMatchers(HttpMethod.POST, "/participant-auth/code", "/participant-auth/verify")
                    .permitAll()
                    .requestMatchers(HttpMethod.GET, "/participant-auth/session")
                    .permitAll()
                    .requestMatchers(HttpMethod.DELETE, "/participant-auth/session")
                    .permitAll()
                    .requestMatchers(HttpMethod.DELETE, "/auth")
                    .hasAuthority(Authority.ROLE_ADMIN.name)
                    .requestMatchers(HttpMethod.GET, "/admin")
                    .hasAuthority("SUPER_ADMIN")
                    .requestMatchers(HttpMethod.GET, "/admin/my", "/trainee/{expo_id}", "/participant/{expo_id}")
                    .hasAuthority(Authority.ROLE_ADMIN.name)
                    .requestMatchers(HttpMethod.PATCH, "/admin/{admin_id}")
                    .hasAuthority("SUPER_ADMIN")
                    .requestMatchers(HttpMethod.DELETE, "/admin/{admin_id}")
                    .hasAuthority("SUPER_ADMIN")
                    .requestMatchers(HttpMethod.DELETE, "/admin")
                    .hasAuthority(Authority.ROLE_ADMIN.name)
                    .requestMatchers("/admin/participant-types/**")
                    .hasAuthority(Authority.ROLE_ADMIN.name)
                    .requestMatchers("/admin/badge-prints/**")
                    .hasAnyAuthority(Authority.ROLE_ADMIN.name, StaffPrincipal.AUTHORITY)
                    .requestMatchers(InternalTokenAuthenticationFilter.INTERNAL_PATH_MATCHER)
                    .hasAuthority(InternalTokenAuthenticationFilter.SERVICE_AUTHORITY)
                // API 문서는 켠 경우에만 연다. 꺼져 있으면 아래 anyRequest 규칙에 걸려 막힌다
                if (swaggerEnabled) {
                    requests
                        .requestMatchers(
                            HttpMethod.GET,
                            "/auth/v3/api-docs",
                            "/auth/v3/api-docs/**",
                            "/auth/swagger-ui.html",
                            "/auth/swagger-ui/**",
                        ).permitAll()
                }
                requests
                    .anyRequest()
                    .denyAll()
            }

        return http.build()
    }

    private fun writeError(
        objectMapper: ObjectMapper,
        response: HttpServletResponse,
        status: Int,
        message: String,
    ) {
        response.status = status
        response.characterEncoding = Charsets.UTF_8.name()
        response.contentType = MediaType.APPLICATION_JSON_VALUE
        objectMapper.writeValue(response.writer, ErrorResponse(status = status, message = message))
    }
}
