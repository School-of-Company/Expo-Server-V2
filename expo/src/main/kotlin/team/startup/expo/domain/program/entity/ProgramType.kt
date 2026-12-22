package team.startup.expo.domain.program.entity

import team.startup.expo.domain.expo.entity.ProgramPersonType

// 프로그램 유형. 유형마다 다른 값은 여기에, 다른 동작은 ProgramTypeHandler 구현에 둔다.
// defaultEntryTimeCheck·personType은 카테고리를 고르지 않은 프로그램의 출석 규칙 기본값이며 V46 이전 출석 동작과 같다.
enum class ProgramType(
    val defaultEntryTimeCheck: Boolean,
    val personType: ProgramPersonType,
    val featureKey: String,
    val formParticipantType: String,
    val notFoundMessage: String,
) {
    STANDARD(true, ProgramPersonType.PARTICIPANT, "STANDARD_PROGRAM", "STANDARD", "일반 프로그램을 찾지 못 했습니다."),
    TRAINING(false, ProgramPersonType.TRAINEE, "TRAINING_PROGRAM", "TRAINEE", "연수 프로그램을 찾지 못했습니다."),
}
