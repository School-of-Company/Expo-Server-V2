package team.startup.spo.support

import org.springframework.http.HttpStatus
import org.springframework.security.core.annotation.AuthenticationPrincipal
import org.springframework.security.oauth2.jwt.Jwt
import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.RestController
import team.startup.spo.global.exception.ExpectedException

/** 아직 실제 엔드포인트가 없어 인증·오류 형식을 HTTP로 확인하려고 둔 테스트 전용 컨트롤러 */
@RestController
@RequestMapping("/spo/test")
class TestProbeController {
    @GetMapping("/admin-id")
    fun adminId(
        @AuthenticationPrincipal jwt: Jwt,
    ): String = jwt.subject.orEmpty()

    @GetMapping("/conflict")
    fun conflict(): Nothing = throw ExpectedException(HttpStatus.CONFLICT, "충돌했습니다.")

    @GetMapping("/boom")
    fun boom(): Nothing = error("unexpected")
}
