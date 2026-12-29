package team.startup.expo.service

import io.kotest.core.spec.style.BehaviorSpec
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import team.startup.expo.domain.participation.service.RegistrationOutboxPublisher
import team.startup.expo.domain.participation.service.RegistrationOutboxRelay

class RegistrationOutboxRelayRoundTests :
    BehaviorSpec({
        val full = RegistrationOutboxPublisher.BATCH_SIZE

        given("아웃박스를 비울 때") {
            `when`("가득 찬 회차 뒤에 덜 찬 회차가 오면") {
                val publisher = mockk<RegistrationOutboxPublisher>()
                every { publisher.publishPending() } returnsMany listOf(full, full, full - 1)

                RegistrationOutboxRelay(publisher).relay()

                then("다음 주기를 기다리지 않고 이어서 발행하고 덜 찬 회차에서 멈춘다") {
                    verify(exactly = 3) { publisher.publishPending() }
                }
            }

            `when`("회차가 계속 가득 차면") {
                val publisher = mockk<RegistrationOutboxPublisher>()
                every { publisher.publishPending() } returns full

                RegistrationOutboxRelay(publisher).relay()

                then("10회차에서 멈추고 남은 이벤트는 다음 주기로 미룬다") {
                    verify(exactly = 10) { publisher.publishPending() }
                }
            }
        }
    })
