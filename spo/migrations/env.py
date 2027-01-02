"""Alembic 실행 환경. 접속 정보는 서버와 같은 Settings(POSTGRES_*)에서 읽는다."""

import asyncio

from alembic import context
from sqlalchemy import Connection, text
from sqlalchemy.ext.asyncio import create_async_engine
from sqlalchemy.pool import NullPool

from spo.config import Settings
from spo.logging import configure_logging

SCHEMA = "spo"


def run_migrations(connection: Connection) -> None:
    # 이력 테이블(alembic_version)도 스포 전용 스키마에 둔다
    context.configure(connection=connection, version_table_schema=SCHEMA)
    # 스키마 생성은 반드시 이 트랜잭션 안에서 한다. configure 전에 connection으로 SQL을 실행하면
    # Alembic이 바깥 트랜잭션으로 보고 커밋하지 않아 전부 롤백된다
    with context.begin_transaction():
        # 동시에 실행되면 한 번에 하나씩 적용한다(Alembic은 Flyway와 달리 잠그지 않는다). 트랜잭션이 끝나면 풀린다
        connection.execute(text("SELECT pg_advisory_xact_lock(hashtext('spo.alembic_version'))"))
        # 이력 테이블은 첫 리비전보다 먼저 만들어지므로 스키마를 리비전이 아니라 여기서 만든다.
        # IF NOT EXISTS는 스키마가 있어도 DB의 CREATE 권한을 요구하므로 없을 때만 실행한다
        if connection.scalar(text(f"SELECT to_regnamespace('{SCHEMA}') IS NULL")):
            connection.execute(text(f"CREATE SCHEMA {SCHEMA}"))
        context.run_migrations()


async def main() -> None:
    engine = create_async_engine(Settings().database_url, poolclass=NullPool)
    try:
        async with engine.connect() as connection:
            await connection.run_sync(run_migrations)
    finally:
        await engine.dispose()


if context.is_offline_mode():
    raise SystemExit("--sql(오프라인) 모드는 지원하지 않는다")

configure_logging()
asyncio.run(main())
