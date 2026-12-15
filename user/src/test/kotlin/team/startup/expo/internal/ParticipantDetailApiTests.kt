package team.startup.expo.internal

import io.kotest.matchers.shouldBe
import org.hamcrest.Matchers.hasKey
import org.hamcrest.Matchers.not
import org.hamcrest.Matchers.nullValue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import org.springframework.beans.factory.annotation.Autowired
import org.springframework.http.MediaType
import org.springframework.test.web.servlet.MockMvc
import org.springframework.test.web.servlet.ResultActions
import org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get
import org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post
import org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath
import org.springframework.test.web.servlet.result.MockMvcResultMatchers.status
import team.startup.expo.domain.participation.entity.StandardParticipant
import team.startup.expo.domain.participation.repository.StandardParticipantRepository
import team.startup.expo.domain.training.entity.ApplicationType
import team.startup.expo.domain.training.entity.Trainee
import team.startup.expo.domain.training.repository.TraineeRepository
import team.startup.expo.support.FakeExpoServer
import team.startup.expo.support.IntegrationTestSupport
import java.time.LocalDateTime

class ParticipantDetailApiTests : IntegrationTestSupport() {
    @Autowired
    private lateinit var mockMvc: MockMvc

    @Autowired
    private lateinit var standardParticipantRepository: StandardParticipantRepository

    @Autowired
    private lateinit var traineeRepository: TraineeRepository

    @BeforeEach
    fun setUp() {
        FakeExpoServer.reset()
        FakeExpoServer.register(EXPO, OTHER_EXPO)
        jdbcTemplate.execute("TRUNCATE TABLE tb_trainee, tb_standard_participant RESTART IDENTITY CASCADE")
    }

    // --- GET /internal/expos/{expoId}/standard-participants/details

    @Test
    fun `행사의 일반 참가자를 id 오름차순으로 신청 답변과 함께 돌려준다`() {
        val first = standard(EXPO, "010-0000-0001", "홍길동", info = """{"이름":"홍길동","학교":"광주"}""", type = ApplicationType.PRE, agree = true)
        val second = standard(EXPO, "01000000002", "김영희", info = null, type = ApplicationType.FIELD, agree = false)
        standard(OTHER_EXPO, "01000000003", "다른행사")

        standardDetails(EXPO)
            .andExpect(status().isOk)
            .andExpect(jsonPath("$.items.length()").value(2))
            .andExpect(jsonPath("$.nextCursor").value(nullValue()))
            .andExpect(jsonPath("$.items[0].participantId").value(first))
            .andExpect(jsonPath("$.items[0].name").value("홍길동"))
            .andExpect(jsonPath("$.items[0].phoneNumber").value("010-0000-0001"))
            .andExpect(jsonPath("$.items[0].personalInformationStatus").value(true))
            .andExpect(jsonPath("$.items[0].applicationType").value("PRE"))
            .andExpect(jsonPath("$.items[0].information.answers.이름").value("홍길동"))
            .andExpect(jsonPath("$.items[0].information.answers.학교").value("광주"))
            .andExpect(jsonPath("$.items[0].information.questions").value(nullValue()))
            .andExpect(jsonPath("$.items[0].surveyAnswer").value(nullValue()))
            .andExpect(jsonPath("$.items[1].participantId").value(second))
            .andExpect(jsonPath("$.items[1].applicationType").value("FIELD"))
            .andExpect(jsonPath("$.items[1].personalInformationStatus").value(false))
            // 신청 답변이 없으면 빈 객체이다
            .andExpect(jsonPath("$.items[1].information.answers").isEmpty)
    }

    @Test
    fun `설문 답변이 있으면 함께 주고 설문이 여럿이면 가장 최근 답변을 준다`() {
        val answered = standard(EXPO, "01000000001", "응답함")
        val unanswered = standard(EXPO, "01000000002", "응답안함")
        surveyAnswer(answered, "11111111-0000-4000-8000-000000000001", """{"1":"예전"}""")
        surveyAnswer(answered, "11111111-0000-4000-8000-000000000002", """{"1":"최근","2":"b"}""")

        standardDetails(EXPO)
            // id 오름차순이라 먼저 만든 참가자가 [0]이다
            .andExpect(jsonPath("$.items[0].participantId").value(answered))
            .andExpect(jsonPath("$.items[0].surveyAnswer.answers.1").value("최근"))
            .andExpect(jsonPath("$.items[0].surveyAnswer.answers.2").value("b"))
            .andExpect(jsonPath("$.items[0].surveyAnswer.questions").value(nullValue()))
            .andExpect(jsonPath("$.items[1].participantId").value(unanswered))
            .andExpect(jsonPath("$.items[1].surveyAnswer").value(nullValue()))
    }

