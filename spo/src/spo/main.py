from collections.abc import AsyncIterator
from contextlib import asynccontextmanager

import asyncpg
from fastapi import FastAPI

from spo.config import Settings
from spo.exceptions import install_error_handlers
from spo.health.router import router as health_router


def create_app(settings: Settings | None = None) -> FastAPI:
    settings = settings or Settings()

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
            yield
        finally:
            await app.state.db.close()

    app = FastAPI(title="expo-spo-server", lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)
    install_error_handlers(app)
    app.include_router(health_router)
    return app
