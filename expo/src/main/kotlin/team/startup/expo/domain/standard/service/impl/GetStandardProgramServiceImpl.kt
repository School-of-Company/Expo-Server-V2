package team.startup.expo.domain.standard.service.impl

import org.springframework.stereotype.Service
import org.springframework.transaction.annotation.Transactional
import team.startup.expo.domain.expo.service.ProgramPolicySupport
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramReadSupport
import team.startup.expo.domain.standard.presentation.dto.response.StandardProgramTitleResponse
import team.startup.expo.domain.standard.service.GetStandardProgramService
import team.startup.expo.global.common.time.EXPO_TIME_ZONE
import team.startup.expo.global.common.time.toProgramLocalDateTime
import java.time.Instant
import java.time.ZoneId

@Service
class GetStandardProgramServiceImpl(
    private val programReadSupport: ProgramReadSupport,
    private val programPolicySupport: ProgramPolicySupport,
) : GetStandardProgramService {
    @Transactional(readOnly = true)
    override fun execute(
        expoId: String,
        programId: Long,
    ): StandardProgramTitleResponse {
        val view = programReadSupport.find(expoId, ProgramType.STANDARD, listOf(programId)).single()
        // 통합 전처럼 없는 프로그램의 404를 진행 중 변경의 409보다 먼저 답한다.
        programPolicySupport.ensureAvailable(expoId)
        val program = view.program
        return StandardProgramTitleResponse(
            id = program.legacyId,
            title = program.title,
            place = program.place,
            startedAt = toInstant(program.startedAt),
            endedAt = toInstant(program.endedAt),
            expoId = expoId,
            groupId = program.groupId,
            policy = view.policy,
            revision = program.revision,
            featureEnabled = view.featureEnabled,
            categoryId = program.categoryId,
            entryTimeCheck = program.entryTimeCheck,
            recordsLeave = program.recordsLeave,
            personType = program.personType,
        )
    }

    // 일반 프로그램 일정은 관리자 화면 입력(KST 지역 일시)을 문자열로 저장한다. 비어 있거나 읽을 수 없으면 null.
    private fun toInstant(value: String?): Instant? =
        value
            ?.takeIf { it.isNotBlank() }
            ?.let {
                runCatching {
                    it
                        .trim()
                        .toProgramLocalDateTime()
                        .atZone(SEOUL)
                        .toInstant()
                }.getOrNull()
            }

    private companion object {
        val SEOUL: ZoneId = ZoneId.of(EXPO_TIME_ZONE)
    }
}
