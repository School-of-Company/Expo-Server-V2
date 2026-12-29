package team.startup.expo.domain.training.presentation.dto.response

import io.swagger.v3.oas.annotations.media.Schema
import team.startup.expo.domain.program.service.ProgramApplicantView

data class TrainingProgramTraineeResponse(
    @field:Schema(description = "식별자", example = "1")
    val id: Long,
    @field:Schema(description = "참가자 이름", example = "가상 참가자")
    val name: String,
    @field:Schema(description = "프로그램 제목", example = "예시 프로그램")
    val programName: String,
    @field:Schema(description = "출석 여부", example = "true")
    val status: Boolean,
    @field:Schema(description = "입장 시각 HH:mm", example = "10:00")
    val entryTime: String?,
    @field:Schema(description = "퇴장 시각 HH:mm", example = "11:00")
    val leaveTime: String?,
) {
    companion object {
        fun from(view: ProgramApplicantView): TrainingProgramTraineeResponse =
            TrainingProgramTraineeResponse(
                id = view.applicationId,
                name = view.name,
                programName = view.programName,
                status = view.attendance != null,
                entryTime = view.attendance?.entryTime,
                leaveTime = view.attendance?.leaveTime,
            )
    }
}
