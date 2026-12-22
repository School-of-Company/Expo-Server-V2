package team.startup.expo.domain.training.service.impl

import org.springframework.stereotype.Service
import org.springframework.transaction.annotation.Transactional
import team.startup.expo.domain.expo.service.ProgramPolicySupport
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramReadSupport
import team.startup.expo.domain.training.presentation.dto.request.TrainingProgramBatchRequest
import team.startup.expo.domain.training.presentation.dto.response.TrainingProgramResponse
import team.startup.expo.domain.training.service.GetTrainingProgramBatchService

@Service
class GetTrainingProgramBatchServiceImpl(
    private val programReadSupport: ProgramReadSupport,
    private val programPolicySupport: ProgramPolicySupport,
) : GetTrainingProgramBatchService {
    // 중복 ID는 한 번만 반환하고, 없는 ID나 다른 박람회 ID가 하나라도 있으면 일부만 돌려주지 않는다
    @Transactional(readOnly = true)
    override fun execute(
        expoId: String,
        request: TrainingProgramBatchRequest,
    ): List<TrainingProgramResponse> {
        // 통합 전처럼 진행 중 변경의 409를 없는 프로그램의 404보다 먼저 답한다. 없는 박람회에는 변경 행이 없어 404가 그대로다.
        programPolicySupport.ensureAvailable(expoId)
        return programReadSupport.find(expoId, ProgramType.TRAINING, request.programIds).map(TrainingProgramResponse::from)
    }
}
