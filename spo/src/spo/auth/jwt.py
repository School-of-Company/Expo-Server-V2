"""관리자 액세스 토큰 검증. Expo·Report 서버와 같은 방식(RS256 공개키, role 클레임)이다.

Gateway는 서명만 확인하고 역할은 보지 않는다. X-User-Id 같은 헤더는 신뢰하지 않고, 관리자 ID는 토큰의 숫자 sub다.
"""

import time

import jwt
from cryptography.hazmat.primitives.asymmetric.rsa import RSAPublicKey
from cryptography.hazmat.primitives.serialization import load_pem_public_key

MAX_TOKEN_LIFETIME_SECONDS = 15 * 60
ISSUED_AT_SKEW_SECONDS = 30


class InvalidToken(Exception):
    pass


def load_public_key(pem: str) -> RSAPublicKey:
    if not pem.strip():
        raise ValueError(
            "JWT_PUBLIC_KEY가 비어 있습니다. "
            "Expo-User-Server JWT_PRIVATE_KEY와 짝인 RS256 공개키(SPKI PEM)를 설정하세요."
        )
    # .env에는 PEM 줄바꿈을 \n 으로 적어 한 줄로 넣는다
    key = load_pem_public_key(pem.replace("\\n", "\n").encode())
    if not isinstance(key, RSAPublicKey):
        raise ValueError("JWT_PUBLIC_KEY는 RSA 공개키여야 합니다.")
    return key


def decode(token: str, key: RSAPublicKey, now: float | None = None) -> tuple[int, str]:
    """검증한 토큰의 (관리자 ID, role)을 돌려준다. 조건에 맞지 않으면 InvalidToken."""
    now = time.time() if now is None else now
    try:
        claims = jwt.decode(
            token,
            key,
            algorithms=["RS256"],
            options={"require": ["sub", "iat", "exp"], "verify_exp": False, "verify_iat": False},
        )
    except jwt.PyJWTError as e:
        raise InvalidToken from e

    sub, iat, exp, role = claims["sub"], claims["iat"], claims["exp"], claims.get("role")
    valid = (
        sub.isdecimal()
        and int(sub) > 0
        and isinstance(iat, int | float)
        and isinstance(exp, int | float)
        and 0 < exp - iat <= MAX_TOKEN_LIFETIME_SECONDS
        and iat <= now + ISSUED_AT_SKEW_SECONDS
        and exp > now
        and isinstance(role, str)
        and role.strip() != ""
    )
    if not valid:
        raise InvalidToken
    return int(sub), role
