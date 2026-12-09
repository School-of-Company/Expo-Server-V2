package team.startup.expo.domain.participation.service.impl

import org.springframework.dao.DataIntegrityViolationException
import org.springframework.http.HttpStatus
import org.springframework.stereotype.Service
import org.springframework.transaction.annotation.Transactional
import team.startup.expo.domain.participation.entity.ExpoParticipantType
import team.startup.expo.domain.participation.entity.Occupation
import team.startup.expo.domain.participation.presentation.dto.request.AddParticipantTypeReqDto
import team.startup.expo.domain.participation.presentation.dto.response.ParticipantTypeResDto
import team.startup.expo.domain.participation.repository.ExpoParticipantTypeRepository
import team.startup.expo.domain.participation.service.ExpoDeletionGuard
import team.startup.expo.domain.participation.service.ParticipantTypeService
import team.startup.expo.global.exception.ExpectedException

/**
 * 박람회에 행이 없으면 기본 유형([Occupation]) 전체를 쓴다. 처음 바꿀 때 기본 유형을 행으로 옮긴 뒤 빼거나 더한다.
 * 유형을 빼도 이미 그 값으로 저장된 참가자는 그대로 두고, 이후 등록만 막는다.
 */
@Service
class ParticipantTypeServiceImpl(
    private val repository: ExpoParticipantTypeRepository,
    private val deletionGuard: ExpoDeletionGuard,
) : ParticipantTypeService {
    @Transactional(readOnly = true)
    override fun getTypes(expoId: String): List<ParticipantTypeResDto> = typesOf(expoId).map(::toResDto)

    @Transactional
    override fun add(
        expoId: String,
        reqDto: AddParticipantTypeReqDto,
    ): ParticipantTypeResDto {
        val name = reqDto.name.trim()
        // 영문 기본 유형 이름을 운영자 유형으로 쓰면 그 기본 유형과 같은 값이 되어 구분할 수 없다
        if (Occupation.entries.any { it.name == name }) throw ExpectedException(HttpStatus.BAD_REQUEST, "기본 유형의 값은 이름으로 쓸 수 없습니다.")
        val types = editableTypesOf(expoId)
        if (types.any { it.name == name || it.code == name }) throw ExpectedException(HttpStatus.CONFLICT, "이미 있는 참가자 유형입니다.")
        // 뺀 기본 유형을 같은 이름으로 다시 더하면 기본 유형의 값으로 되살린다
        val code = Occupation.entries.firstOrNull { it.label == name }?.name ?: name
        return toResDto(save { repository.saveAndFlush(ExpoParticipantType(expoId, code, name)) })
    }

    @Transactional
    override fun remove(
        expoId: String,
        code: String,
    ) {
        val types = editableTypesOf(expoId)
        val target = types.firstOrNull { it.code == code } ?: throw ExpectedException(HttpStatus.NOT_FOUND, "해당 참가자 유형을 찾을 수 없습니다.")
        if (types.size == 1) throw ExpectedException(HttpStatus.CONFLICT, "참가자 유형은 하나 이상 있어야 합니다.")
        repository.delete(target)
    }

    @Transactional(readOnly = true)
    override fun requireAllowed(
        expoId: String,
        codes: Collection<String?>,
    ) {
        val requested = codes.filterNotNull()
        if (requested.isEmpty()) return
        val allowed = typesOf(expoId).map { it.code }.toSet()
        if (!allowed.containsAll(requested)) throw ExpectedException(HttpStatus.BAD_REQUEST, "박람회에서 쓰지 않는 참가자 유형입니다.")
    }

    private fun typesOf(expoId: String): List<ExpoParticipantType> =
        repository.findAllByExpoIdOrderById(expoId).ifEmpty { Occupation.entries.map { ExpoParticipantType(expoId, it.name, it.label) } }

    private fun editableTypesOf(expoId: String): List<ExpoParticipantType> {
        // 삭제 중인 박람회면 여기서 409로 끝나므로, 아래 저장의 제약 위반은 동시 변경뿐이다
        deletionGuard.requireNotDeleted(expoId)
        // 행을 잠가 같은 박람회의 변경을 직렬화한다. 동시에 둘을 빼서 0개가 되면 조용히 기본 목록으로 돌아간다
        val types = repository.findAllByExpoIdForUpdate(expoId)
        if (types.isNotEmpty()) return types
        return save { repository.saveAllAndFlush(Occupation.entries.map { ExpoParticipantType(expoId, it.name, it.label) }) }
    }

    private fun <T> save(block: () -> T): T =
        try {
            block()
        } catch (exception: DataIntegrityViolationException) {
            throw ExpectedException(HttpStatus.CONFLICT, "참가자 유형이 동시에 바뀌었습니다. 다시 시도해 주세요.")
        }

    private fun toResDto(type: ExpoParticipantType) =
        ParticipantTypeResDto(type.code, type.name, Occupation.entries.any { it.name == type.code })
}