    @Test
    fun `제출 당시 문항 스냅샷이 있으면 questions로 돌려주고 없는 행은 null이다`() {
        val withSnapshot = standard(EXPO, "01000000001", "스냅샷있음", info = """{"이름":"홍길동"}""")
        val without = standard(EXPO, "01000000002", "스냅샷없음", info = """{"이름":"김영희"}""")
        informationSnapshot("tb_standard_participant", withSnapshot, SNAPSHOT)
        surveyAnswer(withSnapshot, "11111111-0000-4000-8000-000000000001", """{"1":"a"}""", SNAPSHOT)
        surveyAnswer(without, "11111111-0000-4000-8000-000000000001", """{"1":"b"}""")

        standardDetails(EXPO)
            .andExpect(jsonPath("$.items[0].participantId").value(withSnapshot))
            .andExpect(jsonPath("$.items[0].information.answers.이름").value("홍길동"))
            .andExpect(jsonPath("$.items[0].information.questions[0].title").value("이름"))
            .andExpect(jsonPath("$.items[0].information.questions[0].id").value("1"))
            .andExpect(jsonPath("$.items[0].surveyAnswer.questions[0].title").value("이름"))
            .andExpect(jsonPath("$.items[1].participantId").value(without))
            .andExpect(jsonPath("$.items[1].information.questions").value(nullValue()))
            .andExpect(jsonPath("$.items[1].surveyAnswer.answers.1").value("b"))
            .andExpect(jsonPath("$.items[1].surveyAnswer.questions").value(nullValue()))
    }

    @Test
    fun `연수자도 제출 당시 문항 스냅샷을 돌려준다`() {
        val withSnapshot = trainee(EXPO, "01011110001", "T-1", "스냅샷있음", info = """{"소속":"빛고을초"}""")
        trainee(EXPO, "01011110002", "T-2", "스냅샷없음")
        informationSnapshot("tb_trainee", withSnapshot, SNAPSHOT)

        traineeDetails(EXPO)
            .andExpect(jsonPath("$.items[0].information.questions[0].title").value("이름"))
            .andExpect(jsonPath("$.items[1].information.questions").value(nullValue()))
        mockMvc
            .perform(get("/internal/trainees/$withSnapshot/details").header("X-Internal-Token", INTERNAL_TOKEN))
            .andExpect(jsonPath("$.information.answers.소속").value("빛고을초"))
            .andExpect(jsonPath("$.information.questions[0].title").value("이름"))
    }

    @Test
    fun `페이지 경계에서 nextCursor로 이어 읽고 마지막 페이지는 null이다`() {
        val ids = (1..5).map { standard(EXPO, "0100000000$it", "참가자$it") }

        standardDetails(EXPO, size = 2)
            .andExpect(jsonPath("$.items.length()").value(2))
            .andExpect(jsonPath("$.nextCursor").value(ids[1]))
        standardDetails(EXPO, cursor = ids[1], size = 2)
            .andExpect(jsonPath("$.items[0].participantId").value(ids[2]))
            .andExpect(jsonPath("$.nextCursor").value(ids[3]))
        standardDetails(EXPO, cursor = ids[3], size = 2)
            .andExpect(jsonPath("$.items.length()").value(1))
            .andExpect(jsonPath("$.items[0].participantId").value(ids[4]))
            .andExpect(jsonPath("$.nextCursor").value(nullValue()))
    }

    @Test
    fun `정확히 size개면 마지막 페이지이고 빈 페이지를 더 주지 않는다`() {
        repeat(4) { standard(EXPO, "0100000000$it", "참가자$it") }

        standardDetails(EXPO, size = 4)
            .andExpect(jsonPath("$.items.length()").value(4))
            .andExpect(jsonPath("$.nextCursor").value(nullValue()))
    }

    @Test
    fun `참가자가 없는 행사는 빈 목록이다`() {
        standardDetails(EXPO)
            .andExpect(status().isOk)
            .andExpect(jsonPath("$.items.length()").value(0))
            .andExpect(jsonPath("$.nextCursor").value(nullValue()))
    }

