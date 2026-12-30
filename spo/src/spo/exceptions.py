"""오류 응답은 기존 계약과 같은 {status, message} 형식으로 낸다."""

from http import HTTPStatus

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from starlette.exceptions import HTTPException


def _body(status: int, message: str, headers: dict[str, str] | None = None) -> JSONResponse:
    return JSONResponse({"status": status, "message": message}, status_code=status, headers=headers)


# 기존 Spring과 같은 문구. 업무 코드가 직접 넣은 detail만 그대로 쓴다
def _generic_message(status: int) -> str:
    return "잘못된 요청입니다." if status == 400 else "요청을 처리할 수 없습니다."


async def _http_error(_: Request, exc: HTTPException) -> JSONResponse:
    custom = isinstance(exc.detail, str) and exc.detail != HTTPStatus(exc.status_code).phrase
    message = exc.detail if custom else _generic_message(exc.status_code)
    return _body(exc.status_code, message, exc.headers)


async def _validation_error(_: Request, exc: RequestValidationError) -> JSONResponse:
    return _body(400, _generic_message(400))


# 로그는 남기지 않는다. ServerErrorMiddleware가 응답 뒤 예외를 다시 던져 uvicorn이 같은 JSON으로 한 번 남긴다
async def _unexpected_error(_: Request, exc: Exception) -> JSONResponse:
    return _body(500, "서버 오류가 발생했습니다.")


def install_error_handlers(app: FastAPI) -> None:
    app.add_exception_handler(HTTPException, _http_error)
    app.add_exception_handler(RequestValidationError, _validation_error)
    app.add_exception_handler(Exception, _unexpected_error)
