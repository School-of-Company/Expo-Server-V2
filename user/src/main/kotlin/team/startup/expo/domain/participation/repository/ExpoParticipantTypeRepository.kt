package team.startup.expo.domain.participation.repository

import jakarta.persistence.LockModeType
import org.springframework.data.jpa.repository.JpaRepository
import org.springframework.data.jpa.repository.Lock
import org.springframework.data.jpa.repository.Query
import org.springframework.data.repository.query.Param
import team.startup.expo.domain.participation.entity.ExpoParticipantType

interface ExpoParticipantTypeRepository : JpaRepository<ExpoParticipantType, Long> {
    fun findAllByExpoIdOrderById(expoId: String): List<ExpoParticipantType>

    @Lock(LockModeType.PESSIMISTIC_WRITE)
    @Query("SELECT t FROM ExpoParticipantType t WHERE t.expoId = :expoId ORDER BY t.id")
    fun findAllByExpoIdForUpdate(
        @Param("expoId") expoId: String,
    ): List<ExpoParticipantType>
}
