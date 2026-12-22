package team.startup.expo.domain.standard.service.impl

import org.springframework.stereotype.Service
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramCreationSupport
import team.startup.expo.domain.standard.presentation.dto.request.AddStandardProgramRequest
import team.startup.expo.domain.standard.service.CreateStandardProgramListService

@Service
class CreateStandardProgramListServiceImpl(
    private val programCreationSupport: ProgramCreationSupport,
) : CreateStandardProgramListService {
    override fun execute(
        expoId: String,
        requests: List<AddStandardProgramRequest>,
    ) = programCreationSupport.create(expoId, ProgramType.STANDARD, requests)
}
