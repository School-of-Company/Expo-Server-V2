"""다른 Expo 서비스 내부 API 호출의 공통 부분. evals/에서도 쓰므로 FastAPI에 의존하지 않는다."""

from typing import Self
from urllib.parse import quote

import httpx2
from pydantic import BaseModel, ConfigDict, SecretStr, ValidationError
from pydantic.alias_generators import to_camel

INTERNAL_TOKEN_HEADER = "X-Internal-Token"


class ProviderNotConfigured(Exception):
    """주소와 토큰을 넣지 않은 서비스를 불렀다. 처리하지 않으면 503으로 나간다."""

    def __init__(self, provider: str) -> None:
        super().__init__(f"{provider} 서비스 연결이 설정되지 않았습니다.")


class ProviderError(Exception):
    """상대 서비스 호출 실패. 처리하지 않으면 502로 나간다.

    status는 상대가 답한 상태 코드이고, 연결 실패나 타임아웃으로 응답을 받지 못했으면 None이다.
    메시지는 로그에 남으므로 상대 응답 본문을 넣지 않는다.
    """

    def __init__(self, provider: str, status: int | None, reason: str) -> None:
        super().__init__(f"{provider} 서비스 호출 실패({reason})")
        self.provider = provider
        self.status = status


def path_segment(value: str) -> str:
    """경로 변수 한 칸으로 인코딩한다. 비었거나 점뿐이면 httpx2가 경로를 정리해 다른 내부 API를 부르므로 거부한다."""
    if value in ("", ".", ".."):
        raise ValueError("경로 변수로 쓸 수 없는 값입니다.")
    return quote(value, safe="")


class ProviderModel(BaseModel):
    # 검증 오류 문구에 상대 응답 값이 들어가지 않게 한다
    model_config = ConfigDict(alias_generator=to_camel, populate_by_name=True, hide_input_in_errors=True)


class InternalApi:
    provider: str

    def __init__(
        self,
        url: str,
        token: SecretStr,
        timeout: httpx2.Timeout,
        transport: httpx2.AsyncBaseTransport | None = None,
    ) -> None:
        self._configured = bool(url)
        # trust_env=False: 내부 토큰이 환경 변수의 프록시로 나가지 않게 한다
        self._http = httpx2.AsyncClient(
            base_url=url,
            headers={INTERNAL_TOKEN_HEADER: token.get_secret_value()},
            timeout=timeout,
            transport=transport,
            trust_env=False,
        )

    async def __aenter__(self) -> Self:
        return self

    async def __aexit__(self, *_: object) -> None:
        await self._http.aclose()

    async def _get[T: ProviderModel](
        self,
        model: type[T],
        path: str,
        params: dict[str, str | int] | None = None,
        headers: dict[str, str] | None = None,
    ) -> T:
        if not self._configured:
            raise ProviderNotConfigured(self.provider)
        try:
            response = await self._http.get(path, params=params, headers=headers)
        except httpx2.RequestError as e:
            raise ProviderError(self.provider, None, type(e).__name__) from e
        if not response.is_success:
            raise ProviderError(self.provider, response.status_code, str(response.status_code))
        try:
            return model.model_validate_json(response.content, strict=True)
        except ValidationError as e:
            raise ProviderError(self.provider, response.status_code, "응답 해석 실패") from e
