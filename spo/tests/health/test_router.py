# 로컬 Compose PostgreSQL이 떠 있어야 한다(CI도 같은 Compose를 쓴다).
from fastapi.testclient import TestClient

from spo.config import Settings
from spo.main import create_app


def client(**overrides) -> TestClient:
    return TestClient(create_app(Settings(**overrides)))


def test_liveness_and_prometheus_are_up():
    with client() as c:
        assert c.get("/actuator/health/liveness").json() == {"status": "UP"}
        prometheus = c.get("/actuator/prometheus")
        assert prometheus.status_code == 200
        assert "python_info" in prometheus.text


def test_readiness_is_up_when_db_answers():
    with client() as c:
        for path in ("/actuator/health", "/actuator/health/readiness"):
            response = c.get(path)
            assert response.status_code == 200
            assert response.json() == {"status": "UP"}


def test_readiness_is_down_but_liveness_up_when_db_is_unreachable():
    # 닫힌 포트라 연결이 바로 거부된다
    with client(postgres_port=1) as c:
        response = c.get("/actuator/health/readiness")
        assert response.status_code == 503
        assert response.json() == {"status": "DOWN"}
        assert c.get("/actuator/health/liveness").status_code == 200


def test_api_docs_are_not_exposed():
    with client() as c:
        assert c.get("/docs").status_code == 404
        assert c.get("/openapi.json").status_code == 404


def test_errors_use_status_message_body():
    with client() as c:
        response = c.get("/spo/unknown")
        assert response.status_code == 404
        assert response.json() == {"status": 404, "message": "Not Found"}
        response = c.post("/actuator/health/liveness")
        assert response.status_code == 405
        assert response.json() == {"status": 405, "message": "Method Not Allowed"}
        assert response.headers["allow"] == "GET, HEAD"
