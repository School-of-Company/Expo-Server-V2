package team.startup.expo.domain.program.presentation.dto.request

import team.startup.expo.domain.expo.presentation.dto.request.ProgramPolicyRequest
import team.startup.expo.domain.expo.presentation.dto.request.ProgramSchedule
import team.startup.expo.domain.program.entity.Category
import java.time.LocalDateTime

// 일반·연수 프로그램 생성·수정 요청 DTO. 공통 코드는 toInput()만 읽는다. 함수라 JSON 필드와 API 문서에는 나타나지 않는다.
interface ProgramRequest {
    fun toInput(): ProgramInput
}

// 요청 DTO에서 옮긴 프로그램 입력. category(연수 구분)는 연수 요청만, id·revision은 수정 요청만 채운다.
data class ProgramInput(
    val id: Long?,
    val title: String,
    val startedAt: LocalDateTime,
    val endedAt: LocalDateTime,
    val category: Category?,
    val policy: ProgramPolicyRequest?,
    val place: String?,
    val categoryId: Long?,
    val revision: Long? = null,
) {
    fun schedule(): ProgramSchedule = ProgramSchedule(title, startedAt, endedAt)
}
