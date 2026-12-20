package team.startup.expo.domain.participation.presentation.dto.response

import io.swagger.v3.oas.annotations.media.Schema

data class ParticipantTypeResDto(
    @field:Schema(description = "참가자의 occupation에 저장되는 값. 기본 유형은 영문 이름(예: TEACHER), 더한 유형은 이름 그대로입니다.")
    val code: String,
    val name: String,
    @field:Schema(description = "기본 유형이면 true입니다.")
    val defaultType: Boolean,
)
