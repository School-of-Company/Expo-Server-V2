import asyncio
import logging

from fastapi import APIRouter, Request, Response
from fastapi.responses import JSONResponse
from prometheus_client import CONTENT_TYPE_LATEST, generate_latest
from sqlalchemy import text
from sqlalchemy.ext.asyncio import AsyncEngine

router = APIRouter(prefix="/actuator")
log = logging.getLogger(__name__)


def _status(up: bool) -> JSONResponse:
    return JSONResponse({"status": "UP" if up else "DOWN"}, status_code=200 if up else 503)


async def _db_up(engine: AsyncEngine) -> bool:
    try:
        async with asyncio.timeout(3), engine.connect() as conn:
            await conn.execute(text("SELECT 1"))
        return True
    except Exception as e:
        # /actuator는 접근 로그가 없어 503의 이유를 여기서 남긴다. 메시지에 접속 정보가 섞일 수 있어 이름만 쓴다
        log.warning("DB 확인 실패: %s", type(e).__name__)
        return False


@router.get("/health/liveness")
async def liveness() -> JSONResponse:
    return _status(True)


# 준비 상태에는 DB만 넣는다(다른 서비스 장애로 트래픽에서 빠지지 않게)
@router.get("/health/readiness")
@router.get("/health")
async def readiness(request: Request) -> JSONResponse:
    return _status(await _db_up(request.app.state.db))


@router.get("/prometheus")
async def prometheus() -> Response:
    return Response(generate_latest(), media_type=CONTENT_TYPE_LATEST)
