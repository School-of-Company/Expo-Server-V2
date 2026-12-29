package team.startup.expo.domain.program

import io.kotest.matchers.shouldBe
import jakarta.validation.Validator
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import org.mockito.Mockito.mock
import org.mockito.Mockito.verifyNoInteractions
import org.mockito.Mockito.`when`
import org.springframework.http.HttpStatus
import team.startup.expo.domain.expo.entity.Expo
import team.startup.expo.domain.expo.presentation.dto.response.ProgramDefinition
import team.startup.expo.domain.expo.repository.AdminChangeHistoryRepository
import team.startup.expo.domain.expo.repository.ExpoRepository
import team.startup.expo.domain.expo.service.AdminAccessSupport
import team.startup.expo.domain.expo.service.ExpoEventSupport
import team.startup.expo.domain.expo.service.ProgramPolicySupport
import team.startup.expo.domain.program.entity.Category
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.presentation.dto.request.ProgramInput
import team.startup.expo.domain.program.presentation.dto.request.ProgramRequest
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.domain.program.service.ProgramApplicant
import team.startup.expo.domain.program.service.ProgramApplicantSupport
import team.startup.expo.domain.program.service.ProgramCreationSupport
import team.startup.expo.domain.program.service.ProgramTypeHandler
import team.startup.expo.domain.program.service.ProgramTypeHandlers
import team.startup.expo.domain.program.service.getAllByLegacyIds
import team.startup.expo.global.attendance.ProgramAttendanceClient
import team.startup.expo.global.exception.ExpectedException
import team.startup.expo.support.standardProgram
import team.startup.expo.support.trainingProgram
import java.time.LocalDateTime
import java.util.UUID

class ProgramSupportTests {
    private val expo = Expo("expo-1", "제목", "설명", "2030-01-01", "2030-01-02", "광주", null, "127", "37", 0, 0)
    private val other = Expo("expo-2", "다른", "설명", "2030-01-01", "2030-01-02", "광주", null, "127", "37", 0, 0)
    private val repository = mock(ProgramRepository::class.java)
    private val standard = FakeHandler(ProgramType.STANDARD, null)
    private val training = FakeHandler(ProgramType.TRAINING, 77)
    private val handlers = ProgramTypeHandlers(listOf(standard, training))

    @Test
    fun `옛 ID는 일반이면 tb_program ID, 연수면 매핑 표의 ID다`() {
        standardProgram(3, "일반", START, END, expo).legacyId shouldBe 3
        trainingProgram(5, "연수", START, END, Category.CHOICE, expo, id = 12).legacyId shouldBe 5
    }

    @Test
    fun `새 연수만 유형 구현에서 옛 ID를 받고 기존 프로그램은 두 ID를 그대로 둔다`() {
        val creation =
            ProgramCreationSupport(
                mock(AdminAccessSupport::class.java),
                mock(ExpoRepository::class.java),
                mock(ProgramPolicySupport::class.java),
                repository,
                mock(Validator::class.java),
                mock(AdminChangeHistoryRepository::class.java),
                mock(ExpoEventSupport::class.java),
                handlers,
            )

        creation.toEntity(expo, definition(ProgramType.TRAINING, null)).trainingLegacyId shouldBe 77
        creation.toEntity(expo, definition(ProgramType.STANDARD, null)).trainingLegacyId shouldBe null
        val existing = trainingProgram(5, "연수", START, END, Category.CHOICE, expo, id = 12)
        creation.toEntity(expo, definition(ProgramType.TRAINING, 5), existing).let {
            it.id shouldBe 12
            it.legacyId shouldBe 5
        }
    }

    @Test
    fun `여러 프로그램 생성은 모든 요청을 검증한 뒤에 연수 옛 ID를 받아 실패한 요청이 옛 ID를 쓰지 않는다`() {
        val policies = mock(ProgramPolicySupport::class.java)
        val valid = input("첫째")
        val invalid = input("둘째")
        `when`(policies.create(expo.id, ProgramType.TRAINING, valid)).thenReturn(definition(ProgramType.TRAINING, null))
        `when`(policies.create(expo.id, ProgramType.TRAINING, invalid)).thenThrow(ExpectedException(HttpStatus.CONFLICT, "충돌"))
        val creation =
            ProgramCreationSupport(
                mock(AdminAccessSupport::class.java),
                mock(ExpoRepository::class.java),
                policies,
                repository,
                mock(Validator::class.java),
                mock(AdminChangeHistoryRepository::class.java),
                mock(ExpoEventSupport::class.java),
                handlers,
            )

        assertThrows(ExpectedException::class.java) {
            creation.save(expo, ProgramType.TRAINING, listOf(valid, invalid).map { request(it) }, 1)
        }

        training.legacyIdCalls shouldBe 0
    }

