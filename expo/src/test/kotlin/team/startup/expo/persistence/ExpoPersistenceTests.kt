package team.startup.expo.persistence

import io.kotest.matchers.nulls.shouldNotBeNull
import io.kotest.matchers.shouldBe
import jakarta.persistence.EntityManager
import org.flywaydb.core.Flyway
import org.flywaydb.core.api.FlywayException
import org.hibernate.Hibernate
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import org.springframework.beans.factory.annotation.Autowired
import org.springframework.boot.autoconfigure.EnableAutoConfiguration
import org.springframework.boot.persistence.autoconfigure.EntityScan
import org.springframework.boot.test.context.SpringBootTest
import org.springframework.boot.test.context.TestConfiguration
import org.springframework.boot.testcontainers.service.connection.ServiceConnection
import org.springframework.dao.DataIntegrityViolationException
import org.springframework.data.jpa.repository.config.EnableJpaRepositories
import org.springframework.jdbc.core.JdbcTemplate
import org.springframework.jdbc.datasource.DriverManagerDataSource
import org.springframework.test.annotation.DirtiesContext
import org.springframework.test.context.DynamicPropertyRegistry
import org.springframework.test.context.DynamicPropertySource
import org.springframework.transaction.annotation.Transactional
import org.testcontainers.junit.jupiter.Container
import org.testcontainers.junit.jupiter.Testcontainers
import org.testcontainers.postgresql.PostgreSQLContainer
import team.startup.expo.domain.expo.entity.Expo
import team.startup.expo.domain.expo.repository.ExpoRepository
import team.startup.expo.domain.program.entity.Category
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.support.TestJwt
import team.startup.expo.support.TypedProgramRepository
import team.startup.expo.support.standardProgram
import team.startup.expo.support.trainingProgram
import java.sql.DriverManager
import java.util.UUID

@SpringBootTest(
    classes = [PersistenceTestApplication::class],
    properties = [
        "eureka.client.enabled=false",
        "spring.jpa.hibernate.ddl-auto=validate",
        "spring.flyway.enabled=true",
    ],
)
@Testcontainers
@DirtiesContext(classMode = DirtiesContext.ClassMode.AFTER_CLASS)
class ExpoPersistenceTests {
    @Autowired
    private lateinit var expoRepository: ExpoRepository

    @Autowired
    private lateinit var programRepository: ProgramRepository

    private val trainingProgramRepository by lazy { TypedProgramRepository(programRepository, ProgramType.TRAINING) }

    private val standardProgramRepository by lazy { TypedProgramRepository(programRepository, ProgramType.STANDARD) }

    @Autowired
    private lateinit var entityManager: EntityManager

    @Autowired
    private lateinit var jdbcTemplate: JdbcTemplate

    @Autowired
    private lateinit var flyway: Flyway

    @BeforeEach
    fun clearTables() {
        jdbcTemplate.execute(
            "TRUNCATE TABLE tb_expo_image, tb_training_program_id_map, tb_program, tb_training_program, tb_standard_program, tb_expo " +
                "RESTART IDENTITY CASCADE",
        )
    }

    @Test
    @Transactional
    fun `Expo의 모든 필드를 PostgreSQL에 저장하고 다시 읽는다`() {
        val expo = expo(title = "박람회", description = "상세".repeat(600), coverImage = null)

        expoRepository.saveAndFlush(expo)
        entityManager.clear()

        val reloaded = expoRepository.findById(EXPO_ID).orElseThrow()
        reloaded.id shouldBe EXPO_ID
        reloaded.title shouldBe "박람회"
        reloaded.description shouldBe "상세".repeat(600)
        reloaded.startedDay shouldBe "2026-09-22"
        reloaded.finishedDay shouldBe "2026-09-23"
        reloaded.location shouldBe "서울"
        reloaded.coverImage shouldBe null
        reloaded.x shouldBe "127.123456"
        reloaded.y shouldBe "37.123456"
        reloaded.applicationPerson shouldBe 100L
        reloaded.yesterdayApplicationPerson shouldBe 90L
    }

    @Test
    @Transactional
    fun `동일 ID의 교체 저장은 한 행을 유지하고 전달한 카운터로 덮어쓴다`() {
        expoRepository.saveAndFlush(expo())
        entityManager.clear()

        expoRepository.saveAndFlush(expo(title = "수정 박람회", applicationPerson = 0L, yesterdayApplicationPerson = 0L))
        entityManager.clear()

        expoRepository.count() shouldBe 1L
        expoRepository.findById(EXPO_ID).orElseThrow().let {
            it.id shouldBe EXPO_ID
            it.title shouldBe "수정 박람회"
            it.applicationPerson shouldBe 0L
            it.yesterdayApplicationPerson shouldBe 0L
        }
    }

    @Test
    @Transactional
    fun `카운터 메서드 변경을 flush clear 뒤 확인한다`() {
        expoRepository.saveAndFlush(expo())
        entityManager.clear()

        expoRepository.findById(EXPO_ID).orElseThrow().plusApplicationPerson()
        entityManager.flush()
        entityManager.clear()
        expoRepository.findById(EXPO_ID).orElseThrow().let {
            it.applicationPerson shouldBe 101L
            it.yesterdayApplicationPerson shouldBe 90L
        }
    }

