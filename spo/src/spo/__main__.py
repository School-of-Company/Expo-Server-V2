import uvicorn

from spo.config import Settings
from spo.logging import configure_logging
from spo.main import create_app


def main() -> None:
    configure_logging()
    settings = Settings()
    # log_config=None: uvicorn 기본 평문 로그 설정을 쓰지 않고 위의 JSON 설정을 따른다
    uvicorn.run(
        create_app(settings),
        host=settings.server_address,
        port=settings.server_port,
        log_config=None,
        server_header=False,
    )


if __name__ == "__main__":
    main()
