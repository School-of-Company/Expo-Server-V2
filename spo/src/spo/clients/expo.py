from spo.clients.base import InternalApi, ProviderModel, path_segment


class ExpoSummary(ProviderModel):
    title: str
    # yyyy-MM-dd
    started_day: str
    finished_day: str
    location: str | None = None


class AdminAccess(ProviderModel):
    expo_id: str
    admin_id: int
    permission: str
    policy_version: str
    scope: str


class ExpoApi(InternalApi):
    """Expo 서비스 내부 조회. 행사가 없으면 상대가 404로 답한다."""

    provider = "Expo"

    async def expo(self, expo_id: str) -> ExpoSummary:
        return await self._get(ExpoSummary, f"/internal/expo/{path_segment(expo_id)}")

    async def admin_access(self, expo_id: str, authorization: str) -> AdminAccess:
        """요청자의 Authorization을 그대로 넘긴다. 전역 관리자의 행사 조회 권한 확인이며 행사 소유권을 뜻하지 않는다."""
        return await self._get(
            AdminAccess,
            f"/internal/expo/{path_segment(expo_id)}/admin-access",
            headers={"Authorization": authorization},
        )
