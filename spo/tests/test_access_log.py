import logging

from fastapi.testclient import TestClient
from support import bearer, build_app, make_token


def access_lines(caplog) -> list[tuple[str, str]]:
    return [(r.levelname, r.getMessage()) for r in caplog.records if r.name == "HttpAccess"]


def test_logs_route_template_status_and_level(client, caplog):
    caplog.set_level(logging.INFO, logger="HttpAccess")
    client.get("/spo/probe/42?secret=x", headers=bearer(make_token()))
    client.get("/spo/probe/1?token=y")
    client.get("/spo/nope", headers=bearer(make_token()))

    lines = access_lines(caplog)
    assert [level for level, _ in lines] == ["INFO", "WARNING", "WARNING"]
    assert lines[0][1].startswith("GET /spo/probe/{item_id} status: 200 (")
    # 인증 거절은 라우팅 전이라 템플릿 없이 경로를 쓴다. 쿼리는 남기지 않는다
    assert lines[1][1].startswith("GET /spo/probe/1 status: 401 (")
    assert lines[2][1].startswith("GET /spo/nope status: 404 (")
    assert all("secret" not in m and "token" not in m for _, m in lines)


def test_actuator_is_not_logged(client, caplog):
    caplog.set_level(logging.INFO, logger="HttpAccess")
    client.get("/actuator/health/liveness")
    assert access_lines(caplog) == []


def test_unhandled_error_is_logged_as_500(caplog):
    caplog.set_level(logging.INFO, logger="HttpAccess")
    app = build_app()

    @app.get("/spo/boom")
    async def boom() -> None:
        raise RuntimeError("boom")

    with TestClient(app, raise_server_exceptions=False) as c:
        response = c.get("/spo/boom", headers=bearer(make_token()))
    assert response.json() == {"status": 500, "message": "Internal Server Error"}
    assert access_lines(caplog)[0][0] == "ERROR"
    assert access_lines(caplog)[0][1].startswith("GET /spo/boom status: 500 (")


def test_can_be_disabled(caplog):
    caplog.set_level(logging.INFO, logger="HttpAccess")
    with TestClient(build_app(logging_http_access_enabled=False)) as c:
        c.get("/spo/probe/1")
    assert access_lines(caplog) == []


def test_failure_after_response_started_is_logged_as_500(caplog):
    from fastapi import BackgroundTasks

    caplog.set_level(logging.INFO, logger="HttpAccess")
    app = build_app()

    def fail() -> None:
        raise RuntimeError("background")

    @app.get("/spo/background")
    async def background(tasks: BackgroundTasks) -> dict:
        tasks.add_task(fail)
        return {}

    with TestClient(app, raise_server_exceptions=False) as c:
        c.get("/spo/background", headers=bearer(make_token()))
    assert access_lines(caplog)[0][0] == "ERROR"
    assert " status: 500 (" in access_lines(caplog)[0][1]


async def _call(app, receive_messages, send=None):
    from spo.access_log import AccessLogMiddleware

    messages = iter(receive_messages)

    async def receive():
        return next(messages)

    async def default_send(_):
        pass

    scope = {"type": "http", "method": "POST", "path": "/spo/x", "headers": []}
    await AccessLogMiddleware(app)(scope, receive, send or default_send)


def test_client_disconnect_while_reading_body_is_499(caplog):
    import asyncio

    import pytest
    from starlette.requests import ClientDisconnect

    caplog.set_level(logging.INFO, logger="HttpAccess")

    async def app(scope, receive, send):
        if (await receive())["type"] == "http.disconnect":
            raise ClientDisconnect

    with pytest.raises(ClientDisconnect):
        asyncio.run(_call(app, [{"type": "http.disconnect"}]))
    assert access_lines(caplog) == [("ERROR", access_lines(caplog)[0][1])]
    assert " status: 499 (" in access_lines(caplog)[0][1]


def test_client_disconnect_while_body_error_is_answered_is_499(caplog):
    # FastAPI는 본문을 읽다 끊기면 400으로 바꿔 답한다. 끊긴 요청이라 499로 남긴다
    import asyncio

    caplog.set_level(logging.INFO, logger="HttpAccess")

    async def app(scope, receive, send):
        await receive()
        await send({"type": "http.response.start", "status": 400, "headers": []})
        await send({"type": "http.response.body", "body": b"", "more_body": True})

    asyncio.run(_call(app, [{"type": "http.disconnect"}]))
    assert " status: 499 (" in access_lines(caplog)[0][1]


def test_client_gone_while_sending_response_is_499(caplog):
    import asyncio

    import pytest

    caplog.set_level(logging.INFO, logger="HttpAccess")

    async def app(scope, receive, send):
        await send({"type": "http.response.start", "status": 200, "headers": []})
        await send({"type": "http.response.body", "body": b"x"})

    async def broken_send(message):
        if message["type"] == "http.response.body":
            raise ConnectionResetError

    with pytest.raises(ConnectionResetError):
        asyncio.run(_call(app, [], broken_send))
    assert " status: 499 (" in access_lines(caplog)[0][1]
    assert access_lines(caplog)[0][0] == "ERROR"
