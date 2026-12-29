package team.startup.expo.domain.expo.repository

import org.springframework.stereotype.Repository
import team.startup.expo.domain.expo.presentation.dto.request.ProgramPolicyRequest
import team.startup.expo.domain.expo.presentation.dto.request.ProgramSessionPageRequest
import team.startup.expo.domain.expo.presentation.dto.response.ProgramDefinition
import team.startup.expo.domain.program.repository.ProgramRepository
import tools.jackson.databind.ObjectMapper

@Repository
class ProgramSessionQueryRepository(
    private val programs: ProgramRepository,
    private val mapper: ObjectMapper,
) {
    fun version(expoId: String): String = programs.sessionVersion(expoId)

    fun count(
        expoId: String,
        request: ProgramSessionPageRequest,
    ): Long = programs.sessionCount(expoId, request.programType?.name, request.groupId, request.programId)

    // 페이지 ID를 먼저 정한 뒤 같은 트랜잭션에서 엔티티를 읽는다. 순서는 유형, 옛 ID 순이다.
    fun page(
        expoId: String,
        request: ProgramSessionPageRequest,
    ): List<ProgramDefinition> {
        val ids =
            programs.sessionPageIds(
                expoId,
                request.programType?.name,
                request.groupId,
                request.programId,
                request.size,
                request.page.toLong() * request.size,
            )
        val byId = programs.findAllById(ids).associateBy { it.id }
        return ids.map { id ->
            val program = byId.getValue(id)
            ProgramDefinition.of(program, program.policyJson?.let { mapper.readValue(it, ProgramPolicyRequest::class.java) })
        }
    }
}