    @Test
    fun `옛 ID 일괄 조회는 다른 박람회 프로그램을 섞지 않고 유형의 404 메시지로 끝낸다`() {
        `when`(repository.findAllByLegacyIdIn(ProgramType.TRAINING, listOf(1L, 2L))).thenReturn(
            listOf(
                trainingProgram(1, "연수", START, END, Category.CHOICE, expo, id = 10),
                trainingProgram(2, "연수", START, END, Category.CHOICE, other, id = 11),
            ),
        )

        val error =
            assertThrows(ExpectedException::class.java) {
                repository.getAllByLegacyIds(ProgramType.TRAINING, listOf(1L, 2L, 1L), expo.id)
            }

        error.status shouldBe HttpStatus.NOT_FOUND
        error.message shouldBe "연수 프로그램을 찾지 못했습니다."
    }

    @Test
    fun `빈 옛 ID 목록은 조회하지 않는다`() {
        repository.getAllByLegacyIds(ProgramType.STANDARD, emptyList(), expo.id) shouldBe emptyList()

        verifyNoInteractions(repository)
    }

    @Test
    fun `신청자 조회는 유형 구현의 신청·이름·출석을 합친다`() {
        `when`(repository.findByLegacyId(ProgramType.TRAINING, 5)).thenReturn(
            trainingProgram(5, "연수", START, END, Category.CHOICE, expo, id = 12),
        )
        training.names = listOf(42L to "가", 43L to "나")

        val applicants = ProgramApplicantSupport(repository, handlers).list(ProgramType.TRAINING, 5)

        applicants.map { listOf(it.applicationId, it.name, it.programName, it.attendance?.entryTime) } shouldBe
            listOf(listOf(9L, "가", "연수", "10:00"), listOf(10L, "나", "연수", null))
        training.requestedIds shouldBe listOf(5L, 5L)
    }

    @Test
    fun `신청자 이름이 신청 기록과 다르면 유형의 메시지로 502를 낸다`() {
        `when`(repository.findByLegacyId(ProgramType.TRAINING, 5)).thenReturn(
            trainingProgram(5, "연수", START, END, Category.CHOICE, expo, id = 12),
        )
        training.names = listOf(42L to "가", 42L to "중복")

        val error =
            assertThrows(ExpectedException::class.java) {
                ProgramApplicantSupport(repository, handlers).list(ProgramType.TRAINING, 5)
            }

        error.status shouldBe HttpStatus.BAD_GATEWAY
        error.message shouldBe "TRAINING mismatch"
    }

    @Test
    fun `유형마다 구현이 정확히 하나여야 한다`() {
        assertThrows(IllegalArgumentException::class.java) { ProgramTypeHandlers(listOf(standard)) }
        assertThrows(IllegalArgumentException::class.java) { ProgramTypeHandlers(listOf(standard, training, training)) }
    }

    private fun definition(
        type: ProgramType,
        id: Long?,
    ) = ProgramDefinition(
        expo.id,
        type,
        id,
        "프로그램",
        START,
        END,
        if (type == ProgramType.TRAINING) Category.CHOICE else null,
        UUID.randomUUID(),
        null,
        1,
    )

    private fun input(title: String) =
        ProgramInput(null, title, LocalDateTime.parse(START), LocalDateTime.parse(END), Category.CHOICE, null, null, null)

    private fun request(input: ProgramInput) =
        object : ProgramRequest {
            override fun toInput() = input
        }

    private class FakeHandler(
        override val type: ProgramType,
        private val nextLegacyId: Long?,
    ) : ProgramTypeHandler {
        override val personMismatchMessage = "$type mismatch"
        var names: List<Pair<Long, String>> = emptyList()
        val requestedIds = mutableListOf<Long>()
        var legacyIdCalls = 0

        override fun newLegacyId() = nextLegacyId.also { legacyIdCalls++ }

        override fun applicants(programId: Long) =
            listOf(ProgramApplicant(9, 42), ProgramApplicant(10, 43)).also { requestedIds += programId }

        override fun personNames(
            expoId: String,
            personIds: List<Long>,
        ) = names

        override fun attendances(programId: Long) =
            mapOf(42L to ProgramAttendanceClient.Attendance("10:00", null)).also { requestedIds += programId }

        override fun deleteApplications(programId: Long) = Unit
    }

    private companion object {
        const val START = "2030-01-01T09:00"
        const val END = "2030-01-01T10:00"
    }
}
