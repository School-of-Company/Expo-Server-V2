package team.startup.expo.domain.training.service.impl

import org.springframework.stereotype.Service
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramApplicantSupport
import team.startup.expo.domain.training.presentation.dto.response.TrainingProgramTraineeResponse
import team.startup.expo.domain.training.service.GetTrainingProgramTraineesService

@Service
class GetTrainingProgramTraineesServiceImpl(
    private val programApplicantSupport: ProgramApplicantSupport,
) : GetTrainingProgramTraineesService {
    override fun execute(programId: Long): List<TrainingProgramTraineeResponse> =
        programApplicantSupport.list(ProgramType.TRAINING, programId).map(TrainingProgramTraineeResponse::from)
}