    @Test
    fun `Expo 데이터베이스 제약이 잘못된 값을 거부한다`() {
        assertRejected(
            "INSERT INTO tb_expo VALUES (?, NULL, 'd', '2026-09-22', '2026-09-23', 'l', NULL, 'x', 'y', 1, 1)",
            EXPO_ID,
        )
        assertRejected(
            "INSERT INTO tb_expo VALUES (?, 't', 'd', '2026-09-22', '2026-09-23', 'l', NULL, 'x', 'y', 1, 1)",
            "x".repeat(37),
        )
        expoRepository.saveAndFlush(expo())
        assertRejected(
            "INSERT INTO tb_expo VALUES (?, 't', 'd', '2026-09-22', '2026-09-23', 'l', NULL, 'x', 'y', 1, 1)",
            EXPO_ID,
        )
        assertRejected("UPDATE tb_expo SET application_person = NULL WHERE id = ?", EXPO_ID)
        assertRejected("UPDATE tb_expo SET yesterday_application_person = NULL WHERE id = ?", EXPO_ID)
    }

    @Test
    @Transactional
    fun `연수는 유형·연수 구분·관계와 옛 ID 매핑을 보존한다`() {
        val expoA = expo()
        val expoB = expo(id = EXPO_B_ID, title = "박람회 B")
        expoRepository.saveAllAndFlush(listOf(expoA, expoB))
        // 일반 프로그램이 먼저 tb_program ID 1을 받으므로 연수의 새 ID와 옛 ID가 갈린다.
        standardProgramRepository.saveAndFlush(standard(expo = expoA))

        val (essential, choice, nullable) =
            trainingProgramRepository.saveAllAndFlush(
                listOf(
                    training(expo = expoA, category = Category.ESSENTIAL),
                    training(title = "선택", expo = expoB, category = Category.CHOICE),
                    training(title = "관계 없음", expo = null),
                ),
            )
        listOf(essential, choice, nullable).map { it.id to it.legacyId } shouldBe listOf(2L to 1L, 3L to 2L, 4L to 3L)
        entityManager.clear()

        trainingProgramRepository.findByExpo(expoRepository.getReferenceById(EXPO_ID)).map { it.legacyId } shouldBe listOf(1L)
        trainingProgramRepository.findAllByIdIn(listOf(1, 2)).map { it.legacyId }.toSet() shouldBe setOf(1L, 2L)
        trainingProgramRepository.findById(3).orElseThrow().expo shouldBe null
        // 일반 프로그램 ID 1과 연수 옛 ID 1은 유형으로 구분한다.
        standardProgramRepository.findById(1).orElseThrow().type shouldBe ProgramType.STANDARD
        trainingProgramRepository.findById(1).orElseThrow().id shouldBe 2L
        jdbcTemplate.queryForList(
            "SELECT p.program_type, p.category, m.legacy_id FROM tb_program p " +
                "LEFT JOIN tb_training_program_id_map m ON m.program_id = p.id ORDER BY p.id",
        ) shouldBe
            listOf(
                mapOf("program_type" to "STANDARD", "category" to null, "legacy_id" to null),
                mapOf("program_type" to "TRAINING", "category" to "ESSENTIAL", "legacy_id" to 1L),
                mapOf("program_type" to "TRAINING", "category" to "CHOICE", "legacy_id" to 2L),
                mapOf("program_type" to "TRAINING", "category" to "ESSENTIAL", "legacy_id" to 3L),
            )
        trainingProgramRepository.findById(1).orElseThrow().let {
            it.title shouldBe "필수"
            it.startedAt shouldBe "2026-09-22T09:00"
            it.endedAt shouldBe "2026-09-22T10:00"
            it.category shouldBe Category.ESSENTIAL
            it.expo?.id shouldBe EXPO_ID
        }
    }

    @Test
    fun `프로그램 데이터베이스 제약이 길이·고아 관계·유형별 연수 구분을 거부한다`() {
        assertRejected(
            "INSERT INTO tb_program ($PROGRAM_COLUMNS) VALUES ('TRAINING', ?, 's', 'e', 'ESSENTIAL', gen_random_uuid(), 1, false, true, 'TRAINEE')",
            "t".repeat(51),
        )
        assertRejected(
            "INSERT INTO tb_program ($PROGRAM_COLUMNS) VALUES ('STANDARD', 't', ?, 'e', NULL, gen_random_uuid(), 1, true, true, 'PARTICIPANT')",
            "s".repeat(21),
        )
        assertRejected(
            "INSERT INTO tb_program ($PROGRAM_COLUMNS, expo_id) VALUES ('STANDARD', 't', 's', 'e', NULL, gen_random_uuid(), 1, true, true, 'PARTICIPANT', ?)",
            EXPO_ID,
        )
        // 연수 구분은 연수만 가지며 연수는 반드시 가진다.
        assertRejected(
            "INSERT INTO tb_program ($PROGRAM_COLUMNS) VALUES ('STANDARD', 't', 's', 'e', 'ESSENTIAL', gen_random_uuid(), 1, true, true, 'PARTICIPANT')",
        )
        assertRejected(
            "INSERT INTO tb_program ($PROGRAM_COLUMNS) VALUES ('TRAINING', 't', 's', 'e', NULL, gen_random_uuid(), 1, false, true, 'TRAINEE')",
        )
    }

