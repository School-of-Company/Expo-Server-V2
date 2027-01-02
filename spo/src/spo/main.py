from collections.abc import AsyncIterator
from contextlib import asynccontextmanager

import asyncpg
import httpx2
from fastapi import FastAPI

from spo.access_log import AccessLogMiddleware
from spo.auth.jwt import load_public_key
from spo.auth.middleware import AdminAuthMiddleware
from spo.clients.expo import ExpoApi
from spo.clients.form import FormApi
from spo.config import Settings
from spo.exceptions import install_error_handlers
from spo.health.router import router as health_router


def create_app(settings: Settings | None = None) -> FastAPI:
    settings = settings or Settings()
    public_key = load_public_key(settings.jwt_public_key)

    timeout = httpx2.Timeout(settings.client_read_timeout, connect=settings.client_connect_timeout)

    @asynccontextmanager
    async def lifespan(app: FastAPI) -> AsyncIterator[None]:
        # 기동 때 DB에 붙지 않는다. 연결은 처음 쓸 때 맺어 DB가 늦게 떠도 liveness는 살아 있다
        app.state.db = await asyncpg.create_pool(
            host=settings.postgres_host,
            port=settings.postgres_port,
            database=settings.postgres_db,
            user=settings.postgres_user,
            password=settings.postgres_password,
            min_size=0,
            max_size=5,
        )
        try:
            async with (
                ExpoApi(settings.expo_service_url, settings.expo_internal_token, timeout) as app.state.expo_api,
                FormApi(settings.form_service_url, settings.form_internal_token, timeout) as app.state.form_api,
            ):
                yield
        finally:
            await app.state.db.close()

    app = FastAPI(title="expo-spo-server", lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)
    install_error_handlers(app)
    # 나중에 더한 미들웨어가 바깥이다. 접근 로그가 인증 바깥에 있어야 401/403 거절도 남는다
    app.add_middleware(AdminAuthMiddleware, public_key=public_key)
    if settings.logging_http_access_enabled:
        app.add_middleware(AccessLogMiddleware)
    app.include_router(health_router)
    return app
