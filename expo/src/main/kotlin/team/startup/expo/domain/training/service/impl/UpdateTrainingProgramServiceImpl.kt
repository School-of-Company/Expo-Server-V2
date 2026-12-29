package team.startup.expo.domain.training.service.impl

import org.springframework.stereotype.Service
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramEditSupport
import team.startup.expo.domain.training.presentation.dto.request.UpdateTrainingProgramRequest
import team.startup.expo.domain.training.service.UpdateTrainingProgramService

@Service
class UpdateTrainingProgramServiceImpl(
    private val programEditSupport: ProgramEditSupport,
) : UpdateTrainingProgramService {
    override fun execute(
        trainingProgramId: Long,
        request: UpdateTrainingProgramRequest,
    ) = programEditSupport.update(ProgramType.TRAINING, trainingProgramId, request)
}