    @Test
    @Transactional
    fun `프로그램 수정 조회와 세 삭제 방식은 대상만 변경한다`() {
        val expoA = expo()
        val expoB = expo(id = EXPO_B_ID, title = "박람회 B")
        expoRepository.saveAllAndFlush(listOf(expoA, expoB))
        val (trainingUpdate, trainingBatch, _, trainingKeep) =
            trainingProgramRepository.saveAllAndFlush(
                listOf(
                    training(title = "연수 수정 전", expo = expoA),
                    training(title = "연수 일괄 삭제", expo = expoA),
                    training(title = "연수 조건 삭제", expo = expoA),
                    training(title = "연수 유지", expo = expoB),
                ),
            )
        val (standardUpdate, standardBatch, standardSingle, standardKeep) =
            standardProgramRepository.saveAllAndFlush(
                listOf(
                    standard(title = "일반 수정 전", expo = expoA),
                    standard(title = "일반 일괄 삭제", expo = expoA),
                    standard(title = "일반 개별 삭제", expo = null),
                    standard(title = "일반 유지", expo = expoB),
                ),
            )

        trainingProgramRepository.saveAndFlush(
            trainingProgram(
                legacyId = trainingUpdate.legacyId,
                id = trainingUpdate.id,
                title = "연수 수정 후",
                startedAt = "2026-09-22T11:00",
                endedAt = "2026-09-22T12:00",
                category = Category.ESSENTIAL,
                expo = expoA,
            ),
        )
        standardProgramRepository.saveAndFlush(
            standard(
                id = standardUpdate.id,
                title = "일반 수정 후",
                startedAt = "2026-09-22T13:00",
                endedAt = "2026-09-22T14:00",
                expo = expoA,
            ),
        )
        entityManager.clear()

        trainingProgramRepository.count() shouldBe 4L
        trainingProgramRepository.findById(trainingUpdate.legacyId).orElseThrow().let {
            it.id shouldBe trainingUpdate.id
            it.title shouldBe "연수 수정 후"
            it.startedAt shouldBe "2026-09-22T11:00"
            it.endedAt shouldBe "2026-09-22T12:00"
            it.expo?.id shouldBe EXPO_ID
        }
        standardProgramRepository.count() shouldBe 4L
        standardProgramRepository.findByIdAndExpoId(standardUpdate.legacyId, EXPO_ID).shouldNotBeNull().let {
            it.id shouldBe standardUpdate.id
            it.title shouldBe "일반 수정 후"
            it.startedAt shouldBe "2026-09-22T13:00"
            it.endedAt shouldBe "2026-09-22T14:00"
            it.expo?.id shouldBe EXPO_ID
        }
        standardProgramRepository.findByIdAndExpoId(standardUpdate.legacyId, EXPO_B_ID) shouldBe null
        standardProgramRepository.findByExpo(expoRepository.getReferenceById(EXPO_B_ID)).map { it.id } shouldBe
            listOf(standardKeep.id)
        standardProgramRepository.findById(standardSingle.legacyId).orElseThrow().expo shouldBe null

        programRepository.deleteAllInBatch(listOf(trainingBatch, standardBatch))
        standardProgramRepository.deleteById(standardSingle.legacyId)
        trainingProgramRepository.deleteAll(trainingProgramRepository.findByExpo(expoRepository.getReferenceById(EXPO_ID)))
        entityManager.flush()
        entityManager.clear()

        trainingProgramRepository.findAll().map { it.id } shouldBe listOf(trainingKeep.id)
        standardProgramRepository.findAll().map { it.id }.toSet() shouldBe setOf(standardUpdate.id, standardKeep.id)
        // 지운 연수의 매핑 행도 함께 지운다.
        jdbcTemplate.queryForObject("SELECT count(*) FROM tb_training_program_id_map", Long::class.java) shouldBe 1L
        expoRepository.count() shouldBe 2L

        standardProgramRepository.deleteAll(standardProgramRepository.findByExpo(expoRepository.getReferenceById(EXPO_ID)))
        entityManager.flush()
        entityManager.clear()
        standardProgramRepository.findAll().map { it.id } shouldBe listOf(standardKeep.id)
        expoRepository.count() shouldBe 2L
    }

    @Test
    @Transactional
    fun `Standard의 Expo 관계는 reload 뒤 LAZY proxy로 남는다`() {
        val expo = expo()
        expoRepository.saveAndFlush(expo)
        val program = standardProgramRepository.saveAndFlush(standard(expo = expo))
        entityManager.clear()

        val reloaded = standardProgramRepository.findById(program.legacyId).orElseThrow()
        Hibernate.isInitialized(reloaded.expo) shouldBe false
        reloaded.expo?.title shouldBe "박람회"
        Hibernate.isInitialized(reloaded.expo) shouldBe true
    }

