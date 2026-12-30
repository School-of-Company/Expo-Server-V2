from pydantic_settings import BaseSettings, SettingsConfigDict

SERVICE_NAME = "expo-spo-server"


class Settings(BaseSettings):
    # 환경 변수가 우선이고, .env는 로컬 실행에서만 읽는다(없어도 된다)
    model_config = SettingsConfigDict(env_file=".env", extra="ignore")

    server_address: str = "127.0.0.1"
    server_port: int = 8085

    # 컨테이너에서는 DB가 localhost에 없으므로 POSTGRES_HOST로 지정한다
    postgres_host: str = "localhost"
    postgres_port: int = 35433
    postgres_db: str = "expo_spo"
    postgres_user: str = "expo"
    postgres_password: str
