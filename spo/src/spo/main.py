from collections.abc import AsyncIterator
from contextlib import asynccontextmanager

from fastapi import FastAPI
from sqlalchemy.ext.asyncio import create_async_engine

from spo.access_log import AccessLogMiddleware
from spo.auth.jwt import load_public_key
from spo.auth.middleware import AdminAuthMiddleware
from spo.config import Settings
from spo.exceptions import install_error_handlers
from spo.health.router import router as health_router


def create_app(settings: Settings | None = None) -> FastAPI:
    settings = settings or Settings()
    public_key = load_public_key(settings.jwt_public_key)

    @asynccontextmanager
    async def lifespan(app: FastAPI) -> AsyncIterator[None]:
        # 기동 때 DB에 붙지 않는다. 연결은 처음 쓸 때 맺어 DB가 늦게 떠도 liveness는 살아 있다
        # pool_pre_ping: DB가 재시작돼 끊긴 연결을 꺼내면 버리고 새로 맺는다
        app.state.db = create_async_engine(settings.database_url, pool_size=5, max_overflow=0, pool_pre_ping=True)
        try:
            yield
        finally:
            await app.state.db.dispose()

    app = FastAPI(title="expo-spo-server", lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)
    install_error_handlers(app)
    # 나중에 더한 미들웨어가 바깥이다. 접근 로그가 인증 바깥에 있어야 401/403 거절도 남는다
    app.add_middleware(AdminAuthMiddleware, public_key=public_key)
    if settings.logging_http_access_enabled:
        app.add_middleware(AccessLogMiddleware)
    app.include_router(health_router)
    return app
