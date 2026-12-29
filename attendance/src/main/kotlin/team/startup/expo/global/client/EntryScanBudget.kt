package team.startup.expo.global.client

import feign.Capability
import feign.Client
import feign.Request
import org.springframework.stereotype.Component
import java.time.Duration
import java.util.concurrent.TimeUnit

/**
 * 입장 스캔 한 번이 다른 서비스 호출에 쓸 수 있는 시간 예산(#45). 스캔은 취소 보호 트랜잭션 안에서 DB 커넥션을 쥔 채 여러 번 직렬로
 * 호출하므로, 호출마다의 제한만으로는 합계가 트랜잭션 상한(15초)을 넘을 수 있다. 스캔이 시작될 때 [within]으로 마감 시각을 정하고,
 * [EntryScanBudgetCapability]가 그 뒤의 Feign 호출을 남은 시간으로 줄인다.
 *
 * 예산은 지금 스레드에만 있고 [within]이 끝나면 지운다. Feign 호출은 부른 스레드에서 돌므로 스레드를 넘길 필요가 없다. 다른 스레드의 호출
 * 결과를 기다리는 곳(회차 캐시의 single-flight)은 [remainingMillis]로 기다리는 시간을 직접 제한한다.
 */
object EntryScanBudget {
    private val BUDGET: Duration = Duration.ofSeconds(8)

    /** `application.yaml`의 Feign 기본 제한 중 가장 긴 읽기 제한. 예산이 이보다 적게 남으면 호출의 제한 시간이 줄어든다. */
    private const val LONGEST_CALL_TIMEOUT_MILLIS = 3_000L

    private val deadlineNanos = ThreadLocal<Long>()

    fun <T> within(
        budget: Duration = BUDGET,
        block: () -> T,
    ): T {
        deadlineNanos.set(System.nanoTime() + budget.toNanos())
        try {
            return block()
        } finally {
            deadlineNanos.remove()
        }
    }

    /** 남은 예산(ms, 내림). 입장 스캔 밖이면 `null`, 다 썼으면 0이다. */
    fun remainingMillis(): Long? = deadlineNanos.get()?.let { TimeUnit.NANOSECONDS.toMillis(it - System.nanoTime()).coerceAtLeast(0) }

    /** 지금 호출하면 제한 시간이 평소보다 짧아지는지. */
    fun shortensCalls(): Boolean = remainingMillis()?.let { it < LONGEST_CALL_TIMEOUT_MILLIS } ?: false
}

/**
 * 시간 예산이 끝나 호출을 보내지 않았다. 상대의 실패가 아니므로 회로 차단기가 세지 않는다.
 * 입출력 오류로 던지면 Feign이 "보냈지만 결과 모름"과 같은 예외로 바꾸므로 [java.io.IOException]이 아니어야 한다.
 */
class EntryScanBudgetExhausted : RuntimeException(null, null, false, false)

/** 모든 Feign 클라이언트에 적용한다. 예산이 없는 호출(입장 스캔 밖)은 그대로 보낸다. 비밀 값이 없어 전역 빈이어도 된다. */
@Component
class EntryScanBudgetCapability : Capability {
    override fun enrich(client: Client): Client =
        Client { request, options ->
            val remaining = EntryScanBudget.remainingMillis()
            when {
                remaining == null -> client.execute(request, options)

                // Feign에서 0ms는 무제한이라 남은 시간이 0이면 보내지 않는다
                remaining == 0L -> throw EntryScanBudgetExhausted()

                else -> client.execute(request, options.limitedTo(remaining))
            }
        }

    private fun Request.Options.limitedTo(millis: Long) =
        Request.Options(
            minOf(connectTimeoutMillis().toLong(), millis),
            TimeUnit.MILLISECONDS,
            minOf(readTimeoutMillis().toLong(), millis),
            TimeUnit.MILLISECONDS,
            isFollowRedirects,
        )
}
