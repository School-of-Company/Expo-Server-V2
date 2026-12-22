package team.startup.expo.domain.training.service.impl

import org.springframework.http.HttpStatus
import org.springframework.stereotype.Service
import org.springframework.transaction.support.TransactionTemplate
import team.startup.expo.domain.expo.repository.ExpoRepository
import team.startup.expo.domain.expo.service.ExpoFeatureSupport
import team.startup.expo.domain.expo.service.ProgramPolicySupport
import team.startup.expo.domain.expo.service.lockActive
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.domain.program.service.getAllByLegacyIds
import team.startup.expo.domain.training.presentation.dto.request.ApplyTrainingProgramsRequest
import team.startup.expo.domain.training.service.ApplyTrainingProgramListService
import team.startup.expo.domain.training.service.TrainingApplicationSmsService
import team.startup.expo.domain.training.service.TrainingDependenciesClient
import team.startup.expo.domain.training.service.TrainingOperationType
import team.startup.expo.global.exception.ExpectedException

@Service
class ApplyTrainingProgramListServiceImpl(
    private val expos: ExpoRepository,
    private val policies: ProgramPolicySupport,
    private val features: ExpoFeatureSupport,
    private val programs: ProgramRepository,
    private val dependencies: TrainingDependenciesClient,
    private val sms: TrainingApplicationSmsService,
    private val transactions: TransactionTemplate,
) : ApplyTrainingProgramListService {
    override fun execute(request: ApplyTrainingProgramsRequest) {
        val ids = request.trainingProIds
        if (ids.isEmpty() || ids.any { it <= 0 } || ids.distinct().size != ids.size) {
            throw ExpectedException(HttpStatus.BAD_REQUEST, "연수 프로그램 ID가 올바르지 않습니다.")
        }
        val (expo, found) =
            requireNotNull(
                transactions.execute {
                    val found = programs.findAllByLegacyIdIn(ProgramType.TRAINING, ids)
                    if (found.size != ids.size) throw ExpectedException(HttpStatus.NOT_FOUND, ProgramType.TRAINING.notFoundMessage)
                    if (found.any { it.expo == null }) throw ExpectedException(HttpStatus.BAD_GATEWAY, "프로그램의 박람회 정보가 없습니다.")
                    // 요청은 박람회를 주지 않으므로 첫 프로그램의 박람회로 정하고, 모두 같은 박람회여야 한다.
                    val expoId = requireNotNull(found.first().expo).id
                    val matching = programs.getAllByLegacyIds(ProgramType.TRAINING, ids, expoId)
                    val expo = expos.lockActive(expoId)
                    features.ensureEnabled(expo.id, ProgramType.TRAINING.featureKey)
                    expo to matching
                },
            )
        policies.ensureAdmission(expo.id, found.firstOrNull { it.policyJson != null }?.policyJson)
        dependencies.requireApplicationConfiguration()
        val traineeId = dependencies.resolveTrainee(expo.id, request.trainingId)
        sms.execute(expo, traineeId, found, TrainingOperationType.ADD)
    }
}
