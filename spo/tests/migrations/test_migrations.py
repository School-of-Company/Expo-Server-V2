# 로컬 Compose PostgreSQL이 떠 있어야 한다. 빈 임시 DB를 만들어 쓰고 지운다(개발용 DB는 건드리지 않는다).
import asyncio
import os
import subprocess
import sys
import uuid
from pathlib import Path

import asyncpg
import pytest

from spo.config import Settings

SERVICE_ROOT = Path(__file__).parents[2]


def run_sql(database: str, sql: str) -> list[asyncpg.Record]:
    async def run() -> list[asyncpg.Record]:
        settings = Settings()
        conn = await asyncpg.connect(
            host=settings.postgres_host,
            port=settings.postgres_port,
            user=settings.postgres_user,
            password=settings.postgres_password,
            database=database,
        )
        try:
            return await conn.fetch(sql)
        finally:
            await conn.close()

    return asyncio.run(run())


@pytest.fixture
def empty_db():
    name = f"spo_migration_test_{uuid.uuid4().hex}"
    admin_db = Settings().postgres_db
    run_sql(admin_db, f"CREATE DATABASE {name}")
    try:
        yield name
    finally:
        run_sql(admin_db, f"DROP DATABASE {name} WITH (FORCE)")


def alembic(database: str, *args: str) -> None:
    # env.py가 로그 설정을 바꾸므로 다른 테스트에 번지지 않게 별도 프로세스로 실행한다
    result = subprocess.run(
        [sys.executable, "-m", "alembic", *args],
        cwd=SERVICE_ROOT,
        env=os.environ | {"POSTGRES_DB": database, "PYTHONUTF8": "1"},
        capture_output=True,
        encoding="utf-8",
        timeout=60,
    )
    assert result.returncode == 0, result.stdout + result.stderr


def test_upgrade_creates_spo_schema_with_history_and_can_be_repeated(empty_db):
    alembic(empty_db, "upgrade", "head")
    alembic(empty_db, "upgrade", "head")

    comment = run_sql(empty_db, "SELECT obj_description('spo'::regnamespace, 'pg_namespace') AS c")
    assert comment[0]["c"] == "Expo Spo server: planning drafts, advice and approved insights"
    tables = run_sql(
        empty_db,
        "SELECT schemaname, tablename FROM pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema')",
    )
    assert ("spo", "alembic_version") in [tuple(t) for t in tables]
    assert {t["schemaname"] for t in tables} == {"spo"}
    assert len(run_sql(empty_db, "SELECT version_num FROM spo.alembic_version")) == 1


def test_downgrade_to_base_can_be_upgraded_again(empty_db):
    alembic(empty_db, "upgrade", "head")
    alembic(empty_db, "downgrade", "base")
    assert run_sql(empty_db, "SELECT version_num FROM spo.alembic_version") == []
    alembic(empty_db, "upgrade", "head")
    assert len(run_sql(empty_db, "SELECT version_num FROM spo.alembic_version")) == 1
