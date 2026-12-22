package team.startup.expo.domain.expo.service

import org.springframework.http.HttpStatus
import team.startup.expo.domain.expo.entity.Expo
import team.startup.expo.domain.expo.repository.ExpoRepository
import team.startup.expo.global.exception.ExpectedException

// 프로그램 쓰기·신청 앞의 박람회 확인. 행을 잠그고(최대 5초, #160) 없으면 404, 삭제 중이면 409로 끝낸다. 호출자가 트랜잭션을 연다.
fun ExpoRepository.lockActive(expoId: String): Expo {
    val expo = findLockedById(expoId) ?: throw ExpectedException(HttpStatus.NOT_FOUND, "박람회를 찾지 못 했습니다.")
    if (expo.deletingAt != null) throw ExpectedException(HttpStatus.CONFLICT, "삭제 중인 박람회입니다.")
    return expo
}
