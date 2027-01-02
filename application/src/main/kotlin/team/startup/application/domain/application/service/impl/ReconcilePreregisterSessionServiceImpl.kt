package team.startup.application.domain.application.service.impl

import org.slf4j.LoggerFactory
import org.springframework.stereotype.Service
import org.springframework.transaction.annotation.Propagation
import org.springframework.transaction.annotation.Transactional
import team.startup.application.domain.application.presentation.dto.PreregisterSessionKey
import team.startup.application.domain.application.repository.PreregisterSessionRepository
import team.startup.application.domain.application.service.ReconcilePreregisterSessionService

@Service
class ReconcilePreregisterSessionServiceImpl(
    private val ledger: PreregisterSessionLedger,
    private val repository: PreregisterSessionRepository,
    private val waitlist: PreregisterWaitlist,
    private val gateway: PreregisterSessionGateway,
) : ReconcilePreregisterSessionService {
    private val log = LoggerFactory.getLogger(javaClass)

    @Transactional(propagation = Propagation.NOT_SUPPORTED)
    override fun execute(command: PreregisterSessionKey): Boolean {
        if (command.sessionId <= 0) badSessionRequest("회차 ID가 올바르지 않습니다.")
        val pending =
            ledger.transactions.execute {
                ledger.lock(command.expoId)
                repository.pending(command.expoId, command.sessionId)
            } ?: return true
        // Keep this order. Expo never restores a change ID it dropped, so a definition read after the ID is gone is final:
        // either it already holds the change, or the change was abandoned. The other order can release a block being committed.
        val expoChange = gateway.pendingChange(command.expoId, command.sessionId)
        val observation = ledger.observe(command.expoId, command.sessionId)
        val reconciled =
            requireNotNull(
                ledger.transactions.execute {
                    ledger.lock(command.expoId)
                    val currentPending = repository.pending(command.expoId, command.sessionId)
                    if (currentPending == null) return@execute true
                    if (currentPending != pending) return@execute false
                    if (ledger.reconcile(command.expoId, command.sessionId, observation)) return@execute true
                    val (revision, request) = pending
                    if (observation == null || observation.revision >= revision || expoChange?.abandoned(request.changeId) != true) {
                        return@execute false
                    }
                    repository.release(command.expoId, command.sessionId, revision)
                    log.warn(
                        "Release preregister session block abandoned by Expo: {} / {} / {}",
                        command.expoId,
                        command.sessionId,
                        revision,
                    )
                    true
                },
            )
        // Reopening a closed session can make waiting parties promotable again.
        if (reconciled) waitlist.promoteQuietly(command.expoId, command.sessionId)
        return reconciled
    }
}
