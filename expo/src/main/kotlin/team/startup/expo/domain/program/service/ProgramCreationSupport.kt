package team.startup.expo.domain.program.service

import jakarta.validation.Validator
import org.springframework.http.HttpStatus
import org.springframework.stereotype.Component
import team.startup.expo.domain.expo.entity.Expo
import team.startup.expo.domain.expo.presentation.dto.request.AdminChangeTargetType
import team.startup.expo.domain.expo.presentation.dto.request.AdminChangeType
import team.startup.expo.domain.expo.presentation.dto.request.validateProgramPeriod
import team.startup.expo.domain.expo.presentation.dto.response.ProgramDefinition
import team.startup.expo.domain.expo.repository.AdminChangeHistoryRepository
import team.startup.expo.domain.expo.repository.ExpoRepository
import team.startup.expo.domain.expo.service.AdminAccessSupport
import team.startup.expo.domain.expo.service.ExpoEventSupport
import team.startup.expo.domain.expo.service.ProgramPolicySupport
import team.startup.expo.domain.expo.service.lockActive
import team.startup.expo.domain.program.entity.Program
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.presentation.dto.request.ProgramRequest
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.global.exception.ExpectedException

// 일반·연수 프로그램 생성과 정의 → 엔티티 변환. 유형마다 다른 부분(옛 ID 발급)은 ProgramTypeHandler가 맡는다.
@Component
class ProgramCreationSupport(
    private val adminAccessSupport: AdminAccessSupport,
    private val expoRepository: ExpoRepository,
    private val programPolicySupport: ProgramPolicySupport,
    private val programRepository: ProgramRepository,
    private val validator: Validator,
    private val adminChangeHistoryRepository: AdminChangeHistoryRepository,
    private val expoEventSupport: ExpoEventSupport,
    private val programTypeHandlers: ProgramTypeHandlers,
) {
    fun create(
        expoId: String,
        type: ProgramType,
        requests: List<ProgramRequest>,
    ) {
        val inputs = requests.map { it.toInput() }
        programPolicySupport.creating(expoId, inputs.map { type to it.policy }) {
            if (requests.any { validator.validate(it).isNotEmpty() }) {
                throw ExpectedException(HttpStatus.BAD_REQUEST, "잘못된 요청입니다.")
            }
            val expo = expoRepository.lockActive(expoId)
            expo.validateProgramPeriod(inputs.map { it.schedule() })
            expoEventSupport.changed(expoId)
            save(expo, type, requests, adminAccessSupport.currentAdminId())
        }
    }

    // 박람회 생성도 이 경로로 프로그램을 만든다. 호출자가 트랜잭션과 박람회 행 락을 잡는다.
    // 연수 옛 ID 시퀀스는 롤백해도 돌아오지 않으므로 모든 요청을 검증한 뒤에 옛 ID를 받는다.
    fun save(
        expo: Expo,
        type: ProgramType,
        requests: List<ProgramRequest>,
        adminId: Long?,
    ) {
        val definitions = requests.map { programPolicySupport.create(expo.id, type, it.toInput()) }
        programRepository
            .saveAllAndFlush(definitions.map { toEntity(expo, it) })
            .forEach {
                adminChangeHistoryRepository.record(
                    expo.id,
                    AdminChangeType.PROGRAM_CREATE,
                    AdminChangeTargetType.valueOf(type.name),
                    it.legacyId,
                    it.title,
                    adminId,
                )
            }
    }

    // existing이 없으면 새 프로그램이다. 있으면 tb_program ID와 옛 ID를 그대로 둔다.
    fun toEntity(
        expo: Expo,
        definition: ProgramDefinition,
        existing: Program? = null,
    ): Program =
        Program(
            id = existing?.id,
            type = definition.programType,
            trainingLegacyId =
                if (existing ==
                    null
                ) {
                    programTypeHandlers.of(definition.programType).newLegacyId()
                } else {
                    existing.trainingLegacyId
                },
            title = definition.title,
            startedAt = definition.startedAt,
            endedAt = definition.endedAt,
            category = definition.category,
            expo = expo,
            groupId = definition.groupId,
            policyJson = programPolicySupport.json(definition.policy),
            place = definition.place,
            revision = definition.revision,
            categoryId = definition.categoryId,
            entryTimeCheck = definition.entryTimeCheck,
            recordsLeave = definition.recordsLeave,
            personType = definition.personType,
        )
}
