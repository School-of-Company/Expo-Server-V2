package team.startup.expo.domain.program.service

import org.springframework.http.HttpStatus
import org.springframework.stereotype.Component
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.global.attendance.ProgramAttendanceClient
import team.startup.expo.global.exception.ExpectedException

// 프로그램 신청자와 출석 조회. 신청·이름·출석을 어디서 읽는지는 유형별 ProgramTypeHandler가 정한다. 트랜잭션 없이 원격 호출한다.
@Component
class ProgramApplicantSupport(
    private val programRepository: ProgramRepository,
    private val programTypeHandlers: ProgramTypeHandlers,
) {
    fun list(
        type: ProgramType,
        legacyId: Long,
    ): List<ProgramApplicantView> {
        val program = programRepository.getByLegacyId(type, legacyId)
        val handler = programTypeHandlers.of(type)
        val applications = handler.applicants(legacyId)
        if (applications.isEmpty()) return emptyList()
        val expoId = program.expo?.id ?: throw ExpectedException(HttpStatus.BAD_GATEWAY, "프로그램의 박람회 정보가 없습니다.")
        val personIds = applications.map { it.personId }.distinct()
        val names = handler.personNames(expoId, personIds)
        val namesById = names.toMap()
        if (names.size != personIds.size || namesById.keys != personIds.toSet()) {
            throw ExpectedException(HttpStatus.BAD_GATEWAY, handler.personMismatchMessage)
        }
        val attendances = handler.attendances(legacyId)
        return applications.map {
            ProgramApplicantView(it.applicationId, namesById.getValue(it.personId), program.title, attendances[it.personId])
        }
    }
}

data class ProgramApplicantView(
    val applicationId: Long,
    val name: String,
    val programName: String,
    val attendance: ProgramAttendanceClient.Attendance?,
)
