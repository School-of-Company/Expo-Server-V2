package team.startup.expo.domain.expo.presentation.dto.response

import io.swagger.v3.oas.annotations.media.Schema
import java.util.UUID

data class PreregisterSessionPendingChangeResponse(
    @field:Schema(description = "아직 끝나지 않은 회차 변경의 번호. 없으면 null", example = "3f0c5a0e-7f0b-4a39-9d2c-0d1b2f6f2a11")
    val changeId: UUID?,
)
