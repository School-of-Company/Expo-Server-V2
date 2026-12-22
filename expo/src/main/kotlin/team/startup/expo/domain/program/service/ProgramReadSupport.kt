package team.startup.expo.domain.program.service

import org.springframework.data.repository.findByIdOrNull
import org.springframework.http.HttpStatus
import org.springframework.stereotype.Component
import team.startup.expo.domain.expo.presentation.dto.request.ProgramPolicyRequest
import team.startup.expo.domain.expo.repository.ExpoRepository
import team.startup.expo.domain.expo.service.ExpoFeatureSupport
import team.startup.expo.domain.expo.service.ProgramPolicySupport
import team.startup.expo.domain.program.entity.Program
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.global.exception.ExpectedException

// 일반·연수 프로그램 조회. 호출하는 서비스가 읽기 트랜잭션을 연다. 응답 DTO는 유형별 옛 API 모양으로 호출자가 만든다.
@Component
class ProgramReadSupport(
    private val expoRepository: ExpoRepository,
    private val programRepository: ProgramRepository,
    private val programPolicySupport: ProgramPolicySupport,
    private val expoFeatureSupport: ExpoFeatureSupport,
) {
    // 관리자·공개 목록. 진행 중 변경이 고치거나 지우는 프로그램에는 다음 revision을 붙인다.
    fun list(
        expoId: String,
        type: ProgramType,
    ): List<ProgramView> {
        expoRepository.findByIdOrNull(expoId) ?: throw ExpectedException(HttpStatus.NOT_FOUND, "박람회를 찾지 못 했습니다.")
        val pending = programPolicySupport.pendingRevisions(expoId, type)
        val enabled = expoFeatureSupport.enabled(expoId, type.featureKey)
        return programRepository.findByExpoIdAndTypeOrderByIdAsc(expoId, type).map { view(it, pending[it.legacyId], enabled) }
    }

    // 다른 서비스의 내부 조회. 진행 중 변경이 있으면 409, 요청한 ID가 하나라도 없으면 404다. 옛 ID 순으로 돌려준다.
    fun find(
        expoId: String,
        type: ProgramType,
        legacyIds: Collection<Long>,
    ): List<ProgramView> {
        expoRepository.findByIdOrNull(expoId) ?: throw ExpectedException(HttpStatus.NOT_FOUND, "박람회를 찾을 수 없습니다.")
        programPolicySupport.ensureAvailable(expoId)
        val found = programRepository.getAllByLegacyIds(type, legacyIds, expoId)
        val enabled = expoFeatureSupport.enabled(expoId, type.featureKey)
        return found.sortedBy { it.legacyId }.map { view(it, null, enabled) }
    }

    private fun view(
        program: Program,
        pendingRevision: Long?,
        featureEnabled: Boolean,
    ) = ProgramView(program, programPolicySupport.policy(program.policyJson), pendingRevision, featureEnabled)
}

data class ProgramView(
    val program: Program,
    val policy: ProgramPolicyRequest?,
    val pendingRevision: Long?,
    val featureEnabled: Boolean,
)
