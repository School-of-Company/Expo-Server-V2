package team.startup.expo.domain.standard.service.impl

import org.springframework.stereotype.Service
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramEditSupport
import team.startup.expo.domain.standard.service.DeleteStandardProgramService

@Service
class DeleteStandardProgramServiceImpl(
    private val programEditSupport: ProgramEditSupport,
) : DeleteStandardProgramService {
    override fun execute(programId: Long) = programEditSupport.delete(ProgramType.STANDARD, programId)
}
