package team.startup.expo.domain.expo.service.impl

import org.springframework.data.repository.findByIdOrNull
import org.springframework.http.HttpStatus
import org.springframework.stereotype.Service
import org.springframework.transaction.annotation.Transactional
import team.startup.expo.domain.expo.presentation.dto.response.PreregisterSessionPendingChangeResponse
import team.startup.expo.domain.expo.repository.PreregisterSessionChangeRepository
import team.startup.expo.domain.expo.repository.PreregisterSessionRepository
import team.startup.expo.domain.expo.service.GetInternalPreregisterSessionPendingChangeService
import team.startup.expo.global.exception.ExpectedException

@Service
class GetInternalPreregisterSessionPendingChangeServiceImpl(
    private val sessions: PreregisterSessionRepository,
    private val pendingChanges: PreregisterSessionChangeRepository,
) : GetInternalPreregisterSessionPendingChangeService {
    @Transactional(readOnly = true)
    override fun execute(
        expoId: String,
        sessionId: Long,
    ): PreregisterSessionPendingChangeResponse {
        sessions.findByIdAndExpoId(sessionId, expoId) ?: throw ExpectedException(HttpStatus.NOT_FOUND, "회차를 찾지 못 했습니다.")
        return PreregisterSessionPendingChangeResponse(pendingChanges.findByIdOrNull(sessionId)?.changeId)
    }
}
