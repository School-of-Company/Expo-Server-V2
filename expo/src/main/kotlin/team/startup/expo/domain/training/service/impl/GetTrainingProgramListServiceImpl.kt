package team.startup.expo.domain.training.service.impl

import org.springframework.stereotype.Service
import org.springframework.transaction.annotation.Transactional
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramReadSupport
import team.startup.expo.domain.training.presentation.dto.response.TrainingProgramResponse
import team.startup.expo.domain.training.service.GetTrainingProgramListService

@Service
class GetTrainingProgramListServiceImpl(
    private val programReadSupport: ProgramReadSupport,
) : GetTrainingProgramListService {
    @Transactional(readOnly = true)
    override fun execute(expoId: String): List<TrainingProgramResponse> =
        programReadSupport.list(expoId, ProgramType.TRAINING).map(TrainingProgramResponse::from)
}
