package team.startup.application

import org.junit.jupiter.api.Test
import org.mockito.Mockito.mock
import org.mockito.Mockito.times
import org.mockito.Mockito.verify
import org.mockito.Mockito.`when`
import team.startup.application.domain.application.presentation.dto.FieldVisitParty
import team.startup.application.domain.application.presentation.dto.FieldVisitPartyParticipant
import team.startup.application.domain.application.presentation.dto.FieldVisitRegistration
import team.startup.application.domain.application.presentation.dto.GetOwnerApplicationsCommand
import team.startup.application.domain.application.presentation.dto.ManagedOwnerParticipant
import team.startup.application.domain.application.presentation.dto.OwnerApplicationParty
import team.startup.application.domain.application.repository.FieldVisitRegistrationRepository
import team.startup.application.domain.application.service.impl.GetFieldVisitPartyServiceImpl
import team.startup.application.domain.application.service.impl.RegistrationGateway
import java.time.Clock
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneOffset
import java.util.UUID
import kotlin.test.assertEquals

class GetFieldVisitPartyServiceTests {
    private val gateway = mock(RegistrationGateway::class.java)
    private val visits = mock(FieldVisitRegistrationRepository::class.java)
    private val expoId = UUID.randomUUID()
    private val today = LocalDate.of(2026, 10, 22)
    private val service =
        GetFieldVisitPartyServiceImpl(gateway, visits, Clock.fixed(Instant.parse("2026-10-21T15:00:00Z"), ZoneOffset.UTC))

    @Test
    fun `방문 이력이 섞인 일행도 순서를 지키고 이력은 한 번씩만 조회한다`() {
        val todayVisit = visit(5, today)
        val pastVisit = visit(3, today.minusDays(1))
        `when`(gateway.managedParty(expoId, "session")).thenReturn(
            OwnerApplicationParty(
                listOf(
                    participant(5, representative = true),
                    participant(3, legacy = true),
                    participant(9, legacy = true),
                    participant(1),
                ),
            ),
        )
        `when`(visits.findToday(expoId, listOf(5, 3, 9, 1), today)).thenReturn(mapOf(5L to todayVisit))
        `when`(visits.findByParticipants(expoId, listOf(3, 9))).thenReturn(listOf(pastVisit))
        `when`(visits.preregistered(expoId, 1, today)).thenReturn(true)

        val result = service.execute(GetOwnerApplicationsCommand(expoId, "session"))

        assertEquals(
            FieldVisitParty(
                today,
                listOf(
                    FieldVisitPartyParticipant(5, "참가자5", true, false, todayVisit, false),
                    FieldVisitPartyParticipant(3, "참가자3", false, false, null, false),
                    FieldVisitPartyParticipant(9, "참가자9", false, false, null, true),
                    FieldVisitPartyParticipant(1, "참가자1", false, true, null, false),
                ),
            ),
            result,
        )
        verify(visits, times(1)).findToday(expoId, listOf(5, 3, 9, 1), today)
        verify(visits, times(1)).findByParticipants(expoId, listOf(3, 9))
    }

    private fun participant(
        id: Long,
        representative: Boolean = false,
        legacy: Boolean = false,
    ) = ManagedOwnerParticipant(id, "참가자$id", "GENERAL", representative, legacyFieldRegistered = legacy)

    private fun visit(
        participantId: Long,
        date: LocalDate,
    ) = FieldVisitRegistration(UUID.randomUUID(), expoId, participantId, date, "ACTIVE", 1, Instant.EPOCH, null, null, false)
}
