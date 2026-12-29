package team.startup.expo.domain.training.service

import org.springframework.stereotype.Component
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.domain.program.service.ProgramApplicant
import team.startup.expo.domain.program.service.ProgramTypeHandler
import team.startup.expo.global.attendance.ProgramAttendanceClient

// 연수: 연수자(trainee)로 신청·출석한다. Application·Attendance가 옛 연수 ID를 쓰므로 새 연수도 옛 ID를 받는다.
@Component
class TrainingProgramHandler(
    private val trainingDependenciesClient: TrainingDependenciesClient,
    private val programAttendanceClient: ProgramAttendanceClient,
    private val programRepository: ProgramRepository,
) : ProgramTypeHandler {
    override val type = ProgramType.TRAINING
    override val personMismatchMessage = "연수자 조회 결과가 신청 기록과 일치하지 않습니다."

    override fun newLegacyId(): Long = programRepository.nextTrainingLegacyId()

    override fun applicants(programId: Long): List<ProgramApplicant> =
        trainingDependenciesClient.applications(programId).map { ProgramApplicant(it.applicationId, it.traineeId) }

    override fun personNames(
        expoId: String,
        personIds: List<Long>,
    ): List<Pair<Long, String>> = trainingDependenciesClient.traineeNames(expoId, personIds).map { it.traineeId to it.name }

    override fun attendances(programId: Long) = programAttendanceClient.training(programId)

    override fun deleteApplications(programId: Long) = trainingDependenciesClient.deleteApplications(programId)
}
