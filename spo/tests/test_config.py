import pytest
from pydantic import ValidationError
from sqlalchemy import make_url

from spo.config import Settings


def test_empty_env_values_fall_back_to_defaults(monkeypatch):
    monkeypatch.setenv("LOGGING_HTTP_ACCESS_ENABLED", "")
    monkeypatch.setenv("SERVER_PORT", "")
    settings = Settings()
    assert settings.logging_http_access_enabled is True
    assert settings.server_port == 8085


def test_false_disables_access_log(monkeypatch):
    monkeypatch.setenv("LOGGING_HTTP_ACCESS_ENABLED", "false")
    assert Settings().logging_http_access_enabled is False


def test_validation_error_does_not_contain_setting_values(monkeypatch):
    monkeypatch.setenv("JWT_PUBLIC_KEY", "SECRETKEYVALUE")
    monkeypatch.setenv("SERVER_PORT", "not-a-port")
    with pytest.raises(ValidationError) as error:
        Settings(_env_file=None)
    assert "server_port" in str(error.value)
    assert "SECRETKEYVALUE" not in str(error.value)
    assert "not-a-port" not in str(error.value)


def test_database_url_keeps_special_characters_in_password():
    settings = Settings(
        _env_file=None,
        postgres_host="localhost",
        postgres_port=35433,
        postgres_db="expo_spo",
        postgres_password="p@ss/w%rd:1",
    )
    url = make_url(settings.database_url.render_as_string(hide_password=False))
    assert url.password == "p@ss/w%rd:1"
    assert (url.host, url.port, url.database) == ("localhost", 35433, "expo_spo")
