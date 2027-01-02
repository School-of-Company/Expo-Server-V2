from typing import Any

from spo.clients.base import InternalApi, ProviderModel, path_segment


class PublicSurvey(ProviderModel):
    id: str
    expo_id: str
    title: str


class PublicSurveyQuestion(ProviderModel):
    id: int
    title: str
    form_type: str
    json_data: Any = None


class PublicSurveyAnswer(ProviderModel):
    """익명 응답 한 건. answers는 문항 ID 문자열 키의 저장값 그대로다."""

    id: str
    # 마이크로초 UTC ISO 문자열
    created_at: str
    occupation: str | None = None
    answers: dict[str, Any]


class PublicSurveyAnswerPage(ProviderModel):
    """snapshot_at과 total_count는 첫 조회에서 고정되어 모든 페이지가 같다. next_cursor가 None이면 끝이다."""

    survey: PublicSurvey
    question_definition: str
    questions: list[PublicSurveyQuestion]
    snapshot_at: str
    total_count: int
    answers: list[PublicSurveyAnswer]
    next_cursor: str | None = None


class FormApi(InternalApi):
    """Form 서비스 내부 조회. 응답에는 참가자 ID·이름·전화번호가 없다."""

    provider = "Form"

    async def public_survey_answer_page(self, expo_id: str, cursor: str | None, limit: int) -> PublicSurveyAnswerPage:
        """공개 설문 응답을 (createdAt, id) 오름차순으로 한 페이지 받는다. 공개 설문이 없으면 상대가 404로 답한다.

        cursor가 None이면 처음부터다. 그다음부터는 받은 next_cursor를 그대로 넘긴다. limit 최대는 1000이다.
        """
        params: dict[str, str | int] = {"limit": limit}
        if cursor is not None:
            params["cursor"] = cursor
        return await self._get(
            PublicSurveyAnswerPage, f"/internal/surveys/{path_segment(expo_id)}/public-answers", params=params
        )
