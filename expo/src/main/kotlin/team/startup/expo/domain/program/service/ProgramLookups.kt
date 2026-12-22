package team.startup.expo.domain.program.service

import org.springframework.http.HttpStatus
import team.startup.expo.domain.program.entity.Program
import team.startup.expo.domain.program.entity.ProgramType
import team.startup.expo.domain.program.repository.ProgramRepository
import team.startup.expo.global.exception.ExpectedException

// 유형별 옛 ID로 프로그램을 찾는다. 없으면 유형의 404 메시지로 끝낸다.
fun ProgramRepository.getByLegacyId(
    type: ProgramType,
    legacyId: Long,
): Program = findByLegacyId(type, legacyId) ?: throw ExpectedException(HttpStatus.NOT_FOUND, type.notFoundMessage)

// 요청한 옛 ID가 모두 이 박람회의 프로그램이어야 한다. 하나라도 없으면 일부만 돌려주지 않고 404다. 중복 ID는 한 번만 센다.
fun ProgramRepository.getAllByLegacyIds(
    type: ProgramType,
    legacyIds: Collection<Long>,
    expoId: String,
): List<Program> {
    val ids = legacyIds.distinct()
    if (ids.isEmpty()) return emptyList()
    val found = findAllByLegacyIdIn(type, ids).filter { it.expo?.id == expoId }
    if (found.size != ids.size) throw ExpectedException(HttpStatus.NOT_FOUND, type.notFoundMessage)
    return found
}
