import logging
import sys

import uvicorn

from spo.config import Settings
from spo.logging import configure_logging
from spo.main import create_app


def main() -> None:
    configure_logging()
    try:
        settings = Settings()
        app = create_app(settings)
    except Exception:
        # 설정 오류도 평문 traceback 대신 JSON 한 줄로 남기고 끝낸다
        logging.getLogger("spo").exception("기동 실패")
        sys.exit(1)
    # log_config=None: uvicorn 기본 평문 로그 설정을 쓰지 않고 위의 JSON 설정을 따른다
    uvicorn.run(
        app,
        host=settings.server_address,
        port=settings.server_port,
        log_config=None,
        server_header=False,
    )


if __name__ == "__main__":
    main()
