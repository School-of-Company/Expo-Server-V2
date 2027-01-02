import asyncio
import logging

import httpx2
import pytest
from fastapi.testclient import TestClient
from pydantic import SecretStr, ValidationError
from support import bearer, build_app, make_token

from spo.clients.base import ProviderError
from spo.clients.expo import ExpoApi
from spo.clients.form import FormApi

TOKEN = "internal-token"
EXPO = {"title": "예시 박람회", "startedDay": "2030-01-01", "finishedDay": "2030-01-02", "featureRevision": 0}
PAGE = {
    "survey": {"id": "s1", "expoId": "e1", "title": "설문"},
    "questionDefinition": "CURRENT",
    "questions": [{"id": 1, "order": 1, "title": "소감", "formType": "SENTENCE", "jsonData": {}, "otherJson": None}],
    "snapshotAt": "2030-01-01T00:00:00.000000Z",
    "totalCount": 1,
    "answers": [
        {"id": "a1", "createdAt": "2030-01-01T00:00:00.000000Z", "occupation": "STUDENT", "answers": {"1": "좋음"}}
    ],
    "nextCursor": "c2",
}
FAILURES = {
    "not found": (httpx2.Response(404, text="secret"), 404),
    "server error": (httpx2.Response(500, text="secret"), 500),
    "redirect": (httpx2.Response(302, headers={"Location": "http://secret"}), 302),
    "missing field": (httpx2.Response(200, json={"title": "secret"}), 200),
    "wrong type": (httpx2.Response(200, json=EXPO | {"title": ["secret"]}), 200),
    "not json": (httpx2.Response(200, text="secret"), 200),
    "empty": (httpx2.Response(200), 200),
    "null": (httpx2.Response(200, text="null"), 200),
    "timeout": (httpx2.ReadTimeout("secret"), None),
    "refused": (httpx2.ConnectError("secret"), None),
}


def stub(api_type, answer, requests=None):
    def handle(request: httpx2.Request) -> httpx2.Response:
        if requests is not None:
            requests.append(request)
        if isinstance(answer, Exception):
            raise answer
        return answer

    return api_type("http://provider", SecretStr(TOKEN), httpx2.Timeout(1), httpx2.MockTransport(handle))


def test_expo_sends_internal_token_and_maps_response():
    requests = []
    expo = asyncio.run(stub(ExpoApi, httpx2.Response(200, json=EXPO), requests).expo("e1/../x"))
    assert (expo.title, expo.started_day, expo.finished_day, expo.location) == (
        "예시 박람회",
        "2030-01-01",
        "2030-01-02",
        None,
    )
    assert requests[0].url.raw_path == b"/internal/expo/e1%2F..%2Fx"
    assert requests[0].headers["X-Internal-Token"] == TOKEN


def test_admin_access_forwards_caller_authorization():
    requests = []
    body = {
        "expoId": "e1",
        "adminId": 1,
        "permission": "APPLICATION_READ",
        "policyVersion": "V1",
        "scope": "GLOBAL_ADMIN",
    }
    access = asyncio.run(
        stub(ExpoApi, httpx2.Response(200, json=body), requests).admin_access("e1", "Bearer caller-token")
    )
    assert access.admin_id == 1
    assert requests[0].url.path == "/internal/expo/e1/admin-access"
    assert requests[0].headers["Authorization"] == "Bearer caller-token"
    assert requests[0].headers["X-Internal-Token"] == TOKEN


@pytest.mark.parametrize(
    ("cursor", "query"), [(None, {"limit": "1000"}), ("c+2=", {"limit": "1000", "cursor": "c+2="})]
)
def test_form_reads_cursor_page(cursor, query):
    requests = []
    api = stub(FormApi, httpx2.Response(200, json=PAGE), requests)
    page = asyncio.run(api.public_survey_answer_page("e1", cursor, 1000))
    assert page.survey.id == "s1"
    assert page.answers[0].answers == {"1": "좋음"}
    assert page.next_cursor == "c2"
    assert requests[0].url.path == "/internal/surveys/e1/public-answers"
    assert dict(requests[0].url.params) == query
    assert requests[0].headers["X-Internal-Token"] == TOKEN


@pytest.mark.parametrize(("answer", "status"), FAILURES.values(), ids=FAILURES.keys())
def test_provider_failure_answers_502_without_upstream_body(answer, status, caplog):
    api = stub(ExpoApi, answer)
    with pytest.raises(ProviderError) as error:
        asyncio.run(api.expo("e1"))
    assert error.value.status == status
    # traceback을 남겨도 상대 응답 값이 나오지 않아야 한다
    if isinstance(error.value.__cause__, ValidationError):
        assert "secret" not in str(error.value.__cause__)

    app = build_app()

    @app.get("/spo/expo")
    async def call() -> None:
        await stub(ExpoApi, answer).expo("e1")

    with caplog.at_level(logging.WARNING), TestClient(app) as c:
        response = c.get("/spo/expo", headers=bearer(make_token()))
    assert response.status_code == 502
    assert response.json() == {"status": 502, "message": "연동 서비스 호출에 실패했습니다."}
    assert "Expo 서비스 호출 실패" in caplog.text
    assert "secret" not in caplog.text


def test_unconfigured_providers_start_and_answer_503():
    app = build_app(expo_service_url="", expo_internal_token="", form_service_url="", form_internal_token="")

    @app.get("/spo/expo")
    async def expo() -> None:
        await app.state.expo_api.expo("e1")

    @app.get("/spo/form")
    async def form() -> None:
        await app.state.form_api.public_survey_answer_page("e1", None, 1)

    with TestClient(app) as c:
        for path, name in (("/spo/expo", "Expo"), ("/spo/form", "Form")):
            response = c.get(path, headers=bearer(make_token()))
            assert response.status_code == 503
            assert response.json() == {"status": 503, "message": f"{name} 서비스 연결이 설정되지 않았습니다."}


def test_app_passes_each_provider_its_own_settings():
    app = build_app(
        expo_service_url="http://expo",
        expo_internal_token="expo-token",
        form_service_url="http://form",
        form_internal_token="form-token",
        client_connect_timeout=1.5,
        client_read_timeout=7.5,
    )
    with TestClient(app):
        for api, name in ((app.state.expo_api, "expo"), (app.state.form_api, "form")):
            assert api._http.base_url.host == name
            assert api._http.headers["X-Internal-Token"] == f"{name}-token"
            assert (api._http.timeout.connect, api._http.timeout.read) == (1.5, 7.5)
    assert app.state.expo_api._http.is_closed
    assert app.state.form_api._http.is_closed


@pytest.mark.parametrize("expo_id", ["", ".", ".."])
def test_ids_that_would_change_the_path_are_rejected_before_sending(expo_id):
    requests = []
    expo = stub(ExpoApi, httpx2.Response(200, json=EXPO), requests)
    form = stub(FormApi, httpx2.Response(200, json=PAGE), requests)
    for call in (
        lambda: expo.expo(expo_id),
        lambda: expo.admin_access(expo_id, "Bearer caller-token"),
        lambda: form.public_survey_answer_page(expo_id, None, 1),
    ):
        with pytest.raises(ValueError, match="경로 변수"):
            asyncio.run(call())
    assert requests == []


def test_admin_id_of_wrong_type_is_not_coerced():
    body = {"expoId": "e1", "adminId": True, "permission": "P", "policyVersion": "V1", "scope": "GLOBAL_ADMIN"}
    with pytest.raises(ProviderError):
        asyncio.run(stub(ExpoApi, httpx2.Response(200, json=body)).admin_access("e1", "Bearer caller-token"))
