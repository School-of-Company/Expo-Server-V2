import pytest
from cryptography.hazmat.primitives.asymmetric import rsa
from fastapi import WebSocket, WebSocketDisconnect
from fastapi.testclient import TestClient
from support import PUBLIC_PEM, bearer, build_app, make_token

UNAUTHORIZED = {"status": 401, "message": "인증이 필요합니다."}
FORBIDDEN = {"status": 403, "message": "접근 권한이 없습니다."}


def test_admin_token_reaches_spo_route_with_admin_id(client):
    response = client.get("/spo/probe/3", headers=bearer(make_token()))
    assert response.status_code == 200
    assert response.json() == {"admin_id": 7, "item_id": 3}


def test_health_and_prometheus_are_open_without_token(client):
    for path in ("/actuator/health/liveness", "/actuator/prometheus"):
        assert client.get(path).status_code == 200


def test_missing_or_non_bearer_token_is_401(client):
    assert client.get("/spo/probe/1").json() == UNAUTHORIZED
    response = client.get("/spo/probe/1", headers={"Authorization": f"Basic {make_token()}"})
    assert response.status_code == 401


@pytest.mark.parametrize(
    "token",
    [
        make_token(key=rsa.generate_private_key(public_exponent=65537, key_size=2048)),  # 다른 키로 서명
        make_token(exp=1),  # 만료
        make_token(iat=1_000, exp=1_000 + 16 * 60),  # 유효 시간 15분 초과
        make_token(sub="0"),
        make_token(sub="-1"),
        make_token(sub="admin"),
        make_token(sub=None),
        make_token(role=" "),
        make_token(role=None),
        make_token(role=["ROLE_ADMIN"]),
        "not-a-jwt",
    ],
)
def test_invalid_tokens_are_401(client, token):
    response = client.get("/spo/probe/1", headers=bearer(token))
    assert response.status_code == 401
    assert response.json() == UNAUTHORIZED


def test_token_issued_in_future_beyond_skew_is_401(client):
    import time

    now = int(time.time())
    assert client.get("/spo/probe/1", headers=bearer(make_token(iat=now + 60, exp=now + 300))).status_code == 401
    assert client.get("/spo/probe/1", headers=bearer(make_token(iat=now + 10, exp=now + 300))).status_code == 200


def test_hs256_token_signed_with_public_key_is_401(client):
    # 공개키를 HMAC 비밀로 쓰는 알고리즘 혼동 공격
    import base64
    import hashlib
    import hmac
    import json

    def b64(data: bytes) -> str:
        return base64.urlsafe_b64encode(data).rstrip(b"=").decode()

    header = b64(json.dumps({"alg": "HS256", "typ": "JWT"}).encode())
    payload = b64(json.dumps({"sub": "7", "role": "ROLE_ADMIN", "iat": 0, "exp": 9_999_999_999}).encode())
    signature = b64(hmac.new(PUBLIC_PEM.encode(), f"{header}.{payload}".encode(), hashlib.sha256).digest())
    response = client.get("/spo/probe/1", headers=bearer(f"{header}.{payload}.{signature}"))
    assert response.status_code == 401


def test_non_admin_role_is_403(client):
    response = client.get("/spo/probe/1", headers=bearer(make_token(role="ROLE_USER")))
    assert response.status_code == 403
    assert response.json() == FORBIDDEN


def test_paths_outside_spo_are_denied_even_for_admin(client):
    assert client.get("/other").json() == UNAUTHORIZED
    assert client.get("/other", headers=bearer(make_token())).json() == FORBIDDEN
    # /spo 로 시작하지만 /spo 하위가 아닌 경로
    assert client.get("/spoof", headers=bearer(make_token())).status_code == 403
    # 열린 경로도 GET 만 허용한다
    assert client.post("/actuator/health/liveness").status_code == 401


def test_unknown_spo_path_for_admin_keeps_error_format(client):
    response = client.get("/spo/unknown", headers=bearer(make_token()))
    assert response.json() == {"status": 404, "message": "요청을 처리할 수 없습니다."}


def test_empty_public_key_fails_startup():
    from support import build_app

    with pytest.raises(ValueError, match="JWT_PUBLIC_KEY"):
        build_app(jwt_public_key="")


def test_public_key_with_escaped_newlines_is_accepted():
    from spo.auth.jwt import load_public_key

    load_public_key(PUBLIC_PEM.replace("\n", "\\n"))


def test_websocket_is_rejected_even_with_admin_token():
    app = build_app()

    @app.websocket("/spo/ws")
    async def ws(websocket: WebSocket) -> None:
        await websocket.accept()
        await websocket.send_text("열림")

    with TestClient(app) as c, pytest.raises(WebSocketDisconnect) as closed:
        with c.websocket_connect("/spo/ws", headers=bearer(make_token())) as socket:
            socket.receive_text()
    assert closed.value.code == 1008
