package team.startup.expo.domain.expo.presentation.dto.response

import io.swagger.v3.oas.annotations.media.Schema
import team.startup.expo.domain.expo.entity.ProgramPersonType
import team.startup.expo.domain.expo.presentation.dto.request.ProgramPolicyRequest
import team.startup.expo.domain.expo.presentation.dto.request.UpdateExpoRequest
import team.startup.expo.domain.program.entity.Category
import team.startup.expo.domain.program.entity.Program
import team.startup.expo.domain.program.entity.ProgramType
import java.util.UUID

// id는 유형별 옛 ID다(일반=tb_program ID, 연수=매핑 표의 옛 ID). 진행 중 변경(tb_program_change)과 Application 계약이 이 ID를 쓴다.
data class ProgramDefinition(
    @field:Schema(description = "박람회 식별자", example = "sample-expo")
    val expoId: String,
    @field:Schema(description = "프로그램 유형", example = "STANDARD")
    val programType: ProgramType,
    @field:Schema(description = "식별자", example = "1")
    val id: Long?,
    @field:Schema(description = "제목", example = "예시 박람회")
    val title: String,
    @field:Schema(description = "시작 일시 (ISO 8601 지역 일시)", example = "2030-01-01T10:00")
    val startedAt: String,
    @field:Schema(description = "종료 일시 (ISO 8601 지역 일시)", example = "2030-01-01T11:00")
    val endedAt: String,
    @field:Schema(description = "연수 구분 ESSENTIAL 또는 CHOICE", example = "ESSENTIAL")
    val category: Category? = null,
    @field:Schema(description = "프로그램 묶음 식별자", example = "00000000-0000-0000-0000-000000000001")
    val groupId: UUID,
    @field:Schema(description = "프로그램 모집 정책. 수정 요청에서 null이면 기존 정책 유지")
    val policy: ProgramPolicyRequest?,
    @field:Schema(description = "조회한 정의 버전", example = "1")
    val revision: Long,
    @field:Schema(description = "Session place; null means location to be announced")
    val place: String? = null,
    @field:Schema(description = "프로그램 카테고리 식별자. 고르지 않았거나 카테고리가 지워졌으면 null", example = "1", nullable = true)
    val categoryId: Long? = null,
    // 아래 규칙이 없는 예전 진행 중 변경(tb_program_change)도 V46 백필 값으로 읽는다.
    @field:Schema(description = "입실 시간대 검사 여부", example = "true")
    val entryTimeCheck: Boolean = programType.defaultEntryTimeCheck,
    @field:Schema(description = "퇴장 기록 여부", example = "true")
    val recordsLeave: Boolean = true,
    @field:Schema(description = "출석 식별자 종류 PARTICIPANT 또는 TRAINEE", example = "PARTICIPANT")
    val personType: ProgramPersonType = programType.personType,
) {
    companion object {
        fun of(
            program: Program,
            policy: ProgramPolicyRequest?,
        ): ProgramDefinition =
            ProgramDefinition(
                expoId = requireNotNull(program.expo).id,
                programType = program.type,
                id = program.legacyId,
                title = program.title,
                startedAt = program.startedAt,
                endedAt = program.endedAt,
                category = program.category,
                groupId = program.groupId,
                policy = policy,
                revision = program.revision,
                place = program.place,
                categoryId = program.categoryId,
                entryTimeCheck = program.entryTimeCheck,
                recordsLeave = program.recordsLeave,
                personType = program.personType,
            )
    }
}

data class ProgramMutation(
    @field:Schema(description = "변경 이전 프로그램 정의")
    val previous: ProgramDefinition?,
    @field:Schema(description = "회차 전체 정의")
    val definition: ProgramDefinition?,
) {
    fun requiresApplicationGuard(): Boolean = previous != null && (previous.policy != null || definition?.policy != null)
}

data class ProgramChangePayload(
    @field:Schema(description = "프로그램 변경 목록", example = "[]")
    val mutations: List<ProgramMutation>,
    @field:Schema(description = "박람회 전체 수정 내용")
    val expoUpdate: UpdateExpoRequest? = null,
    @field:Schema(description = "이미지 업로드 관리자 식별자", example = "1")
    val uploadedBy: String? = null,
) {
    fun pendingRevisions(type: ProgramType): Map<Long, Long> =
        mutations
            .mapNotNull { it.previous }
            .filter { it.programType == type }
            .associate { requireNotNull(it.id) to (it.revision + 1) }
}
