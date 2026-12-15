package team.startup.expo.service

import io.kotest.assertions.throwables.shouldThrow
import io.kotest.core.spec.style.BehaviorSpec
import io.kotest.matchers.shouldBe
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import org.springframework.http.HttpStatus
import team.startup.expo.domain.participation.entity.StandardParticipant
import team.startup.expo.domain.participation.presentation.dto.request.CreateStandardParticipantReqDto
import team.startup.expo.domain.participation.repository.StandardParticipantRepository
import team.startup.expo.domain.participation.service.ParticipantRegistrationLock
import team.startup.expo.domain.participation.service.ParticipantTypeService
import team.startup.expo.domain.participation.service.Registration
import team.startup.expo.domain.participation.service.RegistrationIdempotency
import team.startup.expo.domain.participation.service.RegistrationOutboxWriter
import team.startup.expo.domain.participation.service.impl.CreateStandardParticipantServiceImpl
import team.startup.expo.domain.training.entity.ApplicationType
import team.startup.expo.domain.training.presentation.dto.request.CreateTraineeReqDto
import team.startup.expo.domain.training.presentation.dto.response.CreateTraineeResDto
import team.startup.expo.domain.training.service.CreateTraineeService
import team.startup.expo.domain.training.service.impl.RegisterTraineeServiceImpl
import team.startup.expo.global.client.expo.ExpoFeature
import team.startup.expo.global.client.expo.ExpoFeatures
import team.startup.expo.global.exception.ExpectedException
import team.startup.expo.support.expoFeatures
import tools.jackson.databind.json.JsonMapper

