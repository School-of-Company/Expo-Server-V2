package team.startup.expo.domain.participation.entity

import jakarta.persistence.Column
import jakarta.persistence.Entity
import jakarta.persistence.GeneratedValue
import jakarta.persistence.GenerationType
import jakarta.persistence.Id
import jakarta.persistence.Table

/**
 * 박람회에서 쓰는 참가자 유형 하나(#266). 박람회에 행이 없으면 [Occupation] 전체가 그 박람회의 유형이다.
 * [code]는 기본 유형이면 [Occupation] 이름, 운영자가 더한 유형이면 [name]과 같고, 참가자의 `occupation`에 저장된다.
 */
@Entity
@Table(name = "tb_expo_participant_type")
class ExpoParticipantType(
    // Expo 소유 ID — FK 없이 보관한다
    @field:Column(name = "expo_id", nullable = false, length = 36)
    val expoId: String,
    @field:Column(name = "code", nullable = false, length = 30)
    val code: String,
    @field:Column(name = "name", nullable = false, length = 30)
    val name: String,
    @field:Id
    @field:GeneratedValue(strategy = GenerationType.IDENTITY)
    val id: Long? = null,
)
