"""경로별 접근 규칙. 처음부터 막고 필요한 경로만 연다(새 라우트가 인증 없이 열리지 않게).

- GET /actuator/health, /actuator/health/**, /actuator/prometheus: 토큰 없이 허용
- /spo/**: ROLE_ADMIN 토큰만 허용. 관리자 ID는 request.state.admin_id
- 그 밖: 모두 거절
"""

from cryptography.hazmat.primitives.asymmetric.rsa import RSAPublicKey
from fastapi.responses import JSONResponse
from starlette.types import ASGIApp, Receive, Scope, Send

from spo.auth.jwt import InvalidToken, decode

ADMIN_ROLE = "ROLE_ADMIN"


def _is_open(method: str, path: str) -> bool:
    return method == "GET" and (
        path in ("/actuator/health", "/actuator/prometheus") or path.startswith("/actuator/health/")
    )


def _bearer(scope: Scope) -> str | None:
    for name, value in scope["headers"]:
        if name == b"authorization":
            scheme, _, token = value.decode("latin-1").partition(" ")
            return token.strip() or None if scheme.lower() == "bearer" else None
    return None


def _error(status: int, message: str) -> JSONResponse:
    return JSONResponse({"status": status, "message": message}, status_code=status)


class AdminAuthMiddleware:
    def __init__(self, app: ASGIApp, public_key: RSAPublicKey) -> None:
        self.app = app
        self.public_key = public_key

    async def __call__(self, scope: Scope, receive: Receive, send: Send) -> None:
        # 처음부터 막고 필요한 경로만 연다. WebSocket 라우트가 생기면 핸드셰이크 검사를 따로 만든다
        if scope["type"] == "websocket":
            await send({"type": "websocket.close", "code": 1008})
            return
        if scope["type"] != "http" or _is_open(scope["method"], scope["path"]):
            await self.app(scope, receive, send)
            return

        token = _bearer(scope)
        try:
            admin_id, role = decode(token, self.public_key) if token else (None, None)
        except InvalidToken:
            admin_id = None
        if admin_id is None:
            await _error(401, "인증이 필요합니다.")(scope, receive, send)
            return

        path = scope["path"]
        if role != ADMIN_ROLE or not (path == "/spo" or path.startswith("/spo/")):
            await _error(403, "접근 권한이 없습니다.")(scope, receive, send)
            return

        scope.setdefault("state", {})["admin_id"] = admin_id
        await self.app(scope, receive, send)