/** 일반 참가자·연수자 등록이 등록 구분과 동행자 기능 설정(F03, #256)을 따르는지 확인한다. */
class RegistrationFeatureServiceTests :
    BehaviorSpec({
        val questions =
            JsonMapper.builder().build().readTree("""[{"id":"1","title":"동행자","formType":"COMPANION"}]""")
        val withCompanion = """{"동행자":[{"name":"밥","occupation":"GENERAL","region":"JEONNAM"}]}"""

        fun participantReq(
            type: ApplicationType,
            informationJson: String? = null,
        ) = CreateStandardParticipantReqDto(
            expoId = "expo",
            name = "홍길동",
            phoneNumber = "01012345678",
            informationJson = informationJson,
            personalInformationStatus = true,
            applicationType = type,
            occupation = "GENERAL",
            questions = questions,
        )

        fun saved(id: Long) = mockk<StandardParticipant>(relaxed = true) { every { this@mockk.id } returns id }

        class ParticipantFixture(
            existing: StandardParticipant? = null,
        ) {
            val repository =
                mockk<StandardParticipantRepository> {
                    every { findByExpoIdAndPhoneNumber(any(), any()) } returns existing
                    every { findAllByRepresentativeIdOrderById(any()) } returns emptyList()
                    every { findAllByExpoIdAndDigits(any(), any()) } returns emptyList()
                    var next = 10L
                    every { save(any()) } answers { saved(next++) }
                }
            val service =
                CreateStandardParticipantServiceImpl(
                    repository,
                    mockk<ParticipantRegistrationLock>(relaxed = true),
                    mockk<ParticipantTypeService>(relaxed = true),
                )
        }

        fun shouldBeDisabled(block: () -> Unit) {
            val e = shouldThrow<ExpectedException>(block)
            e.status shouldBe HttpStatus.CONFLICT
            e.code shouldBe "FEATURE_DISABLED"
        }

        given("일반 참가자 신규 등록") {
            listOf(
                ApplicationType.PRE to ExpoFeature.PRE_REGISTRATION,
                ApplicationType.FIELD to ExpoFeature.FIELD_REGISTRATION,
            ).forEach { (type, feature) ->
                `when`("$type 요청에 ${feature.name}가 꺼져 있으면") {
                    then("409 FEATURE_DISABLED이고 아무것도 저장하지 않는다") {
                        val f = ParticipantFixture()
                        shouldBeDisabled { f.service.execute(participantReq(type), expoFeatures(feature)) }
                        verify(exactly = 0) { f.repository.save(any()) }
                    }
                }
                `when`("$type 요청에 ${feature.name}가 켜져 있으면") {
                    then("대표자를 만든다") {
                        val f = ParticipantFixture()
                        f.service.execute(participantReq(type), expoFeatures()).created shouldBe true
                    }
                }
            }

            `when`("동행자를 담았는데 COMPANION_REGISTRATION이 꺼져 있으면") {
                then("대표자도 저장하지 않고 409다") {
                    val f = ParticipantFixture()
                    shouldBeDisabled {
                        f.service.execute(
                            participantReq(ApplicationType.PRE, withCompanion),
                            expoFeatures(ExpoFeature.COMPANION_REGISTRATION),
                        )
                    }
                    verify(exactly = 0) { f.repository.save(any()) }
                }
            }

            `when`("동행자 기능만 켜져 있고 등록 기능이 꺼져 있으면") {
                then("동행자 키만으로 허용하지 않는다") {
                    val f = ParticipantFixture()
                    shouldBeDisabled {
                        f.service.execute(
                            participantReq(ApplicationType.FIELD, withCompanion),
                            expoFeatures(ExpoFeature.FIELD_REGISTRATION),
                        )
                    }
                }
            }
        }

        given("이미 등록한 대표자의 재신청") {
            `when`("새 동행자를 더하는데 COMPANION_REGISTRATION이 꺼져 있으면") {
                then("409이고 동행자를 저장하지 않는다") {
                    val f = ParticipantFixture(existing = saved(1))
                    shouldBeDisabled {
                        f.service.execute(
                            participantReq(ApplicationType.PRE, withCompanion),
                            expoFeatures(ExpoFeature.COMPANION_REGISTRATION),
                        )
                    }
                    verify(exactly = 0) { f.repository.save(any()) }
                }
            }
            `when`("새 동행자 없이 다시 신청하면") {
                then("동행자 기능이 꺼져 있어도 기존 대표자로 성공한다") {
                    val f = ParticipantFixture(existing = saved(1))
                    val res = f.service.execute(participantReq(ApplicationType.PRE), expoFeatures(ExpoFeature.COMPANION_REGISTRATION))
                    res.participantId shouldBe 1L
                    res.created shouldBe false
                }
            }
        }

        given("연수자 등록") {
            val createTraineeService = mockk<CreateTraineeService>()
            every { createTraineeService.execute(any()) } returns CreateTraineeResDto(7L, "01012345678")
            val outbox = mockk<RegistrationOutboxWriter>(relaxed = true)
            val idempotency =
                mockk<RegistrationIdempotency> {
                    every { execute(any(), any(), any(), any(), any()) } answers { lastArg<() -> Registration>()() }
                }
            val service = RegisterTraineeServiceImpl(createTraineeService, idempotency, outbox)

            fun traineeReq(type: ApplicationType) =
                CreateTraineeReqDto(
                    expoId = "expo",
                    trainingId = "T1",
                    name = "홍길동",
                    phoneNumber = "01012345678",
                    personalInformationStatus = true,
                    applicationType = type,
                )

            fun register(
                type: ApplicationType,
                features: ExpoFeatures,
            ) = service.execute(traineeReq(type), features)

            `when`("FIELD 요청에 FIELD_REGISTRATION이 꺼져 있으면") {
                then("409이고 연수자와 아웃박스를 만들지 않는다") {
                    shouldBeDisabled { register(ApplicationType.FIELD, expoFeatures(ExpoFeature.FIELD_REGISTRATION)) }
                    verify(exactly = 0) { createTraineeService.execute(any()) }
                    verify(exactly = 0) { outbox.registered(any(), any(), any(), any(), any()) }
                }
            }
            `when`("PRE 요청에 PRE_REGISTRATION이 꺼져 있으면") {
                then("409다") {
                    shouldBeDisabled { register(ApplicationType.PRE, expoFeatures(ExpoFeature.PRE_REGISTRATION)) }
                }
            }
            `when`("기능이 켜져 있으면") {
                then("연수자를 만든다") {
                    register(ApplicationType.FIELD, expoFeatures()).traineeId shouldBe 7L
                }
            }
            `when`("기능 설정을 읽지 못했으면") {
                then("503이다") {
                    val down = ExpoFeatures(emptyMap(), ExpoFeatures.unavailable())
                    shouldThrow<ExpectedException> { register(ApplicationType.PRE, down) }.status shouldBe HttpStatus.SERVICE_UNAVAILABLE
                }
            }
        }
    })