    @Test
    @Transactional
    fun `Training의 Expo 관계는 reload 뒤 LAZY proxy로 남는다`() {
        val expo = expo()
        expoRepository.saveAndFlush(expo)
        val program = trainingProgramRepository.saveAndFlush(training(expo = expo))
        entityManager.clear()

        val reloaded = trainingProgramRepository.findById(program.legacyId).orElseThrow()
        Hibernate.isInitialized(reloaded.expo) shouldBe false
        reloaded.expo?.title shouldBe "박람회"
        Hibernate.isInitialized(reloaded.expo) shouldBe true
    }

    @Test
    fun `PostgreSQL FK cascade는 부모 대상 자식만 삭제한다`() {
        val expoA = expo()
        val expoB = expo(id = EXPO_B_ID, title = "박람회 B")
        expoRepository.saveAllAndFlush(listOf(expoA, expoB))
        trainingProgramRepository.saveAllAndFlush(
            listOf(training(expo = expoA), training(title = "유지", expo = expoB)),
        )
        standardProgramRepository.saveAllAndFlush(
            listOf(standard(expo = expoA), standard(title = "유지", expo = expoB)),
        )
        entityManager.clear()

        jdbcTemplate.update("DELETE FROM tb_expo WHERE id = ?", EXPO_ID) shouldBe 1
        entityManager.clear()

        trainingProgramRepository.count() shouldBe 1L
        standardProgramRepository.count() shouldBe 1L
        jdbcTemplate.queryForObject("SELECT count(*) FROM tb_training_program_id_map", Long::class.java) shouldBe 1L
        expoRepository.count() shouldBe 1L

        jdbcTemplate.update("DELETE FROM tb_program WHERE expo_id = ? AND program_type = 'STANDARD'", EXPO_B_ID) shouldBe 1
        expoRepository.count() shouldBe 1L
    }

    @Test
    fun `Flyway 재실행은 기존 행과 migration history를 바꾸지 않는다`() {
        expoRepository.saveAndFlush(expo())
        val historyCount =
            jdbcTemplate.queryForObject(
                "SELECT COUNT(*) FROM flyway_schema_history WHERE success",
                Long::class.java,
            )

        flyway.migrate().migrationsExecuted shouldBe 0
        val versions = flyway.info().all().mapNotNull { it.version?.version }
        versions.size shouldBe versions.toSet().size
        flyway
            .info()
            .current()
            .version.version shouldBe "48"

        expoRepository.count() shouldBe 1L
        jdbcTemplate.queryForObject(
            "SELECT COUNT(*) FROM flyway_schema_history WHERE success",
            Long::class.java,
        ) shouldBe historyCount
    }

    @Test
    fun `승인된 VARCHAR 길이와 필수 title을 PostgreSQL이 강제한다`() {
        jdbcTemplate.update(
            "INSERT INTO tb_expo VALUES (?, ?, 'd', 's', 'f', 'l', NULL, 'x', 'y', 1, 1)",
            EXPO_ID,
            "t".repeat(51),
        ) shouldBe 1
        assertRejected("UPDATE tb_expo SET started_day = ? WHERE id = ?", "s".repeat(21), EXPO_ID)
        assertRejected("UPDATE tb_expo SET finished_day = ? WHERE id = ?", "f".repeat(21), EXPO_ID)
        assertRejected("UPDATE tb_expo SET x = ? WHERE id = ?", "x".repeat(16), EXPO_ID)
        assertRejected("UPDATE tb_expo SET y = ? WHERE id = ?", "y".repeat(16), EXPO_ID)
        assertRejected(
            "INSERT INTO tb_program ($PROGRAM_COLUMNS) VALUES ('TRAINING', NULL, 's', 'e', 'ESSENTIAL', gen_random_uuid(), 1, false, true, 'TRAINEE')",
        )
        assertRejected(
            "INSERT INTO tb_program ($PROGRAM_COLUMNS) VALUES ('STANDARD', 't', 's', ?, NULL, gen_random_uuid(), 1, true, true, 'PARTICIPANT')",
            "e".repeat(21),
        )
    }

    @Test
    fun `승인되지 않은 Category 문자열은 ORM 로딩에서 실패한다`() {
        val id =
            jdbcTemplate.queryForObject(
                "INSERT INTO tb_program ($PROGRAM_COLUMNS) " +
                    "VALUES ('TRAINING', 't', 's', 'e', 'UNKNOWN', gen_random_uuid(), 1, false, true, 'TRAINEE') RETURNING id",
                Long::class.java,
            )!!

        assertThrows(RuntimeException::class.java) {
            programRepository.findById(id)
        }
    }

    @Test
    fun `프로그램 저장은 저장되지 않은 Expo를 cascade persist하지 않는다`() {
        assertThrows(RuntimeException::class.java) {
            trainingProgramRepository.saveAndFlush(training(expo = expo()))
        }
        entityManager.clear()

        expoRepository.count() shouldBe 0L
        trainingProgramRepository.count() shouldBe 0L
    }

    @Test
    fun `Flyway는 history 없는 nonempty schema를 자동 baseline하지 않는다`() {
        PostgreSQLContainer("postgres:17-alpine").use { database ->
            database.start()
            DriverManager.getConnection(database.jdbcUrl, database.username, database.password).use { connection ->
                connection.createStatement().use { statement ->
                    statement.execute("CREATE TABLE existing_data (id BIGINT PRIMARY KEY)")
                }
            }

            assertThrows(FlywayException::class.java) {
                Flyway
                    .configure()
                    .dataSource(database.jdbcUrl, database.username, database.password)
                    .load()
                    .migrate()
            }
        }
    }

