package team.startup.expo.domain.training.service.impl

import org.springframework.stereotype.Service
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramCreationSupport
import team.startup.expo.domain.training.presentation.dto.request.AddTrainingProgramRequest
import team.startup.expo.domain.training.service.CreateTrainingProgramService

@Service
class CreateTrainingProgramServiceImpl(
    private val programCreationSupport: ProgramCreationSupport,
) : CreateTrainingProgramService {
    override fun execute(
        expoId: String,
        request: AddTrainingProgramRequest,
    ) = programCreationSupport.create(expoId, ProgramType.TRAINING, listOf(request))
}
