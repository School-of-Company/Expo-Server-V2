package team.startup.spo.support

import org.springframework.http.HttpStatus
import org.springframework.security.core.annotation.AuthenticationPrincipal
import org.springframework.security.oauth2.jwt.Jwt
import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.PathVariable
import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.RestController
import team.startup.spo.global.client.expo.ExpoApi
import team.startup.spo.global.exception.ExpectedException

/** 아직 실제 엔드포인트가 없어 인증·오류 형식·연동 오류 변환을 HTTP로 확인하려고 둔 테스트 전용 컨트롤러 */
@RestController
@RequestMapping("/spo/test")
class TestProbeController(
    private val expoApi: ExpoApi,
) {
    @GetMapping("/admin-id")
    fun adminId(
        @AuthenticationPrincipal jwt: Jwt,
    ): String = jwt.subject.orEmpty()

    @GetMapping("/conflict")
    fun conflict(): Nothing = throw ExpectedException(HttpStatus.CONFLICT, "충돌했습니다.")

    @GetMapping("/boom")
    fun boom(): Nothing = error("unexpected")

    @GetMapping("/expo/{expoId}")
    fun expo(
        @PathVariable("expoId") expoId: String,
    ): String = expoApi.expo(expoId).title
}
