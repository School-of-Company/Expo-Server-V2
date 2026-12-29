package team.startup.application

import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertDoesNotThrow
import org.junit.jupiter.api.assertThrows
import team.startup.application.domain.application.service.impl.CompanionAnswers
import team.startup.application.domain.application.service.impl.RegistrationRequestRejectedException
import tools.jackson.databind.JsonNode
import tools.jackson.module.kotlin.jacksonObjectMapper
import kotlin.test.assertEquals

class CompanionAnswersTests {
    private val mapper = jacksonObjectMapper()

    private fun companion(
        occupation: String,
        school: String? = null,
    ) = mapper.valueToTree<JsonNode>(
        mapOf("name" to "동행자", "occupation" to occupation, "region" to "OTHER") + listOfNotNull(school?.let { "school" to it }),
    )

    @Test
    fun `동행자 직업은 박람회의 참가자 유형 목록으로 판정한다`() {
        // 운영자가 "바이어"를 더하고 교사를 뺀 박람회
        val types = ParticipantTypeFixtures.codes - "TEACHER" + "바이어"
        assertDoesNotThrow { CompanionAnswers.validate(companion("바이어")) }
        assertDoesNotThrow { CompanionAnswers.requireParticipantTypes(listOf("바이어", "GENERAL"), types) }
        assertDoesNotThrow { CompanionAnswers.requireParticipantTypes(emptyList(), types) }
        for (occupation in listOf("TEACHER", "UNKNOWN", " GENERAL ")) {
            val rejected =
                assertThrows<RegistrationRequestRejectedException> { CompanionAnswers.requireParticipantTypes(listOf(occupation), types) }
            assertEquals(400, rejected.statusCode.value())
            assertEquals("ANSWER_INVALID", rejected.code)
            assertEquals("동행자 직업이 올바르지 않습니다.", rejected.reason)
        }
    }

    @Test
    fun `동행자 직업 형식은 User 상한을 따르고 학교는 교사와 예비교사만 받는다`() {
        assertDoesNotThrow { CompanionAnswers.validate(companion("가".repeat(30))) }
        assertDoesNotThrow { CompanionAnswers.validate(companion("PRE_SERVICE_TEACHER", "광주교대")) }
        for ((answer, reason) in listOf(
            companion("가".repeat(31)) to "동행자 직업이 올바르지 않습니다.",
            companion(" ") to "동행자 직업이 올바르지 않습니다.",
            companion("바이어", "광주고") to "이 직업은 동행자 학교를 받지 않습니다.",
            companion("TEACHER") to "동행자 학교는 1~100자여야 합니다.",
        )) {
            assertEquals(reason, assertThrows<RegistrationRequestRejectedException> { CompanionAnswers.validate(answer) }.reason)
        }
    }
}
