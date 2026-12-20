package team.startup.expo.domain.participation.presentation

import io.swagger.v3.oas.annotations.Operation
import io.swagger.v3.oas.annotations.security.SecurityRequirement
import io.swagger.v3.oas.annotations.tags.Tag
import jakarta.validation.Valid
import org.springframework.http.HttpStatus
import org.springframework.web.bind.annotation.DeleteMapping
import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.PathVariable
import org.springframework.web.bind.annotation.PostMapping
import org.springframework.web.bind.annotation.RequestBody
import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.ResponseStatus
import org.springframework.web.bind.annotation.RestController
import team.startup.expo.domain.participation.presentation.dto.request.AddParticipantTypeReqDto
import team.startup.expo.domain.participation.presentation.dto.response.ParticipantTypeResDto
import team.startup.expo.domain.participation.service.ParticipantTypeService

@Tag(name = "참가자 유형(관리자)", description = "박람회별 참가자 유형 조회, 추가, 제거")
@SecurityRequirement(name = "bearerAuth")
@RestController
@RequestMapping("/admin/participant-types/{expo_id}")
class ParticipantTypeController(
    private val participantTypeService: ParticipantTypeService,
) {
    @Operation(summary = "참가자 유형 목록", description = "바꾼 적이 없는 박람회는 기본 유형 9개입니다.")
    @GetMapping
    fun getTypes(
        @PathVariable("expo_id") expoId: String,
    ): List<ParticipantTypeResDto> = participantTypeService.getTypes(expoId)

    @Operation(
        summary = "참가자 유형 추가",
        description =
            "운영자가 입력한 이름으로 유형을 더합니다. 뺀 기본 유형의 이름이면 그 기본 유형을 되살립니다. " +
                "이미 있는 이름이면 409, 기본 유형의 영문 값(예: TEACHER)이면 400입니다.",
    )
    @PostMapping
    @ResponseStatus(HttpStatus.CREATED)
    fun add(
        @PathVariable("expo_id") expoId: String,
        @Valid @RequestBody reqDto: AddParticipantTypeReqDto,
    ): ParticipantTypeResDto = participantTypeService.add(expoId, reqDto)

    @Operation(
        summary = "참가자 유형 제거",
        description = "기본 유형도 뺄 수 있습니다. 이미 그 유형으로 등록한 참가자는 그대로이고 이후 등록만 막습니다. 없으면 404, 마지막 하나면 409입니다.",
    )
    @DeleteMapping("/{code}")
    @ResponseStatus(HttpStatus.NO_CONTENT)
    fun remove(
        @PathVariable("expo_id") expoId: String,
        @PathVariable("code") code: String,
    ) {
        participantTypeService.remove(expoId, code)
    }
}
