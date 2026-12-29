package team.startup.expo.domain.standard.service.impl

import org.springframework.stereotype.Service
import org.springframework.transaction.annotation.Transactional
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramReadSupport
import team.startup.expo.domain.standard.presentation.dto.response.StandardProgramResponse
import team.startup.expo.domain.standard.service.GetStandardProgramListService

@Service
class GetStandardProgramListServiceImpl(
    private val programReadSupport: ProgramReadSupport,
) : GetStandardProgramListService {
    @Transactional(readOnly = true)
    override fun execute(expoId: String): List<StandardProgramResponse> =
        programReadSupport.list(expoId, ProgramType.STANDARD).map(StandardProgramResponse::from)
}
