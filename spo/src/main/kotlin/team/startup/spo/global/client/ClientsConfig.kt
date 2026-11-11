package team.startup.spo.global.client

import org.springframework.boot.context.properties.ConfigurationProperties
import org.springframework.boot.context.properties.EnableConfigurationProperties
import org.springframework.context.annotation.Bean
import org.springframework.context.annotation.Configuration
import org.springframework.http.HttpStatus
import org.springframework.http.HttpStatusCode
import org.springframework.http.client.JdkClientHttpRequestFactory
import org.springframework.web.client.RestClient
import org.springframework.web.client.RestClientException
import org.springframework.web.client.support.RestClientAdapter
import org.springframework.web.service.invoker.HttpServiceProxyFactory
import team.startup.spo.global.client.expo.ExpoApi
import team.startup.spo.global.client.form.FormApi
import team.startup.spo.global.exception.ExpectedException
import java.io.IOException
import java.lang.reflect.InvocationTargetException
import java.lang.reflect.Proxy
import java.net.http.HttpClient
import java.time.Duration

/**
 * 다른 Expo 서비스의 내부 API 연결 설정. 주소와 내부 토큰은 선택이라 둘 다 비어 있어도 기동하고, 그 서비스를 호출할 때만 503이다.
 * 둘 중 하나만 있으면 기동에 실패한다. 토큰은 받는 쪽이 `X-Internal-Token`으로 검증하는 값이다(Expo `EXPO_INTERNAL_TOKEN`, Form `INTERNAL_TOKEN`).
 */
@ConfigurationProperties(prefix = "clients")
data class ClientsProperties(
    val expo: Provider = Provider(),
    val form: Provider = Provider(),
    val connectTimeout: Duration = Duration.ofSeconds(3),
    val readTimeout: Duration = Duration.ofSeconds(10),
) {
    init {
        mapOf("expo" to expo, "form" to form).forEach { (name, provider) ->
            require(provider.url.isBlank() == provider.internalToken.isBlank()) {
                "clients.$name.url과 clients.$name.internal-token은 함께 넣거나 함께 비워야 합니다."
            }
        }
    }

    data class Provider(
        val url: String = "",
        val internalToken: String = "",
    ) {
        // data class의 기본 toString은 토큰을 그대로 출력한다
        override fun toString() = "Provider(url=$url, internalToken=***)"
    }
}

/** 상대 서비스가 오류 상태로 답했거나([status]) 연결·타임아웃으로 응답을 받지 못했다([status] null). 처리하지 않으면 502로 나간다. */
class ProviderException(
    val provider: String,
    val status: Int?,
    cause: Throwable? = null,
) : RuntimeException("$provider 서비스 호출 실패(${status ?: "응답 없음"})", cause)

@Configuration
@EnableConfigurationProperties(ClientsProperties::class)
class ClientsConfig(
    private val properties: ClientsProperties,
) {
    @Bean
    fun expoApi(builder: RestClient.Builder): ExpoApi = internalApi(builder, "Expo", properties.expo)

    @Bean
    fun formApi(builder: RestClient.Builder): FormApi = internalApi(builder, "Form", properties.form)

    // ponytail: 타임아웃만 둔다. 재시도·회로 차단기는 실제 장애 패턴이 보이면 Report의 ClientResilience처럼 추가한다
    private inline fun <reified T : Any> internalApi(
        builder: RestClient.Builder,
        name: String,
        provider: ClientsProperties.Provider,
    ): T {
        val requestFactory =
            JdkClientHttpRequestFactory(HttpClient.newBuilder().connectTimeout(properties.connectTimeout).build())
                .apply { setReadTimeout(properties.readTimeout) }
        val client =
            builder
                .requestFactory(requestFactory)
                .baseUrl(provider.url)
                .defaultHeader(INTERNAL_TOKEN_HEADER, provider.internalToken)
                .requestInterceptor { request, body, execution ->
                    if (provider.url.isBlank()) {
                        throw ExpectedException(HttpStatus.SERVICE_UNAVAILABLE, "$name 서비스 연결이 설정되지 않았습니다.")
                    }
                    try {
                        execution.execute(request, body)
                    } catch (e: IOException) {
                        throw ProviderException(name, null, e)
                    }
                }.defaultStatusHandler(HttpStatusCode::isError) { _, response ->
                    throw ProviderException(name, response.statusCode.value())
                }.build()
        val api = HttpServiceProxyFactory.builderFor(RestClientAdapter.create(client)).build().createClient(T::class.java)
        // 2xx인데 본문이 비었거나 JSON null이면 프록시가 non-null 반환형에도 null을 돌려준다. 응답 해석 실패로 본다(502)
        return Proxy.newProxyInstance(T::class.java.classLoader, arrayOf(T::class.java)) { _, method, args ->
            try {
                method.invoke(api, *(args ?: emptyArray()))
            } catch (e: InvocationTargetException) {
                throw e.targetException
            } ?: throw RestClientException("$name 서비스 응답 본문이 없습니다.")
        } as T
    }

    private companion object {
        const val INTERNAL_TOKEN_HEADER = "X-Internal-Token"
    }
}