    @Test
    fun `잘못된 cursor나 size는 400이다`() {
        standardDetails(EXPO, size = 0).andExpect(status().isBadRequest)
        standardDetails(EXPO, size = 501).andExpect(status().isBadRequest)
        standardDetails(EXPO, cursor = -1).andExpect(status().isBadRequest)
        standardDetails(EXPO, size = 500).andExpect(status().isOk)
    }

    // --- GET /internal/expos/{expoId}/trainees/details

    @Test
    fun `행사의 연수자를 id 오름차순으로 신청 답변과 함께 돌려준다`() {
        val first = trainee(EXPO, "01011110001", "T-1", "김연수", info = """{"소속":"빛고을초"}""")
        val second = trainee(EXPO, "01011110002", "T-2", "이연수", info = null, type = ApplicationType.FIELD)
        trainee(OTHER_EXPO, "01011110003", "T-3", "다른행사")

        traineeDetails(EXPO)
            .andExpect(status().isOk)
            .andExpect(jsonPath("$.items.length()").value(2))
            .andExpect(jsonPath("$.nextCursor").value(nullValue()))
            .andExpect(jsonPath("$.items[0].traineeId").value(first))
            .andExpect(jsonPath("$.items[0].name").value("김연수"))
            .andExpect(jsonPath("$.items[0].trainingId").value("T-1"))
            .andExpect(jsonPath("$.items[0].phoneNumber").value("01011110001"))
            .andExpect(jsonPath("$.items[0].personalInformationStatus").value(true))
            .andExpect(jsonPath("$.items[0].applicationType").value("PRE"))
            .andExpect(jsonPath("$.items[0].information.answers.소속").value("빛고을초"))
            .andExpect(jsonPath("$.items[0].information.questions").value(nullValue()))
            .andExpect(jsonPath("$.items[1].traineeId").value(second))
            .andExpect(jsonPath("$.items[1].applicationType").value("FIELD"))
            .andExpect(jsonPath("$.items[1].information.answers").isEmpty)
    }

    @Test
    fun `연수자도 nextCursor로 이어 읽고 빈 행사는 빈 목록이다`() {
        val ids = (1..3).map { trainee(EXPO, "0101111000$it", "T-$it", "연수자$it") }

        traineeDetails(EXPO, size = 2).andExpect(jsonPath("$.nextCursor").value(ids[1]))
        traineeDetails(EXPO, cursor = ids[1], size = 2)
            .andExpect(jsonPath("$.items.length()").value(1))
            .andExpect(jsonPath("$.nextCursor").value(nullValue()))
        traineeDetails(OTHER_EXPO)
            .andExpect(jsonPath("$.items.length()").value(0))
            .andExpect(jsonPath("$.nextCursor").value(nullValue()))
        traineeDetails(EXPO, size = 501).andExpect(status().isBadRequest)
    }

    // --- GET /internal/trainees/{traineeId}/details

    @Test
    fun `연수자 한 명의 상세를 돌려주고 없으면 404이다`() {
        val id = trainee(EXPO, "01011110001", "T-1", "김연수", info = """{"소속":"빛고을초"}""")

        mockMvc
            .perform(get("/internal/trainees/$id/details").header("X-Internal-Token", INTERNAL_TOKEN))
            .andExpect(status().isOk)
            .andExpect(jsonPath("$.traineeId").value(id))
            .andExpect(jsonPath("$.expoId").value(EXPO))
            .andExpect(jsonPath("$.name").value("김연수"))
            .andExpect(jsonPath("$.trainingId").value("T-1"))
            .andExpect(jsonPath("$.information.answers.소속").value("빛고을초"))
            .andExpect(jsonPath("$.phoneNumber").doesNotExist())
        mockMvc
            .perform(get("/internal/trainees/${id + 1000}/details").header("X-Internal-Token", INTERNAL_TOKEN))
            .andExpect(status().isNotFound)
    }

    // --- POST /internal/standard-participants/details

