package team.startup.expo.domain.participation.presentation.dto.request

import io.swagger.v3.oas.annotations.media.Schema
import jakarta.validation.constraints.NotBlank
import jakarta.validation.constraints.Size

data class AddParticipantTypeReqDto(
    @field:Schema(description = "참가자 유형 이름(예: 바이어). 뺀 기본 유형의 이름(예: 교사)이면 그 기본 유형을 되살립니다.")
    @field:NotBlank
    @field:Size(max = 30)
    val name: String,
)
