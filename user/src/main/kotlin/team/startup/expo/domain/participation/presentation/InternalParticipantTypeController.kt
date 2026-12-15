package team.startup.expo.domain.participation.presentation

import io.swagger.v3.oas.annotations.Operation
import io.swagger.v3.oas.annotations.security.SecurityRequirement
import io.swagger.v3.oas.annotations.tags.Tag
import jakarta.validation.constraints.Size
import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.PathVariable
import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.RestController
import team.startup.expo.domain.participation.presentation.dto.response.ParticipantTypeResDto
import team.startup.expo.domain.participation.service.ParticipantTypeService

/** 서비스 간 호출 전용이다. `X-Internal-Token`이 필요하며 gateway에 라우팅하지 않는다. */
@Tag(name = "내부: 참가자 유형", description = "신청·입장 서비스가 박람회의 참가자 유형을 확인한다")
@SecurityRequirement(name = "internalToken")
@RestController
@RequestMapping("/internal/participant-types")
class InternalParticipantTypeController(
    private val participantTypeService: ParticipantTypeService,
) {
    @Operation(summary = "박람회 참가자 유형 목록", description = "바꾼 적이 없는 박람회는 기본 유형 9개입니다.")
    @GetMapping("/{expoId}")
    fun getTypes(
        @PathVariable("expoId") @Size(min = 1, max = 36) expoId: String,
    ): List<ParticipantTypeResDto> = participantTypeService.getTypes(expoId)
}
