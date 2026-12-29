package team.startup.expo.domain.standard.service.impl

import org.springframework.stereotype.Service
import org.springframework.transaction.support.TransactionTemplate
import team.startup.expo.domain.expo.repository.ExpoRepository
import team.startup.expo.domain.expo.service.ExpoFeatureSupport
import team.startup.expo.domain.expo.service.ProgramPolicySupport
import team.startup.expo.domain.expo.service.lockActive
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.domain.program.service.getAllByLegacyIds
import team.startup.expo.domain.standard.presentation.dto.request.ApplyStandardProgramsRequest
import team.startup.expo.domain.standard.service.ApplyStandardProgramsService
import team.startup.expo.domain.standard.service.StandardDependenciesClient

@Service
class ApplyStandardProgramsServiceImpl(
    private val expos: ExpoRepository,
    private val policies: ProgramPolicySupport,
    private val features: ExpoFeatureSupport,
    private val programs: ProgramRepository,
    private val dependencies: StandardDependenciesClient,
    private val transactions: TransactionTemplate,
) : ApplyStandardProgramsService {
    // #160: 연수 신청처럼 박람회 행 락은 로컬 확인에만 쓰고, User·Application 호출은 트랜잭션 밖에서 한다.
    override fun execute(
        expoId: String,
        request: ApplyStandardProgramsRequest,
    ) {
        // 기능 OFF는 원격 조회 전에 409로 답한다. 락 안에서 한 번 더 확인한다.
        features.ensureEnabled(expoId, ProgramType.STANDARD.featureKey)
        val participantId = dependencies.resolveParticipant(expoId, request.phoneNumber)
        val programIds = request.standardProIds.distinct()
        transactions.executeWithoutResult {
            expos.lockActive(expoId)
            features.ensureEnabled(expoId, ProgramType.STANDARD.featureKey)
            programs
                .getAllByLegacyIds(ProgramType.STANDARD, programIds, expoId)
                .forEach { policies.ensureAdmission(expoId, it.policyJson) }
        }
        if (programIds.isNotEmpty()) dependencies.apply(expoId, participantId, programIds)
    }
}
