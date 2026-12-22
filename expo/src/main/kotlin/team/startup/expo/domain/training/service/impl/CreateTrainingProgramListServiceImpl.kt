package team.startup.expo.domain.training.service.impl

import org.springframework.stereotype.Service
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramCreationSupport
import team.startup.expo.domain.training.presentation.dto.request.AddTrainingProgramRequest
import team.startup.expo.domain.training.service.CreateTrainingProgramListService

@Service
class CreateTrainingProgramListServiceImpl(
    private val programCreationSupport: ProgramCreationSupport,
) : CreateTrainingProgramListService {
    override fun execute(
        expoId: String,
        requests: List<AddTrainingProgramRequest>,
    ) = programCreationSupport.create(expoId, ProgramType.TRAINING, requests)
}
