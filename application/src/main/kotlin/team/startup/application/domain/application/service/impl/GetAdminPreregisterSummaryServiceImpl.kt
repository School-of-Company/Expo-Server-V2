package team.startup.application.domain.application.service.impl

import org.springframework.http.HttpStatus
import org.springframework.stereotype.Service
import org.springframework.transaction.PlatformTransactionManager
import org.springframework.transaction.annotation.Propagation
import org.springframework.transaction.annotation.Transactional
import org.springframework.transaction.support.TransactionTemplate
import org.springframework.web.server.ResponseStatusException
import team.startup.application.domain.application.presentation.dto.AdminOccupation
import team.startup.application.domain.application.presentation.dto.AdminPreregisterOccupationSummary
import team.startup.application.domain.application.presentation.dto.AdminPreregisterSummary
import team.startup.application.domain.application.repository.PreregisterSessionRepository
import team.startup.application.domain.application.service.GetAdminPreregisterSummaryService
import tools.jackson.databind.ObjectMapper
import java.util.UUID

@Service
class GetAdminPreregisterSummaryServiceImpl(
    private val repository: PreregisterSessionRepository,
    private val participants: AdminParticipantGateway,
    private val mapper: ObjectMapper,
    transactionManager: PlatformTransactionManager,
) : GetAdminPreregisterSummaryService {
    private val reads = TransactionTemplate(transactionManager).apply { isReadOnly = true }

    // The User occupation lookup runs after the ledger snapshot, outside the transaction and Expo lock.
    @Transactional(propagation = Propagation.NOT_SUPPORTED)
    override fun execute(expoId: UUID): AdminPreregisterSummary {
        val (summary, confirmedIds, waiting) =
            requireNotNull(
                reads.execute {
                    repository.readLock(expoId)
                    if (repository.expoDeleted(expoId)) throw ResponseStatusException(HttpStatus.CONFLICT, "삭제된 행사입니다.")
                    Triple(
                        repository.adminSummary(expoId),
                        repository.confirmedParticipantIds(expoId),
                        repository.waitingRegistrations(expoId),
                    )
                },
            )
        val confirmed =
            participants
                .occupations(expoId, confirmedIds)
                .values
                .groupingBy { it }
                .eachCount()
        val waitingByOccupation = waiting.flatMap { PreregisterSeatCategory.partyOccupations(it, mapper) }.groupingBy { it }.eachCount()
        return summary.copy(occupations = occupationSummaries(confirmed, waitingByOccupation))
    }

    companion object {
        /** Fixed occupations and null always appear; operator-added participant type codes follow in code order (#89). */
        fun occupationSummaries(
            confirmed: Map<String?, Int>,
            waiting: Map<String?, Int>,
        ): List<AdminPreregisterOccupationSummary> {
            val fixed = AdminOccupation.entries.map { it.name } + null
            val custom = (confirmed.keys + waiting.keys).filterNotNull().filter { it !in fixed }.sorted()
            return (fixed + custom).map {
                AdminPreregisterOccupationSummary(it, (confirmed[it] ?: 0).toLong(), (waiting[it] ?: 0).toLong())
            }
        }
    }
}
