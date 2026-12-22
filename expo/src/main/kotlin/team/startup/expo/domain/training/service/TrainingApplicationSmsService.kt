package team.startup.expo.domain.training.service

import team.startup.expo.domain.expo.entity.Expo
import team.startup.expo.domain.program.entity.Program

interface TrainingApplicationSmsService {
    fun execute(
        expo: Expo,
        traineeId: Long,
        programs: List<Program>,
        type: TrainingOperationType,
        sendSms: Boolean = true,
    )
}
