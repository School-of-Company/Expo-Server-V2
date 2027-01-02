package team.startup.expo.domain.expo.service

import io.micrometer.context.ContextExecutorService
import io.micrometer.context.ContextSnapshotFactory
import jakarta.annotation.PreDestroy
import org.springframework.beans.factory.annotation.Value
import org.springframework.context.annotation.Lazy
import org.springframework.http.HttpStatus
import org.springframework.stereotype.Component
import team.startup.expo.global.client.Downstream
import team.startup.expo.global.client.DownstreamCircuitBreakers
import team.startup.expo.global.client.InternalServiceClient
import team.startup.expo.global.client.PublicFormClient
import team.startup.expo.global.exception.ExpectedException
import java.util.concurrent.CompletableFuture
import java.util.concurrent.Executors

@Component
class FormLookupClient(
    @Value("\${expo.form-service-url:}") private val formServiceUrl: String,
    @Lazy private val forms: PublicFormClient,
    breakers: DownstreamCircuitBreakers,
) : InternalServiceClient(
        breakers,
        notConfiguredMessage = "Form 서비스 연결이 설정되지 않았습니다.",
        interruptedMessage = "Form 서비스 연결이 중단됐습니다.",
        unreachableMessage = "Form 서비스에 연결할 수 없습니다.",
    ) {
    // 요청 스레드의 trace 컨텍스트를 작업 스레드로 넘긴다. 없으면 Form 호출이 요청과 다른 새 trace(traceparent)로 나간다
    private val lookupExecutor = ContextExecutorService.wrap(Executors.newFixedThreadPool(8), ContextSnapshotFactory.builder().build())

    fun requireConfiguration() = requireConfigured(formServiceUrl)

    @PreDestroy
    fun shutdown() {
        lookupExecutor.shutdown()
    }

    fun lookup(
        resource: String,
        expoId: String,
        type: String,
        applicationType: String? = null,
    ): CompletableFuture<Boolean> = CompletableFuture.supplyAsync({ exists(resource, expoId, type, applicationType) }, lookupExecutor)

    private fun exists(
        resource: String,
        expoId: String,
        type: String,
        applicationType: String?,
    ): Boolean {
        val response =
            call(Downstream.FORM, formServiceUrl, token = null, idempotent = true) {
                forms.lookup(resource, expoId, type, applicationType)
            }
        return when (response.status()) {
            200 -> true
            404 -> false
            else -> throw ExpectedException(HttpStatus.BAD_GATEWAY, "Form 서비스 응답을 확인할 수 없습니다.")
        }
    }
}
