# 베이스 이미지는 digest로 고정한다. 태그만 있는 줄은 .github/scripts/pin-base-images.sh 로 고정한다
FROM ghcr.io/astral-sh/uv:0.11@sha256:77280f2f771df71f90786c314fe1bbc1e023feac652969bbf139c280babf2eb7 AS uv

FROM python:3.13-slim@sha256:8ecf205d1da0963036b80808e1d91b2a92c6eb305ecf9e663b5b4934e33d0f1f AS build
COPY --from=uv /uv /usr/local/bin/uv
ENV UV_COMPILE_BYTECODE=1 UV_LINK_MODE=copy UV_PYTHON_DOWNLOADS=never
WORKDIR /app
# 의존성 층을 먼저 만들어 소스만 바뀌면 이 층을 다시 쓴다
COPY pyproject.toml uv.lock .python-version ./
RUN --mount=type=cache,target=/root/.cache/uv \
    uv sync --locked --no-dev --no-install-project
COPY src ./src
RUN --mount=type=cache,target=/root/.cache/uv \
    uv sync --locked --no-dev --no-editable

FROM python:3.13-slim@sha256:8ecf205d1da0963036b80808e1d91b2a92c6eb305ecf9e663b5b4934e33d0f1f
WORKDIR /app
RUN groupadd --system app && useradd --system --gid app --no-create-home app
COPY --from=build --chown=app:app /app/.venv /app/.venv
# 스키마 마이그레이션은 서버 기동과 따로 실행한다: docker run --rm --entrypoint alembic <환경 변수> <이미지> upgrade head
COPY --chown=app:app alembic.ini ./
COPY --chown=app:app migrations ./migrations
USER app
ENV PATH=/app/.venv/bin:$PATH PYTHONUNBUFFERED=1
# 설정 기본값(127.0.0.1)은 컨테이너 밖에서 닿지 않아 0.0.0.0으로 덮는다
ENV SERVER_ADDRESS=0.0.0.0
EXPOSE 8085
# 포트는 실행할 때의 SERVER_PORT를 따른다
HEALTHCHECK --interval=10s --timeout=5s --start-period=20s --retries=3 \
  CMD ["python", "-c", "import os, urllib.request; urllib.request.urlopen(f\"http://127.0.0.1:{os.environ.get('SERVER_PORT', '8085')}/actuator/health/readiness\", timeout=4)"]
ENTRYPOINT ["python", "-m", "spo"]
