import time

import jwt
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric import rsa
from fastapi import FastAPI, Request

from spo.config import Settings
from spo.main import create_app

_KEY = rsa.generate_private_key(public_exponent=65537, key_size=2048)
PUBLIC_PEM = (
    _KEY.public_key().public_bytes(serialization.Encoding.PEM, serialization.PublicFormat.SubjectPublicKeyInfo).decode()
)


def make_token(key=_KEY, algorithm="RS256", **overrides) -> str:
    now = int(time.time())
    claims = {"sub": "7", "role": "ROLE_ADMIN", "iat": now, "exp": now + 600} | overrides
    claims = {k: v for k, v in claims.items() if v is not None}
    return jwt.encode(claims, key, algorithm=algorithm)


def bearer(token: str) -> dict[str, str]:
    return {"Authorization": f"Bearer {token}"}


def build_app(**overrides) -> FastAPI:
    app = create_app(Settings(**({"jwt_public_key": PUBLIC_PEM} | overrides)))

    # 인증 규칙을 HTTP로 확인하려고 테스트에서만 /spo 라우트를 둔다
    @app.get("/spo/probe/{item_id}")
    async def probe(item_id: int, request: Request) -> dict:
        return {"admin_id": request.state.admin_id, "item_id": item_id}

    @app.get("/other")
    async def other() -> dict:
        return {}

    return app
