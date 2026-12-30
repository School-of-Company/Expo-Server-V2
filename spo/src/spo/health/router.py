import asyncpg
from fastapi import APIRouter, Request, Response
from fastapi.responses import JSONResponse
from prometheus_client import CONTENT_TYPE_LATEST, generate_latest

router = APIRouter(prefix="/actuator")


def _status(up: bool) -> JSONResponse:
    return JSONResponse({"status": "UP" if up else "DOWN"}, status_code=200 if up else 503)


async def _db_up(pool: asyncpg.Pool) -> bool:
    try:
        async with pool.acquire(timeout=3) as conn:
            await conn.fetchval("SELECT 1", timeout=3)
        return True
    except Exception:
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
