package team.startup.expo.domain.training.service.impl

import org.springframework.stereotype.Service
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramEditSupport
import team.startup.expo.domain.training.service.DeleteTrainingProgramService

@Service
class DeleteTrainingProgramServiceImpl(
    private val programEditSupport: ProgramEditSupport,
) : DeleteTrainingProgramService {
    override fun execute(programId: Long) = programEditSupport.delete(ProgramType.TRAINING, programId)
}
