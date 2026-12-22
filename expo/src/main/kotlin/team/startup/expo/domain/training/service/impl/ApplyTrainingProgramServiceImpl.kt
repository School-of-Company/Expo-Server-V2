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
import team.startup.expo.domain.program.service.getByLegacyId
import team.startup.expo.domain.training.presentation.dto.request.ApplyTrainingProgramRequest
import team.startup.expo.domain.training.service.ApplyTrainingProgramService
import team.startup.expo.domain.training.service.TrainingApplicationSmsService
import team.startup.expo.domain.training.service.TrainingDependenciesClient
import team.startup.expo.domain.training.service.TrainingOperationType
import team.startup.expo.global.exception.ExpectedException

@Service
class ApplyTrainingProgramServiceImpl(
    private val expos: ExpoRepository,
    private val policies: ProgramPolicySupport,
    private val features: ExpoFeatureSupport,
    private val programs: ProgramRepository,
    private val dependencies: TrainingDependenciesClient,
    private val sms: TrainingApplicationSmsService,
    private val transactions: TransactionTemplate,
) : ApplyTrainingProgramService {
    override fun execute(
        programId: Long,
        request: ApplyTrainingProgramRequest,
    ) {
        val (expo, program) =
            requireNotNull(
                transactions.execute {
                    val program = programs.getByLegacyId(ProgramType.TRAINING, programId)
                    val expoId = program.expo?.id ?: throw ExpectedException(HttpStatus.BAD_GATEWAY, "프로그램의 박람회 정보가 없습니다.")
                    val expo = expos.lockActive(expoId)
                    features.ensureEnabled(expo.id, ProgramType.TRAINING.featureKey)
                    expo to program
                },
            )
        policies.ensureAdmission(expo.id, program.policyJson)
        dependencies.requireApplicationConfiguration()
        val traineeId = dependencies.resolveTrainee(expo.id, request.trainingId)
        sms.execute(expo, traineeId, listOf(program), TrainingOperationType.ADD, sendSms = false)
    }
}
