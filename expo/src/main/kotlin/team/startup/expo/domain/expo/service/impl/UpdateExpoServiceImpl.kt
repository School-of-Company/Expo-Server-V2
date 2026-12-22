package team.startup.expo.domain.expo.service.impl

import org.springframework.http.HttpStatus
import org.springframework.stereotype.Service
import team.startup.expo.domain.expo.presentation.dto.request.UpdateExpoRequest
import team.startup.expo.domain.expo.presentation.dto.response.ProgramChangePayload
import team.startup.expo.domain.expo.presentation.dto.response.ProgramMutation
import team.startup.expo.domain.expo.service.AdminAccessSupport
import team.startup.expo.domain.expo.service.ApplyProgramChangeService
import team.startup.expo.domain.expo.service.ProgramPolicySupport
import team.startup.expo.domain.expo.service.UpdateExpoService
import team.startup.expo.domain.image.service.ImageAttachmentSupport
import team.startup.expo.domain.program.entity.Program
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.presentation.dto.request.ProgramInput
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.global.exception.ExpectedException

@Service
class UpdateExpoServiceImpl(
    private val admins: AdminAccessSupport,
    private val programs: ProgramRepository,
    private val policies: ProgramPolicySupport,
    private val images: ImageAttachmentSupport,
    private val applyChange: ApplyProgramChangeService,
) : UpdateExpoService {
    override fun execute(
        expoId: String,
        request: UpdateExpoRequest,
    ) {
        request.validatePeriod()
        request.validatePreregisterCapacities()
        val uploadedBy =
            admins.currentName()
                ?: throw ExpectedException(HttpStatus.UNAUTHORIZED, "인증이 필요합니다.")
        val pending =
            policies.stage(expoId, policies.command("UPDATE_EXPO", request, uploadedBy)) { expo ->
                if (request.coverImage != expo.coverImage) {
                    images.validate(request.coverImage, uploadedBy, expoId).reserve(expoId)
                }
                // 요청의 id는 유형별 옛 ID다. 두 유형의 ID를 모두 확인한 뒤 수정·추가, 그다음 빠진 프로그램 삭제 순으로 담는다.
                val replacements =
                    listOf(
                        ProgramType.STANDARD to request.updateStandardProRequestDto,
                        ProgramType.TRAINING to request.updateTrainingProRequestDto,
                    ).map { (type, requests) ->
                        Replacement(
                            type,
                            requests.map { it.toInput() },
                            programs.findByExpoIdAndTypeOrderByIdAsc(expoId, type).associateBy(Program::legacyId),
                        )
                    }
                replacements.forEach { validateIds(it.requestedIds, it.existing.keys) }
                val mutations =
                    replacements.flatMap { replacement ->
                        replacement.inputs.mapNotNull { input ->
                            val current = input.id?.let { policies.definition(replacement.existing.getValue(it)) }
                            if (current == null) {
                                ProgramMutation(null, policies.create(expoId, replacement.type, input))
                            } else {
                                policies.update(current, input)
                            }
                        }
                    } +
                        replacements.flatMap { replacement ->
                            replacement.existing
                                .filterKeys { it !in replacement.requestedIds }
                                .values
                                .map { ProgramMutation(policies.definition(it), null) }
                        }
                ProgramChangePayload(mutations, request, uploadedBy)
            } ?: return
        applyChange.execute(expoId, pending.changeId)
    }

    private fun validateIds(
        requested: List<Long>,
        existing: Set<Long>,
    ) {
        if (requested.size != requested.distinct().size || requested.any { it !in existing }) {
            throw ExpectedException(HttpStatus.CONFLICT, "박람회 프로그램 정보가 충돌합니다.")
        }
    }

    private class Replacement(
        val type: ProgramType,
        val inputs: List<ProgramInput>,
        val existing: Map<Long, Program>,
    ) {
        val requestedIds = inputs.mapNotNull { it.id }
    }
}