    @Test
    fun `V23부터 V35에서 최신 버전까지 기존 데이터와 migration history를 보존한다`() {
        listOf(23, 24, 25, 26, 27, 28, 29, 31, 35).forEach { target ->
            DriverManager.getConnection(postgres.jdbcUrl, postgres.username, postgres.password).use { connection ->
                try {
                    Flyway
                        .configure()
                        .dataSource(postgres.jdbcUrl, postgres.username, postgres.password)
                        .schemas("preregister_upgrade")
                        .target(target.toString())
                        .load()
                        .migrate()
                    connection.createStatement().use { statement ->
                        statement.execute("SET search_path TO preregister_upgrade")
                        statement.execute(
                            """INSERT INTO tb_expo (id,title,description,started_day,finished_day,location,x,y,application_person,yesterday_application_person)
                           VALUES ('$EXPO_ID','기존 박람회','설명','2026-10-31','2026-11-01','광주','127','37',5,3)""",
                        )
                    }
                    val upgradeJdbc =
                        JdbcTemplate(
                            DriverManagerDataSource(postgres.jdbcUrl, postgres.username, postgres.password),
                        )
                    val historyBefore =
                        upgradeJdbc.queryForList(
                            "SELECT version, script, checksum FROM preregister_upgrade.flyway_schema_history ORDER BY installed_rank",
                        )
                    connection.createStatement().use { statement ->
                        statement.execute(
                            "INSERT INTO tb_training_sms_outbox (event_id,expo_id,trainee_id,fingerprint,state) VALUES ('legacy-event','$EXPO_ID',42,'ADD:1','SENT')",
                        )
                        statement.execute(
                            "INSERT INTO tb_standard_program (id,title,started_at,ended_at,expo_id) VALUES (42,'동일 제목','2026-10-31T09:00','2026-10-31T10:00','$EXPO_ID')",
                        )
                        statement.execute(
                            "INSERT INTO tb_training_program (id,title,started_at,ended_at,category,expo_id) VALUES (42,'동일 제목','2026-10-31T09:00','2026-10-31T10:00','ESSENTIAL','$EXPO_ID')",
                        )
                        if (target >= 24) {
                            statement.execute(
                                "INSERT INTO tb_preregister_session (expo_id,title,started_at,ended_at,place,capacity,waiting_capacity,closed) VALUES ('$EXPO_ID','기존 회차','2026-10-31 09:00+09','2026-10-31 10:00+09','광주',10,0,false)",
                            )
                        }
                        if (target == 25) {
                            statement.execute(
                                "INSERT INTO tb_preregister_session_change (session_id,change_id,next_revision,operation,definition_changed) VALUES (1,'00000000-0000-0000-0000-000000000001',2,'DELETE',false)",
                            )
                        }
                        if (target >= 27) {
                            statement.execute(
                                "INSERT INTO tb_program_change(expo_id,change_id,command_json,payload_json) " +
                                    "VALUES ('$EXPO_ID','00000000-0000-0000-0000-000000000002','[]','{}')",
                            )
                        }
                    }
                    val sessionsBefore =
                        if (target >=
                            24
                        ) {
                            upgradeJdbc.queryForList("SELECT * FROM preregister_upgrade.tb_preregister_session")
                        } else {
                            emptyList()
                        }
                    val changesBefore =
                        if (target ==
                            25
                        ) {
                            upgradeJdbc.queryForList("SELECT * FROM preregister_upgrade.tb_preregister_session_change")
                        } else {
                            emptyList()
                        }
                    val standardBefore = upgradeJdbc.queryForMap("SELECT * FROM preregister_upgrade.tb_standard_program WHERE id=42")
                    val trainingBefore = upgradeJdbc.queryForMap("SELECT * FROM preregister_upgrade.tb_training_program WHERE id=42")
                    Flyway
                        .configure()
                        .dataSource(postgres.jdbcUrl, postgres.username, postgres.password)
                        .schemas("preregister_upgrade")
                        .load()
                        .let { upgrade ->
                            val pending = upgrade.info().pending().size
                            upgrade.migrate().migrationsExecuted shouldBe pending
                        }
                    val expo = upgradeJdbc.queryForMap("SELECT * FROM preregister_upgrade.tb_expo WHERE id='$EXPO_ID'")
                    // V38이 기존 박람회의 휴대폰 인증을 켜고 revision을 올린다.
                    expo["participant_phone_verification_required"] shouldBe true
                    expo["participant_phone_verification_revision"] shouldBe 1L
                    upgradeJdbc
                        .queryForList(
                            "SELECT version, script, checksum FROM preregister_upgrade.flyway_schema_history ORDER BY installed_rank",
                        ).take(historyBefore.size) shouldBe
                        historyBefore
                    val upgradedSessions = upgradeJdbc.queryForList("SELECT * FROM preregister_upgrade.tb_preregister_session")
                    // V40은 기존 회차·박람회의 구분 정원을 채우거나 나누지 않는다.
                    val added = listOf("cancel_ended_at", "teacher_capacity", "non_teacher_capacity")
                    upgradedSessions.forEach { session -> added.forEach { session[it] shouldBe null } }
                    upgradedSessions.map { it - added } shouldBe sessionsBefore.map { it - added }
                    expo["preregister_teacher_capacity"] shouldBe null
                    expo["preregister_non_teacher_capacity"] shouldBe null
                    val upgradedChanges = upgradeJdbc.queryForList("SELECT * FROM preregister_upgrade.tb_preregister_session_change")
                    upgradedChanges.forEach { it["admin_id"] shouldBe null }
                    upgradedChanges.map { it - "admin_id" } shouldBe changesBefore
                    val programChanges = upgradeJdbc.queryForList("SELECT * FROM preregister_upgrade.tb_program_change")
                    programChanges.size shouldBe if (target >= 27) 1 else 0
                    programChanges.forEach {
                        it["admin_id"] shouldBe null
                        it["command_json"] shouldBe "[]"
                        it["payload_json"] shouldBe "{}"
                    }
                    upgradeJdbc.queryForObject(
                        "SELECT count(*) FROM preregister_upgrade.tb_admin_change_history",
                        Long::class.java,
                    ) shouldBe 0L
                    val standard = upgradeJdbc.queryForMap("SELECT * FROM preregister_upgrade.tb_standard_program WHERE id=42")
                    val training = upgradeJdbc.queryForMap("SELECT * FROM preregister_upgrade.tb_training_program WHERE id=42")
                    // V36 장소와 V46 카테고리·출석 규칙 열만 새로 생긴다.
                    val programColumns = listOf("place", "category_id", "entry_time_check", "records_leave", "person_type")
                    if (target >= 27) {
                        standard - programColumns shouldBe standardBefore
                        training - programColumns shouldBe trainingBefore
                    }
                    // V46: 기존 프로그램은 지금의 출석 동작을 규칙으로 갖고, 기존 박람회에는 기본 카테고리 6개가 생긴다.
                    listOf(
                        standard["category_id"],
                        standard["entry_time_check"],
                        standard["records_leave"],
                        standard["person_type"],
                    ) shouldBe
                        listOf(null, true, true, "PARTICIPANT")
                    listOf(
                        training["category_id"],
                        training["entry_time_check"],
                        training["records_leave"],
                        training["person_type"],
                    ) shouldBe
                        listOf(null, false, true, "TRAINEE")
                    upgradeJdbc.queryForList(
                        "SELECT name FROM preregister_upgrade.tb_program_category WHERE expo_id=? ORDER BY sort_order",
                        String::class.java,
                        EXPO_ID,
                    ) shouldBe listOf("강연·세미나", "체험", "워크숍", "연수", "상담·멘토링", "공연·행사")
                    upgradeJdbc.queryForObject(
                        "SELECT count(*) FROM preregister_upgrade.tb_program_form_guard WHERE id=1",
                        Long::class.java,
                    ) shouldBe
                        1L
                    upgradeJdbc.queryForObject("SELECT count(*) FROM preregister_upgrade.tb_program_form_change", Long::class.java) shouldBe
                        0L
                    standard["id"] shouldBe 42L
                    training["id"] shouldBe 42L
                    training["category"] shouldBe "ESSENTIAL"
                    standard["expo_id"] shouldBe EXPO_ID
                    training["expo_id"] shouldBe EXPO_ID
                    standard["place"] shouldBe null
                    training["place"] shouldBe null
                    standard["revision"] shouldBe 1L
                    training["revision"] shouldBe 1L
                    standard["policy_json"] shouldBe null
                    training["policy_json"] shouldBe null
                    (standard["group_id"] != training["group_id"]) shouldBe true
                    // V48: 일반은 같은 ID로, 연수는 일반의 마지막 ID 뒤 새 ID로 옮기고 옛 ID를 매핑 표에 남긴다. 옛 테이블은 그대로다.
                    upgradeJdbc.queryForList(
                        "SELECT p.id, p.program_type, p.category, p.title, m.legacy_id FROM preregister_upgrade.tb_program p " +
                            "LEFT JOIN preregister_upgrade.tb_training_program_id_map m ON m.program_id = p.id ORDER BY p.id",
                    ) shouldBe
                        listOf(
                            mapOf("id" to 42L, "program_type" to "STANDARD", "category" to null, "title" to "동일 제목", "legacy_id" to null),
                            mapOf(
                                "id" to 43L,
                                "program_type" to "TRAINING",
                                "category" to "ESSENTIAL",
                                "title" to "동일 제목",
                                "legacy_id" to 42L,
                            ),
                        )
                    upgradeJdbc.queryForObject(
                        "SELECT nextval(pg_get_serial_sequence('preregister_upgrade.tb_program', 'id'))",
                        Long::class.java,
                    ) shouldBe 44L
                    upgradeJdbc.queryForObject(
                        "SELECT nextval(pg_get_serial_sequence('preregister_upgrade.tb_training_program_id_map', 'legacy_id'))",
                        Long::class.java,
                    ) shouldBe 43L
                    connection.createStatement().use { statement ->
                        statement.executeQuery("SELECT title,application_person FROM tb_expo").use { result ->
                            result.next() shouldBe true
                            result.getString("title") shouldBe "기존 박람회"
                            result.getLong("application_person") shouldBe 5L
                        }
                        statement.executeQuery("SELECT COUNT(*) FROM tb_preregister_session").use { result ->
                            result.next() shouldBe true
                            result.getLong(1) shouldBe if (target >= 24) 1L else 0L
                        }
                        statement.executeQuery("SELECT COUNT(*) FROM tb_preregister_session_change").use { result ->
                            result.next() shouldBe true
                            result.getLong(1) shouldBe if (target == 25) 1L else 0L
                        }
                        statement.executeQuery("SELECT event_id,state,application_state FROM tb_training_sms_outbox").use { result ->
                            result.next() shouldBe true
                            result.getString("event_id") shouldBe "legacy-event"
                            result.getString("state") shouldBe "SENT"
                            result.getString("application_state") shouldBe "LEGACY"
                            result.next() shouldBe false
                        }
                    }
                } finally {
                    connection.createStatement().use { it.execute("DROP SCHEMA IF EXISTS preregister_upgrade CASCADE") }
                }
            }
        }
    }