    @Test
    fun `일괄 조회는 요청 순서대로 돌려주고 중복 id는 한 번만 준다`() {
        val a = standard(EXPO, "01000000001", "가")
        val b = standard(EXPO, "01000000002", "나", agree = false)
        val c = standard(EXPO, "01000000003", "다")

        briefs(EXPO, listOf(c, a, b, a))
            .andExpect(status().isOk)
            .andExpect(jsonPath("$.length()").value(3))
            .andExpect(jsonPath("$[0].participantId").value(c))
            .andExpect(jsonPath("$[1].participantId").value(a))
            .andExpect(jsonPath("$[2].participantId").value(b))
            .andExpect(jsonPath("$[2].name").value("나"))
            .andExpect(jsonPath("$[2].phoneNumber").value("01000000002"))
            .andExpect(jsonPath("$[2].personalInformationStatus").value(false))
            .andExpect(jsonPath("$[0].information").doesNotExist())
    }

    @Test
    fun `문자 수신 번호는 본인 번호가 있으면 본인 번호이고 없는 동행자는 대표자 번호이다`() {
        val representative = standard(EXPO, "01000000001", "대표")
        val companion = companion(EXPO, "동행", representative)
        val otherRepresentative = standard(EXPO, "01000000002", "다른대표")
        val otherCompanion = companion(EXPO, "다른동행", otherRepresentative)

        briefs(EXPO, listOf(companion, representative, otherCompanion))
            .andExpect(status().isOk)
            .andExpect(jsonPath("$[0].participantId").value(companion))
            .andExpect(jsonPath("$[0].phoneNumber").doesNotExist())
            .andExpect(jsonPath("$[0].notificationPhoneNumber").value("01000000001"))
            .andExpect(jsonPath("$[1].phoneNumber").value("01000000001"))
            .andExpect(jsonPath("$[1].notificationPhoneNumber").value("01000000001"))
            .andExpect(jsonPath("$[2].notificationPhoneNumber").value("01000000002"))
    }

    @Test
    fun `대표자 없이 번호도 없는 참가자의 문자 수신 번호는 null이다`() {
        val orphan = companion(EXPO, "혼자", null)

        briefs(EXPO, listOf(orphan))
            .andExpect(status().isOk)
            .andExpect(jsonPath("$[0].phoneNumber").doesNotExist())
            .andExpect(jsonPath("$[0].notificationPhoneNumber").doesNotExist())
    }

    @Test
    fun `일괄 조회는 직업과 대표자 id와 이어진 연수자를 주고 연결이 없으면 null이다`() {
        val representative = standard(EXPO, "01000000001", "대표")
        val companion = companion(EXPO, "동행", representative)
        setOccupation(representative, "TEACHER")
        val traineeId = trainee(EXPO, "01000000009", "T-1", "연수")
        link(traineeId, representative)

        briefs(EXPO, listOf(representative, companion))
            .andExpect(status().isOk)
            .andExpect(jsonPath("$[0].occupation").value("TEACHER"))
            .andExpect(jsonPath("$[0].representativeId").doesNotExist())
            .andExpect(jsonPath("$[0].linkedTraineeId").value(traineeId))
            .andExpect(jsonPath("$[1].occupation").doesNotExist())
            .andExpect(jsonPath("$[1].representativeId").value(representative))
            .andExpect(jsonPath("$[1].linkedTraineeId").doesNotExist())
    }

    @Test
    fun `커서 목록도 수신 번호와 직업과 대표자 id와 연수 연결을 주고 대표자가 앞 페이지에 있어도 수신 번호를 채운다`() {
        val representative = standard(EXPO, "01000000001", "대표")
        val companion = companion(EXPO, "동행", representative)
        setOccupation(companion, "PARENT")
        val traineeId = trainee(EXPO, "01000000009", "T-1", "연수")
        link(traineeId, companion)

        // size=1이라 대표자는 첫 페이지, 동행자는 둘째 페이지에 있다
        get("/internal/expos/$EXPO/standard-participants/details?cursor=$representative&size=1")
            .let { mockMvc.perform(it.header("X-Internal-Token", INTERNAL_TOKEN)) }
            .andExpect(status().isOk)
            .andExpect(jsonPath("$.items[0].participantId").value(companion))
            .andExpect(jsonPath("$.items[0].phoneNumber").doesNotExist())
            .andExpect(jsonPath("$.items[0].notificationPhoneNumber").value("01000000001"))
            .andExpect(jsonPath("$.items[0].occupation").value("PARENT"))
            .andExpect(jsonPath("$.items[0].representativeId").value(representative))
            .andExpect(jsonPath("$.items[0].linkedTraineeId").value(traineeId))
    }

