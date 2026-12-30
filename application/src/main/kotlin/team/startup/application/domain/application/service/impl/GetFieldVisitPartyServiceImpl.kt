package team.startup.application.domain.application.service.impl

import org.springframework.stereotype.Service
import team.startup.application.domain.application.presentation.dto.FieldVisitParty
import team.startup.application.domain.application.presentation.dto.FieldVisitPartyParticipant
import team.startup.application.domain.application.presentation.dto.GetOwnerApplicationsCommand
import team.startup.application.domain.application.repository.FieldVisitRegistrationRepository
import team.startup.application.domain.application.service.GetFieldVisitPartyService
import team.startup.application.domain.application.time.ExpoProgramTime
import java.time.Clock
import java.time.LocalDate

@Service
class GetFieldVisitPartyServiceImpl(
    private val gateway: RegistrationGateway,
    private val visits: FieldVisitRegistrationRepository,
    private val clock: Clock = Clock.systemUTC(),
) : GetFieldVisitPartyService {
    override fun execute(command: GetOwnerApplicationsCommand): FieldVisitParty {
        val party = gateway.managedParty(command.expoId, command.sessionId)
        val today = LocalDate.now(clock.withZone(ExpoProgramTime.seoul))
        val todayVisits = visits.findToday(command.expoId, party.participants.map { it.participantId }, today)
        val legacyIds = party.participants.filter { it.legacyFieldRegistered }.map { it.participantId }
        val visitedLegacyIds = visits.findByParticipants(command.expoId, legacyIds).map { it.participantId }.toSet()
        return FieldVisitParty(
            today,
            party.participants.map {
                FieldVisitPartyParticipant(
                    it.participantId,
                    it.name,
                    it.representative,
                    visits.preregistered(command.expoId, it.participantId, today),
                    todayVisits[it.participantId],
                    it.legacyFieldRegistered && it.participantId !in visitedLegacyIds,
                )
            },
        )
    }
}
