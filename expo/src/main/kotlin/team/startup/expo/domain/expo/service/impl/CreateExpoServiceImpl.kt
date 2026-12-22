package team.startup.expo.domain.expo.service.impl

import org.springframework.http.HttpStatus
import org.springframework.stereotype.Service
import team.startup.expo.domain.expo.entity.Expo
import team.startup.expo.domain.expo.entity.ExpoMember
import team.startup.expo.domain.expo.entity.ExpoMemberRole
import team.startup.expo.domain.expo.presentation.dto.request.CreateExpoRequest
import team.startup.expo.domain.expo.presentation.dto.response.CreateExpoResponse
import team.startup.expo.domain.expo.repository.ExpoMemberRepository
import team.startup.expo.domain.expo.repository.ExpoRepository
import team.startup.expo.domain.expo.service.AdminAccessSupport
import team.startup.expo.domain.expo.service.CreateExpoService
import team.startup.expo.domain.expo.service.ExpoEventSupport
import team.startup.expo.domain.expo.service.ExpoFeatureSupport
import team.startup.expo.domain.expo.service.ProgramCategorySupport
import team.startup.expo.domain.expo.service.ProgramPolicySupport
import team.startup.expo.domain.image.service.AttachExpoImageService
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.service.ProgramCreationSupport
import team.startup.expo.global.common.id.ExpoIdGenerator
import team.startup.expo.global.exception.ExpectedException

@Service
class CreateExpoServiceImpl(
    private val admins: AdminAccessSupport,
    private val expoRepository: ExpoRepository,
    private val policies: ProgramPolicySupport,
    private val programCreationSupport: ProgramCreationSupport,
    private val expoIdGenerator: ExpoIdGenerator,
    private val attachExpoImageService: AttachExpoImageService,
    private val members: ExpoMemberRepository,
    private val events: ExpoEventSupport,
    private val features: ExpoFeatureSupport,
    private val categories: ProgramCategorySupport,
) : CreateExpoService {
    override fun execute(request: CreateExpoRequest): CreateExpoResponse {
        // 폼 검증을 트랜잭션 밖에서 먼저 하도록 ID를 미리 만든다.
        val expoId = expoIdGenerator.generate()
        val programs =
            request.addStandardProRequestDto.map { ProgramType.STANDARD to it.policy } +
                request.addTrainingProRequestDto.map { ProgramType.TRAINING to it.policy }
        return requireNotNull(
            policies.creating(expoId, programs) {
                request.validatePeriod()
                request.validatePreregisterCapacities()
                val expo =
                    Expo(
                        id = expoId,
                        title = request.title,
                        description = request.description,
                        startedDay = request.startedDay.toString(),
                        finishedDay = request.finishedDay.toString(),
                        location = request.location,
                        coverImage = request.coverImage,
                        x = request.x,
                        y = request.y,
                        applicationPerson = 0L,
                        yesterdayApplicationPerson = 0L,
                        preregisterTeacherCapacity = request.preregisterTeacherCapacity,
                        preregisterNonTeacherCapacity = request.preregisterNonTeacherCapacity,
                    )
                expoRepository.saveAndFlush(expo)
                categories.seedDefaults(expo.id)
                features.initialize(expo.id)
                events.changed(expo.id)
                val creatorId =
                    admins.currentAdminId() ?: throw ExpectedException(HttpStatus.UNAUTHORIZED, "인증이 필요합니다.")
                members.saveAndFlush(ExpoMember(expo.id, creatorId, ExpoMemberRole.OWNER))

                programCreationSupport.save(expo, ProgramType.STANDARD, request.addStandardProRequestDto, creatorId)
                programCreationSupport.save(expo, ProgramType.TRAINING, request.addTrainingProRequestDto, creatorId)

                val uploadedBy =
                    admins.currentName() ?: throw ExpectedException(HttpStatus.UNAUTHORIZED, "인증이 필요합니다.")
                attachExpoImageService.execute(request.coverImage, uploadedBy, expo.id)

                CreateExpoResponse(expoId = expo.id)
            },
        )
    }
}
