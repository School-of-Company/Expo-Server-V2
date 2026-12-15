package team.startup.expo.global.client.expo.projection

import team.startup.expo.global.client.expo.ExpoPeriod

/**
 * 검증을 마친 박람회 변경 이벤트. tombstone이면 [period]가 `null`이고 [sessionIds]가 비어 있다.
 * [features]는 기능 키별 `effectiveEnabled`이고, 이벤트에 없거나 해석할 수 없으면 `null`이다.
 */
data class ExpoProjectionChange(
    val expoId: String,
    val eventId: String,
    val version: Long,
    val deleted: Boolean,
    val period: ExpoPeriod?,
    val deleting: Boolean,
    val sessionIds: Set<Long>,
    val features: Map<String, Boolean>? = null,
)