    @Test
    fun `커서 목록은 동행자마다 자기 직업과 지역과 소속을 주고 미수집이면 키를 둔 채 null이다`() {
        val representative = standard(EXPO, "01000000001", "대표")
        val student = companion(EXPO, "학생동행", representative)
        val teacher = companion(EXPO, "교사동행", representative)
        val unknown = companion(EXPO, "미수집동행", representative)
        setProfile(representative, "PARENT", "GWANGJU", null)
        setProfile(student, "ELEMENTARY_STUDENT", "JEONNAM", null)
        setProfile(teacher, "TEACHER", "OTHER", "빛고을초")

        standardDetails(EXPO)
            .andExpect(status().isOk)
            .andExpect(jsonPath("$.items[0].participantId").value(representative))
            .andExpect(jsonPath("$.items[0].occupation").value("PARENT"))
            .andExpect(jsonPath("$.items[0].region").value("GWANGJU"))
            .andExpect(jsonPath("$.items[1].participantId").value(student))
            .andExpect(jsonPath("$.items[1].occupation").value("ELEMENTARY_STUDENT"))
            .andExpect(jsonPath("$.items[1].region").value("JEONNAM"))
            .andExpect(jsonPath("$.items[2].participantId").value(teacher))
            .andExpect(jsonPath("$.items[2].occupation").value("TEACHER"))
            .andExpect(jsonPath("$.items[2].region").value("OTHER"))
            .andExpect(jsonPath("$.items[2].school").value("빛고을초"))
            .andExpect(jsonPath("$.items[3].participantId").value(unknown))
            // 값이 없어도 키는 빠지지 않는다
            .andExpect(jsonPath("$.items[0]", hasKey("school")))
            .andExpect(jsonPath("$.items[0].school").value(nullValue()))
            .andExpect(jsonPath("$.items[3]", hasKey("occupation")))
            .andExpect(jsonPath("$.items[3]", hasKey("region")))
            .andExpect(jsonPath("$.items[3]", hasKey("school")))
            .andExpect(jsonPath("$.items[3].occupation").value(nullValue()))
            .andExpect(jsonPath("$.items[3].region").value(nullValue()))
            .andExpect(jsonPath("$.items[3].school").value(nullValue()))
        searchIds("occupation=TEACHER") shouldBe (listOf(teacher))
        // 일괄 조회 응답은 그대로다
        briefs(EXPO, listOf(teacher))
            .andExpect(jsonPath("$[0]", not(hasKey("region"))))
            .andExpect(jsonPath("$[0]", not(hasKey("school"))))
    }

    @Test
    fun `q는 이름을 대소문자 무시 부분 일치로 찾고 다른 박람회는 찾지 않는다`() {
        val kim = standard(EXPO, "01000000001", "Kim철수")
        standard(EXPO, "01000000002", "이영희")
        standard(OTHER_EXPO, "01000000003", "Kim다른")

        searchIds("q=kIM") shouldBe (listOf(kim))
        searchIds("q=영") shouldBe (listOf(kim + 1))
        searchIds("q=없는이름") shouldBe (emptyList())
    }

    @Test
    fun `q의 퍼센트와 밑줄은 와일드카드가 아니다`() {
        standard(EXPO, "01000000001", "가나다")
        val literal = standard(EXPO, "01000000002", "100%_")

        searchIds("q=%") shouldBe (listOf(literal))
        searchIds("q=_") shouldBe (listOf(literal))
    }

    @Test
    fun `숫자 q는 하이픈을 뺀 전화번호 부분 일치로 찾고 동행자는 대표 수신 번호로 찾는다`() {
        val representative = standard(EXPO, "010-1234-5678", "대표")
        val companion = companion(EXPO, "동행", representative)
        standard(EXPO, "01099990000", "다른사람")

        searchIds("q=1234-56") shouldBe (listOf(representative, companion))
        searchIds("q=01099") shouldBe (listOf(representative + 2))
    }

    @Test
    fun `occupation은 정확히 같은 직업만 남기고 q와 함께 쓰면 둘 다 만족해야 한다`() {
        val teacher = standard(EXPO, "01000000001", "김교사")
        val parent = standard(EXPO, "01000000002", "김학부모")
        setOccupation(teacher, "TEACHER")
        setOccupation(parent, "PARENT")

        searchIds("occupation=TEACHER") shouldBe (listOf(teacher))
        searchIds("occupation=PARENT&q=김") shouldBe (listOf(parent))
        searchIds("occupation=TEACHER&q=학부모") shouldBe (emptyList())
    }

