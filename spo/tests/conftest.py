import pytest
from fastapi.testclient import TestClient
from support import build_app


@pytest.fixture
def client():
    with TestClient(build_app()) as c:
        yield c
