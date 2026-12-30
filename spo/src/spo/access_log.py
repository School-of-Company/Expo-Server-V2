"""요청 1건당 접근 로그 1줄(`GET /spo/drafts/{id} status: 200 (12ms)`). Expo 서비스 공통 형식이다.

경로는 매칭된 라우트 템플릿을 쓰고, 없으면(인증 거절·404) 쿼리를 뺀 경로를 200자까지 쓴다.
쿼리·헤더·쿠키·본문은 남기지 않는다. /actuator/** 는 남기지 않는다.

499는 요청 본문을 읽는 중이거나 스트리밍 응답 중에 클라이언트가 끊겼을 때만 남는다. uvicorn은 끊긴 연결에
써도 예외 없이 무시하므로, 핸들러가 처리하는 동안 떠난 요청은 핸들러가 낸 상태(대개 200)로 남는다.
"""

import logging
import time

from starlette.requests import ClientDisconnect
from starlette.types import ASGIApp, Message, Receive, Scope, Send

# module_of가 점 없는 로거 이름을 그대로 module로 쓴다 -> module=HttpAccess
log = logging.getLogger("HttpAccess")
CLIENT_CLOSED_REQUEST = 499
MAX_PATH_LENGTH = 200


def _path_of(scope: Scope) -> str:
    route = scope.get("route")
    template = getattr(route, "path_format", None) or getattr(route, "path", None)
    return template or scope["path"][:MAX_PATH_LENGTH]


class AccessLogMiddleware:
    def __init__(self, app: ASGIApp) -> None:
        self.app = app

    async def __call__(self, scope: Scope, receive: Receive, send: Send) -> None:
        path = scope.get("path", "")
        if scope["type"] != "http" or path == "/actuator" or path.startswith("/actuator/"):
            await self.app(scope, receive, send)
            return

        started = time.perf_counter()
        status = 500  # 응답을 시작하지 못하고 예외가 나면 서버가 500으로 바꾼다
        response_done = False
        disconnected = False

        async def receive_watching_disconnect() -> Message:
            nonlocal disconnected
            message = await receive()
            if message["type"] == "http.disconnect" and not response_done:
                disconnected = True
            return message

        async def send_with_status(message: Message) -> None:
            nonlocal status, response_done, disconnected
            if message["type"] == "http.response.start":
                status = message["status"]
            try:
                await send(message)
            except OSError:  # uvicorn은 끊긴 연결에 쓰면 그냥 돌아온다. 예외를 던지는 서버에 대비한 것이다
                disconnected = True
                raise
            # 마지막 본문까지 보낸 뒤에 끊긴 것은 정상 완료로 본다
            if message["type"] == "http.response.body" and not message.get("more_body", False):
                response_done = True

        try:
            await self.app(scope, receive_watching_disconnect, send_with_status)
        except ClientDisconnect:
            disconnected = True
            raise
        except Exception:
            # 응답을 시작한 뒤(스트리밍·백그라운드 작업) 실패해도 실패로 남긴다
            status = 500
            raise
        finally:
            if disconnected and not response_done:
                status = CLIENT_CLOSED_REQUEST
            elapsed_ms = int((time.perf_counter() - started) * 1000)
            message = f"{scope['method']} {_path_of(scope)} status: {status} ({elapsed_ms}ms)"
            if status >= 500 or status == CLIENT_CLOSED_REQUEST:
                level = logging.ERROR
            elif status >= 400:
                level = logging.WARNING
            else:
                level = logging.INFO
            log.log(level, message)