    @Test
    fun `필터를 써도 id 오름차순 커서와 size 규칙을 지킨다`() {
        val a = standard(EXPO, "01000000001", "김가")
        standard(EXPO, "01000000002", "이나")
        val c = standard(EXPO, "01000000003", "김다")
        val d = standard(EXPO, "01000000004", "김라")

        mockMvc
            .perform(get("/internal/expos/$EXPO/standard-participants/details?q=김&size=2").header("X-Internal-Token", INTERNAL_TOKEN))
            .andExpect(status().isOk)
            .andExpect(jsonPath("$.items.length()").value(2))
            .andExpect(jsonPath("$.items[0].participantId").value(a))
            .andExpect(jsonPath("$.items[1].participantId").value(c))
            .andExpect(jsonPath("$.nextCursor").value(c))
        mockMvc
            .perform(
                get("/internal/expos/$EXPO/standard-participants/details?q=김&size=2&cursor=$c").header("X-Internal-Token", INTERNAL_TOKEN),
            ).andExpect(status().isOk)
            .andExpect(jsonPath("$.items.length()").value(1))
            .andExpect(jsonPath("$.items[0].participantId").value(d))
            .andExpect(jsonPath("$.nextCursor").value(nullValue()))
    }

    @Test
    fun `너무 긴 occupation이나 q는 400이다`() {
        standard(EXPO, "01000000001", "가")

        mockMvc
            .perform(
                get(
                    "/internal/expos/$EXPO/standard-participants/details?occupation=${"A".repeat(31)}",
                ).header("X-Internal-Token", INTERNAL_TOKEN),
            ).andExpect(status().isBadRequest)
        mockMvc
            .perform(
                get("/internal/expos/$EXPO/standard-participants/details?q=${"a".repeat(51)}").header("X-Internal-Token", INTERNAL_TOKEN),
            ).andExpect(status().isBadRequest)
    }

    @Test
    fun `일괄 조회에 없는 id나 다른 박람회의 id가 섞이면 조용히 빼지 않고 404이다`() {
        val a = standard(EXPO, "01000000001", "가")
        val other = standard(OTHER_EXPO, "01000000002", "다른행사")

        briefs(EXPO, listOf(a, a + 1000)).andExpect(status().isNotFound)
        briefs(EXPO, listOf(a, other)).andExpect(status().isNotFound)
    }

    @Test
    fun `일괄 조회의 잘못된 요청은 400이다`() {
        briefs(EXPO, emptyList()).andExpect(status().isBadRequest)
        briefs(EXPO, (1L..10_001L).toList()).andExpect(status().isBadRequest)
    }

    // --- 인증

    @Test
    fun `토큰이 없거나 틀리거나 관리자 토큰만 있으면 모두 401이다`() {
        val id = standard(EXPO, "01000000001", "가")
        val requests =
            listOf(
                get("/internal/expos/$EXPO/standard-participants/details"),
                get("/internal/expos/$EXPO/trainees/details"),
                get("/internal/trainees/$id/details"),
                post("/internal/standard-participants/details")
                    .contentType(MediaType.APPLICATION_JSON)
                    .content("""{"expoId":"$EXPO","participantIds":[$id]}"""),
            )
        requests.forEach { request ->
            mockMvc.perform(request).andExpect(status().isUnauthorized)
        }
        mockMvc
            .perform(get("/internal/expos/$EXPO/standard-participants/details").header("X-Internal-Token", "wrong"))
            .andExpect(status().isUnauthorized)
        mockMvc
            .perform(get("/internal/expos/$EXPO/standard-participants/details").header("Authorization", bearerOf(1L)))
            .andExpect(status().isUnauthorized)
    }

    private fun standardDetails(
        expoId: String,
        cursor: Long? = null,
        size: Int? = null,
    ): ResultActions = details("/internal/expos/$expoId/standard-participants/details", cursor, size)

    private fun traineeDetails(
        expoId: String,
        cursor: Long? = null,
        size: Int? = null,
    ): ResultActions = details("/internal/expos/$expoId/trainees/details", cursor, size)

    private fun details(
        path: String,
        cursor: Long?,
        size: Int?,
    ): ResultActions {
        val request = get(path).header("X-Internal-Token", INTERNAL_TOKEN)
        cursor?.let { request.param("cursor", it.toString()) }
        size?.let { request.param("size", it.toString()) }
        return mockMvc.perform(request)
    }