    @Test
    fun `V47은 tb_expo_feature 행을 features JSON으로 복사하고 행이 없는 박람회는 빈 객체로 둔다`() {
        val migrator = { version: String? ->
            Flyway
                .configure()
                .dataSource(postgres.jdbcUrl, postgres.username, postgres.password)
                .schemas("feature_jsonb_upgrade")
                .apply { if (version != null) target(version) }
                .load()
        }
        val upgradeJdbc = JdbcTemplate(DriverManagerDataSource(postgres.jdbcUrl, postgres.username, postgres.password))
        try {
            migrator("46").migrate()
            listOf(EXPO_ID, EXPO_B_ID).forEach { id ->
                upgradeJdbc.update(
                    """INSERT INTO feature_jsonb_upgrade.tb_expo (id,title,description,started_day,finished_day,location,x,y,application_person,yesterday_application_person)
                       VALUES (?,'박람회','설명','2026-10-31','2026-11-01','광주','127','37',0,0)""",
                    id,
                )
            }
            upgradeJdbc.update(
                "INSERT INTO feature_jsonb_upgrade.tb_expo_feature (expo_id,feature_key,enabled) VALUES (?,'SURVEY',false),(?,'PAPER_QR',true)",
                EXPO_ID,
                EXPO_ID,
            )

            migrator(null).migrate()

            val features = { id: String ->
                upgradeJdbc.queryForObject(
                    "SELECT features::text FROM feature_jsonb_upgrade.tb_expo WHERE id=?",
                    String::class.java,
                    id,
                )
            }
            features(EXPO_ID) shouldBe """{"SURVEY": false, "PAPER_QR": true}"""
            features(EXPO_B_ID) shouldBe "{}"
            // 롤백 때 이전 코드가 읽도록 옛 테이블과 행이 남는다.
            upgradeJdbc.queryForObject("SELECT count(*) FROM feature_jsonb_upgrade.tb_expo_feature", Long::class.java) shouldBe 2L
        } finally {
            upgradeJdbc.execute("DROP SCHEMA IF EXISTS feature_jsonb_upgrade CASCADE")
        }
    }

