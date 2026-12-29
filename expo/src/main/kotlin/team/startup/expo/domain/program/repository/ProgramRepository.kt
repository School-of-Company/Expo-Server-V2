package team.startup.expo.domain.program.repository

import org.springframework.data.jpa.repository.JpaRepository
import org.springframework.data.jpa.repository.Query
import team.startup.expo.domain.program.entity.Program
import team.startup.expo.domain.program.entity.ProgramType
import java.util.UUID

interface ProgramRepository : JpaRepository<Program, Long> {
    // 유형 이름 순(STANDARD, TRAINING) 다음 ID 순. 통합 전 "일반 전체 뒤 연수 전체" 순서와 같다.
    fun findByExpoIdOrderByTypeAscIdAsc(expoId: String): List<Program>

    fun findByExpoIdAndTypeOrderByIdAsc(
        expoId: String,
        type: ProgramType,
    ): List<Program>

    fun findByGroupId(groupId: UUID): List<Program>

    fun existsByExpoIdAndTypeAndPolicyJsonIsNotNull(
        expoId: String,
        type: ProgramType,
    ): Boolean

    // 유형별 옛 ID로 찾는다. 일반은 매핑 행이 없어 tb_program ID가 곧 옛 ID다.
    @Query(
        "select program from Program program where program.type = :type and coalesce(program.trainingLegacyId, program.id) in :legacyIds",
    )
    fun findAllByLegacyIdIn(
        type: ProgramType,
        legacyIds: Collection<Long>,
    ): List<Program>

    fun findByLegacyId(
        type: ProgramType,
        legacyId: Long,
    ): Program? = findAllByLegacyIdIn(type, listOf(legacyId)).singleOrNull()

    @Query("SELECT nextval(pg_get_serial_sequence('tb_training_program_id_map', 'legacy_id'))", nativeQuery = true)
    fun nextTrainingLegacyId(): Long

    @Query(
        "SELECT md5(COALESCE(string_agg(program_type || ':' || id || ':' || revision, ',' ORDER BY program_type, id), '')) " +
            "FROM (" + SESSIONS + ") programs",
        nativeQuery = true,
    )
    fun sessionVersion(expoId: String): String

    @Query("SELECT count(*) FROM (" + SESSIONS + ") programs WHERE " + SESSION_FILTER, nativeQuery = true)
    fun sessionCount(
        expoId: String,
        programType: String?,
        groupId: UUID?,
        programId: Long?,
    ): Long

    @Query(
        "SELECT program_id FROM (" + SESSIONS + ") programs WHERE " + SESSION_FILTER +
            " ORDER BY program_type, id LIMIT :size OFFSET :offset",
        nativeQuery = true,
    )
    fun sessionPageIds(
        expoId: String,
        programType: String?,
        groupId: UUID?,
        programId: Long?,
        size: Int,
        offset: Long,
    ): List<Long>

    companion object {
        // 회차 조회·정의 버전은 통합 전처럼 유형별 옛 ID를 쓴다. program_id는 tb_program ID다.
        private const val SESSIONS =
            "SELECT program.program_type, COALESCE(map.legacy_id, program.id) AS id, program.id AS program_id, " +
                "program.group_id, program.revision FROM tb_program program " +
                "LEFT JOIN tb_training_program_id_map map ON map.program_id = program.id WHERE program.expo_id = :expoId"
        private const val SESSION_FILTER =
            "(CAST(:programType AS text) IS NULL OR program_type = :programType) AND " +
                "(CAST(:groupId AS uuid) IS NULL OR group_id = :groupId) AND (CAST(:programId AS bigint) IS NULL OR id = :programId)"
    }
}