    private fun briefs(
        expoId: String,
        ids: List<Long>,
    ): ResultActions =
        mockMvc.perform(
            post("/internal/standard-participants/details")
                .header("X-Internal-Token", INTERNAL_TOKEN)
                .contentType(MediaType.APPLICATION_JSON)
                .content("""{"expoId":"$expoId","participantIds":[${ids.joinToString(",")}]}"""),
        )

    private fun searchIds(query: String): List<Long> {
        val body =
            mockMvc
                .perform(get("/internal/expos/$EXPO/standard-participants/details?$query").header("X-Internal-Token", INTERNAL_TOKEN))
                .andExpect(status().isOk)
                .andReturn()
                .response.contentAsString
        return Regex("\"participantId\":(\\d+)").findAll(body).map { it.groupValues[1].toLong() }.toList()
    }

    private fun setOccupation(
        participantId: Long,
        occupation: String,
    ) {
        jdbcTemplate.update("UPDATE tb_standard_participant SET occupation = ? WHERE id = ?", occupation, participantId)
    }

    private fun setProfile(
        participantId: Long,
        occupation: String,
        region: String,
        school: String?,
    ) {
        jdbcTemplate.update(
            "UPDATE tb_standard_participant SET occupation = ?, region = ?, school = ? WHERE id = ?",
            occupation,
            region,
            school,
            participantId,
        )
    }

    private fun link(
        traineeId: Long,
        participantId: Long,
    ) {
        jdbcTemplate.update("UPDATE tb_trainee SET standard_participant_id = ? WHERE id = ?", participantId, traineeId)
    }

    private fun companion(
        expoId: String,
        name: String,
        representativeId: Long?,
    ): Long =
        standardParticipantRepository
            .save(
                StandardParticipant(
                    expoId = expoId,
                    name = name,
                    phoneNumber = null,
                    personalInformationStatus = true,
                    applicationType = ApplicationType.PRE,
                    applicationDate = LocalDateTime.of(2026, 10, 1, 10, 0),
                    representativeId = representativeId,
                ),
            ).id!!

    private fun standard(
        expoId: String,
        phone: String,
        name: String,
        info: String? = null,
        type: ApplicationType = ApplicationType.PRE,
        agree: Boolean = true,
    ): Long =
        standardParticipantRepository
            .save(
                StandardParticipant(
                    expoId = expoId,
                    name = name,
                    phoneNumber = phone,
                    informationJson = info,
                    personalInformationStatus = agree,
                    applicationType = type,
                    applicationDate = LocalDateTime.of(2026, 10, 1, 10, 0),
                ),
            ).id!!

    private fun trainee(
        expoId: String,
        phone: String,
        trainingId: String,
        name: String,
        info: String? = null,
        type: ApplicationType = ApplicationType.PRE,
    ): Long =
        traineeRepository
            .save(
                Trainee(
                    expoId = expoId,
                    name = name,
                    phoneNumber = phone,
                    trainingId = trainingId,
                    informationJson = info,
                    personalInformationStatus = true,
                    applicationType = type,
                    applicationDate = LocalDateTime.of(2026, 10, 1, 10, 0),
                ),
            ).id!!

    private fun surveyAnswer(
        participantId: Long,
        surveyId: String,
        answerJson: String,
        questions: String? = null,
    ) {
        jdbcTemplate.update(
            "INSERT INTO tb_standard_participant_survey_answer " +
                "(survey_id, standard_participant_id, answer_json, personal_information_status, answer_questions) " +
                "VALUES (?, ?, ?::jsonb, true, ?::jsonb)",
            surveyId,
            participantId,
            answerJson,
            questions,
        )
    }

    private fun informationSnapshot(
        table: String,
        id: Long,
        questions: String,
    ) {
        jdbcTemplate.update(
            "UPDATE $table SET information_form_id = 'form-1', information_questions = ?::jsonb WHERE id = ?",
            questions,
            id,
        )
    }

    private companion object {
        const val EXPO = "0199aaaa-0000-7000-8000-0000000000d1"
        const val OTHER_EXPO = "0199aaaa-0000-7000-8000-0000000000d2"
        const val SNAPSHOT = """[{"id":"1","title":"이름","order":0}]"""
    }
}
