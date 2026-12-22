package team.startup.expo.domain.training.service.impl

import org.springframework.stereotype.Service
import org.springframework.transaction.annotation.Transactional
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramReadSupport
import team.startup.expo.domain.training.presentation.dto.request.TrainingProgramBatchRequest
import team.startup.expo.domain.training.presentation.dto.response.TrainingProgramResponse
import team.startup.expo.domain.training.service.GetTrainingProgramBatchService

@Service
class GetTrainingProgramBatchServiceImpl(
    private val programReadSupport: ProgramReadSupport,
) : GetTrainingProgramBatchService {
    // 중복 ID는 한 번만 반환하고, 없는 ID나 다른 박람회 ID가 하나라도 있으면 일부만 돌려주지 않는다
    @Transactional(readOnly = true)
    override fun execute(
        expoId: String,
        request: TrainingProgramBatchRequest,
    ): List<TrainingProgramResponse> =
        programReadSupport.find(expoId, ProgramType.TRAINING, request.programIds).map(TrainingProgramResponse::from)
}
