"""spo 스키마 초기화 (이전 Flyway V1__init_spo_schema.sql과 같은 결과)

Revision ID: 0001
Revises:
"""

from alembic import op

revision: str = "0001"
down_revision: str | None = None
branch_labels: str | None = None
depends_on: str | None = None


def upgrade() -> None:
    # 스키마 자체는 이력 테이블보다 먼저 있어야 해서 env.py가 만든다
    op.execute("COMMENT ON SCHEMA spo IS 'Expo Spo server: planning drafts, advice and approved insights'")


def downgrade() -> None:
    # 이력 테이블이 spo 스키마에 있으므로 스키마는 지우지 않는다
    op.execute("COMMENT ON SCHEMA spo IS NULL")
