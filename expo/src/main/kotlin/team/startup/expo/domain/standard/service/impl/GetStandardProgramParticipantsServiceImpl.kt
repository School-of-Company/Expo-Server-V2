package team.startup.expo.domain.standard.service.impl

import org.springframework.stereotype.Service
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramApplicantSupport
import team.startup.expo.domain.standard.presentation.dto.response.StandardProgramParticipantResponse
import team.startup.expo.domain.standard.service.GetStandardProgramParticipantsService

@Service
class GetStandardProgramParticipantsServiceImpl(
    private val programApplicantSupport: ProgramApplicantSupport,
) : GetStandardProgramParticipantsService {
    override fun execute(programId: Long): List<StandardProgramParticipantResponse> =
        programApplicantSupport.list(ProgramType.STANDARD, programId).map(StandardProgramParticipantResponse::from)
}
