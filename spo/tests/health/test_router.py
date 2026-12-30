# 로컬 Compose PostgreSQL이 떠 있어야 한다(CI도 같은 Compose를 쓴다).
from fastapi.testclient import TestClient
from support import build_app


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


def test_readiness_is_down_but_liveness_up_when_db_is_unreachable():
    # 닫힌 포트라 연결이 바로 거부된다
    with TestClient(build_app(postgres_port=1)) as c:
        response = c.get("/actuator/health/readiness")
        assert response.status_code == 503
        assert response.json() == {"status": "DOWN"}
        assert c.get("/actuator/health/liveness").status_code == 200
