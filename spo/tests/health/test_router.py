# 로컬 Compose PostgreSQL이 떠 있어야 한다(CI도 같은 Compose를 쓴다).
from fastapi.testclient import TestClient
from support import bearer, build_app, make_token


def test_liveness_and_prometheus_are_up(client):
    assert client.get("/actuator/health/liveness").json() == {"status": "UP"}
    prometheus = client.get("/actuator/prometheus")
    assert prometheus.status_code == 200
    assert "python_info" in prometheus.text


def test_readiness_is_up_when_db_answers(client):
    for path in ("/actuator/health", "/actuator/health/readiness"):
        response = client.get(path)
        assert response.status_code == 200
        assert response.json() == {"status": "UP"}


def test_readiness_is_down_but_liveness_up_when_db_is_unreachable(caplog):
    # 닫힌 포트라 연결이 바로 거부된다
    with TestClient(build_app(postgres_port=1)) as c:
        response = c.get("/actuator/health/readiness")
        assert response.status_code == 503
        assert response.json() == {"status": "DOWN"}
        assert any(r.message.startswith("DB 확인 실패: ") for r in caplog.records)
        assert c.get("/actuator/health/liveness").status_code == 200


def test_errors_keep_spring_messages_and_headers():
    app = build_app()

    @app.get("/spo/boom")
    async def boom() -> None:
        raise RuntimeError("boom")

    admin = bearer(make_token())
    with TestClient(app, raise_server_exceptions=False) as c:
        assert c.get("/spo/unknown", headers=admin).json() == {"status": 404, "message": "요청을 처리할 수 없습니다."}
        assert c.get("/spo/probe/abc", headers=admin).json() == {"status": 400, "message": "잘못된 요청입니다."}
        response = c.post("/spo/probe/1", headers=admin)
        assert response.json() == {"status": 405, "message": "요청을 처리할 수 없습니다."}
        assert response.headers["allow"] == "GET, HEAD"
        assert c.get("/spo/boom", headers=admin).json() == {"status": 500, "message": "서버 오류가 발생했습니다."}
