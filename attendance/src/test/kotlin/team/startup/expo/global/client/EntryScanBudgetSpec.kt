package team.startup.expo.global.client

import feign.Client
import feign.Feign
import feign.Request
import feign.RequestLine
import feign.Response
import feign.Retryer
import io.github.resilience4j.circuitbreaker.CircuitBreaker
import io.kotest.assertions.throwables.shouldThrow
import io.kotest.core.spec.IsolationMode
import io.kotest.core.spec.style.BehaviorSpec
import io.kotest.matchers.collections.shouldBeEmpty
import io.kotest.matchers.ints.shouldBeInRange
import io.kotest.matchers.longs.shouldBeInRange
import io.kotest.matchers.nulls.shouldNotBeNull
import io.kotest.matchers.shouldBe
import team.startup.expo.global.exception.ExpectedException
import java.net.SocketTimeoutException
import java.time.Duration
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit

/** 입장 스캔 시간 예산이 Feign 호출의 제한 시간을 줄이고, 예산이 끝나면 보내지 않는지 확인한다(#45). */
class EntryScanBudgetSpec : BehaviorSpec() {
    override fun isolationMode() = IsolationMode.InstancePerLeaf

    private interface Remote {
        @RequestLine("POST /entries")
        fun call()
    }

    private class NotSent : RuntimeException()

    private class Unknown : RuntimeException()

    private val sent = mutableListOf<Request.Options>()
    private var respond: (Request) -> Response = {
        Response
            .builder()
            .status(200)
            .request(it)
            .headers(emptyMap())
            .build()
    }
    private val remote =
        Feign
            .builder()
            .client(
                Client { request, options ->
                    sent += options
                    respond(request)
                },
            ).options(Request.Options(2_000, TimeUnit.MILLISECONDS, 3_000, TimeUnit.MILLISECONDS, false))
            .retryer(Retryer.NEVER_RETRY)
            .addCapability(EntryScanBudgetCapability())
            .target(Remote::class.java, "http://user")
    private val breaker = ClientCircuitBreakerConfiguration().userCircuitBreaker()

    private fun record() =
        breaker.callService(
            "유저",
            onOutcomeUnknown = { throw Unknown() },
            onNotSent = { throw NotSent() },
        ) { remote.call() }

    init {
        given("스캔 밖의 호출") {
            then("원래 제한 시간을 그대로 쓴다") {
                remote.call()
                sent.single().connectTimeoutMillis() shouldBe 2_000
                sent.single().readTimeoutMillis() shouldBe 3_000
            }
        }

        given("스캔 안의 호출") {
            then("예산이 넉넉하면 원래 제한 시간을 쓴다") {
                EntryScanBudget.within { remote.call() }
                sent.single().connectTimeoutMillis() shouldBe 2_000
                sent.single().readTimeoutMillis() shouldBe 3_000
            }
            then("남은 예산이 원래 제한보다 짧은 쪽만 줄이고 리다이렉트 설정은 유지한다") {
                EntryScanBudget.within(Duration.ofMillis(2_500)) { remote.call() }
                sent.single().connectTimeoutMillis() shouldBe 2_000
                sent.single().readTimeoutMillis() shouldBeInRange 2_001..2_500
                sent.single().isFollowRedirects shouldBe false
            }
            then("앞선 호출이 쓴 시간만큼 다음 호출의 제한이 줄어든다") {
                EntryScanBudget.within(Duration.ofMillis(1_500)) {
                    remote.call()
                    Thread.sleep(100)
                    remote.call()
                }
                sent[1].readTimeoutMillis() shouldBeInRange 1..1_400
                sent[1].connectTimeoutMillis() shouldBeInRange 1..1_400
            }
        }

        given("예산이 끝난 스캔") {
            then("보내지 않고 보내지 않음으로 알린다") {
                shouldThrow<NotSent> { EntryScanBudget.within(Duration.ZERO) { record() } }
                sent.shouldBeEmpty()
            }
            then("1ms 미만이 남아도 보내지 않는다(Feign에서 0은 무제한이다)") {
                shouldThrow<NotSent> { EntryScanBudget.within(Duration.ofNanos(999_999)) { record() } }
                sent.shouldBeEmpty()
            }
            then("보내지 않음을 따로 받지 않는 호출은 지금과 같은 503이다") {
                val e =
                    shouldThrow<ExpectedException> {
                        EntryScanBudget.within(Duration.ZERO) { breaker.callService("유저") { remote.call() } }
                    }
                e.status.value() shouldBe 503
                e.message shouldBe "유저 서비스를 잠시 사용할 수 없습니다."
            }
            then("아무리 반복해도 회로 차단기에 실패로 세지 않는다") {
                repeat(30) { shouldThrow<NotSent> { EntryScanBudget.within(Duration.ZERO) { record() } } }
                breaker.state shouldBe CircuitBreaker.State.CLOSED
                breaker.metrics.numberOfBufferedCalls shouldBe 0
            }
        }

        given("줄어든 제한 시간으로 보냈지만 응답을 받지 못한 호출") {
            then("보내지 않음이 아니라 결과 모름이고 회로 차단기에 실패로 센다") {
                respond = { throw SocketTimeoutException("Read timed out") }
                shouldThrow<Unknown> { EntryScanBudget.within(Duration.ofMillis(500)) { record() } }
                sent.size shouldBe 1
                breaker.metrics.numberOfFailedCalls shouldBe 1
            }
        }

        given("스캔이 끝난 스레드") {
            then("성공한 뒤 예산이 남지 않는다") {
                EntryScanBudget.within { EntryScanBudget.remainingMillis().shouldNotBeNull() shouldBeInRange 7_000L..8_000L }
                EntryScanBudget.remainingMillis() shouldBe null
            }
            then("예외로 끝나도 예산이 남지 않고 다음 호출은 원래 제한 시간을 쓴다") {
                shouldThrow<IllegalStateException> { EntryScanBudget.within(Duration.ZERO) { error("boom") } }
                EntryScanBudget.remainingMillis() shouldBe null
                remote.call()
                sent.single().readTimeoutMillis() shouldBe 3_000
            }
            then("동시에 도는 다른 스레드에는 보이지 않는다") {
                EntryScanBudget.within {
                    CompletableFuture.supplyAsync { EntryScanBudget.remainingMillis() }.join() shouldBe null
                }
            }
        }
    }
}
