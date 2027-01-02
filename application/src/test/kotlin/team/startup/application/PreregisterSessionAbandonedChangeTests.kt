package team.startup.application

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import org.junit.jupiter.params.ParameterizedTest
import org.junit.jupiter.params.provider.CsvSource
import org.junit.jupiter.params.provider.EnumSource
import org.mockito.ArgumentMatchers.any
import org.mockito.Mockito.inOrder
import org.mockito.Mockito.mock
import org.mockito.Mockito.never
import org.mockito.Mockito.verify
import org.mockito.Mockito.`when`
import org.springframework.transaction.PlatformTransactionManager
import org.springframework.transaction.support.SimpleTransactionStatus
import team.startup.application.domain.application.presentation.dto.PreregisterChangeOperation
import team.startup.application.domain.application.presentation.dto.PreregisterSessionChangeRequest
import team.startup.application.domain.application.presentation.dto.PreregisterSessionDefinition
import team.startup.application.domain.application.presentation.dto.PreregisterSessionKey
import team.startup.application.domain.application.presentation.dto.sameAs
import team.startup.application.domain.application.repository.PreregisterSessionRepository
import team.startup.application.domain.application.service.impl.DownstreamCircuits
import team.startup.application.domain.application.service.impl.ExpoPendingChange
import team.startup.application.domain.application.service.impl.PreregisterSessionGateway
import team.startup.application.domain.application.service.impl.PreregisterSessionLedger
import team.startup.application.domain.application.service.impl.PreregisterWaitlist
import team.startup.application.domain.application.service.impl.ReconcilePreregisterSessionServiceImpl
import tools.jackson.databind.json.JsonMapper
import java.net.http.HttpResponse
import java.time.Instant
import java.util.UUID

class PreregisterSessionAbandonedChangeTests {
    private val repository = mock(PreregisterSessionRepository::class.java)
    private val gateway = mock(PreregisterSessionGateway::class.java)
    private val transactionManager = mock(PlatformTransactionManager::class.java)
    private val ledger = PreregisterSessionLedger(repository, gateway, transactionManager)
    private val service = ReconcilePreregisterSessionServiceImpl(ledger, repository, mock(PreregisterWaitlist::class.java), gateway)
    private val expoId = UUID.randomUUID()
    private val changeId = UUID.randomUUID()
    private val current =
        PreregisterSessionDefinition(
            1,
            expoId,
            "Session",
            Instant.parse("2030-01-01T00:00:00Z"),
            Instant.parse("2030-01-01T01:00:00Z"),
            "Place",
            10,
            false,
            1,
        )
    private val next = current.copy(capacity = 5, revision = 2)

    @BeforeEach
    fun setup() {
        `when`(transactionManager.getTransaction(any())).thenReturn(SimpleTransactionStatus())
        `when`(gateway.find(expoId, 1)).thenReturn(current)
        block(update(changeId))
    }

    private fun update(id: UUID?) = PreregisterSessionChangeRequest(PreregisterChangeOperation.UPDATE, true, next, id)

    private fun block(request: PreregisterSessionChangeRequest) {
        `when`(repository.pending(expoId, 1)).thenReturn(2L to request)
    }

    private fun expoHolds(change: ExpoPendingChange?) {
        `when`(gateway.pendingChange(expoId, 1)).thenReturn(change)
    }

    private fun reconcile() = service.execute(PreregisterSessionKey(expoId, 1))

    private fun assertKept() {
        assertFalse(reconcile())
        verify(repository, never()).release(expoId, 1, 2)
    }

    @ParameterizedTest
    @EnumSource(PreregisterChangeOperation::class)
    fun `change Expo dropped before saving it is released`(operation: PreregisterChangeOperation) {
        block(PreregisterSessionChangeRequest(operation, true, next.takeIf { operation == PreregisterChangeOperation.UPDATE }, changeId))
        expoHolds(ExpoPendingChange(null))
        assertTrue(reconcile())
        verify(repository).release(expoId, 1, 2)
        // Once the change ID is gone, only a definition read afterwards is final.
        inOrder(gateway).apply {
            verify(gateway).pendingChange(expoId, 1)
            verify(gateway).find(expoId, 1)
        }
    }

    @Test
    fun `block is released when Expo already holds another change`() {
        expoHolds(ExpoPendingChange(UUID.randomUUID()))
        assertTrue(reconcile())
        verify(repository).release(expoId, 1, 2)
    }

    @Test
    fun `block is kept while Expo still holds the same change`() {
        expoHolds(ExpoPendingChange(changeId))
        assertKept()
    }

    @Test
    fun `block is kept when Expo gives no clear answer`() {
        expoHolds(null)
        assertKept()
    }

    @Test
    fun `block is kept when the session is missing or already at the next revision with other content`() {
        expoHolds(ExpoPendingChange(null))
        `when`(gateway.find(expoId, 1)).thenReturn(null, next.copy(place = "Other"))
        assertKept()
        assertKept()
    }

    @Test
    fun `saved change is completed and not released`() {
        expoHolds(ExpoPendingChange(null))
        `when`(gateway.find(expoId, 1)).thenReturn(next)
        assertTrue(reconcile())
        verify(repository).complete(expoId, 1, 2, false)
        verify(repository, never()).release(expoId, 1, 2)
    }

    @Test
    fun `newer block that replaced the judged one is kept`() {
        expoHolds(ExpoPendingChange(null))
        `when`(repository.pending(expoId, 1)).thenReturn(2L to update(changeId), 2L to update(UUID.randomUUID()))
        assertKept()
    }

    @Test
    fun `block without a change ID is released only when Expo holds no change`() {
        block(update(null))
        expoHolds(ExpoPendingChange(UUID.randomUUID()))
        assertKept()
        expoHolds(ExpoPendingChange(null))
        assertTrue(reconcile())
        verify(repository).release(expoId, 1, 2)
    }

    @Test
    fun `same content with another change ID is another change`() {
        assertTrue(update(changeId).sameAs(update(changeId)))
        assertFalse(update(changeId).sameAs(update(UUID.randomUUID())))
        assertFalse(update(null).sameAs(update(changeId)))
    }

    @ParameterizedTest
    @CsvSource(
        delimiter = '|',
        value = [
            "200 | {\"changeId\":null}                                   | true  |",
            "200 | {\"changeId\":\"00000000-0000-0000-0000-000000000001\"} | true  | 00000000-0000-0000-0000-000000000001",
            "200 | {}                                                    | false |",
            "200 | []                                                    | false |",
            "200 | broken                                                | false |",
            "200 | {\"changeId\":\"not-a-uuid\"}                           | false |",
            "404 | {\"changeId\":null}                                   | false |",
            "500 | {\"changeId\":null}                                   | false |",
        ],
    )
    fun `only a clear Expo answer tells which change it holds`(
        status: Int,
        body: String,
        clear: Boolean,
        held: UUID?,
    ) {
        @Suppress("UNCHECKED_CAST")
        val response = mock(HttpResponse::class.java) as HttpResponse<String>
        `when`(response.statusCode()).thenReturn(status)
        `when`(response.body()).thenReturn(body)
        val circuits =
            mock(DownstreamCircuits::class.java) { call -> if (call.method.name == "send") response else null }
        val answer = PreregisterSessionGateway(JsonMapper(), "http://expo", "token", circuits).pendingChange(expoId, 1)
        assertEquals(if (clear) ExpoPendingChange(held) else null, answer)
    }
}
