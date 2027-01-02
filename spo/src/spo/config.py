from typing import Self

from pydantic import PositiveFloat, SecretStr, field_validator, model_validator
from pydantic_settings import BaseSettings, SettingsConfigDict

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

    # 다른 Expo 서비스 내부 API. 주소와 토큰을 둘 다 비우면 기동하고 그 서비스 호출만 503이다
    # 토큰은 받는 쪽이 X-Internal-Token으로 검증하는 값이다(Expo EXPO_INTERNAL_TOKEN, Form INTERNAL_TOKEN)
    expo_service_url: str = ""
    expo_internal_token: SecretStr = SecretStr("")
    form_service_url: str = ""
    form_internal_token: SecretStr = SecretStr("")
    # 초 단위
    client_connect_timeout: PositiveFloat = 3
    client_read_timeout: PositiveFloat = 10

    @field_validator(
        "expo_service_url", "expo_internal_token", "form_service_url", "form_internal_token", mode="before"
    )
    @classmethod
    def _strip(cls, value: object) -> object:
        return value.strip() if isinstance(value, str) else value

    @model_validator(mode="after")
    def _require_url_and_token_together(self) -> Self:
        for name, url, token in (
            ("EXPO", self.expo_service_url, self.expo_internal_token),
            ("FORM", self.form_service_url, self.form_internal_token),
        ):
            if bool(url) != bool(token.get_secret_value()):
                raise ValueError(f"{name}_SERVICE_URL과 {name}_INTERNAL_TOKEN은 함께 넣거나 함께 비워야 합니다.")
        return self
