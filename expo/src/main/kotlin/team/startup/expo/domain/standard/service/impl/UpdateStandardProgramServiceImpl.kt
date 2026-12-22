package team.startup.expo.domain.standard.service.impl

import org.springframework.stereotype.Service
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramEditSupport
import team.startup.expo.domain.standard.presentation.dto.request.UpdateStandardProgramRequest
import team.startup.expo.domain.standard.service.UpdateStandardProgramService

@Service
class UpdateStandardProgramServiceImpl(
    private val programEditSupport: ProgramEditSupport,
) : UpdateStandardProgramService {
    override fun execute(
        programId: Long,
        request: UpdateStandardProgramRequest,
    ) = programEditSupport.update(ProgramType.STANDARD, programId, request)
}
