import pytest
from pydantic import ValidationError

from spo.config import Settings


def test_empty_env_values_fall_back_to_defaults(monkeypatch):
    monkeypatch.setenv("LOGGING_HTTP_ACCESS_ENABLED", "")
    monkeypatch.setenv("SERVER_PORT", "")
    monkeypatch.setenv("CLIENT_CONNECT_TIMEOUT", "")
    monkeypatch.setenv("CLIENT_READ_TIMEOUT", "")
    settings = Settings()
    assert settings.logging_http_access_enabled is True
    assert settings.server_port == 8085
    assert (settings.client_connect_timeout, settings.client_read_timeout) == (3, 10)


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


@pytest.mark.parametrize("name", ["EXPO", "FORM"])
@pytest.mark.parametrize(("url", "token"), [("http://localhost:1", " "), ("", "real-token")])
def test_provider_url_and_token_must_be_set_together(monkeypatch, name, url, token):
    monkeypatch.setenv(f"{name}_SERVICE_URL", url)
    monkeypatch.setenv(f"{name}_INTERNAL_TOKEN", token)
    with pytest.raises(ValidationError, match=f"{name}_SERVICE_URL과 {name}_INTERNAL_TOKEN") as error:
        Settings(_env_file=None, postgres_password="x")
    assert "real-token" not in str(error.value)


def test_settings_repr_hides_internal_token(monkeypatch):
    monkeypatch.setenv("EXPO_SERVICE_URL", "http://localhost:1")
    monkeypatch.setenv("EXPO_INTERNAL_TOKEN", "real-token")
    settings = Settings(_env_file=None, postgres_password="x")
    assert settings.expo_internal_token.get_secret_value() == "real-token"
    assert "real-token" not in repr(settings)