    @Test
    fun `V48은 값이 채워진 프로그램 행을 그대로 옮기고 지운 ID 뒤에서 새 ID를 시작한다`() {
        val schema = "unified_program_upgrade"
        val migrator = { version: String? ->
            Flyway
                .configure()
                .dataSource(postgres.jdbcUrl, postgres.username, postgres.password)
                .schemas(schema)
                .apply { if (version != null) target(version) }
                .load()
        }
        val upgradeJdbc = JdbcTemplate(DriverManagerDataSource(postgres.jdbcUrl, postgres.username, postgres.password))
        try {
            migrator("47").migrate()
            upgradeJdbc.update(
                """INSERT INTO $schema.tb_expo (id,title,description,started_day,finished_day,location,x,y,application_person,yesterday_application_person)
                   VALUES (?,'박람회','설명','2026-10-31','2026-11-01','광주','127','37',0,0)""",
                EXPO_ID,
            )
            val categoryId =
                upgradeJdbc.queryForObject(
                    "INSERT INTO $schema.tb_program_category (expo_id,name,sort_order,entry_time_check,records_leave,person_type) " +
                        "VALUES (?,'워크숍',1,false,true,'TRAINEE') RETURNING id",
                    Long::class.java,
                    EXPO_ID,
                )
            val groupId = UUID.fromString("00000000-0000-0000-0000-0000000000aa")
            val policy =
                """{"capacity":10,"waitingCapacity":2,"groupId":"$groupId","allowedOccupations":["GENERAL"],""" +
                    """"applicationStartedAt":"2026-10-01T00:00:00Z","applicationEndedAt":"2026-10-30T00:00:00Z",""" +
                    """"cancelEndedAt":"2026-10-30T00:00:00Z","promotionEndedAt":"2026-10-30T00:00:00Z",""" +
                    """"formId":"00000000-0000-0000-0000-000000000001","closed":false,"preRegistrationCapacity":7,"onsiteCapacity":3}"""
            // 기본값과 다른 값을 모든 열에 채우고 ID는 시퀀스에서 받는다.
            val columns =
                "title,started_at,ended_at,expo_id,group_id,policy_json,place,revision,category_id,entry_time_check,records_leave,person_type"
            val values = "'채운 회차','2026-10-31T09:00','2026-10-31T10:00',?,?,?,'본관',3,?,false,true,'TRAINEE'"

            fun insert(sql: String) = upgradeJdbc.update(sql, EXPO_ID, groupId, policy, categoryId)
            repeat(3) { insert("INSERT INTO $schema.tb_standard_program ($columns) VALUES ($values)") }
            repeat(2) { insert("INSERT INTO $schema.tb_training_program ($columns,category) VALUES ($values,'CHOICE')") }
            // 마지막 행을 지워 두 시퀀스가 max(id)보다 앞서게 한다(일반 3 > 2, 연수 2 > 1).
            upgradeJdbc.update("DELETE FROM $schema.tb_standard_program WHERE id=3")
            upgradeJdbc.update("DELETE FROM $schema.tb_training_program WHERE id=2")
            val before =
                upgradeJdbc.queryForList("SELECT * FROM $schema.tb_standard_program ORDER BY id") +
                    upgradeJdbc.queryForList("SELECT * FROM $schema.tb_training_program ORDER BY id")

            migrator(null).migrate()

            val after =
                upgradeJdbc.queryForList(
                    "SELECT p.*, m.legacy_id FROM $schema.tb_program p " +
                        "LEFT JOIN $schema.tb_training_program_id_map m ON m.program_id = p.id ORDER BY p.id",
                )
            // 일반은 같은 ID, 연수 옛 1은 일반 시퀀스가 이미 낸 3 뒤의 4를 받는다.
            after.map { listOf(it["id"], it["program_type"], it["legacy_id"], it["category"]) } shouldBe
                listOf(
                    listOf(1L, "STANDARD", null, null),
                    listOf(2L, "STANDARD", null, null),
                    listOf(4L, "TRAINING", 1L, "CHOICE"),
                )
            after.map { it - listOf("id", "program_type", "legacy_id", "category") } shouldBe before.map { it - listOf("id", "category") }
            upgradeJdbc.queryForObject(
                "SELECT nextval(pg_get_serial_sequence('$schema.tb_program', 'id'))",
                Long::class.java,
            ) shouldBe 5L
            upgradeJdbc.queryForObject(
                "SELECT nextval(pg_get_serial_sequence('$schema.tb_training_program_id_map', 'legacy_id'))",
                Long::class.java,
            ) shouldBe 3L
        } finally {
            upgradeJdbc.execute("DROP SCHEMA IF EXISTS $schema CASCADE")
        }
    }

