package team.startup.expo.domain.participation.entity

/**
 * 일반 참가자의 직업(유형). Form 서비스의 `Occupation`과 같은 이름을 쓴다. 이름이 다르면 신청 요청이 `400`이 되므로
 * Form과 함께 바꾼다.
 *
 * 컬럼은 `VARCHAR`로 이름을 그대로 저장한다. 값을 바꾸면 기존 행도 함께 옮겨야 한다(`V10`, `V13` 참고).
 *
 * 박람회마다 쓰는 참가자 유형의 기본값이다(#266). 박람회는 이 중 일부를 빼거나 운영자가 입력한 유형을 더할 수 있으며,
 * 더한 유형은 이름을 그대로 값으로 저장한다([ExpoParticipantType]).
 */
enum class Occupation(
    val label: String,
) {
    KINDERGARTEN_STUDENT("유치원생"),
    ELEMENTARY_STUDENT("초등학생"),
    MIDDLE_SCHOOL_STUDENT("중학생"),
    HIGH_SCHOOL_STUDENT("고등학생"),
    SCHOOL_STAFF("교직원"),
    PARENT("학부모"),

    /** 위에 속하지 않는 참가자 */
    GENERAL("일반인"),

    /** 소속을 입력한다. */
    TEACHER("교사"),

    /** 소속을 입력한다. */
    PRE_SERVICE_TEACHER("예비교사"),
}
