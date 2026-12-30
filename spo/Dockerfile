# 베이스 이미지는 digest로 고정한다. 태그만 있는 줄은 .github/scripts/pin-base-images.sh 로 고정한다
FROM ghcr.io/astral-sh/uv:0.14@sha256:63f073253f2826c7776cfd6072c08003422c4ada0ed87c7edc734ad2358f2c7f AS uv

FROM python:3.15-slim@sha256:0f67aa500f18586fe4e9bb124c4431661e28e5254fddab76027fc8b8fc751b8a AS build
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

FROM python:3.15-slim@sha256:0f67aa500f18586fe4e9bb124c4431661e28e5254fddab76027fc8b8fc751b8a
WORKDIR /app
RUN groupadd --system app && useradd --system --gid app --no-create-home app
COPY --from=build --chown=app:app /app/.venv /app/.venv
USER app
ENV PATH=/app/.venv/bin:$PATH PYTHONUNBUFFERED=1
# 설정 기본값(127.0.0.1)은 컨테이너 밖에서 닿지 않아 0.0.0.0으로 덮는다
ENV SERVER_ADDRESS=0.0.0.0
EXPOSE 8085
# 포트는 실행할 때의 SERVER_PORT를 따른다
HEALTHCHECK --interval=10s --timeout=5s --start-period=20s --retries=3 \
  CMD ["python", "-c", "import os, urllib.request; urllib.request.urlopen(f\"http://127.0.0.1:{os.environ.get('SERVER_PORT', '8085')}/actuator/health/readiness\", timeout=4)"]
ENTRYPOINT ["python", "-m", "spo"]
