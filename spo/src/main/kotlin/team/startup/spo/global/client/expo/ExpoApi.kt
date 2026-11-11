package team.startup.spo.global.client.expo

import org.springframework.http.HttpHeaders
import org.springframework.web.bind.annotation.PathVariable
import org.springframework.web.bind.annotation.RequestHeader
import org.springframework.web.service.annotation.GetExchange
import org.springframework.web.service.annotation.HttpExchange

/** Expo-Expo-Server 내부 조회. 행사가 없으면 공급자가 404로 답한다. */
@HttpExchange("/internal/expo")
interface ExpoApi {
    @GetExchange("/{expoId}")
    fun expo(
        @PathVariable("expoId") expoId: String,
    ): ExpoSummary

    /** 요청자의 Authorization을 그대로 넘긴다. 전역 관리자의 행사 조회 권한 확인이며 행사 소유권을 뜻하지 않는다. */
    @GetExchange("/{expoId}/admin-access")
    fun adminAccess(
        @PathVariable("expoId") expoId: String,
        @RequestHeader(HttpHeaders.AUTHORIZATION) authorization: String,
    ): AdminAccess
}

data class ExpoSummary(
    val title: String,
    // yyyy-MM-dd
    val startedDay: String,
    val finishedDay: String,
    val location: String? = null,
)

data class AdminAccess(
    val expoId: String,
    val adminId: Long,
    val permission: String,
    val policyVersion: String,
    val scope: String,
)
