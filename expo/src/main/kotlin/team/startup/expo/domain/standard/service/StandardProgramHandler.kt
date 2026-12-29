package team.startup.expo.domain.standard.service

import org.springframework.stereotype.Component
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramApplicant
import team.startup.expo.domain.program.service.ProgramTypeHandler
import team.startup.expo.global.attendance.ProgramAttendanceClient

// 일반 프로그램: 참가자(participant)로 신청·출석한다. ID는 tb_program ID를 그대로 쓴다.
@Component
class StandardProgramHandler(
    private val standardDependenciesClient: StandardDependenciesClient,
    private val programAttendanceClient: ProgramAttendanceClient,
) : ProgramTypeHandler {
    override val type = ProgramType.STANDARD
    override val personMismatchMessage = "참가자 조회 결과가 신청 기록과 일치하지 않습니다."

    override fun newLegacyId(): Long? = null

    override fun applicants(programId: Long): List<ProgramApplicant> =
        standardDependenciesClient.applications(programId).map { ProgramApplicant(it.applicationId, it.participantId) }

    override fun personNames(
        expoId: String,
        personIds: List<Long>,
    ): List<Pair<Long, String>> = standardDependenciesClient.participantNames(expoId, personIds).map { it.participantId to it.name }

    override fun attendances(programId: Long) = programAttendanceClient.standard(programId)

    override fun deleteApplications(programId: Long) = standardDependenciesClient.deleteApplications(programId)
}
