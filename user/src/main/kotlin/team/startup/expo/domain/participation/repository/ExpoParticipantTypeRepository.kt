package team.startup.expo.domain.participation.repository

import org.springframework.data.jpa.repository.JpaRepository
import team.startup.expo.domain.participation.entity.ExpoParticipantType

interface ExpoParticipantTypeRepository : JpaRepository<ExpoParticipantType, Long> {
    fun findAllByExpoIdOrderById(expoId: String): List<ExpoParticipantType>
}
