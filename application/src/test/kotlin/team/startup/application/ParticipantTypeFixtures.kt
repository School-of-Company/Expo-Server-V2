package team.startup.application

// #87: User `GET /internal/participant-types/{expoId}` 대역. 유형을 바꾼 적 없는 박람회처럼 기본 유형 9개를 준다.
object ParticipantTypeFixtures {
    const val PATH = "/internal/participant-types/"

    val codes =
        setOf(
            "KINDERGARTEN_STUDENT",
            "ELEMENTARY_STUDENT",
            "MIDDLE_SCHOOL_STUDENT",
            "HIGH_SCHOOL_STUDENT",
            "SCHOOL_STAFF",
            "PARENT",
            "GENERAL",
            "TEACHER",
            "PRE_SERVICE_TEACHER",
        )

    fun json(): String = codes.joinToString(prefix = "[", postfix = "]") { """{"code":"$it","name":"$it","defaultType":true}""" }
}
