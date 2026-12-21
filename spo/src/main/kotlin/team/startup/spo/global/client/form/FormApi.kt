package team.startup.spo.global.client.form

import org.springframework.web.bind.annotation.PathVariable
import org.springframework.web.bind.annotation.RequestParam
import org.springframework.web.service.annotation.GetExchange
import org.springframework.web.service.annotation.HttpExchange
import tools.jackson.databind.JsonNode

/**
 * Expo-Form-Server 내부 조회. 행사 공통 공개 설문 응답을 (createdAt, id) 오름차순 커서 페이지로 받는다.
 * 행사에 공개 설문이 없으면 공급자가 404로 답한다. 응답에는 참가자 ID·이름·전화번호가 없다.
 */
@HttpExchange("/internal/surveys")
interface FormApi {
    /** [cursor]가 null이면 처음부터다. 공급자가 준 nextCursor를 그대로 넘긴다. [limit] 최대는 1000이다. */
    @GetExchange("/{expoId}/public-answers")
    fun publicSurveyAnswerPage(
        @PathVariable("expoId") expoId: String,
        @RequestParam("cursor", required = false) cursor: String?,
        @RequestParam("limit") limit: Int,
    ): PublicSurveyAnswerPage
}

data class PublicSurvey(
    val id: String,
    val expoId: String,
    val title: String,
)

data class PublicSurveyQuestion(
    val id: Long,
    val title: String,
    val formType: String,
    val jsonData: JsonNode? = null,
)

/** 익명 응답 한 건. [answers]는 문항 ID 문자열 키의 저장값 그대로다. */
data class PublicSurveyAnswer(
    val id: String,
    // 마이크로초 UTC ISO 문자열
    val createdAt: String,
    val occupation: String? = null,
    val answers: JsonNode,
)

/** [snapshotAt]·[totalCount]는 첫 조회에서 고정되어 모든 페이지가 같다. [nextCursor]가 null이면 끝이다. */
data class PublicSurveyAnswerPage(
    val survey: PublicSurvey,
    val questionDefinition: String,
    val questions: List<PublicSurveyQuestion>,
    val snapshotAt: String,
    val totalCount: Long,
    val answers: List<PublicSurveyAnswer>,
    val nextCursor: String? = null,
)
