package team.startup.expo.domain.program.entity

import jakarta.persistence.Column
import jakarta.persistence.Entity
import jakarta.persistence.EnumType
import jakarta.persistence.Enumerated
import jakarta.persistence.FetchType
import jakarta.persistence.GeneratedValue
import jakarta.persistence.GenerationType
import jakarta.persistence.Id
import jakarta.persistence.JoinColumn
import jakarta.persistence.ManyToOne
import jakarta.persistence.PrimaryKeyJoinColumn
import jakarta.persistence.SecondaryTable
import jakarta.persistence.Table
import org.hibernate.annotations.OnDelete
import org.hibernate.annotations.OnDeleteAction
import org.hibernate.annotations.SecondaryRow
import team.startup.expo.domain.expo.entity.Expo
import team.startup.expo.domain.expo.entity.ProgramPersonType
import java.util.UUID

// 일반 프로그램과 연수를 합친 프로그램(#31). 연수의 옛 ID는 매핑 표에 있고, 일반 프로그램은 매핑 행이 없다.
@Entity
@Table(name = "tb_program")
@SecondaryTable(name = TRAINING_ID_MAP, pkJoinColumns = [PrimaryKeyJoinColumn(name = "program_id")])
@SecondaryRow(table = TRAINING_ID_MAP, optional = true)
class Program(
    @field:Id
    @field:GeneratedValue(strategy = GenerationType.IDENTITY)
    val id: Long? = null,
    @field:Enumerated(EnumType.STRING)
    @field:Column(name = "program_type", nullable = false, length = 16)
    val type: ProgramType,
    @field:Column(name = "legacy_id", table = TRAINING_ID_MAP)
    val trainingLegacyId: Long? = null,
    @field:Column(nullable = false, length = 50)
    val title: String,
    @field:Column(name = "started_at", nullable = false, length = 20)
    val startedAt: String,
    @field:Column(name = "ended_at", nullable = false, length = 20)
    val endedAt: String,
    // 연수 구분. 연수만 가진다.
    @field:Enumerated(EnumType.STRING)
    @field:Column(length = 255)
    val category: Category? = null,
    @field:ManyToOne(fetch = FetchType.LAZY)
    @field:JoinColumn(name = "expo_id")
    @field:OnDelete(action = OnDeleteAction.CASCADE)
    val expo: Expo?,
    @field:Column(name = "group_id", nullable = false)
    val groupId: UUID = UUID.randomUUID(),
    @field:Column(name = "policy_json", columnDefinition = "TEXT")
    val policyJson: String? = null,
    @field:Column(length = 255)
    val place: String? = null,
    @field:Column(nullable = false)
    val revision: Long = 1,
    // 프로그램 카테고리. 카테고리를 지우면 DB가 NULL로 바꾸고 아래 출석 규칙은 그대로 둔다.
    @field:Column(name = "category_id")
    val categoryId: Long? = null,
    @field:Column(name = "entry_time_check", nullable = false)
    val entryTimeCheck: Boolean = type.defaultEntryTimeCheck,
    @field:Column(name = "records_leave", nullable = false)
    val recordsLeave: Boolean = true,
    @field:Enumerated(EnumType.STRING)
    @field:Column(name = "person_type", nullable = false, length = 16)
    val personType: ProgramPersonType = type.personType,
) {
    // 옛 standard/training API·이벤트·다른 서비스가 쓰는 유형별 ID. 일반은 tb_program ID, 연수는 매핑 표의 옛 ID다.
    val legacyId: Long get() = trainingLegacyId ?: requireNotNull(id)
}

const val TRAINING_ID_MAP = "tb_training_program_id_map"
