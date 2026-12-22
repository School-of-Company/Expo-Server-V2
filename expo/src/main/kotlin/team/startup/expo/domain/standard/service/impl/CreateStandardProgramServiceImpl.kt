package team.startup.expo.domain.standard.service.impl

import org.springframework.stereotype.Service
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramCreationSupport
import team.startup.expo.domain.standard.presentation.dto.request.AddStandardProgramRequest
import team.startup.expo.domain.standard.service.CreateStandardProgramService

@Service
class CreateStandardProgramServiceImpl(
    private val programCreationSupport: ProgramCreationSupport,
) : CreateStandardProgramService {
    override fun execute(
        expoId: String,
        request: AddStandardProgramRequest,
    ) = programCreationSupport.create(expoId, ProgramType.STANDARD, listOf(request))
}
