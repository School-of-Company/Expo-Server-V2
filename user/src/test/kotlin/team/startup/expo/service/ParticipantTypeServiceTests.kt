package team.startup.expo.service

import io.kotest.assertions.throwables.shouldThrow
import io.kotest.core.spec.style.BehaviorSpec
import io.kotest.matchers.shouldBe
import io.mockk.every
import io.mockk.mockk
import io.mockk.slot
import io.mockk.verify
import org.springframework.http.HttpStatus
import team.startup.expo.domain.participation.entity.ExpoParticipantType
import team.startup.expo.domain.participation.entity.Occupation
import team.startup.expo.domain.participation.presentation.dto.request.AddParticipantTypeReqDto
import team.startup.expo.domain.participation.repository.ExpoParticipantTypeRepository
import team.startup.expo.domain.participation.service.ExpoDeletionGuard
import team.startup.expo.domain.participation.service.impl.ParticipantTypeServiceImpl
import team.startup.expo.global.exception.ExpectedException

class ParticipantTypeServiceTests :
    BehaviorSpec({
        val repository = mockk<ExpoParticipantTypeRepository>(relaxed = true)
        val service = ParticipantTypeServiceImpl(repository, mockk<ExpoDeletionGuard>(relaxed = true))

        fun stored(vararg types: Pair<String, String>) =
            types.mapIndexed { i, (code, name) -> ExpoParticipantType(EXPO, code, name, id = i + 1L) }

        fun status(block: () -> Unit) = shouldThrow<ExpectedException> { block() }.status

        given("유형을 바꾼 적이 없는 박람회") {
            every { repository.findAllByExpoIdOrderById(EXPO) } returns emptyList()
            every { repository.findAllByExpoIdForUpdate(EXPO) } returns emptyList()

            `when`("목록을 보면") {
                then("기본 유형 9개다") {
                    service.getTypes(EXPO).map { it.code } shouldBe Occupation.entries.map { it.name }
                }
            }
            `when`("기본 유형으로 등록하면") {
                then("통과하고, 없는 값은 400이다") {
                    service.requireAllowed(EXPO, listOf("TEACHER", null))
                    status { service.requireAllowed(EXPO, listOf("바이어")) } shouldBe HttpStatus.BAD_REQUEST
                }
            }
            `when`("바이어를 더하면") {
                val saved = slot<ExpoParticipantType>()
                every { repository.saveAllAndFlush(any<List<ExpoParticipantType>>()) } answers { firstArg() }
                every { repository.saveAndFlush(capture(saved)) } answers { firstArg() }
                val result = service.add(EXPO, AddParticipantTypeReqDto(" 바이어 "))

                then("기본 유형을 먼저 행으로 옮기고 이름을 값으로 저장한다") {
                    verify { repository.saveAllAndFlush(match<List<ExpoParticipantType>> { it.size == 9 }) }
                    saved.captured.code shouldBe "바이어"
                    result.defaultType shouldBe false
                }
            }
        }

        given("교사를 빼고 바이어를 더한 박람회") {
            every { repository.findAllByExpoIdOrderById(EXPO) } returns stored("PARENT" to "학부모", "바이어" to "바이어")
            every { repository.findAllByExpoIdForUpdate(EXPO) } returns stored("PARENT" to "학부모", "바이어" to "바이어")

            `when`("교사를 다시 더하면") {
                val saved = slot<ExpoParticipantType>()
                every { repository.saveAndFlush(capture(saved)) } answers { firstArg() }
                val result = service.add(EXPO, AddParticipantTypeReqDto("교사"))

                then("기본 유형 값으로 되살린다") {
                    saved.captured.code shouldBe "TEACHER"
                    result.defaultType shouldBe true
                }
            }
            `when`("이미 있는 이름이나 기본 유형의 영문 값을 더하면") {
                then("각각 409, 400이다") {
                    status { service.add(EXPO, AddParticipantTypeReqDto("바이어")) } shouldBe HttpStatus.CONFLICT
                    status { service.add(EXPO, AddParticipantTypeReqDto("TEACHER")) } shouldBe HttpStatus.BAD_REQUEST
                }
            }
            `when`("뺀 교사로 등록하면") {
                then("400이다") {
                    status { service.requireAllowed(EXPO, listOf("TEACHER")) } shouldBe HttpStatus.BAD_REQUEST
                    service.requireAllowed(EXPO, listOf("바이어", "PARENT"))
                }
            }
            `when`("없는 유형을 빼면") {
                then("404다") {
                    status { service.remove(EXPO, "TEACHER") } shouldBe HttpStatus.NOT_FOUND
                }
            }
        }

        given("유형이 하나만 남은 박람회") {
            every { repository.findAllByExpoIdOrderById(EXPO) } returns stored("바이어" to "바이어")
            every { repository.findAllByExpoIdForUpdate(EXPO) } returns stored("바이어" to "바이어")

            `when`("마지막 유형을 빼면") {
                then("409다") {
                    status { service.remove(EXPO, "바이어") } shouldBe HttpStatus.CONFLICT
                }
            }
        }
    }) {
    private companion object {
        const val EXPO = "expo-1"
    }
}
