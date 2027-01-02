"""Expo 로그 표준: stdout에 JSON 한 줄, 필수 키 @timestamp/level/service/module/message."""

import json
import logging
import sys
from datetime import UTC, datetime

from spo.config import SERVICE_NAME


def module_of(logger_name: str) -> str:
    """우리 코드(spo.<기능>...)는 기능 이름을, 그 밖의 로거는 로거 이름의 바로 위 이름을 쓴다."""
    segments = logger_name.split(".")
    if len(segments) >= 2 and segments[0] == "spo":
        return segments[1]
    return segments[-2] if len(segments) >= 2 else segments[0]


# Expo 로그 표준의 level 값(TRACE/DEBUG/INFO/WARN/ERROR)에 맞춘다
_LEVELS = {"WARNING": "WARN", "CRITICAL": "ERROR"}


class JsonFormatter(logging.Formatter):
    def format(self, record: logging.LogRecord) -> str:
        line = {
            "@timestamp": datetime.fromtimestamp(record.created, UTC).isoformat(timespec="milliseconds"),
            "level": _LEVELS.get(record.levelname, record.levelname),
            "service": SERVICE_NAME,
            "module": module_of(record.name),
            "logger_name": record.name,
            "message": record.getMessage(),
        }
        if record.exc_info and record.exc_info[0]:
            # 오류 알림은 stack_trace의 첫 단어를 예외 이름으로 쓴다. Java처럼 "예외: 메시지"로 시작하게 한다
            exc_type, exc, _ = record.exc_info
            line["stack_trace"] = f"{exc_type.__name__}: {exc}\n{self.formatException(record.exc_info)}"
        return json.dumps(line, ensure_ascii=False)


def configure_logging() -> None:
    handler = logging.StreamHandler(sys.stdout)
    handler.setFormatter(JsonFormatter())
    root = logging.getLogger()
    root.handlers = [handler]
    root.setLevel(logging.INFO)
    # uvicorn 로거도 root로 보내 같은 JSON 형식으로 찍는다. 요청별 접근 로그는 #164에서 따로 남긴다
    for name in ("uvicorn", "uvicorn.error"):
        logging.getLogger(name).handlers = []
        logging.getLogger(name).propagate = True
    logging.getLogger("uvicorn.access").disabled = True
    # httpx2는 요청마다 쿼리 문자열이 든 전체 URL을 INFO로 찍는다
    logging.getLogger("httpx2").setLevel(logging.WARNING)
