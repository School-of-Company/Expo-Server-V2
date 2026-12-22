package team.startup.expo.support

import team.startup.expo.domain.expo.entity.Expo
import team.startup.expo.domain.expo.entity.ProgramPersonType
import team.startup.expo.domain.program.entity.Category
import team.startup.expo.domain.program.entity.Program
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.repository.ProgramRepository
import java.util.Optional
import java.util.UUID

// 통합 전 StandardProgram 생성자와 같은 인자 순서로 일반 프로그램을 만든다. id는 tb_program ID이자 옛 ID다.
fun standardProgram(
    id: Long? = null,
    title: String,
    startedAt: String,
    endedAt: String,
    expo: Expo?,
    groupId: UUID = UUID.randomUUID(),
    policyJson: String? = null,
    place: String? = null,
    revision: Long = 1,
    categoryId: Long? = null,
    entryTimeCheck: Boolean = true,
    recordsLeave: Boolean = true,
    personType: ProgramPersonType = ProgramPersonType.PARTICIPANT,
) = Program(
    id = id,
    type = ProgramType.STANDARD,
    title = title,
    startedAt = startedAt,
    endedAt = endedAt,
    expo = expo,
    groupId = groupId,
    policyJson = policyJson,
    place = place,
    revision = revision,
    categoryId = categoryId,
    entryTimeCheck = entryTimeCheck,
    recordsLeave = recordsLeave,
    personType = personType,
)

// 통합 전 TrainingProgram 생성자와 같은 인자 순서로 연수를 만든다. legacyId는 매핑 표의 옛 ID이고 id는 tb_program ID다.
// 옛 ID 없이 저장하면 TypedProgramRepository가 운영 코드처럼 매핑 표 시퀀스에서 옛 ID를 받는다.
fun trainingProgram(
    legacyId: Long? = null,
    title: String,
    startedAt: String,
    endedAt: String,
    category: Category,
    expo: Expo?,
    groupId: UUID = UUID.randomUUID(),
    policyJson: String? = null,
    place: String? = null,
    revision: Long = 1,
    categoryId: Long? = null,
    entryTimeCheck: Boolean = false,
    recordsLeave: Boolean = true,
    personType: ProgramPersonType = ProgramPersonType.TRAINEE,
    id: Long? = null,
) = Program(
    id = id,
    type = ProgramType.TRAINING,
    trainingLegacyId = legacyId,
    title = title,
    startedAt = startedAt,
    endedAt = endedAt,
    category = category,
    expo = expo,
    groupId = groupId,
    policyJson = policyJson,
    place = place,
    revision = revision,
    categoryId = categoryId,
    entryTimeCheck = entryTimeCheck,
    recordsLeave = recordsLeave,
    personType = personType,
)

// 통합 전 "tb_${type}_program WHERE id = ?"를 대신하는 tb_program 조건. type은 "standard" 또는 "training", legacyId는 유형별 옛 ID다.
fun programByLegacyId(
    type: String,
    legacyId: Long,
): String {
    val programLegacyId = "COALESCE((SELECT legacy_id FROM tb_training_program_id_map WHERE program_id = tb_program.id), id)"
    return "program_type = '${type.uppercase()}' AND $programLegacyId = $legacyId"
}

// 통합 전 유형별 저장소(StandardProgramRepository·TrainingProgramRepository)처럼 쓰는 테스트 도우미. ID는 유형별 옛 ID다.
class TypedProgramRepository(
    private val programs: ProgramRepository,
    private val type: ProgramType,
) {
    fun findByExpo(expo: Expo): List<Program> = findByExpoIdOrderByIdAsc(expo.id)

    fun findByExpoIdOrderByIdAsc(expoId: String): List<Program> = programs.findByExpoIdAndTypeOrderByIdAsc(expoId, type)

    fun findAll(): List<Program> = programs.findAll().filter { it.type == type }.sortedBy { it.legacyId }

    fun count(): Long = findAll().size.toLong()

    fun existsById(id: Long): Boolean = programs.findByLegacyId(type, id) != null

    fun findById(id: Long): Optional<Program> = Optional.ofNullable(programs.findByLegacyId(type, id))

    fun findAllByIdIn(ids: List<Long>): List<Program> = programs.findAllByLegacyIdIn(type, ids)

    fun findByIdAndExpoId(
        id: Long,
        expoId: String,
    ): Program? = programs.findByLegacyId(type, id)?.takeIf { it.expo?.id == expoId }

    fun save(program: Program): Program = programs.save(withLegacyId(program))

    fun saveAndFlush(program: Program): Program = programs.saveAndFlush(withLegacyId(program))

    fun saveAllAndFlush(programs: List<Program>): List<Program> = this.programs.saveAllAndFlush(programs.map(::withLegacyId))

    fun deleteAll(programs: List<Program>) = this.programs.deleteAll(programs)

    fun deleteAll() = programs.deleteAll(findAll())

    fun deleteById(id: Long) = programs.findByLegacyId(type, id)?.let(programs::delete)

    private fun withLegacyId(program: Program): Program {
        require(program.type == type)
        if (program.type != ProgramType.TRAINING || program.trainingLegacyId != null) return program
        return Program(
            id = program.id,
            type = program.type,
            trainingLegacyId = programs.nextTrainingLegacyId(),
            title = program.title,
            startedAt = program.startedAt,
            endedAt = program.endedAt,
            category = program.category,
            expo = program.expo,
            groupId = program.groupId,
            policyJson = program.policyJson,
            place = program.place,
            revision = program.revision,
            categoryId = program.categoryId,
            entryTimeCheck = program.entryTimeCheck,
            recordsLeave = program.recordsLeave,
            personType = program.personType,
        )
    }
}