    private fun assertRejected(
        sql: String,
        vararg args: Any,
    ) {
        assertThrows(DataIntegrityViolationException::class.java) {
            jdbcTemplate.update(sql, *args)
        }
    }

    companion object {
        @JvmStatic
        @DynamicPropertySource
        fun jwtPublicKey(registry: DynamicPropertyRegistry) {
            registry.add("JWT_PUBLIC_KEY") { TestJwt.publicKeyPem }
        }

        private const val EXPO_ID = "123456789012-1234-1234-1234-12345678"
        private const val EXPO_B_ID = "abcdefabcdef-abcd-abcd-abcd-abcdefab"

        @Container
        @ServiceConnection
        @JvmStatic
        val postgres = PostgreSQLContainer("postgres:17-alpine")

        private fun expo(
            id: String = EXPO_ID,
            title: String = "박람회",
            description: String = "설명",
            coverImage: String? = "https://example.com/cover.png",
            applicationPerson: Long = 100L,
            yesterdayApplicationPerson: Long = 90L,
        ) = Expo(
            id = id,
            title = title,
            description = description,
            startedDay = "2026-09-22",
            finishedDay = "2026-09-23",
            location = "서울",
            coverImage = coverImage,
            x = "127.123456",
            y = "37.123456",
            applicationPerson = applicationPerson,
            yesterdayApplicationPerson = yesterdayApplicationPerson,
        )

        private const val PROGRAM_COLUMNS =
            "program_type, title, started_at, ended_at, category, group_id, revision, entry_time_check, records_leave, person_type"

        private fun training(
            title: String = "필수",
            startedAt: String = "2026-09-22T09:00",
            endedAt: String = "2026-09-22T10:00",
            category: Category = Category.ESSENTIAL,
            expo: Expo?,
        ) = trainingProgram(title = title, startedAt = startedAt, endedAt = endedAt, category = category, expo = expo)

        private fun standard(
            id: Long? = null,
            title: String = "일반",
            startedAt: String = "2026-09-22T09:00",
            endedAt: String = "2026-09-22T10:00",
            expo: Expo?,
        ) = standardProgram(id = id, title = title, startedAt = startedAt, endedAt = endedAt, expo = expo)
    }
}

@TestConfiguration(proxyBeanMethods = false)
@EnableAutoConfiguration
@EntityScan("team.startup.expo.domain")
@EnableJpaRepositories("team.startup.expo.domain")
class PersistenceTestApplication
