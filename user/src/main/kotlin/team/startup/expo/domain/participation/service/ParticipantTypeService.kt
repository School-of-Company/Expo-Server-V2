package team.startup.expo.domain.participation.service

import team.startup.expo.domain.participation.presentation.dto.request.AddParticipantTypeReqDto
import team.startup.expo.domain.participation.presentation.dto.response.ParticipantTypeResDto

interface ParticipantTypeService {
    fun getTypes(expoId: String): List<ParticipantTypeResDto>

    fun add(
        expoId: String,
        reqDto: AddParticipantTypeReqDto,
    ): ParticipantTypeResDto

    fun remove(
        expoId: String,
        code: String,
    )

    /** `null`이 아닌 값이 모두 박람회의 참가자 유형이어야 한다. 아니면 400이다. */
    fun requireAllowed(
        expoId: String,
        codes: Collection<String?>,
    )
}
