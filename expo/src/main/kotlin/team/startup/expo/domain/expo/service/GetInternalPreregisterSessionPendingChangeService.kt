package team.startup.expo.domain.expo.service

import team.startup.expo.domain.expo.presentation.dto.response.PreregisterSessionPendingChangeResponse

interface GetInternalPreregisterSessionPendingChangeService {
    fun execute(
        expoId: String,
        sessionId: Long,
    ): PreregisterSessionPendingChangeResponse
}
