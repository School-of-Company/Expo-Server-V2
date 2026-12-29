package team.startup.expo.domain.program.service

import org.springframework.stereotype.Component
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.global.attendance.ProgramAttendanceClient

// 프로그램 유형마다 다른 동작. 공통 프로그램 코드는 ProgramTypeHandlers.of(type)으로 구현을 골라 부른다.
// programId는 유형별 옛 ID다(Application·Attendance가 이전 전까지 쓰는 ID).
interface ProgramTypeHandler {
    val type: ProgramType

    // 신청자 이름 조회 결과가 신청 기록과 다를 때의 502 메시지
    val personMismatchMessage: String

    // 새 프로그램의 옛 ID. 일반 프로그램은 tb_program ID를 그대로 쓰므로 null이다.
    fun newLegacyId(): Long?

    fun applicants(programId: Long): List<ProgramApplicant>

    // (신청자 ID, 이름) 목록
    fun personNames(
        expoId: String,
        personIds: List<Long>,
    ): List<Pair<Long, String>>

    fun attendances(programId: Long): Map<Long, ProgramAttendanceClient.Attendance>

    // 지운 프로그램의 신청·출석 기록을 지운다. 로컬 삭제 커밋 뒤에 부른다.
    fun deleteApplications(programId: Long)
}

// personId는 일반이면 참가자 ID, 연수면 연수자 ID다.
data class ProgramApplicant(
    val applicationId: Long,
    val personId: Long,
)

@Component
class ProgramTypeHandlers(
    handlers: List<ProgramTypeHandler>,
) {
    private val byType = handlers.associateBy { it.type }

    init {
        require(handlers.size == byType.size && byType.keys == ProgramType.entries.toSet()) {
            "Every program type needs exactly one handler"
        }
    }

    fun of(type: ProgramType): ProgramTypeHandler = byType.getValue(type)
}
