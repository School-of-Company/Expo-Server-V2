from pydantic_settings import BaseSettings, SettingsConfigDict
from sqlalchemy import URL

SERVICE_NAME = "expo-spo-server"


class Settings(BaseSettings):
    # 환경 변수가 우선이고, .env는 로컬 실행에서만 읽는다(없어도 된다). 빈 값은 기본값을 쓴다
    # 기동 실패 로그에 설정값(비밀값 포함)이 찍히지 않게 검증 오류에서 입력값을 뺀다
    model_config = SettingsConfigDict(env_file=".env", extra="ignore", env_ignore_empty=True, hide_input_in_errors=True)

    server_address: str = "127.0.0.1"
    server_port: int = 8085

    # 컨테이너에서는 DB가 localhost에 없으므로 POSTGRES_HOST로 지정한다
    postgres_host: str = "localhost"
    postgres_port: int = 35433
    postgres_db: str = "expo_spo"
    postgres_user: str = "expo"
    postgres_password: str

    # Auth 서버(Expo-User-Server) 액세스 토큰 서명 검증용 RS256 공개키(SPKI PEM). 비어 있으면 기동에 실패한다
    jwt_public_key: str = ""

    # 요청 1건당 접근 로그 1줄(module=HttpAccess)
    logging_http_access_enabled: bool = True

    @property
    def database_url(self) -> URL:
        # 문자열로 이어 붙이면 비밀번호의 @, %, / 에서 깨지므로 URL.create로 만든다
        return URL.create(
            "postgresql+asyncpg",
            username=self.postgres_user,
            password=self.postgres_password,
            host=self.postgres_host,
            port=self.postgres_port,
            database=self.postgres_db,
        )
