package team.startup.expo.domain.program.service

import org.springframework.http.HttpStatus
import org.springframework.stereotype.Component
import team.startup.expo.domain.expo.presentation.dto.request.validateProgramPeriod
import team.startup.expo.domain.expo.presentation.dto.response.ProgramChangePayload
import team.startup.expo.domain.expo.presentation.dto.response.ProgramMutation
import team.startup.expo.domain.expo.service.ApplyProgramChangeService
import team.startup.expo.domain.expo.service.ProgramPolicySupport
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.presentation.dto.request.ProgramRequest
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.global.exception.ExpectedException

// 일반·연수 프로그램 단건 수정·삭제. 진행 중 변경(tb_program_change)으로 예약한 뒤 적용한다.
// 명령 문자열은 통합 전과 같아("UPDATE_STANDARD", 옛 ID, 요청) 배포 전에 예약된 변경도 같은 요청으로 재시도할 수 있다.
@Component
class ProgramEditSupport(
    private val programRepository: ProgramRepository,
    private val programPolicySupport: ProgramPolicySupport,
    private val applyProgramChangeService: ApplyProgramChangeService,
) {
    fun update(
        type: ProgramType,
        legacyId: Long,
        request: ProgramRequest,
    ) {
        val input = request.toInput()
        val expoId = expoId(type, legacyId)
        val pending =
            programPolicySupport.stage(expoId, programPolicySupport.command("UPDATE_${type.name}", legacyId, request)) { expo ->
                expo.validateProgramPeriod(listOf(input.schedule()))
                val current = programRepository.getByLegacyId(type, legacyId)
                ProgramChangePayload(listOfNotNull(programPolicySupport.update(programPolicySupport.definition(current), input)))
            } ?: return
        applyProgramChangeService.execute(expoId, pending.changeId)
    }

    fun delete(
        type: ProgramType,
        legacyId: Long,
    ) {
        val expoId = expoId(type, legacyId)
        val pending =
            programPolicySupport.stage(expoId, programPolicySupport.command("DELETE_${type.name}", legacyId)) {
                val current = programRepository.getByLegacyId(type, legacyId)
                ProgramChangePayload(listOf(ProgramMutation(programPolicySupport.definition(current), null)))
            } ?: return
        applyProgramChangeService.execute(expoId, pending.changeId)
    }

    private fun expoId(
        type: ProgramType,
        legacyId: Long,
    ): String =
        programRepository.getByLegacyId(type, legacyId).expo?.id ?: throw ExpectedException(HttpStatus.NOT_FOUND, type.notFoundMessage)
}
